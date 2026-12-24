package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	s "github.com/egoist/mygo/style"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
	"github.com/huagelong/devingPanel/internal/updater"
)

type testMainQueue struct {
	mu    sync.Mutex
	funcs []func()
}

func (q *testMainQueue) post(fn func()) {
	q.mu.Lock()
	q.funcs = append(q.funcs, fn)
	q.mu.Unlock()
}

func (q *testMainQueue) drain() {
	for {
		q.mu.Lock()
		if len(q.funcs) == 0 {
			q.mu.Unlock()
			return
		}
		batch := q.funcs
		q.funcs = nil
		q.mu.Unlock()
		for _, fn := range batch {
			fn()
		}
	}
}

func newUpdateTestApp(t *testing.T) (*App, *localstate.Store, *testMainQueue) {
	t.Helper()
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	queue := &testMainQueue{}
	app := New(ctx)
	app.store = store
	app.dataStatus.Set("ready")
	app.updater.versionFn = func() string { return "0.2.0" }
	app.updater.isDevFn = func() bool { return false }
	app.updater.nowFn = func() time.Time { return time.Date(2026, 12, 24, 15, 30, 0, 0, time.Local) }
	app.updater.runOnMainFn = queue.post
	return app, store, queue
}

func sampleUpdateInfo(canSelfUpdate bool) *updater.Info {
	return &updater.Info{
		Version:       "0.3.0",
		Current:       "0.2.0",
		CanSelfUpdate: canSelfUpdate,
		Notes: strings.Join([]string{
			"### 新功能",
			"",
			"- 支持检查更新与增量升级，可在 `官方镜像` 与 `GitHub` 之间切换。",
			"- 优化桌面端表格布局与窄窗口换行体验。",
			"- 完善多标签镜像保护与失败标签清理。",
		}, "\n"),
	}
}

func TestUpdateDialogLayoutThemesAndSourceSwitch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		width   float32
		height  float32
		dark    bool
		english bool
	}{
		{"wide-light-zh", 1200, 720, false, false},
		{"wide-dark-zh", 1200, 720, true, false},
		{"narrow-light-zh", 390, 640, false, false},
		{"narrow-dark-en", 390, 640, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, store, _ := newUpdateTestApp(t)
			app.english.Set(tc.english)
			app.theme.Set(desktopTheme(tc.dark))
			app.compact.Set(tc.width < 768)
			info := sampleUpdateInfo(true)
			app.updater.available.Set(info)
			app.updater.dialogMode.Set(updateDialogAvailable)
			app.updater.dialogOpen.Set(true)

			tester := ui.NewTester(app.View, tc.width, tc.height)
			defer tester.Close()
			tester.Frame()
			tester.Advance(300 * time.Millisecond)

			captureDesktopLayout(t, tester, fmt.Sprintf("update-dialog-%s.png", tc.name))

			wantTexts := []string{"devingPanel 0.3.0 可更新", "当前版本 0.2.0。安装前会先退出 devingPanel，完成后自动重新打开。", "新功能", "更新源", "跳过此版本", "稍后", "安装并重启"}
			if tc.english {
				wantTexts = []string{"devingPanel 0.3.0 available", "Current version 0.2.0. devingPanel will quit before installing and reopen automatically.", "Update source", "Skip this version", "Later", "Install and restart"}
			}
			for _, want := range wantTexts {
				bounds, ok := tester.Find(want)
				if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > tc.width+1 || bounds.Y+bounds.H > tc.height+1 {
					t.Fatalf("missing or clipped %q: bounds=%v texts=%v", want, bounds, tester.Texts())
				}
			}

			// Verify source switch updates DualSource and persists to SQLite.
			app.setUpdateSource(localstate.UpdateSourceGitHub)
			if app.updater.source.Source() != localstate.UpdateSourceGitHub {
				t.Fatalf("expected github source on DualSource, got %s", app.updater.source.Source())
			}
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if store.UpdaterSettings(t.Context()).Source == localstate.UpdateSourceGitHub {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
			t.Fatalf("source preference was not persisted: %+v", store.UpdaterSettings(t.Context()))
		})
	}
}

func TestUpdateSkipAndAutoCheckSuppression(t *testing.T) {
	app, store, queue := newUpdateTestApp(t)
	info := sampleUpdateInfo(true)
	app.updater.available.Set(info)
	app.updater.dialogMode.Set(updateDialogAvailable)
	app.updater.dialogOpen.Set(true)

	tester := ui.NewTester(app.View, 1200, 720)
	defer tester.Close()
	tester.Frame()
	if err := tester.Click("跳过此版本"); err != nil {
		t.Fatal(err)
	}
	if app.updater.dialogOpen.Get() {
		t.Fatal("dialog stayed open after skipping")
	}
	if app.updater.settings.Get().SkippedVersion != "0.3.0" {
		t.Fatalf("skipped version not set: %+v", app.updater.settings.Get())
	}

	// Automatic check skips 0.3.0 silently.
	app.updater.checkFn = func(context.Context, *updater.DualSource, string) (*updater.Info, error) {
		return info, nil
	}
	app.checkForUpdates(false)
	waitUntil(t, queue, func() bool { return !app.updater.checking.Get() })
	if app.updater.dialogOpen.Get() {
		t.Fatal("automatic check popped up a skipped version")
	}

	// Manual check still displays the skipped version.
	app.checkForUpdates(true)
	waitUntil(t, queue, func() bool { return !app.updater.checking.Get() })
	if !app.updater.dialogOpen.Get() || app.updater.dialogMode.Get() != updateDialogAvailable {
		t.Fatal("manual check did not show skipped version")
	}

	waitUntil(t, queue, func() bool {
		return store.UpdaterSettings(t.Context()).SkippedVersion == "0.3.0"
	})
}

func TestUpdateErrorSwitchSourceAndRetry(t *testing.T) {
	app, _, queue := newUpdateTestApp(t)
	app.updater.checkFn = func(_ context.Context, src *updater.DualSource, _ string) (*updater.Info, error) {
		if src.Source() == localstate.UpdateSourceMirror {
			return nil, errors.New("HTTP 502 Bad Gateway")
		}
		return sampleUpdateInfo(true), nil
	}

	tester := ui.NewTester(app.View, 1200, 720)
	defer tester.Close()
	app.checkForUpdates(true)
	waitUntil(t, queue, func() bool { return !app.updater.checking.Get() })
	tester.Frame()
	tester.Advance(300 * time.Millisecond)

	if !app.updater.dialogOpen.Get() || app.updater.dialogMode.Get() != updateDialogError {
		t.Fatalf("expected error dialog, open=%v mode=%s", app.updater.dialogOpen.Get(), app.updater.dialogMode.Get())
	}
	captureDesktopLayout(t, tester, "update-error-1200.png")
	if !tester.HasText("检查更新失败") || !tester.HasText("HTTP 502") {
		t.Fatalf("missing error details: %v", tester.Texts())
	}

	app.setUpdateSource(localstate.UpdateSourceGitHub)
	if err := tester.Click("重试"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, queue, func() bool { return !app.updater.checking.Get() })
	tester.Frame()
	if app.updater.dialogMode.Get() != updateDialogAvailable || app.updater.available.Get() == nil {
		t.Fatalf("retry from GitHub did not succeed: mode=%s err=%s", app.updater.dialogMode.Get(), app.updater.checkError.Get())
	}
}

func TestUpdateInstallGuardsProgressAndReadOnlyFallback(t *testing.T) {
	t.Run("blocked by unsaved draft and active release", func(t *testing.T) {
		app, _, _ := newUpdateTestApp(t)
		info := sampleUpdateInfo(true)
		var installed atomic.Bool
		info.Install = func(context.Context, func(int64, int64)) error {
			installed.Store(true)
			return nil
		}
		app.updater.available.Set(info)
		app.updater.dialogOpen.Set(true)

		editor := makeProjectEditor(localstate.Project{ID: 0}, projectconfig.Manifest{}, nil, nil)
		app.projects.editor.Set(editor)
		app.startUpdateInstall()
		if installed.Load() || !strings.Contains(app.updater.installError.Get(), "未保存") {
			t.Fatalf("unsaved draft should block install: installed=%v err=%q", installed.Load(), app.updater.installError.Get())
		}

		app.projects.editor.Set(nil)
		app.release.busy.Set(true)
		app.startUpdateInstall()
		if installed.Load() || !strings.Contains(app.updater.installError.Get(), "正在执行") {
			t.Fatalf("active release should block install: installed=%v err=%q", installed.Load(), app.updater.installError.Get())
		}
	})

	t.Run("downloading progress cancel and complete", func(t *testing.T) {
		app, _, queue := newUpdateTestApp(t)
		started := make(chan struct{})
		release := make(chan struct{})
		info := sampleUpdateInfo(true)
		info.Install = func(ctx context.Context, progress func(int64, int64)) error {
			// Verify delta completion followed by full-archive fallback resets stage back to downloading.
			progress(100, 100)
			progress(12*1024*1024, 24*1024*1024)
			close(started)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		}
		var relaunched atomic.Bool
		app.updater.relaunchFn = func() { relaunched.Store(true) }
		app.updater.available.Set(info)

		tester := ui.NewTester(app.View, 1200, 720)
		defer tester.Close()
		app.startUpdateInstall()
		<-started
		waitUntil(t, queue, func() bool { return app.updater.downloaded.Get() > 0 })
		tester.Frame()
		tester.Advance(300 * time.Millisecond)

		captureDesktopLayout(t, tester, "update-progress-1200.png")
		if app.updater.installStage.Get() != updateStageDownloading {
			t.Fatalf("expected stage reset to downloading after delta fallback, got %s", app.updater.installStage.Get())
		}
		if !tester.HasText("50%") || !tester.HasText("12.0 MB") {
			t.Fatalf("missing progress text: %v", tester.Texts())
		}
		// Escape must not dismiss installing modal.
		tester.Key(0, ui.KeyEscape)
		if !app.updater.dialogOpen.Get() || app.updater.dialogMode.Get() != updateDialogInstalling {
			t.Fatal("escape dismissed installing dialog")
		}
		// Cancel returns cleanly to available mode.
		if err := tester.Click("取消"); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, queue, func() bool { return app.updater.dialogMode.Get() == updateDialogAvailable })
		if relaunched.Load() {
			t.Fatal("canceled install must not relaunch")
		}
	})

	t.Run("read-only install opens download page", func(t *testing.T) {
		app, _, _ := newUpdateTestApp(t)
		var opened string
		app.updater.openURLFn = func(url string) error { opened = url; return nil }
		app.updater.available.Set(sampleUpdateInfo(false))
		app.updater.dialogMode.Set(updateDialogAvailable)
		app.updater.dialogOpen.Set(true)

		tester := ui.NewTester(app.View, 1200, 720)
		defer tester.Close()
		tester.Frame()
		if err := tester.Click("前往下载页"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(opened, "/releases/tag/v0.3.0") {
			t.Fatalf("unexpected download page URL: %q", opened)
		}
	})
}

func TestUpdateSettingsAndFooterAndScreenLock(t *testing.T) {
	app, _, _ := newUpdateTestApp(t)
	app.page.Set(settings)
	app.settingsSection.Set(settingsUpdates)
	app.updater.available.Set(sampleUpdateInfo(true))

	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprintf("settings-%.0f", width), func(t *testing.T) {
			app.compact.Set(width < 768)
			tester := ui.NewTester(func() {
				ui.Themed(app.theme).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Column().Style(s.Padding(16)).Children(app.settingsPage)
				})
			}, width, 720)
			defer tester.Close()
			tester.Frame()
			tester.Advance(200 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("update-settings-%.0f.png", width))
			for _, label := range []string{"关于与更新", "当前版本 v0.2.0", "有新版本 v0.3.0", "启动时自动检查更新", "更新源", "检查更新"} {
				bounds, ok := tester.Find(label)
				if !ok || bounds.X < 0 || bounds.X+bounds.W > width+1 {
					t.Fatalf("missing or clipped %q: %v", label, bounds)
				}
				if label == "当前版本 v0.2.0" && bounds.H > 32 {
					t.Fatalf("version label wrapped unexpectedly: %v", bounds)
				}
			}
		})
	}

	// Footer shows update badge and opens dialog.
	app.compact.Set(false)
	footer := ui.NewTester(app.View, 1200, 720)
	defer footer.Close()
	footer.Frame()
	if err := footer.Click("有更新 v0.3.0"); err != nil {
		t.Fatalf("footer update button click failed: %v", err)
	}
	if !app.updater.dialogOpen.Get() {
		t.Fatal("footer click did not open update dialog")
	}

	// Screen lock closes idle update dialog and unlock resumes pending auto-popup.
	app.screenLock.config.Set(localstate.ScreenLock{Minutes: 5})
	app.lockScreen()
	if app.updater.dialogOpen.Get() {
		t.Fatal("lockScreen did not close idle update dialog")
	}
	app.screenLock.locked.Set(false)
	app.updater.pendingAutoPopup = true
	app.resumePendingUpdateDialog()
	if !app.updater.dialogOpen.Get() {
		t.Fatal("resumePendingUpdateDialog did not reopen dialog after unlock")
	}
}

func TestSidebarUpdateButtonStatesAndClick(t *testing.T) {
	t.Run("wide light and dark states", func(t *testing.T) {
		app, _, queue := newUpdateTestApp(t)
		app.page.Set(settings)
		app.settingsSection.Set(settingsUpdates)
		var checks atomic.Int32
		app.updater.checkFn = func(context.Context, *updater.DualSource, string) (*updater.Info, error) {
			checks.Add(1)
			return sampleUpdateInfo(true), nil
		}

		tester := ui.NewTester(app.View, 1200, 720)
		defer tester.Close()
		tester.Frame()
		tester.Advance(200 * time.Millisecond)

		captureDesktopLayout(t, tester, "sidebar-update-idle-1200.png")
		if err := tester.Click("检查更新"); err != nil {
			t.Fatalf("idle sidebar update button click failed: %v", err)
		}
		waitUntil(t, queue, func() bool { return !app.updater.checking.Get() })
		tester.Frame()
		tester.Advance(200 * time.Millisecond)
		if checks.Load() != 1 || !app.updater.dialogOpen.Get() {
			t.Fatalf("expected check to run and open dialog: checks=%d open=%v", checks.Load(), app.updater.dialogOpen.Get())
		}

		// Close dialog and verify highlighted button sits above Settings.
		app.updater.dialogOpen.Set(false)
		tester.Frame()
		tester.Advance(200 * time.Millisecond)
		captureDesktopLayout(t, tester, "sidebar-update-highlight-1200.png")
		updateBounds, hasUpdate := tester.Find("有新版本 v0.3.0，点击更新")
		settingsBounds, hasSettings := tester.Find("设置")
		if !hasUpdate || !hasSettings || updateBounds.Y >= settingsBounds.Y {
			t.Fatalf("expected highlighted update button above Settings: update=%v settings=%v", updateBounds, settingsBounds)
		}

		// Dark theme screenshot for contrast check against active Settings icon.
		app.theme.Set(desktopTheme(true))
		tester.Frame()
		tester.Advance(200 * time.Millisecond)
		captureDesktopLayout(t, tester, "sidebar-update-highlight-dark-1200.png")

		// Clicking highlighted button opens dialog without re-running check.
		if err := tester.Click("有新版本 v0.3.0，点击更新"); err != nil {
			t.Fatalf("highlighted update button click failed: %v", err)
		}
		if checks.Load() != 1 || !app.updater.dialogOpen.Get() {
			t.Fatalf("highlighted click should open dialog directly: checks=%d open=%v", checks.Load(), app.updater.dialogOpen.Get())
		}

		// Skipping the version returns sidebar button to idle state.
		app.skipAvailableUpdate()
		tester.Frame()
		if _, stillHighlighted := tester.Find("有新版本 v0.3.0，点击更新"); stillHighlighted {
			t.Fatal("skipped version kept sidebar button highlighted")
		}
		if _, hasIdle := tester.Find("检查更新"); !hasIdle {
			t.Fatal("sidebar button did not return to idle label after skip")
		}
	})

	t.Run("narrow drawer shows highlighted update button", func(t *testing.T) {
		app, _, _ := newUpdateTestApp(t)
		app.page.Set(settings)
		app.settingsSection.Set(settingsUpdates)
		app.compact.Set(true)
		app.updater.available.Set(sampleUpdateInfo(true))
		app.menuOpen.Set(true)

		tester := ui.NewTester(app.View, 390, 640)
		defer tester.Close()
		tester.Frame()
		tester.Advance(300 * time.Millisecond)
		captureDesktopLayout(t, tester, "sidebar-update-drawer-390.png")

		bounds, ok := tester.Find("有新版本 v0.3.0，点击更新")
		if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > 390 || bounds.Y+bounds.H > 640 {
			t.Fatalf("drawer update button missing or clipped: %v", bounds)
		}
		if err := tester.Click("有新版本 v0.3.0，点击更新"); err != nil {
			t.Fatalf("drawer update button click failed: %v", err)
		}
		if app.menuOpen.Get() || !app.updater.dialogOpen.Get() {
			t.Fatalf("drawer click should close drawer and open update dialog: menu=%v dialog=%v", app.menuOpen.Get(), app.updater.dialogOpen.Get())
		}
	})
}

func waitUntil(t *testing.T, queue *testMainQueue, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		queue.drain()
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}
