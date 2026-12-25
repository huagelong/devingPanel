package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (a *App) backupSettings() {
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	dialog := ui.NewSignal("")
	message := ui.NewSignal("")
	password, repeated := ui.NewSignal(""), ui.NewSignal("")
	busy, overwrite, cloud := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	var preview localstate.BackupConfig
	var envelope localstate.BackupEnvelope
	var source string
	disabled := func() bool { return busy.Get() || a.settingsLocked() }
	open := func(kind string) {
		password.Set("")
		repeated.Set("")
		overwrite.Set(false)
		message.Set("")
		dialog.Set(kind)
	}
	var stopOperation context.CancelFunc
	cancelOperation := func() {
		if stopOperation != nil {
			stopOperation()
			stopOperation = nil
			busy.Set(false)
		}
	}
	run := func(work func(context.Context) error, finish func(error)) {
		cancelOperation()
		request, stop := context.WithCancel(ctx)
		stopOperation = stop
		busy.Set(true)
		go func() {
			defer stop()
			err := work(request)
			mygo.RunOnMain(func() {
				if request.Err() == nil {
					stopOperation = nil
					busy.Set(false)
					finish(err)
				}
			})
		}()
	}
	submit := func() {
		if disabled() {
			return
		}
		store := a.store
		if store == nil && dialog.Peek() != "password" {
			return
		}
		switch dialog.Peek() {
		case "password":
			value := password.Peek()
			if value != repeated.Peek() || utf8.RuneCountInString(value) < 8 || utf8.RuneCountInString(value) > 1024 {
				message.Set("password-length")
				return
			}
			a.backupPassword.Set(value)
			open("")
		case "export":
			value := a.backupPassword.Peek()
			if value == "" {
				return
			}
			open("")
			options := mygo.SaveDialogOptions{Parent: a.window, Title: a.t("导出配置", "Export configuration"),
				DefaultPath: "devingpanel-" + time.Now().Format("20060102-150405") + ".json"}
			var path string
			run(func(ctx context.Context) error {
				var err error
				path, err = mygo.Dialog.Save(options)
				if err != nil || path == "" || ctx.Err() != nil {
					return err
				}
				data, err := encryptCurrentBackup(ctx, store, value)
				if err != nil || ctx.Err() != nil {
					return err
				}
				return writeNewBackup(path, data)
			}, func(err error) {
				switch {
				case errors.Is(err, os.ErrExist):
					a.notify(a.backupMessage("exists"), false)
				case err != nil:
					a.notify(a.backupMessage("export-error"), false)
				case path != "":
					a.notify(a.backupMessage("exported"), true)
				}
			})
		case "decrypt":
			value := password.Peek()
			selected := envelope
			password.Set("")
			var result localstate.BackupConfig
			run(func(context.Context) error {
				var err error
				result, err = selected.Decrypt(value)
				return err
			}, func(err error) {
				if dialog.Peek() != "decrypt" {
					return
				}
				if err != nil {
					message.Set("decrypt-error")
					return
				}
				preview = result
				open("restore")
			})
		case "restore":
			if overwrite.Peek() && !a.backupRestoreLocked() {
				a.restoreBackup(store, preview)
			}
		}
	}
	choose := func() {
		if disabled() || a.store == nil || a.backupRestoreLocked() {
			return
		}
		store := a.store
		options := mygo.OpenDialogOptions{Parent: a.window, Title: a.t("选择文件导入", "Choose backup file")}
		var path string
		var selected localstate.BackupEnvelope
		run(func(ctx context.Context) error {
			blocked, err := store.RestoreBlocked(ctx)
			if err != nil {
				return err
			}
			if blocked {
				return localstate.ErrRestoreBusy
			}
			paths, err := mygo.Dialog.Open(options)
			if err != nil || len(paths) != 1 || ctx.Err() != nil {
				return err
			}
			path = paths[0]
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			info, err := file.Stat()
			if err != nil || !info.Mode().IsRegular() || info.Size() > localstate.MaxBackupSize {
				return localstate.ErrBackupInvalid
			}
			data, err := io.ReadAll(io.LimitReader(file, localstate.MaxBackupSize+1))
			if err != nil {
				return err
			}
			selected, err = localstate.ParseBackup(data)
			return err
		}, func(err error) {
			switch {
			case errors.Is(err, localstate.ErrRestoreBusy):
				a.notify(a.backupMessage("blocked"), false)
			case err != nil:
				a.notify(a.backupMessage("invalid"), false)
			case path != "":
				source = filepath.Base(path)
				envelope = selected
				open("decrypt")
			}
		})
	}
	ui.Column().Style(panel, s.Gap(12)).Children(func() {
		ui.Text(func() string { return a.t("备份与恢复", "Backup and restore") }).Style(section)
		ui.Text(func() string {
			return a.t("备份保存在本机，包含主机、项目和非敏感设置。", "Backups include hosts, projects, and non-secret settings.")
		}).Style(muted)
		ui.Column().Style(s.Gap(8), s.Padding(12), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(140), s.Gap(6)).Children(func() {
					ui.Text(a.t("备份加密密码", "Backup encryption password")).Style(s.FontWeight(s.Semibold))
					ui.Dynamic(func() {
						if a.backupPassword.Get() == "" {
							a.historyResultBadge(a.t("未设置，无法创建备份", "Set a password to create backups"), "warning")
						} else {
							a.historyResultBadge(a.t("已设置 · 仅本次会话", "Set for this session"), "success")
						}
					})
				})
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Show(func() bool { return a.backupPassword.Get() == "" }, func() {
						a.primaryIcon("key", "设置加密密码", "Set backup password").
							Disabled(disabled).OnClick(func() { open("password") })
					}, func() {
						a.secondaryIcon("key", "更改加密密码", "Change backup password").
							Disabled(disabled).OnClick(func() { open("password") })
						a.toolIcon("delete", "清除密码", "Clear password").Disabled(disabled).
							OnClick(func() { a.backupPassword.Set("") })
					})
				})
			})
			ui.Text(a.t("密码仅在本次会话有效。恢复备份时需要输入创建备份时使用的密码。", "Passwords last for this session. To restore a backup, enter the password used to create it.")).Style(muted)
		})
		ui.Row().Style(s.Gap(16), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			underlineTab(func() string { return a.t("本地备份", "Local backup") }, func() bool { return !cloud.Get() }, func() { cloud.Set(false) })
			underlineTab(func() string { return a.t("S3 备份", "S3 backup") }, cloud.Get, func() { cancelOperation(); cloud.Set(true) })
		})
		ui.Show(cloud, func() {
			a.s3BackupSettings(func(data []byte, name string) error {
				selected, err := localstate.ParseBackup(data)
				if err == nil {
					envelope, source = selected, name
					open("decrypt")
				}
				return err
			})
		}, func() {
			ui.Text(func() string { return a.t("本地配置备份", "Local configuration backup") }).Style(s.FontWeight(s.Semibold))
			ui.Text(a.t("导出主机、项目和非敏感设置。导入前可预览配置和冲突。", "Export hosts, projects and non-secret settings. Review the configuration and conflicts before importing.")).Style(muted)
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Badge(func() string { return a.backupCounts(len(a.hosts.entries.Get()), len(a.projects.entries.Get())) })
				ui.Badge(a.t("加密 JSON · AES-256-GCM", "Encrypted JSON · AES-256-GCM"))
			})
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				a.primaryIcon("export", "导出配置", "Export configuration").Disabled(func() bool {
					return disabled() || a.backupPassword.Get() == ""
				}).OnClick(func() { open("export") })
				a.secondaryIcon("import", "选择文件导入", "Choose file to import").
					Disabled(func() bool { return disabled() || a.backupRestoreLocked() }).OnClick(choose)
			})
		})
		ui.Show(a.unsavedProject, func() {
			ui.Text(a.t("恢复前，请回到项目页保存或放弃未保存的更改。", "Save or discard your project changes before restoring a backup.")).Style(s.TextColor(s.Palette.Warning))
		})
		ui.Text(func() string {
			return a.t("请保管加密密码。备份排除凭据、变量值、发布历史和 VPS 数据。", "Keep your password safe. Backups exclude credentials, variable values, release history, and server data.")
		}).Style(muted, s.Background(s.Palette.Surface), s.Padding(12, 16), s.Radius(6))
	})
	ui.DialogFor(dialog, func(kind string, body ui.Element) {
		ui.OnCleanup(func() {
			if kind == "decrypt" {
				cancelOperation()
			}
			password.Set("")
			repeated.Set("")
		})
		title := func() string { return a.backupDialogTitle(kind) }
		a.renderDialog(body, dialogLayout{
			title: title, close: func() { cancelOperation(); open("") },
			content: func() {
				switch kind {
				case "password":
					a.backupPasswordField(password, func() string { return a.t("加密密码", "Backup password") }, nil)
					a.backupPasswordField(repeated, func() string { return a.t("确认密码", "Confirm password") }, submit)
				case "export":
					dialogTarget(a.backupCounts(len(a.hosts.entries.Peek()), len(a.projects.entries.Peek())), "JSON · AES-256-GCM")
				case "decrypt":
					dialogTarget(source)
					a.backupPasswordField(password, func() string { return a.t("备份文件密码", "Backup file password") }, submit)
				case "restore":
					dialogTarget(source, envelope.CreatedAt.Local().Format(time.DateTime), a.backupCounts(len(preview.Hosts), len(preview.Projects)))
					dialogWarning(a.t("恢复会清空本机发布历史。", "Restore clears local release history."),
						a.t("备份中的主机、项目和设置将覆盖本机配置。", "Hosts, projects and settings in this backup will replace the local configuration."))
					ui.DynamicOn(a.english.Get, func(bool) {
						ui.Checkbox(overwrite, a.t("我确认覆盖本机配置", "I confirm replacing local configuration"))
					})
				}
			},
			feedback: func() {
				ui.Show(func() bool { return message.Get() != "" }, func() {
					ui.Text(func() string { return a.backupMessage(message.Get()) }).Style(s.TextColor(s.Palette.Danger))
				})
			},
			actions: func() {
				icon := map[string]string{"password": "save", "export": "export", "decrypt": "unlock", "restore": "import"}[kind]
				button := a.namedAction(ui.PrimaryButton(""), icon, title)
				if kind == "restore" {
					button.Style(destructiveAction)
				}
				button.Disabled(func() bool {
					return disabled() || kind == "restore" && (!overwrite.Get() || a.backupRestoreLocked())
				}).OnClick(submit)
			},
		})
	})
}

func (a *App) backupPasswordField(value *ui.Signal[string], label func() string, submit func()) {
	ui.Text(label)
	ui.TextInput(value).Password(true).MaxLength(1024).OnSubmit(submit).Label(label).Style(s.Width(s.Fill))
}

func (a *App) backupCounts(hosts, projects int) string {
	return fmt.Sprintf(a.t("%d 台主机 · %d 个项目", "%d hosts · %d projects"), hosts, projects)
}

func (editor *projectEditor) missingReviewKeys() (environment, arguments []string) {
	scopedEnv, scopedArgs := map[string]bool{}, map[string]bool{}
	for _, scope := range editor.reviewKeys.Scopes {
		if scope.Service != "" {
			scopedArgs[scope.Name] = true
			if !slices.ContainsFunc(editor.manifest.Builds, func(build projectconfig.Build) bool {
				_, found := build.Args[scope.Name]
				return build.Service == scope.Service && found
			}) {
				arguments = append(arguments, scope.Service+" / "+scope.Name)
			}
			continue
		}
		scopedEnv[scope.Name] = true
		if scope.HostID != 0 && !slices.Contains(editor.targets.Get(), scope.HostID) {
			continue
		}
		if !slices.ContainsFunc(editor.environment.records.Get(), func(variable localstate.EnvironmentVariable) bool {
			return variable.Name == scope.Name && variable.HostID == scope.HostID
		}) {
			label := "*"
			if scope.HostID != 0 {
				label = fmt.Sprintf("#%d", scope.HostID)
			}
			environment = append(environment, label+" / "+scope.Name)
		}
	}
	for _, key := range editor.reviewKeys.Environment {
		if scopedEnv[key] {
			continue
		}
		if !slices.ContainsFunc(editor.environment.records.Get(), func(variable localstate.EnvironmentVariable) bool {
			return variable.Name == key && (variable.HostID == 0 || slices.Contains(editor.targets.Get(), variable.HostID))
		}) {
			environment = append(environment, key)
		}
	}
	for _, key := range editor.reviewKeys.BuildArgs {
		if scopedArgs[key] {
			continue
		}
		if !slices.ContainsFunc(editor.manifest.Builds, func(build projectconfig.Build) bool { _, found := build.Args[key]; return found }) {
			arguments = append(arguments, key)
		}
	}
	return environment, arguments
}

func (a *App) restoredProjectReview(editor *projectEditor) {
	confirm := ui.NewSignal(false)
	ui.Column().Style(panel).Children(func() {
		ui.Text(func() string {
			return a.t("请核对项目路径、构建参数、环境变量，并重新确认目标主机指纹。", "Review the project path, build arguments, and environment. Verify each target host fingerprint.")
		}).Style(muted)
		ui.Dynamic(func() {
			environment, arguments := editor.missingReviewKeys()
			for _, group := range []struct {
				label, tab string
				names      []string
			}{
				{a.t("待补充环境变量", "Missing variables"), "environment", environment},
				{a.t("待补充构建参数", "Missing build arguments"), "build", arguments},
			} {
				if len(group.names) > 0 {
					ui.Text(group.label + " · " + strings.Join(group.names, ", ")).Style(s.BreakAll(true))
					ui.Button(a.t("去补充", "Edit") + " · " + group.label).Style(s.AlignSelf(s.Start)).OnClick(func() { editor.tab.Set(group.tab) })
				}
			}
			ui.Text(a.t("* 表示项目通用，# 表示主机编号。请核对变量和构建参数的值。旧备份缺少范围，请逐台主机、逐个服务核对。", "* means project-wide, # identifies a host. Verify values. For older backups without scopes, check every host and service.")).Style(muted)
		})
		a.namedAction(ui.Button(""), "check", func() string { return a.t("确认已复核项目", "Confirm project review") }).Style(s.AlignSelf(s.Start)).
			Disabled(func() bool {
				targets, hosts := editor.targets.Get(), a.hosts.entries.Get()
				environment, arguments := editor.missingReviewKeys()
				return len(environment)+len(arguments) > 0 || editor.baseline == nil || editor.dirty() || len(targets) == 0 || a.projectChangesBlocked() ||
					slices.ContainsFunc(targets, func(id int64) bool {
						return !slices.ContainsFunc(hosts, func(host localstate.Host) bool { return host.ID == id && host.Fingerprint != "" })
					})
			}).OnClick(func() { confirm.Set(true) })
	})
	ui.Dialog(confirm, func(body ui.Element) {
		a.renderDialog(body, dialogLayout{
			title: func() string { return a.t("复核项目", "Review project") }, close: func() { confirm.Set(false) },
			content: func() {
				targetDetail := editor.record.Directory
				if cfg := projectConfigDisplay(editor.record, false); cfg != "" {
					targetDetail += " · " + cfg
				}
				dialogTarget(editor.name.Peek(), targetDetail)
				ui.Text(func() string {
					return a.t("确认已核对项目配置并可重新发布？", "Confirm that the project is ready to release again?")
				})
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "check", func() string { return a.t("确认已复核", "Confirm review") }).Disabled(a.projectChangesBlocked).OnClick(func() {
					confirm.Set(false)
					store := a.store
					a.projects.operation.Set(a.t("正在保存项目复核结果", "Saving project review"))
					a.projects.busy.Set(true)
					go func() {
						ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
						defer cancel()
						err := store.ConfirmRestoredProject(ctx, editor.record.ID)
						mygo.RunOnMain(func() {
							a.projects.operation.Set("")
							a.projects.busy.Set(false)
							if err == nil {
								editor.needsReview.Set(false)
							} else {
								a.projects.message.Set(projectDatabaseError)
							}
						})
					}()
				})
			},
		})
	})
}

func (a *App) backupDialogTitle(kind string) string {
	switch kind {
	case "password":
		return a.t("保存加密密码", "Save backup password")
	case "export":
		return a.t("导出配置", "Export configuration")
	case "decrypt":
		return a.t("解密并预览", "Decrypt and preview")
	default:
		return a.t("确认恢复", "Confirm restore")
	}
}

func (a *App) backupMessage(code string) string {
	switch code {
	case "password-length":
		return a.t("请输入两次相同的密码，长度为 8 至 1024 个字符。", "Enter the same 8 to 1024 character password twice.")
	case "decrypt-error":
		return a.t("密码错误或备份文件已损坏。", "The password is incorrect or the backup is damaged.")
	case "invalid":
		return a.t("请选择受支持的桌面加密备份文件。", "Choose a supported encrypted desktop backup file.")
	case "exists":
		return a.t("该文件已存在，请选择新文件名。", "This file already exists. Choose a new filename.")
	case "exported":
		return a.t("加密配置已导出。", "Encrypted configuration exported.")
	case "restored":
		return a.t("配置已恢复。请重新确认主机指纹并复核项目。", "Configuration restored. Verify host fingerprints and review projects.")
	case "blocked":
		return a.t("请先结束发布或核对未确认的任务。", "Finish or verify pending release work first.")
	case "export-error":
		return a.t("导出失败，请检查文件位置和权限。", "Export failed. Check the file location and permissions.")
	default:
		return a.t("恢复失败，原有配置仍可使用。", "Restore failed. Your existing configuration is still available.")
	}
}

func (a *App) unsavedProject() bool {
	editor := a.projects.editor.Get()
	return editor != nil && (editor.record.ID == 0 || editor.dirty())
}

func (a *App) backupRestoreLocked() bool {
	return a.mcp.changing.Get() || a.unsavedProject() || a.releaseWorkInProgress() || a.projects.busy.Get() ||
		a.hosts.form.Get() != nil || a.hosts.groupDialog.Get() != nil
}

func (a *App) restoreBackup(store *localstate.Store, backup localstate.BackupConfig) {
	if a.backupRestoreLocked() {
		a.notify(a.backupMessage("blocked"), false)
		return
	}
	a.backupRestoring.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		defer cancel()
		err := store.RestoreBackup(ctx, backup)
		if err != nil {
			code := "restore-error"
			if errors.Is(err, localstate.ErrRestoreBusy) {
				code = "blocked"
			}
			mygo.RunOnMain(func() { a.backupRestoring.Set(false); a.notify(a.backupMessage(code), false) })
			return
		}
		hosts, hostErr := store.Hosts(ctx)
		projects, projectErr := store.Projects(ctx)
		groups, groupErr := store.HostGroups(ctx)
		groupEnvCodes, _ := store.HostGroupEnvCodes(ctx)
		summaries := readProjectSummaries(projects)
		schedule, _ := store.CleanupSchedule(ctx)
		mygo.RunOnMain(func() {
			a.stopMCP()
			a.hosts.entries.Set(hosts)
			a.hosts.groups.Set(groups)
			if groupEnvCodes != nil {
				a.hosts.groupEnvCodes.Set(groupEnvCodes)
			}
			a.hosts.checks.Set(map[int64]hostObservation{})
			a.hosts.detailID.Set(0)
			a.resources.projectID = 0
			a.hosts.terminal.Set(nil)
			a.hosts.loadFailed.Set(hostErr != nil || groupErr != nil)
			a.projects.editor.Set(nil)
			a.projects.creation.Set(nil)
			a.projects.configPicker.Set(nil)
			a.projects.entries.Set(summaries)
			a.projects.loadFailed.Set(projectErr != nil)
			a.release.step.Set(releaseProjectStep)
			a.release.project.Set(projectSummary{})
			a.release.targets.Set(nil)
			a.release.host.Set(localstate.Host{})
			a.release.batchHosts.Set(nil)
			a.release.review.Set(nil)
			a.release.tasks.Set(nil)
			a.release.active.Set(nil)
			a.release.historyDetails.Set(0)
			a.release.openReleaseLog.Set(0)
			a.release.message.Set("")
			a.release.history.Set(false)
			a.release.batchWaiting.Set("")
			a.release.batchVerifying.Set("")
			a.containerHost.Set(0)
			a.containerLog.Set(nil)
			a.feedback.Set(nil)
			a.retention.count.Set(strconv.Itoa(backup.Keep))
			a.retention.schedule.Set(schedule)
			a.retention.automatic.Set(schedule.Enabled)
			a.themeMode.Set(backup.Theme)
			a.updateTheme()
			a.resourceInterval.Set(backup.CollectionSeconds)
			select {
			case <-a.resourceIntervalUpdates:
			default:
			}
			a.resourceIntervalUpdates <- backup.CollectionSeconds
			a.resourceScanGeneration.Set(a.resourceScanGeneration.Peek() + 1)
			a.backupRestoring.Set(false)
			a.notify(a.backupMessage("restored"), true)
		})
		removeQueuedHostCredentials(ctx, store, removeHostCredential)
		if dir, err := mygo.App.Path(mygo.PathUserData); err == nil {
			removeBackupArchives(ctx, store, dir)
		}
	}()
}

func writeNewBackup(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

func removeBackupArchives(ctx context.Context, store *localstate.Store, directory string) {
	paths, err := store.BackupArchivesToRemove(ctx)
	if err != nil {
		return
	}
	for _, path := range paths {
		relative, err := filepath.Rel(directory, path)
		if err != nil || relative != filepath.Base(relative) || !strings.HasPrefix(relative, "release-") || filepath.Ext(relative) != ".tar" {
			continue
		}
		if err := os.Remove(path); err == nil || errors.Is(err, os.ErrNotExist) {
			_ = store.FinishBackupArchiveRemoval(ctx, path)
		}
	}
}

func encryptCurrentBackup(ctx context.Context, store *localstate.Store, value string) ([]byte, error) {
	backup, err := store.BackupSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	for i := range backup.Projects {
		project := &backup.Projects[i]
		if manifest, _, err := projectconfig.LoadFile(project.Directory, project.ConfigFile); err == nil {
			for _, build := range manifest.Builds {
				for key := range build.Args {
					project.BuildArgs = append(project.BuildArgs, key)
					scope := localstate.BackupKeyScope{Service: build.Service, Name: key}
					if !slices.Contains(project.Scopes, scope) {
						project.Scopes = append(project.Scopes, scope)
					}
				}
			}
			sort.Strings(project.BuildArgs)
			project.BuildArgs = slices.Compact(project.BuildArgs)
		}
	}
	return localstate.EncryptBackup(backup, value)
}
