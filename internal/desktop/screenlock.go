package desktop

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type screenLockState struct {
	config                              *ui.Signal[localstate.ScreenLock]
	checking, unavailable, locked, busy *ui.Signal[bool]
	started, blurred                    time.Time
}

func newScreenLockState() screenLockState {
	return screenLockState{
		config:   ui.NewSignal(localstate.ScreenLock{}),
		checking: ui.NewSignal(false), unavailable: ui.NewSignal(false),
		locked: ui.NewSignal(false), busy: ui.NewSignal(false),
	}
}

func (a *App) setScreenLock(config localstate.ScreenLock, err error) {
	a.screenLock.config.Set(config)
	a.screenLock.unavailable.Set(err != nil)
	a.screenLock.locked.Set(config.Minutes > 0)
	a.screenLock.checking.Set(false)
}

func screenLockExpired(minutes int, now, started, blurred time.Time, systemIdle time.Duration) bool {
	if minutes <= 0 {
		return false
	}
	interval := time.Duration(minutes) * time.Minute
	if !blurred.IsZero() && now.Sub(blurred) >= interval {
		return true
	}
	return now.Sub(started) >= interval && systemIdle >= interval
}

func (a *App) watchScreenLock(window *mygo.Window) {
	check := func() {
		lock := &a.screenLock
		if lock.config.Peek().Minutes > 0 && !lock.locked.Peek() &&
			screenLockExpired(lock.config.Peek().Minutes, time.Now(), lock.started, lock.blurred, mygo.Power.IdleTime()) {
			a.lockScreen()
		}
	}
	if !window.IsFocused() {
		a.screenLock.blurred = time.Now()
	}
	window.OnBlur(func() { a.screenLock.blurred = time.Now() })
	window.OnFocus(func() {
		check()
		a.screenLock.blurred = time.Time{}
	})
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				mygo.RunOnMain(check)
			case <-a.ctx.Done():
				return
			}
		}
	}()
}

func (a *App) lockScreen() {
	if a.screenLock.config.Peek().Minutes == 0 || a.screenLock.locked.Peek() || a.screenLock.busy.Peek() {
		return
	}
	if form := a.hosts.form.Peek(); form != nil {
		form.clearCredentialDraft()
		form.proxyPassword.Set("")
	}
	a.backupPassword.Set("")
	a.hosts.form.Set(nil)
	a.hosts.groupDialog.Set(nil)
	if editor := a.projects.editor.Peek(); editor != nil && editor.environment.value != nil {
		form := &editor.environment
		form.showValue.Set(false)
		if original, _ := form.original(); form.sensitive.Get() || original.CredentialRef != "" {
			if form.value.Get() != "" {
				form.value.Set("")
				form.message.Set(a.t("锁屏已清除敏感草稿值，请重新输入。", "Screen lock cleared the sensitive draft value. Enter it again."))
			}
		}
	}
	a.projects.creation.Set(nil)
	a.projects.configPicker.Set(nil)
	a.hosts.terminal.Set(nil)
	a.containerLog.Set(nil)
	a.release.openReleaseLog.Set(0)
	a.menuOpen.Set(false)
	if a.updater.dialogOpen.Peek() && a.updater.dialogMode.Peek() != updateDialogInstalling {
		a.updater.dialogOpen.Set(false)
	}
	a.feedback.Set(nil)
	if item := a.confirmation.Peek(); item != nil && !item.allowWhenLocked {
		a.confirmation.Set(nil)
		item.resolve(0)
	}
	a.projects.message.Set(projectNoMessage)
	a.screenLock.locked.Set(true)
}

func (a *App) screenLockView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(panel, s.Width(s.Fill), s.MaxWidth(420)).Children(func() {
			ui.Dynamic(func() {
				switch {
				case a.screenLock.checking.Get():
					ui.Text(func() string { return a.t("正在读取锁屏设置", "Loading screen lock settings") })
				case a.screenLock.unavailable.Get():
					ui.Text(func() string { return a.t("无法读取锁屏设置", "Could not load screen lock settings") }).Style(section)
					a.primaryIcon("refresh", "重试", "Retry").OnClick(a.retryScreenLock)
				default:
					a.unlockForm()
				}
			})
		})
	})
}

func (a *App) retryScreenLock() {
	a.screenLock.checking.Set(true)
	store := a.store
	if store == nil {
		go a.loadSettings()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		config, err := store.ScreenLock(ctx)
		mygo.RunOnMain(func() { a.setScreenLock(config, err) })
	}()
}

func (a *App) unlockForm() {
	password, message := ui.NewSignal(""), ui.NewSignal("")
	ui.OnCleanup(func() { password.Set("") })
	submit := func() {
		if a.screenLock.busy.Peek() || password.Peek() == "" {
			return
		}
		config, current := a.screenLock.config.Peek(), password.Peek()
		password.Set("")
		message.Set("")
		a.screenLock.busy.Set(true)
		go func() {
			matches := config.Matches(current)
			recordScreenLockAudit("unlock", matches)
			mygo.RunOnMain(func() {
				a.screenLock.busy.Set(false)
				if !matches {
					message.Set("password")
					return
				}
				if a.screenLock.config.Peek() == config {
					a.screenLock.started = time.Now()
					a.screenLock.locked.Set(false)
					a.resumePendingUpdateDialog()
				}
			})
		}()
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Icon(shellIcons["lock"]).Style(s.Width(20), s.Height(20))
		ui.Text("devingPanel").Style(s.FontWeight(s.Semibold))
	})
	ui.Text(func() string { return a.t("已锁定", "Locked") }).Style(title)
	ui.Text(func() string {
		return a.t("输入本机锁屏密码以继续。", "Enter your screen lock password to continue.")
	}).Style(muted)
	a.lockPasswordInput(password, func() string { return a.t("锁屏密码", "Screen lock password") }, submit)
	a.lockFeedback(message)
	a.primaryIcon("unlock", "解锁", "Unlock").Disabled(func() bool {
		return a.screenLock.busy.Get() || password.Get() == ""
	}).OnClick(submit)
	ui.Column().Style(s.Gap(6)).Children(func() {
		label := func() string { return a.t("语言", "Language") }
		ui.Text(label)
		a.languageSelect(label)
	})
	ui.Text(func() string {
		return a.t("锁屏仅限制当前客户端窗口的操作。", "Screen lock limits access to this app window.")
	}).Style(muted)
}

func (a *App) lockPasswordInput(value *ui.Signal[string], label func() string, submit func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(label)
		input := ui.TextInput(value).Password(true).MaxLength(1024).OnSubmit(submit)
		input.Label(label).Style(s.Width(s.Fill), s.MaxWidth(640), s.Height(40), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.TextMuted))
	})
}

func (a *App) lockFeedback(code *ui.Signal[string]) {
	ui.Show(func() bool { return code.Get() != "" }, func() {
		ui.Text(func() string {
			switch code.Get() {
			case "password":
				return a.t("密码有误，请重试。", "Incorrect password. Try again.")
			case "new-password":
				return a.t("请输入 8 至 1024 个字符，两次输入须一致。", "Enter 8 to 1024 characters and confirm the same password.")
			case "interval":
				return a.t("间隔须为 1 至 1440 分钟的整数。", "Enter a whole number from 1 to 1440 minutes.")
			default:
				return a.t("无法保存锁屏设置，请重试。", "Could not save screen lock settings. Try again.")
			}
		}).Style(s.TextColor(s.Palette.Danger))
	})
}

func (a *App) securitySettings() {
	ui.DynamicOn(a.screenLock.config.Get, func(config localstate.ScreenLock) {
		current, password, confirmation := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
		message, mode := ui.NewSignal(""), ui.NewSignal("")
		initialMinutes := config.Minutes
		if initialMinutes == 0 {
			initialMinutes = localstate.DefaultLockMinutes
		}
		minutes := ui.NewSignal(strconv.Itoa(initialMinutes))
		ui.OnCleanup(func() {
			current.Set("")
			password.Set("")
			confirmation.Set("")
		})
		save := func() {
			if a.settingsLocked() || a.screenLock.busy.Peek() || a.store == nil {
				return
			}
			message.Set("")
			interval, err := strconv.Atoi(minutes.Peek())
			if mode.Peek() == "disable" {
				interval = 0
			} else if err != nil || interval < 1 || interval > 1440 {
				message.Set("interval")
				return
			}
			newPassword := ""
			if config.Minutes == 0 || mode.Peek() == "change" {
				newPassword = password.Peek()
				if newPassword != confirmation.Peek() || utf8.RuneCountInString(newPassword) < 8 || utf8.RuneCountInString(newPassword) > 1024 {
					message.Set("new-password")
					return
				}
			}
			oldPassword := current.Peek()
			current.Set("")
			password.Set("")
			confirmation.Set("")
			store := a.store
			operation := "interval"
			switch {
			case config.Minutes == 0:
				operation = "enable"
			case interval == 0:
				operation = "disable"
			case newPassword != "":
				operation = "change-password"
			}
			a.screenLock.busy.Set(true)
			go func() {
				ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
				defer cancel()
				next, err := store.UpdateScreenLock(ctx, config, oldPassword, newPassword, interval)
				recordScreenLockAudit(operation, err == nil)
				mygo.RunOnMain(func() {
					a.screenLock.busy.Set(false)
					if errors.Is(err, localstate.ErrLockPassword) {
						message.Set("password")
					} else if errors.Is(err, localstate.ErrLockNewPassword) {
						message.Set("new-password")
					} else if err != nil {
						a.notify(a.t("无法保存锁屏设置，请重试。", "Could not save screen lock settings. Try again."), false)
					} else {
						a.screenLock.started = time.Now()
						a.screenLock.config.Set(next)
						a.notify(a.t("锁屏设置已保存。", "Screen lock settings saved."), true)
					}
				})
			}()
		}
		disabled := func() bool { return a.settingsLocked() || a.screenLock.busy.Get() }
		ui.Column().Style(panel, s.Gap(12)).Children(func() {
			ui.Text(func() string { return a.t("安全", "Security") }).Style(section, s.Padding(0, 0, 12),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string { return a.t("本机锁屏", "Screen lock") }).Style(s.FontWeight(s.Semibold), s.Grow(1))
				if config.Minutes > 0 {
					a.historyResultBadge(a.t("已启用", "Enabled"), "success")
				} else {
					a.historyResultBadge(a.t("未启用", "Disabled"), "muted")
				}
			})
			ui.Text(func() string {
				return a.t("达到设定的无操作时长后会锁屏。重新打开客户端时也需要输入锁屏密码。", "The app locks after the selected idle time. Enter your password when you reopen it.")
			}).Style(muted)
			newPasswordInputs := func() {
				a.lockPasswordInput(password, func() string { return a.t("新锁屏密码", "New screen lock password") }, save)
				a.lockPasswordInput(confirmation, func() string { return a.t("确认新密码", "Confirm new password") }, save)
			}
			if config.Minutes == 0 {
				newPasswordInputs()
			}
			label := func() string {
				return a.t("无操作自动锁屏间隔", "Auto-lock after inactivity")
			}
			ui.Text(label)
			a.lockIntervalInput(minutes, label, disabled)
			if config.Minutes == 0 {
				a.lockFeedback(message)
				a.namedAction(ui.PrimaryButton(""), "lock", func() string { return a.t("启用锁屏", "Enable screen lock") }).
					Style(s.AlignSelf(s.Start)).Disabled(disabled).OnClick(save)
				ui.Text(func() string {
					return a.t("忘记密码后无法在客户端内找回。", "Keep your password safe. The app cannot recover it.")
				}).Style(muted)
				return
			}
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				a.namedAction(ui.Button(""), "save", func() string { return a.t("保存间隔", "Save interval") }).Disabled(disabled).OnClick(func() { mode.Set("interval") })
				a.namedAction(ui.Button(""), "key", func() string { return a.t("修改锁屏密码", "Change lock password") }).Disabled(disabled).OnClick(func() { mode.Set("change") })
				a.namedAction(ui.PrimaryButton(""), "lock", func() string { return a.t("立即锁屏", "Lock now") }).OnClick(a.lockScreen)
			})
			ui.Row().Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(12, 0, 0, 0)).Children(func() {
				a.namedAction(ui.Button(""), "unlock", func() string { return a.t("关闭锁屏", "Disable screen lock") }).Style(s.TextColor(s.Palette.Danger)).Disabled(disabled).OnClick(func() { mode.Set("disable") })
			})
			ui.DialogFor(mode, func(action string, dialog ui.Element) {
				ui.OnCleanup(func() {
					current.Set("")
					password.Set("")
					confirmation.Set("")
					message.Set("")
				})
				a.renderDialog(dialog, dialogLayout{
					title: func() string {
						switch action {
						case "change":
							return a.t("修改锁屏密码", "Change lock password")
						case "disable":
							return a.t("关闭锁屏", "Disable screen lock")
						default:
							return a.t("保存间隔", "Save interval")
						}
					},
					close: func() { mode.Set("") },
					content: func() {
						a.lockPasswordInput(current, func() string { return a.t("当前锁屏密码", "Current screen lock password") }, save)
						if action == "change" {
							newPasswordInputs()
						}
					},
					feedback: func() { a.lockFeedback(message) },
					actions: func() {
						if action == "disable" {
							a.namedAction(ui.PrimaryButton(""), "unlock", func() string { return a.t("确认关闭锁屏", "Disable screen lock") }).Style(destructiveAction).Disabled(disabled).OnClick(save)
						} else {
							a.namedAction(ui.PrimaryButton(""), "save", func() string { return a.t("确认保存", "Confirm save") }).Disabled(disabled).OnClick(save)
						}
					},
				})
			})
		})
	})
}

func (a *App) lockIntervalInput(minutes *ui.Signal[string], label func() string, disabled func() bool) {
	presets := []string{"1", "5", "15", "30", "60"}
	custom := ui.NewSignal(!slices.Contains(presets, minutes.Peek()))
	ui.DynamicOn(a.english.Get, func(bool) {
		options := make([]string, len(presets))
		for i, value := range presets {
			options[i] = value + a.t(" 分钟", " min")
		}
		other := a.t("自定义", "Custom")
		selected := other
		if index := slices.Index(presets, minutes.Peek()); index >= 0 && !custom.Peek() {
			selected = options[index]
		}
		preset := ui.NewSignal(selected)
		ui.Select(preset, append(options, other)).Label(label).Style(s.Width(s.Fill), s.MaxWidth(340)).Disabled(disabled).OnChange(func() {
			index := slices.Index(options, preset.Get())
			custom.Set(index < 0)
			if index >= 0 {
				minutes.Set(presets[index])
			}
		})
	})
	ui.Show(custom, func() {
		ui.TextInput(minutes).Label(func() string {
			return a.t("自定义间隔（分钟）", "Custom interval (minutes)")
		}).Style(s.Width(s.Fill), s.MaxWidth(340)).Disabled(disabled)
	})
}
