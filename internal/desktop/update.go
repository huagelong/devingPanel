package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/updater"
)

const (
	updateDialogAvailable     = "available"
	updateDialogError         = "error"
	updateDialogInstalling    = "installing"
	updateDialogInstalledWait = "installed-wait"

	updateStageDownloading = "downloading"
	updateStageApplying    = "applying"

	updateCheckInitialDelay = 10 * time.Second
	updateCheckInterval     = 24 * time.Hour
	updateProgressInterval  = 80 * time.Millisecond
)

type updateState struct {
	source           *updater.DualSource
	settings         *ui.Signal[localstate.UpdaterSettings]
	checking         *ui.Signal[bool]
	available        *ui.Signal[*updater.Info]
	checkError       *ui.Signal[string]
	dialogOpen       *ui.Signal[bool]
	dialogMode       *ui.Signal[string]
	installError     *ui.Signal[string]
	downloaded       *ui.Signal[int64]
	total            *ui.Signal[int64]
	installStage     *ui.Signal[string]
	installCancel    context.CancelFunc
	pendingAutoPopup bool
	relaunching      bool
	markdownOpts     markdown.Options

	checkFn     func(ctx context.Context, src *updater.DualSource, currentVersion string) (*updater.Info, error)
	relaunchFn  func()
	openURLFn   func(url string) error
	versionFn   func() string
	isDevFn     func() bool
	nowFn       func() time.Time
	runOnMainFn func(func())
}

func newUpdateState() updateState {
	return updateState{
		source:       updater.NewDualSource(localstate.UpdateSourceMirror),
		settings:     ui.NewSignal(localstate.UpdaterSettings{Source: localstate.UpdateSourceMirror, AutoCheck: true}),
		checking:     ui.NewSignal(false),
		available:    ui.NewSignal[*updater.Info](nil),
		checkError:   ui.NewSignal(""),
		dialogOpen:   ui.NewSignal(false),
		dialogMode:   ui.NewSignal(updateDialogAvailable),
		installError: ui.NewSignal(""),
		downloaded:   ui.NewSignal(int64(0)),
		total:        ui.NewSignal(int64(0)),
		installStage: ui.NewSignal(updateStageDownloading),
		checkFn:      updater.Check,
		relaunchFn:   func() { mygo.App.Relaunch() },
		openURLFn:    mygo.Shell.OpenExternal,
		versionFn:    mygo.App.Version,
		isDevFn:      mygo.IsDev,
		nowFn:        time.Now,
		runOnMainFn:  mygo.RunOnMain,
	}
}

func (a *App) currentAppVersion() string {
	if a.updater.versionFn != nil {
		if v := strings.TrimSpace(a.updater.versionFn()); v != "" {
			return v
		}
	}
	return "0.0.0"
}

func (a *App) watchUpdates() {
	go func() {
		timer := time.NewTimer(updateCheckInitialDelay)
		defer timer.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-timer.C:
				a.updater.runOnMainFn(func() {
					if a.updater.settings.Peek().AutoCheck && !a.updater.isDevFn() {
						a.checkForUpdates(false)
					}
				})
				timer.Reset(updateCheckInterval)
			}
		}
	}()
}

func (a *App) saveUpdaterSettingsAsync(prefs localstate.UpdaterSettings) {
	store := a.store
	if store == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		_ = store.SaveUpdaterSettings(ctx, prefs)
	}()
}

func (a *App) setUpdateSource(source string) {
	normalized := localstate.NormalizeUpdateSource(source)
	a.updater.source.SetSource(normalized)
	prefs := a.updater.settings.Peek()
	prefs.Source = normalized
	a.updater.settings.Set(prefs)
	a.saveUpdaterSettingsAsync(prefs)
}

func (a *App) setAutoCheckUpdates(enabled bool) {
	prefs := a.updater.settings.Peek()
	prefs.AutoCheck = enabled
	a.updater.settings.Set(prefs)
	a.saveUpdaterSettingsAsync(prefs)
}

func (a *App) skipAvailableUpdate() {
	info := a.updater.available.Peek()
	if info == nil {
		a.updater.dialogOpen.Set(false)
		return
	}
	prefs := a.updater.settings.Peek()
	prefs.SkippedVersion = info.Version
	a.updater.settings.Set(prefs)
	a.updater.dialogOpen.Set(false)
	a.updater.pendingAutoPopup = false
	a.saveUpdaterSettingsAsync(prefs)
}

func (a *App) openUpdateDialog() {
	if a.updater.available.Peek() != nil {
		a.updater.installError.Set("")
		a.updater.dialogMode.Set(updateDialogAvailable)
		a.updater.dialogOpen.Set(true)
		a.updater.pendingAutoPopup = false
		return
	}
	if a.updater.checkError.Peek() != "" {
		a.updater.dialogMode.Set(updateDialogError)
		a.updater.dialogOpen.Set(true)
		return
	}
	a.checkForUpdates(true)
}

func (a *App) resumePendingUpdateDialog() {
	if !a.updater.pendingAutoPopup {
		return
	}
	if a.updater.available.Peek() == nil {
		a.updater.pendingAutoPopup = false
		return
	}
	if a.screenLock.locked.Peek() || a.screenLock.checking.Peek() || a.screenLock.unavailable.Peek() ||
		a.confirmation.Peek() != nil || a.backupRestoring.Peek() {
		return
	}
	a.updater.pendingAutoPopup = false
	a.updater.installError.Set("")
	a.updater.dialogMode.Set(updateDialogAvailable)
	a.updater.dialogOpen.Set(true)
}

func (a *App) checkForUpdates(manual bool) {
	if a.updater.checking.Peek() || a.updater.dialogMode.Peek() == updateDialogInstalling {
		return
	}
	a.updater.checking.Set(true)
	src := a.updater.source
	current := a.currentAppVersion()
	checkFn := a.updater.checkFn
	nowFn := a.updater.nowFn

	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		info, err := checkFn(ctx, src, current)
		checkedAt := nowFn().UnixMilli()
		a.updater.runOnMainFn(func() {
			a.updater.checking.Set(false)
			if a.ctx.Err() != nil {
				return
			}
			if errors.Is(err, updater.ErrDevBuild) {
				if manual {
					a.notify(a.t("开发构建不支持自动更新。", "Development builds do not support automatic updates."), false)
				}
				return
			}
			prefs := a.updater.settings.Peek()
			prefs.LastCheckedMS = checkedAt
			a.updater.settings.Set(prefs)
			a.saveUpdaterSettingsAsync(prefs)

			if err != nil {
				msg := a.formatUpdateError(err)
				a.updater.checkError.Set(msg)
				if manual {
					a.updater.dialogMode.Set(updateDialogError)
					a.updater.dialogOpen.Set(true)
				}
				return
			}
			a.updater.checkError.Set("")
			if info == nil {
				a.updater.available.Set(nil)
				a.updater.pendingAutoPopup = false
				if manual {
					if a.updater.dialogMode.Peek() == updateDialogError {
						a.updater.dialogOpen.Set(false)
					}
					a.notify(fmt.Sprintf(a.t("当前已是最新版本 v%s。", "You are already on the latest version v%s."), current), true)
				}
				return
			}
			a.updater.available.Set(info)
			a.updater.installError.Set("")
			if manual {
				a.updater.pendingAutoPopup = false
				a.updater.dialogMode.Set(updateDialogAvailable)
				a.updater.dialogOpen.Set(true)
				return
			}
			if info.Version == prefs.SkippedVersion {
				return
			}
			if a.screenLock.locked.Peek() || a.screenLock.checking.Peek() || a.screenLock.unavailable.Peek() ||
				a.confirmation.Peek() != nil || a.backupRestoring.Peek() || a.updater.dialogOpen.Peek() {
				a.updater.pendingAutoPopup = true
				return
			}
			a.updater.dialogMode.Set(updateDialogAvailable)
			a.updater.dialogOpen.Set(true)
		})
	}()
}

func (a *App) formatUpdateError(err error) string {
	text := err.Error()
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "signature") || strings.Contains(lower, "not signed"):
		return a.t("更新包签名校验失败，已拒绝安装。请检查更新源或稍后重试。", "Update signature verification failed. Installation was rejected.")
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return a.t("连接更新源超时，可切换更新源后重试。", "Timed out connecting to the update source. Switch source and try again.")
	case strings.Contains(lower, "http "):
		return fmt.Sprintf(a.t("更新源返回异常（%s），可切换更新源后重试。", "Update source returned an error (%s). Switch source and try again."), text)
	default:
		return fmt.Sprintf(a.t("无法获取更新：%s", "Could not fetch update: %s"), text)
	}
}

func (a *App) updateBlockedReason() string {
	if a.releaseRunning() || a.releaseWorkInProgress() || a.projects.busy.Peek() || a.backupRestoring.Peek() {
		return a.t("当前有正在执行的发布、保存或恢复任务，请等待完成后再更新。", "Wait for active releases, saves, or restores to finish before updating.")
	}
	if editor := a.projects.editor.Peek(); editor != nil && (editor.record.ID == 0 || editor.dirty()) {
		return a.t("项目有未保存的修改，请先保存或放弃后再更新。", "Save or discard unsaved project changes before updating.")
	}
	return ""
}

func (a *App) startUpdateInstall() {
	info := a.updater.available.Peek()
	if info == nil || a.updater.dialogMode.Peek() == updateDialogInstalling {
		return
	}
	if !info.CanSelfUpdate {
		url := a.updater.source.DownloadPageURL(a.updater.source.Source(), info.Version)
		if err := a.updater.openURLFn(url); err != nil {
			a.updater.installError.Set(a.t("无法打开浏览器下载页，请手动前往官网或 GitHub Releases 下载。", "Could not open the download page in your browser. Visit the website or GitHub Releases manually."))
		}
		return
	}
	if reason := a.updateBlockedReason(); reason != "" {
		a.updater.installError.Set(reason)
		return
	}
	if info.Install == nil {
		a.updater.installError.Set(a.t("当前版本缺少安装能力，请前往下载页手动更新。", "This build cannot install the update automatically. Open the download page to update manually."))
		return
	}

	ctx, cancel := context.WithCancel(a.ctx)
	a.updater.installCancel = cancel
	a.updater.installError.Set("")
	a.updater.downloaded.Set(0)
	a.updater.total.Set(0)
	a.updater.installStage.Set(updateStageDownloading)
	a.updater.dialogMode.Set(updateDialogInstalling)
	a.updater.dialogOpen.Set(true)

	var (
		progressMu     sync.Mutex
		lastProgress   time.Time
		lastDownloaded int64
		lastTotal      int64
	)
	progress := func(downloaded, total int64) {
		now := time.Now()
		progressMu.Lock()
		done := total > 0 && downloaded >= total
		reset := downloaded < lastDownloaded || (lastTotal > 0 && total != lastTotal)
		if !done && !reset && now.Sub(lastProgress) < updateProgressInterval {
			progressMu.Unlock()
			return
		}
		lastProgress = now
		lastDownloaded = downloaded
		lastTotal = total
		progressMu.Unlock()
		a.updater.runOnMainFn(func() {
			if a.updater.dialogMode.Peek() != updateDialogInstalling {
				return
			}
			a.updater.downloaded.Set(downloaded)
			a.updater.total.Set(total)
			if done {
				a.updater.installStage.Set(updateStageApplying)
			} else {
				a.updater.installStage.Set(updateStageDownloading)
			}
		})
	}

	go func() {
		err := info.Install(ctx, progress)
		cancel()
		a.updater.runOnMainFn(func() {
			a.updater.installCancel = nil
			if a.ctx.Err() != nil {
				return
			}
			if err != nil {
				a.updater.dialogMode.Set(updateDialogAvailable)
				a.updater.installStage.Set(updateStageDownloading)
				if errors.Is(err, context.Canceled) {
					a.updater.installError.Set("")
					return
				}
				a.updater.installError.Set(a.formatUpdateError(err))
				return
			}
			if reason := a.updateBlockedReason(); reason != "" {
				a.updater.installError.Set(reason)
				a.updater.dialogMode.Set(updateDialogInstalledWait)
				return
			}
			a.updater.relaunching = true
			a.updater.relaunchFn()
		})
	}()
}

func (a *App) cancelUpdateInstall() {
	if a.updater.installStage.Peek() == updateStageApplying {
		return
	}
	if a.updater.installCancel != nil {
		a.updater.installCancel()
	}
}

func (a *App) restartInstalledUpdate() {
	if reason := a.updateBlockedReason(); reason != "" {
		a.updater.installError.Set(reason)
		return
	}
	a.updater.relaunching = true
	a.updater.relaunchFn()
}

func (a *App) closeUpdateDialog() {
	if a.updater.dialogMode.Peek() == updateDialogInstalling {
		return
	}
	a.updater.dialogOpen.Set(false)
}

func (a *App) updateSourceLabel(source string) string {
	if source == localstate.UpdateSourceGitHub {
		return "GitHub"
	}
	return a.t("官方镜像", "Official mirror")
}

func (a *App) updateSourceSelect(compact bool) {
	label := func() string { return a.t("更新源", "Update source") }
	ui.DynamicOn(a.english.Get, func(bool) {
		mirrorLabel := a.updateSourceLabel(localstate.UpdateSourceMirror)
		ghLabel := a.updateSourceLabel(localstate.UpdateSourceGitHub)
		selected := ui.NewSignal(a.updateSourceLabel(a.updater.settings.Get().Source))
		ui.Effect(func() {
			selected.Set(a.updateSourceLabel(a.updater.settings.Get().Source))
		})
		control := ui.Select(selected, []string{mirrorLabel, ghLabel}).Label(label).
			Style(s.Height(36))
		if compact {
			control.Style(s.Width(144), s.MinWidth(132))
		} else {
			control.Style(s.Width(s.Fill), s.MaxWidth(340))
		}
		control.Disabled(func() bool {
			return a.updater.checking.Get() || a.updater.dialogMode.Get() == updateDialogInstalling
		}).OnChange(func() {
			if selected.Get() == ghLabel {
				a.setUpdateSource(localstate.UpdateSourceGitHub)
			} else {
				a.setUpdateSource(localstate.UpdateSourceMirror)
			}
		})
	})
}

func (a *App) renderUpdateDialog() {
	dismissable := ui.NewSignal(false)
	ui.Effect(func() {
		dismissable.Set(a.updater.dialogOpen.Get() && a.updater.dialogMode.Get() != updateDialogInstalling)
	})
	ui.Watch(dismissable.Get, func(next, prev bool) {
		if prev && !next && a.updater.dialogOpen.Peek() && a.updater.dialogMode.Peek() != updateDialogInstalling {
			a.updater.dialogOpen.Set(false)
		}
	})
	ui.Dialog(dismissable, func(body ui.Element) {
		a.renderUpdateDialogPanel(body)
	})
	ui.Show(func() bool {
		return a.updater.dialogOpen.Get() && a.updater.dialogMode.Get() == updateDialogInstalling
	}, func() {
		ui.Overlay(func() {
			ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0),
				s.Align(s.Center), s.Justify(s.Center), s.Padding(16), s.Background(s.RGBA(0, 0, 0, 0.35))).Children(func() {
				panelEl := ui.Column().Style(s.Background(s.Palette.Background), s.Radius(8),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.16)})).Role(ui.RoleDialog)
				a.renderUpdateDialogPanel(panelEl)
			})
		})
	})
}

func (a *App) renderUpdateDialogPanel(body ui.Element) {
	mode := a.updater.dialogMode.Get
	installing := func() bool { return mode() == updateDialogInstalling }
	body.Style(dialogMotion, s.Width(s.Fill), s.MaxWidth(580), s.MaxHeight(s.Percent(90)), s.Padding(20), s.Gap(16)).Children(func() {
		titleFn := func() string {
			switch mode() {
			case updateDialogError:
				return a.t("检查更新失败", "Update check failed")
			case updateDialogInstalledWait:
				return a.t("更新已安装", "Update installed")
			case updateDialogInstalling:
				info := a.updater.available.Get()
				if info != nil {
					if a.updater.installStage.Get() == updateStageApplying {
						return fmt.Sprintf(a.t("正在安装 devingPanel %s…", "Installing devingPanel %s…"), info.Version)
					}
					return fmt.Sprintf(a.t("正在下载 devingPanel %s…", "Downloading devingPanel %s…"), info.Version)
				}
				return a.t("正在下载更新…", "Downloading update…")
			default:
				info := a.updater.available.Get()
				if info != nil {
					return fmt.Sprintf(a.t("devingPanel %s 可更新", "devingPanel %s available"), info.Version)
				}
				return a.t("发现新版本", "Update available")
			}
		}
		closeBtn := a.dialogHeader(titleFn, a.closeUpdateDialog)
		closeBtn.Disabled(installing)

		ui.Text(func() string {
			cur := a.currentAppVersion()
			switch mode() {
			case updateDialogError:
				return a.t("无法从当前更新源获取版本信息，可切换更新源后重试。", "Could not check for updates from the current source. Switch the source and try again.")
			case updateDialogInstalledWait:
				return a.t("新版本文件已准备就绪。完成当前任务并保存修改后，重启应用即可生效。", "The new version is ready. Finish active tasks and save your changes, then restart to apply it.")
			default:
				info := a.updater.available.Get()
				if info != nil && !info.CanSelfUpdate {
					return fmt.Sprintf(a.t("当前版本 %s。当前安装方式不支持自动替换，请前往下载页手动更新。", "Current version %s. This installation cannot update itself. Open the download page to update manually."), cur)
				}
				return fmt.Sprintf(a.t("当前版本 %s。安装前会先退出 devingPanel，完成后自动重新打开。", "Current version %s. devingPanel will quit before installing and reopen automatically."), cur)
			}
		}).Style(muted, s.FontSize(13))

		ui.DynamicOn(func() string {
			currentMode := mode()
			if currentMode == updateDialogError {
				if a.updater.checking.Get() {
					return "error:checking"
				}
				return "error:" + a.updater.checkError.Get()
			}
			notes := ""
			if info := a.updater.available.Get(); info != nil {
				notes = strings.TrimSpace(info.Notes)
			}
			return "notes:" + currentMode + "\x00" + notes
		}, func(state string) {
			if state == "error:checking" {
				ui.Column().Style(dialogSurface, s.Padding(14, 16), s.Gap(6)).Children(func() {
					ui.Text(func() string { return a.t("正在检查更新…", "Checking for updates…") }).Style(muted, s.FontSize(13))
				})
				return
			}
			if msg, ok := strings.CutPrefix(state, "error:"); ok {
				ui.Column().Style(dialogSurface, s.Padding(14, 16), s.Gap(6)).Children(func() {
					ui.Text(msg).Style(s.FontSize(13), s.BreakAll(true))
				})
				return
			}
			_, notes, _ := strings.Cut(state, "\x00")
			ui.ScrollView().Style(dialogSurface, s.Shrink(1), s.MinHeight(0), s.MaxHeight(300), s.Padding(14, 16)).Children(func() {
				if notes == "" {
					ui.Text(func() string {
						return a.t("此版本未附带更新说明。", "No release notes were provided for this version.")
					}).Style(muted, s.FontSize(13))
					return
				}
				markdown.View(notes, &a.updater.markdownOpts)
			})
		})

		ui.Show(func() bool { return a.updater.installError.Get() != "" }, func() {
			dialogWarning(a.updater.installError.Get(), "")
		})

		ui.Row().Style(s.Shrink(0), s.Gap(12), s.Wrap(true), s.Align(s.Center),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(14, 0, 0, 0)).Children(func() {
			ui.DynamicOn(mode, func(currentMode string) {
				switch currentMode {
				case updateDialogInstalling:
					a.updateInstallProgressFooter()
				case updateDialogError:
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(func() string { return a.t("更新源", "Update source") }).Style(muted, s.FontSize(13), s.NoShrink(true))
						a.updateSourceSelect(true)
					})
					ui.Box().Style(s.Grow(1))
					ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.End)).Children(func() {
						ui.Button(a.t("关闭", "Close")).Style(pressMotion, s.MinHeight(36), s.Padding(0, 14)).OnClick(a.closeUpdateDialog)
						ui.PrimaryButton(func() string {
							if a.updater.checking.Get() {
								return a.t("正在检查…", "Checking…")
							}
							return a.t("重试", "Retry")
						}).Style(pressMotion, s.MinHeight(36), s.Padding(0, 14)).
							Disabled(a.updater.checking).OnClick(func() { a.checkForUpdates(true) })
					})
				case updateDialogInstalledWait:
					ui.Box().Style(s.Grow(1))
					ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.End)).Children(func() {
						ui.Button(a.t("稍后手动重启", "Restart later")).Style(pressMotion, s.MinHeight(36), s.Padding(0, 14)).OnClick(a.closeUpdateDialog)
						ui.PrimaryButton(a.t("立即重启", "Restart now")).Style(pressMotion, s.MinHeight(36), s.Padding(0, 14)).OnClick(a.restartInstalledUpdate)
					})
				default:
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(func() string { return a.t("更新源", "Update source") }).Style(muted, s.FontSize(13), s.NoShrink(true))
						a.updateSourceSelect(true)
					})
					ui.Box().Style(s.Grow(1))
					ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.End)).Children(func() {
						ui.Button(a.t("跳过此版本", "Skip this version")).Style(pressMotion, s.MinHeight(36), s.Padding(0, 12)).OnClick(a.skipAvailableUpdate)
						ui.ButtonBase().Label(func() string { return a.t("稍后", "Later") }).
							Style(pressMotion, s.MinHeight(36), s.Padding(0, 14), s.Radius(6),
								s.Background(s.Palette.Surface), s.Hover(s.Background(s.Palette.SurfaceHover)),
								s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus))).
							OnClick(a.closeUpdateDialog).
							Children(func() { ui.Text(func() string { return a.t("稍后", "Later") }) })
						primaryLabel := func() string {
							if info := a.updater.available.Get(); info != nil && !info.CanSelfUpdate {
								return a.t("前往下载页", "Open download page")
							}
							return a.t("安装并重启", "Install and restart")
						}
						ui.PrimaryButton(primaryLabel).Style(pressMotion, s.MinHeight(36), s.Padding(0, 14)).OnClick(a.startUpdateInstall)
					})
				}
			})
		})
	})
}

func (a *App) updateInstallProgressFooter() {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
		ui.Text(func() string {
			if a.updater.installStage.Get() == updateStageApplying {
				return a.t("正在校验签名并准备更新文件…", "Verifying signature and preparing update…")
			}
			downloaded := a.updater.downloaded.Get()
			total := a.updater.total.Get()
			if total > 0 {
				percent := int(min(100, downloaded*100/total))
				return fmt.Sprintf(a.t("正在下载更新 %s / %s（%d%%）", "Downloading update %s / %s (%d%%)"), formatBytes(downloaded), formatBytes(total), percent)
			}
			if downloaded > 0 {
				return fmt.Sprintf(a.t("正在下载更新 %s", "Downloading update %s"), formatBytes(downloaded))
			}
			return a.t("正在连接更新源…", "Connecting to update source…")
		}).Style(muted, s.FontSize(13))
		ui.ProgressBar(func() float64 {
			if a.updater.installStage.Get() == updateStageApplying {
				return -1
			}
			total := a.updater.total.Get()
			if total <= 0 {
				return -1
			}
			return min(1, float64(a.updater.downloaded.Get())/float64(total))
		}).Style(s.Width(s.Fill), s.Height(8))
	})
	ui.Button(a.t("取消", "Cancel")).Style(pressMotion, s.MinHeight(36), s.Padding(0, 14)).
		Disabled(func() bool { return a.updater.installStage.Get() == updateStageApplying }).
		OnClick(a.cancelUpdateInstall)
}

func formatBytes(bytes int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case bytes >= mb:
		return fmt.Sprintf("%.1f MB", float64(bytes)/mb)
	case bytes >= kb:
		return fmt.Sprintf("%.1f KB", float64(bytes)/kb)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

func (a *App) hasAvailableUpdate() bool {
	info := a.updater.available.Get()
	return info != nil && info.Version != a.updater.settings.Get().SkippedVersion
}

func (a *App) sidebarUpdateButton(drawer bool) {
	_ = drawer
	label := func() string {
		if a.hasAvailableUpdate() {
			return fmt.Sprintf(a.t("有新版本 v%s，点击更新", "Update v%s available"), a.updater.available.Get().Version)
		}
		if a.updater.checking.Get() {
			return a.t("正在检查更新…", "Checking for updates…")
		}
		return a.t("检查更新", "Check for updates")
	}
	ui.ButtonBase().Label(label).Tooltip(label).Style(ghostStyle, s.Width(36), s.Height(36), s.Padding(0), s.Dynamic(func() s.Attr {
		if a.hasAvailableUpdate() {
			color := a.historyResultColor("success")
			return s.Of(
				s.TextColor(color),
				s.Background(color.Alpha(0.14)),
				s.Hover(s.Background(color.Alpha(0.22))),
				s.BorderWidth(1),
				s.BorderColor(color.Alpha(0.35)),
			)
		}
		return s.TextColor(s.Palette.TextMuted)
	})).Disabled(func() bool {
		return a.updater.checking.Get() || a.updater.dialogMode.Get() == updateDialogInstalling
	}).OnClick(func() {
		a.menuOpen.Set(false)
		a.openUpdateDialog()
	}).Children(func() {
		ui.Icon(actionIcon("download")).Style(s.Width(19), s.Height(19))
		ui.Show(a.hasAvailableUpdate, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Top(5), s.Right(5), s.Width(6), s.Height(6), s.Radius(3),
				s.Background(func() s.Color { return a.historyResultColor("success") }))
		})
	})
}

func (a *App) footerVersionControl() {
	version := a.currentAppVersion()
	if version == "" || version == "0.0.0" {
		if raw := mygo.App.Version(); raw != "" {
			version = raw
		} else {
			return
		}
	}
	ui.ButtonBase().Label(func() string {
		if a.hasAvailableUpdate() {
			return fmt.Sprintf(a.t("有更新 v%s", "Update v%s"), a.updater.available.Get().Version)
		}
		return fmt.Sprintf(a.t("检查更新（v%s）", "Check for updates (v%s)"), version)
	}).Tooltip(func() string {
		return a.t("点击检查或查看应用更新", "Click to check or view app updates")
	}).Style(ghostStyle, s.Height(24), s.Padding(0, 8), s.Gap(6)).OnClick(a.openUpdateDialog).Children(func() {
		ui.Dynamic(func() {
			if a.hasAvailableUpdate() {
				ui.Icon(actionIcon("download")).Style(s.Width(13), s.Height(13), s.TextColor(a.linkColor()))
				ui.Text(fmt.Sprintf(a.t("有更新 v%s", "Update v%s"), a.updater.available.Get().Version)).Style(s.FontSize(12), s.TextColor(a.linkColor()))
				return
			}
			ui.Text("v"+version).Style(muted, s.FontSize(12))
		})
	})
}

func (a *App) updateSettings() {
	ui.Column().Style(panel, s.Padding(0), s.Gap(0)).Children(func() {
		ui.Column().Style(s.Padding(20, 24), s.Gap(6), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text(func() string { return a.t("关于与更新", "About & Updates") }).Style(section)
			ui.Text(func() string {
				return a.t("查看当前版本、选择更新源并检查应用更新。", "View the current version, choose an update source, and check for updates.")
			}).Style(muted)
		})
		ui.Column().Style(s.Padding(24), s.Gap(16), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Grow(1), s.MinWidth(180)).Children(func() {
					ui.Text(func() string {
						return fmt.Sprintf(a.t("当前版本 v%s", "Current version v%s"), a.currentAppVersion())
					}).Style(s.FontWeight(s.Semibold), s.NoShrink(true))
					ui.Box().Children(func() {
						ui.Dynamic(func() {
							switch {
							case a.updater.checking.Get():
								a.historyResultBadge(a.t("检查中", "Checking"), "")
							case a.updater.available.Get() != nil:
								a.historyResultBadge(fmt.Sprintf(a.t("有新版本 v%s", "Update v%s"), a.updater.available.Get().Version), "success")
							case a.updater.checkError.Get() != "":
								a.historyResultBadge(a.t("检查失败", "Check failed"), "danger")
							}
						})
					})
				})
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return a.updater.available.Get() != nil }, func() {
						ui.PrimaryButton(a.t("查看更新", "View update")).Style(pressMotion, s.MinHeight(36), s.Padding(0, 14)).OnClick(a.openUpdateDialog)
					})
					a.namedAction(ui.Button(""), "refresh", func() string {
						if a.updater.checking.Get() {
							return a.t("正在检查…", "Checking…")
						}
						if a.updater.checkError.Get() != "" {
							return a.t("重试检查", "Retry check")
						}
						return a.t("检查更新", "Check for updates")
					}).Disabled(func() bool {
						return a.updater.checking.Get() || a.updater.dialogMode.Get() == updateDialogInstalling
					}).OnClick(func() { a.checkForUpdates(true) })
				})
			})

			ui.Text(func() string {
				prefs := a.updater.settings.Get()
				parts := []string{}
				if prefs.LastCheckedMS > 0 {
					ts := time.UnixMilli(prefs.LastCheckedMS).Local().Format("2006-01-02 15:04")
					parts = append(parts, fmt.Sprintf(a.t("上次检查：%s", "Last checked: %s"), ts))
				} else {
					parts = append(parts, a.t("尚未检查更新。", "Not checked yet."))
				}
				if prefs.SkippedVersion != "" {
					parts = append(parts, fmt.Sprintf(a.t("已跳过版本：v%s", "Skipped version: v%s"), prefs.SkippedVersion))
				}
				return strings.Join(parts, " · ")
			}).Style(muted, s.FontSize(13))

			ui.Show(func() bool { return a.updater.checkError.Get() != "" }, func() {
				ui.Column().Style(dialogSurface, s.Padding(12, 14), s.Gap(4)).Children(func() {
					ui.Text(a.updater.checkError.Get).Style(s.TextColor(s.Palette.Danger), s.FontSize(13), s.BreakAll(true))
				})
			})

			ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))

			ui.Column().Style(s.Gap(6)).Children(func() {
				auto := ui.NewSignal(a.updater.settings.Get().AutoCheck)
				ui.Effect(func() { auto.Set(a.updater.settings.Get().AutoCheck) })
				ui.Checkbox(auto, a.t("启动时自动检查更新", "Check for updates automatically")).OnChange(func() {
					a.setAutoCheckUpdates(auto.Get())
				})
				ui.Text(func() string {
					return a.t("应用启动后在后台静默检查，运行期间每 24 小时检查一次。", "Checks quietly after launch and every 24 hours while running.")
				}).Style(muted, s.FontSize(13))
			})

			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.Text(func() string { return a.t("更新源", "Update source") })
				a.updateSourceSelect(false)
				ui.Text(func() string {
					return a.t("官方镜像通过 Cloudflare 加速分发；GitHub 直连官方发布页，两者校验同一发布签名。切换后将在下次下载或重试时生效。", "The official mirror is served via Cloudflare; GitHub connects directly to Releases. Both verify the same signature. Changes apply to the next download or retry.")
				}).Style(muted, s.FontSize(13))
			})
		})
	})
}
