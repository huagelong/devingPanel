package desktop

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

const mainTrayID = "devingpanel-main"

var reservedAppShortcuts = []struct {
	accelerator string
	zh, en      string
}{
	{"CmdOrCtrl+K", "快速跳转", "Quick jump"},
	{"CmdOrCtrl+L", "立即锁屏", "Lock now"},
	{"CmdOrCtrl+S", "保存项目", "Save project"},
}

type windowBehaviorState struct {
	settings      *ui.Signal[localstate.WindowBehavior]
	shortcut      *ui.Signal[ui.KeyShortcut]
	errorMessage  *ui.Signal[string]
	recording     bool
	registeredKey string
	tray          *mygo.Tray
	trayActive    bool
	icon          []byte
	quitRequested bool
	forceQuit     bool
	saveMu        sync.Mutex
	latestSave    localstate.WindowBehavior
	pendingSave   *localstate.WindowBehavior
	saveDirty     bool
	saveRunning   bool

	registerShortcutFn   func(acc string, fn func()) error
	unregisterShortcutFn func(acc string)
	createTrayFn         func() error
	destroyTrayFn        func()
	isVisibleFn          func() bool
	isMinimizedFn        func() bool
	hideWindowFn         func()
	showWindowFn         func()
	closeWindowFn        func()
	destroyWindowFn      func()
}

func newWindowBehaviorState() windowBehaviorState {
	defaults := localstate.WindowBehavior{BossKey: localstate.DefaultBossKey}
	return windowBehaviorState{
		settings: ui.NewSignal(defaults),
		shortcut: ui.NewSignal(parseShortcutOrZero(defaults.BossKey)),
		errorMessage: ui.NewSignal(""),
	}
}

func parseShortcutOrZero(acc string) ui.KeyShortcut {
	acc = strings.TrimSpace(acc)
	if acc == "" {
		return ui.KeyShortcut{}
	}
	parsed, err := ui.ParseKeyShortcut(acc)
	if err != nil {
		return ui.KeyShortcut{}
	}
	return parsed
}

func sameShortcut(left, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == right {
		return true
	}
	if left == "" || right == "" {
		return false
	}
	lp, lerr := ui.ParseKeyShortcut(left)
	rp, rerr := ui.ParseKeyShortcut(right)
	return lerr == nil && rerr == nil && lp == rp
}

func (a *App) SetIcon(png []byte) {
	if len(png) == 0 {
		a.windowBehavior.icon = nil
		return
	}
	a.windowBehavior.icon = append([]byte(nil), png...)
}

func (a *App) BeginForceQuit() {
	a.windowBehavior.forceQuit = true
}

func (a *App) needsTray(prefs localstate.WindowBehavior) bool {
	return prefs.MinimizeToTray || prefs.BossKeyEnabled
}

func (a *App) hasQuitGuard() bool {
	editor := a.projects.editor.Peek()
	unsaved := editor != nil && (editor.record.ID == 0 || editor.dirty())
	active := a.releaseWorkInProgress() || a.releaseRunning() || a.projects.busy.Peek()
	return unsaved || active
}

func (a *App) windowVisible() bool {
	visible := true
	if a.windowBehavior.isVisibleFn != nil {
		visible = a.windowBehavior.isVisibleFn()
	} else if a.window != nil {
		visible = a.window.IsVisible()
	}
	if !visible {
		return false
	}
	if a.windowBehavior.isMinimizedFn != nil {
		return !a.windowBehavior.isMinimizedFn()
	}
	if a.window != nil {
		return !a.window.IsMinimized()
	}
	return true
}

func (a *App) ShowWindow() {
	a.showWindow()
}

func (a *App) showWindow() {
	if a.windowBehavior.showWindowFn != nil {
		a.windowBehavior.showWindowFn()
		return
	}
	if a.window == nil {
		return
	}
	if a.window.IsMinimized() {
		a.window.Restore()
	}
	a.window.Show()
	a.window.Focus()
}

func (a *App) hideToTray() bool {
	if err := a.ensureTray(); err != nil {
		msg := a.formatTrayError(err)
		a.windowBehavior.errorMessage.Set(msg)
		a.notify(msg, false)
		return false
	}
	if a.windowBehavior.hideWindowFn != nil {
		a.windowBehavior.hideWindowFn()
		return true
	}
	if a.window != nil {
		a.window.Hide()
	}
	return true
}

func (a *App) closeWindow() {
	if a.windowBehavior.closeWindowFn != nil {
		a.windowBehavior.closeWindowFn()
		return
	}
	if a.window != nil {
		a.window.Close()
	}
}

func (a *App) destroyWindow() {
	if a.windowBehavior.destroyWindowFn != nil {
		a.windowBehavior.destroyWindowFn()
		return
	}
	if a.window != nil {
		a.window.Destroy()
	}
}

func (a *App) toggleWindowVisibility() {
	if a.windowVisible() {
		a.hideToTray()
		return
	}
	a.showWindow()
}

func (a *App) toggleBossKey() {
	if a.windowVisible() {
		if !a.hideToTray() {
			return
		}
		prefs := a.windowBehavior.settings.Peek()
		if prefs.BossKeyLockScreen && a.screenLock.config.Peek().Minutes > 0 && !a.screenLock.locked.Peek() {
			a.lockScreen()
		}
		return
	}
	a.showWindow()
}

func (a *App) RequestQuit() {
	a.windowBehavior.quitRequested = true
	if !a.windowVisible() && a.hasQuitGuard() {
		a.showWindow()
	}
}

func (a *App) requestQuitFromTray() {
	a.RequestQuit()
	a.closeWindow()
}

func (a *App) trayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: a.t("显示 / 隐藏窗口", "Show / Hide window"),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleWindowVisibility() },
		},
		mygo.Separator(),
		{
			Label: a.t("退出 devingPanel", "Quit devingPanel"),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.requestQuitFromTray() },
		},
	})
}

func (a *App) ensureTray() error {
	if a.windowBehavior.trayActive {
		return nil
	}
	if a.windowBehavior.createTrayFn != nil {
		if err := a.windowBehavior.createTrayFn(); err != nil {
			return err
		}
		a.windowBehavior.trayActive = true
		return nil
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      mainTrayID,
		Icon:    a.windowBehavior.icon,
		ToolTip: "devingPanel",
		Menu:    a.trayMenu(),
	})
	if err != nil {
		return err
	}
	tray.OnClick(func() { a.toggleWindowVisibility() })
	a.windowBehavior.tray = tray
	a.windowBehavior.trayActive = true
	return nil
}

func (a *App) destroyTray() {
	if !a.windowBehavior.trayActive {
		return
	}
	if a.windowBehavior.destroyTrayFn != nil {
		a.windowBehavior.destroyTrayFn()
	}
	if a.windowBehavior.tray != nil {
		a.windowBehavior.tray.Destroy()
		a.windowBehavior.tray = nil
	}
	a.windowBehavior.trayActive = false
}

func (a *App) refreshTrayMenu() {
	if a.windowBehavior.tray != nil {
		a.windowBehavior.tray.SetMenu(a.trayMenu())
	}
}

func (a *App) registerShortcut(acc string, fn func()) error {
	if a.windowBehavior.registerShortcutFn != nil {
		return a.windowBehavior.registerShortcutFn(acc, fn)
	}
	return mygo.GlobalShortcut.Register(acc, fn)
}

func (a *App) unregisterShortcut(acc string) {
	if acc == "" {
		return
	}
	if a.windowBehavior.unregisterShortcutFn != nil {
		a.windowBehavior.unregisterShortcutFn(acc)
		return
	}
	mygo.GlobalShortcut.Unregister(acc)
}

func (a *App) formatTrayError(err error) string {
	return fmt.Sprintf(a.t("无法创建系统托盘图标：%v", "Could not create the system tray icon: %v"), err)
}

func (a *App) formatBossKeyError(acc string, err error) string {
	return fmt.Sprintf(a.t("无法注册老板键 %s（可能已被其他应用占用）：%v", "Could not register boss key %s (it may be in use by another app): %v"), acc, err)
}

func (a *App) syncBossKey(prefs localstate.WindowBehavior) {
	if a.windowBehavior.registeredKey != "" {
		a.unregisterShortcut(a.windowBehavior.registeredKey)
		a.windowBehavior.registeredKey = ""
	}
	if !prefs.BossKeyEnabled {
		a.windowBehavior.errorMessage.Set("")
		return
	}
	if a.windowBehavior.recording {
		return
	}
	acc := strings.TrimSpace(prefs.BossKey)
	if acc == "" {
		a.windowBehavior.errorMessage.Set(a.t("请先录制老板键快捷键。", "Record a boss key shortcut first."))
		return
	}
	if err := a.registerShortcut(acc, a.toggleBossKey); err != nil {
		a.windowBehavior.errorMessage.Set(a.formatBossKeyError(acc, err))
		return
	}
	a.windowBehavior.registeredKey = acc
	a.windowBehavior.errorMessage.Set("")
}

func (a *App) applyWindowBehavior(prefs localstate.WindowBehavior) {
	a.windowBehavior.settings.Set(prefs)
	a.windowBehavior.shortcut.Set(parseShortcutOrZero(prefs.BossKey))
	if a.needsTray(prefs) {
		if err := a.ensureTray(); err != nil {
			a.windowBehavior.errorMessage.Set(a.formatTrayError(err))
			return
		}
	} else {
		a.destroyTray()
	}
	a.syncBossKey(prefs)
}

func (a *App) cleanupWindowBehavior() {
	if a.windowBehavior.registeredKey != "" {
		a.unregisterShortcut(a.windowBehavior.registeredKey)
		a.windowBehavior.registeredKey = ""
	}
	a.destroyTray()
}

func (a *App) saveWindowBehaviorAsync(prefs localstate.WindowBehavior) {
	store := a.store
	if store == nil {
		return
	}
	a.windowBehavior.saveMu.Lock()
	copyPrefs := prefs
	a.windowBehavior.latestSave = prefs
	a.windowBehavior.pendingSave = &copyPrefs
	a.windowBehavior.saveDirty = true
	if a.windowBehavior.saveRunning {
		a.windowBehavior.saveMu.Unlock()
		return
	}
	a.windowBehavior.saveRunning = true
	a.windowBehavior.saveMu.Unlock()

	go func() {
		for {
			a.windowBehavior.saveMu.Lock()
			next := a.windowBehavior.pendingSave
			a.windowBehavior.pendingSave = nil
			if next == nil {
				a.windowBehavior.saveRunning = false
				a.windowBehavior.saveMu.Unlock()
				return
			}
			a.windowBehavior.saveMu.Unlock()

			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			err := store.SaveWindowBehavior(ctx, *next)
			cancel()

			if err == nil {
				a.windowBehavior.saveMu.Lock()
				if a.windowBehavior.pendingSave == nil {
					a.windowBehavior.saveDirty = false
				}
				a.windowBehavior.saveMu.Unlock()
			}
		}
	}()
}

func (a *App) flushWindowBehavior(ctx context.Context) {
	if a.store == nil {
		return
	}
	a.windowBehavior.saveMu.Lock()
	dirty := a.windowBehavior.saveDirty || a.windowBehavior.pendingSave != nil
	latest := a.windowBehavior.latestSave
	a.windowBehavior.pendingSave = nil
	a.windowBehavior.saveMu.Unlock()
	if !dirty {
		return
	}
	if err := a.store.SaveWindowBehavior(ctx, latest); err == nil {
		a.windowBehavior.saveMu.Lock()
		if a.windowBehavior.pendingSave == nil {
			a.windowBehavior.saveDirty = false
		}
		a.windowBehavior.saveMu.Unlock()
	}
}

func (a *App) setMinimizeToTray(enabled bool) {
	next := a.windowBehavior.settings.Peek()
	next.MinimizeToTray = enabled
	if a.needsTray(next) {
		if err := a.ensureTray(); err != nil {
			a.windowBehavior.errorMessage.Set(a.formatTrayError(err))
			return
		}
	}
	a.windowBehavior.settings.Set(next)
	if !a.needsTray(next) {
		a.destroyTray()
	}
	if next.BossKeyEnabled {
		a.syncBossKey(next)
	} else {
		a.windowBehavior.errorMessage.Set("")
	}
	a.saveWindowBehaviorAsync(next)
}

func (a *App) setBossKeyEnabled(enabled bool) {
	next := a.windowBehavior.settings.Peek()
	next.BossKeyEnabled = enabled
	if a.needsTray(next) {
		if err := a.ensureTray(); err != nil {
			a.windowBehavior.errorMessage.Set(a.formatTrayError(err))
			return
		}
	}
	a.windowBehavior.settings.Set(next)
	a.syncBossKey(next)
	if !a.needsTray(next) {
		a.destroyTray()
	}
	a.saveWindowBehaviorAsync(next)
}

func (a *App) setBossKey(acc string) {
	acc = strings.TrimSpace(acc)
	next := a.windowBehavior.settings.Peek()
	if sameShortcut(next.BossKey, acc) {
		return
	}
	next.BossKey = acc
	a.windowBehavior.settings.Set(next)
	a.syncBossKey(next)
	a.saveWindowBehaviorAsync(next)
}

func (a *App) setBossKeyRecording(active bool) {
	a.windowBehavior.recording = active
	if active {
		if a.windowBehavior.registeredKey != "" {
			a.unregisterShortcut(a.windowBehavior.registeredKey)
			a.windowBehavior.registeredKey = ""
		}
		return
	}
	a.syncBossKey(a.windowBehavior.settings.Peek())
}

func (a *App) setBossKeyLockScreen(enabled bool) {
	next := a.windowBehavior.settings.Peek()
	next.BossKeyLockScreen = enabled
	a.windowBehavior.settings.Set(next)
	a.saveWindowBehaviorAsync(next)
}

func (a *App) validateBossKey(key ui.KeyShortcut) error {
	if key.IsZero() {
		return nil
	}
	for _, reserved := range reservedAppShortcuts {
		parsed, err := ui.ParseKeyShortcut(reserved.accelerator)
		if err != nil {
			continue
		}
		if key.Mods == parsed.Mods && key.Key == parsed.Key {
			return fmt.Errorf(a.t("该快捷键已用于「%s」，请换一个。", "This shortcut is used for %s. Choose another."), a.t(reserved.zh, reserved.en))
		}
	}
	return nil
}

func (a *App) windowBehaviorSettings() {
	ui.Watch(a.windowBehavior.shortcut.Get, func(current, _ ui.KeyShortcut) {
		acc := current.Accelerator()
		if sameShortcut(acc, a.windowBehavior.settings.Peek().BossKey) {
			return
		}
		a.setBossKey(acc)
	})
	ui.Column().Style(s.Gap(16), s.Padding(16, 0, 0, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(func() string { return a.t("窗口与快捷键", "Window & shortcuts") }).Style(s.FontWeight(s.Semibold))
			ui.Text(func() string {
				return a.t("控制关闭主窗口时的行为与全局隐藏快捷键。", "Control what happens when closing the main window and the global hide shortcut.")
			}).Style(muted)
		})
		ui.DynamicOn(a.english.Get, func(bool) {
			minimize := ui.NewSignal(a.windowBehavior.settings.Peek().MinimizeToTray)
			ui.Effect(func() { minimize.Set(a.windowBehavior.settings.Get().MinimizeToTray) })
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Checkbox(minimize, a.t("关闭主窗口时最小化到系统托盘", "Minimize to system tray when closing the window")).
					Disabled(a.settingsLocked).OnChange(func() {
					a.setMinimizeToTray(minimize.Get())
					minimize.Set(a.windowBehavior.settings.Peek().MinimizeToTray)
				})
				ui.Text(func() string {
					return a.t("开启后关闭按钮只隐藏窗口；如需退出，请使用托盘菜单。", "Closing hides the window instead of quitting. Use the tray menu to exit.")
				}).Style(muted)
			})
			ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(s.Palette.Border))
			bossEnabled := ui.NewSignal(a.windowBehavior.settings.Peek().BossKeyEnabled)
			ui.Effect(func() { bossEnabled.Set(a.windowBehavior.settings.Get().BossKeyEnabled) })
			lockOnHide := ui.NewSignal(a.windowBehavior.settings.Peek().BossKeyLockScreen)
			ui.Effect(func() { lockOnHide.Set(a.windowBehavior.settings.Get().BossKeyLockScreen) })
			ui.Column().Style(s.Gap(10)).Children(func() {
				ui.Checkbox(bossEnabled, a.t("启用老板键（一键隐藏或唤回窗口）", "Enable boss key (hide or restore the window)")).
					Disabled(a.settingsLocked).OnChange(func() {
					a.setBossKeyEnabled(bossEnabled.Get())
					bossEnabled.Set(a.windowBehavior.settings.Peek().BossKeyEnabled)
				})
				ui.Text(func() string {
					return a.t("在后台按下快捷键可快速隐藏或唤回主窗口。", "Press the shortcut from any app to hide or restore the window.")
				}).Style(muted)
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.Text(a.t("老板键快捷键", "Boss key shortcut"))
					ui.ShortcutRecorder(a.windowBehavior.shortcut).
						Label(a.t("老板键快捷键", "Boss key shortcut")).
						Placeholder(a.t("点击录制快捷键", "Click to record shortcut")).
						Validate(a.validateBossKey).
						OnRecording(a.setBossKeyRecording).
						Style(s.Width(s.Fill), s.MaxWidth(340), s.Height(36)).
						Disabled(a.settingsLocked)
					ui.Text(func() string {
						return a.t("按下带修饰键的组合即可录制，Backspace/Delete 可清除。", "Press a key combination with a modifier to record. Backspace or Delete clears it.")
					}).Style(muted)
				})
				ui.Show(func() bool { return a.windowBehavior.errorMessage.Get() != "" }, func() {
					ui.Text(a.windowBehavior.errorMessage.Get).Style(s.TextColor(s.Palette.Danger))
				})
				lockDisabled := func() bool {
					return a.settingsLocked() || !a.windowBehavior.settings.Get().BossKeyEnabled || a.screenLock.config.Get().Minutes == 0
				}
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.Checkbox(lockOnHide, a.t("按老板键隐藏时同时锁定界面", "Lock screen when hiding with the boss key")).
						Disabled(lockDisabled).OnChange(func() {
						a.setBossKeyLockScreen(lockOnHide.Get())
						lockOnHide.Set(a.windowBehavior.settings.Peek().BossKeyLockScreen)
					})
					ui.Show(func() bool { return a.screenLock.config.Get().Minutes == 0 }, func() {
						ui.Text(func() string {
							return a.t("在「安全」中启用本机锁屏后可使用此选项。", "Enable screen lock in Security to use this option.")
						}).Style(muted)
					})
				})
			})
		})
	})
}
