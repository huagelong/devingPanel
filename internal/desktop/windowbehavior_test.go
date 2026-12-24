package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func newWindowBehaviorTestApp(t *testing.T) (*App, *localstate.Store, *windowBehaviorMock) {
	t.Helper()
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	mock := &windowBehaviorMock{visible: true}
	app := New(ctx)
	app.store = store
	app.dataStatus.Set("ready")
	app.windowBehavior.registerShortcutFn = func(acc string, fn func()) error {
		if mock.registerErr != nil {
			return mock.registerErr
		}
		mock.registered = append(mock.registered, acc)
		mock.activeKey = acc
		mock.bossKeyFn = fn
		return nil
	}
	app.windowBehavior.unregisterShortcutFn = func(acc string) {
		mock.unregistered = append(mock.unregistered, acc)
		if mock.activeKey == acc {
			mock.activeKey = ""
			mock.bossKeyFn = nil
		}
	}
	app.windowBehavior.createTrayFn = func() error {
		if mock.trayErr != nil {
			return mock.trayErr
		}
		mock.trayCreates++
		return nil
	}
	app.windowBehavior.destroyTrayFn = func() {
		mock.trayDestroys++
	}
	app.windowBehavior.isVisibleFn = func() bool { return mock.visible }
	app.windowBehavior.isMinimizedFn = func() bool { return mock.minimized }
	app.windowBehavior.hideWindowFn = func() { mock.visible = false; mock.hides++ }
	app.windowBehavior.showWindowFn = func() { mock.visible = true; mock.minimized = false; mock.shows++ }
	app.windowBehavior.closeWindowFn = func() {
		mock.closes++
		ev := &mygo.CloseEvent{}
		app.handleClose(ev)
		mock.lastPrevented = ev.DefaultPrevented()
	}
	return app, store, mock
}

type windowBehaviorMock struct {
	visible       bool
	minimized     bool
	hides         int
	shows         int
	closes        int
	trayCreates   int
	trayDestroys  int
	registered    []string
	unregistered  []string
	activeKey     string
	bossKeyFn     func()
	registerErr   error
	trayErr       error
	lastPrevented bool
}

func waitForWindowBehavior(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for persisted window behavior")
}

func TestWindowBehaviorSettingsLayout(t *testing.T) {
	for _, tc := range []struct {
		name    string
		width   float32
		dark    bool
		english bool
		file    string
	}{
		{"wide-light-zh", 1200, false, false, "window-behavior-1200.png"},
		{"wide-dark-zh", 1200, true, false, "window-behavior-dark-1200.png"},
		{"narrow-light-zh", 390, false, false, "window-behavior-390.png"},
		{"wide-light-en", 1200, false, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _, _ := newWindowBehaviorTestApp(t)
			app.theme.Set(desktopTheme(tc.dark))
			app.english.Set(tc.english)
			app.page.Set(settings)
			app.settingsSection.Set(1)
			app.compact.Set(tc.width < 768)
			app.wide.Set(tc.width >= 1100)

			tester := ui.NewTester(app.View, tc.width, 850)
			defer tester.Close()
			tester.Frame()

			expected := []string{
				"外观与窗口",
				"窗口与快捷键",
				"关闭主窗口时最小化到系统托盘",
				"启用老板键（一键隐藏或唤回窗口）",
				"老板键快捷键",
				"按老板键隐藏时同时锁定界面",
			}
			if tc.english {
				expected = []string{
					"Appearance & Window",
					"Window & shortcuts",
					"Minimize to system tray when closing the window",
					"Enable boss key (hide or restore the window)",
					"Boss key shortcut",
					"Lock screen when hiding with the boss key",
				}
			}
			for _, label := range expected {
				rect, ok := tester.Find(label)
				if !ok {
					t.Fatalf("missing %q in %v", label, tester.Texts())
				}
				if rect.X < -1 || rect.X+rect.W > tc.width+1 {
					t.Fatalf("clipped %q: %+v (width %.0f)", label, rect, tc.width)
				}
			}
			if tc.file != "" {
				captureDesktopLayout(t, tester, tc.file)
			}
		})
	}
}

func TestWindowBehaviorMinimizeToTrayAndExitGuards(t *testing.T) {
	app, store, mock := newWindowBehaviorTestApp(t)
	ctx := context.Background()

	// Default closes normally without creating a tray.
	ev := &mygo.CloseEvent{}
	app.handleClose(ev)
	if ev.DefaultPrevented() || mock.hides != 0 || mock.trayCreates != 0 {
		t.Fatalf("default close should exit directly: prevented=%v hides=%d trays=%d", ev.DefaultPrevented(), mock.hides, mock.trayCreates)
	}

	// Enable minimize-to-tray: creates tray and persists.
	app.setMinimizeToTray(true)
	if !app.windowBehavior.trayActive || mock.trayCreates != 1 {
		t.Fatalf("expected tray created, active=%v creates=%d", app.windowBehavior.trayActive, mock.trayCreates)
	}
	waitForWindowBehavior(t, func() bool { return store.WindowBehavior(ctx).MinimizeToTray })

	// Window close hides to tray instead of quitting.
	ev = &mygo.CloseEvent{}
	app.handleClose(ev)
	if !ev.DefaultPrevented() || mock.hides != 1 || mock.visible {
		t.Fatalf("close should hide to tray: prevented=%v hides=%d visible=%v", ev.DefaultPrevented(), mock.hides, mock.visible)
	}

	// Tray quit shows window when quit guard is active, then calls closeWindow bypassing tray.
	app.projects.busy.Set(true)
	app.requestQuitFromTray()
	if mock.shows != 1 || !mock.visible || mock.closes != 1 || !mock.lastPrevented {
		t.Fatalf("tray quit with active task should show window and trigger close guard: shows=%d visible=%v closes=%d prevented=%v",
			mock.shows, mock.visible, mock.closes, mock.lastPrevented)
	}
	// Canceling/returning from close resets quitRequested so subsequent close minimizes again.
	app.projects.busy.Set(false)
	ev = &mygo.CloseEvent{}
	app.handleClose(ev)
	if !ev.DefaultPrevented() || mock.hides != 2 || mock.visible {
		t.Fatalf("after canceled quit, close should still minimize to tray: prevented=%v hides=%d", ev.DefaultPrevented(), mock.hides)
	}

	// Tray quit with no active guards allows close without preventing default.
	app.requestQuitFromTray()
	if mock.closes != 2 || mock.lastPrevented {
		t.Fatalf("tray quit without guards should allow close: closes=%d prevented=%v", mock.closes, mock.lastPrevented)
	}

	// Relaunching bypasses minimize-to-tray.
	app.updater.relaunching = true
	ev = &mygo.CloseEvent{}
	app.handleClose(ev)
	if ev.DefaultPrevented() {
		t.Fatal("relaunching should bypass minimize-to-tray")
	}
	app.updater.relaunching = false

	// BeginForceQuit (OS session ending) bypasses minimize-to-tray.
	app.BeginForceQuit()
	ev = &mygo.CloseEvent{}
	app.handleClose(ev)
	if ev.DefaultPrevented() {
		t.Fatal("force quit should bypass minimize-to-tray")
	}

	// Disabling minimize-to-tray destroys tray.
	app.setMinimizeToTray(false)
	if app.windowBehavior.trayActive || mock.trayDestroys != 1 {
		t.Fatalf("expected tray destroyed, active=%v destroys=%d", app.windowBehavior.trayActive, mock.trayDestroys)
	}
}

func TestWindowBehaviorTrayFailurePreventsHidingAndReverts(t *testing.T) {
	app, _, mock := newWindowBehaviorTestApp(t)
	mock.trayErr = errors.New("no system tray")

	app.setMinimizeToTray(true)
	if app.windowBehavior.settings.Peek().MinimizeToTray {
		t.Fatal("MinimizeToTray should revert when tray creation fails")
	}
	if app.windowBehavior.errorMessage.Peek() == "" {
		t.Fatal("expected inline error when tray creation fails")
	}

	// Even if already enabled in memory, hideToTray must fail without hiding the window.
	app.windowBehavior.settings.Set(localstate.WindowBehavior{MinimizeToTray: true, BossKey: localstate.DefaultBossKey})
	ev := &mygo.CloseEvent{}
	app.handleClose(ev)
	if ev.DefaultPrevented() || mock.hides != 0 || !mock.visible {
		t.Fatalf("failed tray must not hide window: prevented=%v hides=%d visible=%v", ev.DefaultPrevented(), mock.hides, mock.visible)
	}
}

func TestWindowBehaviorBossKeyLifecycleAndLock(t *testing.T) {
	app, store, mock := newWindowBehaviorTestApp(t)
	ctx := context.Background()

	// Enable screen lock config so lock-on-hide can take effect.
	app.screenLock.config.Set(localstate.ScreenLock{Minutes: 5})
	app.screenLock.locked.Set(false)

	app.setBossKeyEnabled(true)
	if mock.activeKey != localstate.DefaultBossKey || !app.windowBehavior.trayActive {
		t.Fatalf("expected boss key and tray registered, activeKey=%q tray=%v", mock.activeKey, app.windowBehavior.trayActive)
	}
	waitForWindowBehavior(t, func() bool { return store.WindowBehavior(ctx).BossKeyEnabled })

	// Toggle boss key hides window without locking when BossKeyLockScreen is false.
	mock.bossKeyFn()
	if mock.visible || app.screenLock.locked.Peek() {
		t.Fatalf("boss key should hide without locking: visible=%v locked=%v", mock.visible, app.screenLock.locked.Peek())
	}
	// Pressing again restores window.
	mock.bossKeyFn()
	if !mock.visible {
		t.Fatal("second boss key press should restore window")
	}

	// With lock-on-hide enabled, hiding locks the screen.
	app.setBossKeyLockScreen(true)
	mock.bossKeyFn()
	if mock.visible || !app.screenLock.locked.Peek() {
		t.Fatalf("boss key with lock-on-hide should hide and lock: visible=%v locked=%v", mock.visible, app.screenLock.locked.Peek())
	}

	// Recording pauses the global shortcut and resumes when finished.
	app.setBossKeyRecording(true)
	if mock.activeKey != "" {
		t.Fatalf("recording should unregister active boss key, got %q", mock.activeKey)
	}
	app.setBossKeyRecording(false)
	if mock.activeKey != localstate.DefaultBossKey {
		t.Fatalf("ending recording should restore boss key, got %q", mock.activeKey)
	}

	// Validator rejects built-in shortcuts.
	for _, reserved := range []string{"CmdOrCtrl+K", "CmdOrCtrl+L", "CmdOrCtrl+S"} {
		parsed, err := ui.ParseKeyShortcut(reserved)
		if err != nil {
			t.Fatalf("parse %s: %v", reserved, err)
		}
		if err := app.validateBossKey(parsed); err == nil {
			t.Fatalf("expected validator to reject %s", reserved)
		}
	}

	// Conflict error keeps BossKeyEnabled true and surfaces inline error.
	mock.registerErr = errors.New("already registered")
	app.setBossKey("Ctrl+Alt+B")
	if !app.windowBehavior.settings.Peek().BossKeyEnabled {
		t.Fatal("BossKeyEnabled should stay true on hotkey conflict")
	}
	if app.windowBehavior.errorMessage.Peek() == "" {
		t.Fatal("expected inline error on hotkey conflict")
	}
	mock.registerErr = nil

	// Clearing shortcut unregisters hotkey and prompts user.
	app.setBossKey("")
	if mock.activeKey != "" || app.windowBehavior.errorMessage.Peek() == "" {
		t.Fatalf("clearing boss key should unregister and show hint: activeKey=%q err=%q", mock.activeKey, app.windowBehavior.errorMessage.Peek())
	}
	waitForWindowBehavior(t, func() bool { return store.WindowBehavior(ctx).BossKey == "" })

	// Same shortcut with platform alias must not trigger redundant re-registration.
	app.windowBehavior.settings.Set(localstate.WindowBehavior{BossKeyEnabled: true, BossKey: localstate.DefaultBossKey})
	before := len(mock.registered)
	alias := parseShortcutOrZero(localstate.DefaultBossKey).Accelerator()
	app.setBossKey(alias)
	if len(mock.registered) != before {
		t.Fatalf("alias %q for %q should not re-register", alias, localstate.DefaultBossKey)
	}
}

func TestWindowBehaviorRequestQuitShowWindowFlushAndStartupLanguage(t *testing.T) {
	t.Run("RequestQuit and ShowWindow", func(t *testing.T) {
		app, _, mock := newWindowBehaviorTestApp(t)
		app.setMinimizeToTray(true)

		// Hide window to tray first.
		ev := &mygo.CloseEvent{}
		app.handleClose(ev)
		if !ev.DefaultPrevented() || mock.visible {
			t.Fatalf("expected hidden to tray: prevented=%v visible=%v", ev.DefaultPrevented(), mock.visible)
		}

		// ShowWindow restores hidden window.
		app.ShowWindow()
		if !mock.visible || mock.shows != 1 {
			t.Fatalf("ShowWindow should restore window: visible=%v shows=%d", mock.visible, mock.shows)
		}

		// Hide again, then call RequestQuit with active quit guard.
		ev = &mygo.CloseEvent{}
		app.handleClose(ev)
		app.projects.busy.Set(true)
		app.RequestQuit()
		if !mock.visible || mock.shows != 2 {
			t.Fatalf("RequestQuit with quit guard should show window: visible=%v shows=%d", mock.visible, mock.shows)
		}
		ev = &mygo.CloseEvent{}
		app.handleClose(ev)
		if !ev.DefaultPrevented() || mock.hides != 2 {
			t.Fatalf("RequestQuit with active busy guard should hit close guard, not hide: prevented=%v hides=%d", ev.DefaultPrevented(), mock.hides)
		}

		// RequestQuit without guard allows close directly without hiding.
		app.projects.busy.Set(false)
		app.RequestQuit()
		ev = &mygo.CloseEvent{}
		app.handleClose(ev)
		if ev.DefaultPrevented() || mock.hides != 2 {
			t.Fatalf("RequestQuit without guard should bypass minimize-to-tray: prevented=%v hides=%d", ev.DefaultPrevented(), mock.hides)
		}
	})

	t.Run("flushWindowBehavior after app ctx canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		store, err := localstate.Open(ctx, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()

		app := New(ctx)
		app.store = store
		app.windowBehavior.createTrayFn = func() error { return nil }
		app.windowBehavior.destroyTrayFn = func() {}

		// Cancel app.ctx before saving to simulate main.go defer cancel() ordering.
		cancel()
		want := localstate.WindowBehavior{MinimizeToTray: true, BossKeyEnabled: true, BossKey: "Ctrl+Alt+J"}
		app.windowBehavior.settings.Set(want)
		app.saveWindowBehaviorAsync(want)
		flushCtx, flushCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer flushCancel()
		app.flushWindowBehavior(flushCtx)

		got := store.WindowBehavior(context.Background())
		if got != want {
			t.Fatalf("flushed WindowBehavior = %+v, want %+v", got, want)
		}
	})

	t.Run("english startup error message", func(t *testing.T) {
		app, _, mock := newWindowBehaviorTestApp(t)
		mock.trayErr = errors.New("tray unavailable")
		app.english.Set(true)
		app.applyWindowBehavior(localstate.WindowBehavior{MinimizeToTray: true, BossKey: localstate.DefaultBossKey})
		msg := app.windowBehavior.errorMessage.Peek()
		if !strings.Contains(msg, "Could not create the system tray icon") {
			t.Fatalf("expected English tray error, got %q", msg)
		}
	})
}
