package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestMotionQuickJump(t *testing.T) {
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(app.View, float32(width), 460)
			defer tester.Close()
			trigger := "快速跳转"
			if width < 768 {
				trigger = "切换侧栏"
				if _, visible := tester.Find("快速跳转"); visible {
					t.Fatal("narrow toolbar still contains quick jump")
				}
				if err := tester.Click(trigger); err != nil {
					t.Fatal(err)
				}
				tester.Advance(250 * time.Millisecond)
				captureDesktopLayout(t, tester, "motion-drawer-small.png")
			}
			if err := tester.Click("快速跳转"); err != nil {
				t.Fatal(err)
			}
			tester.Advance(250 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("motion-jump-%d.png", width))
			if app.menuOpen.Get() || !tester.Focused("快速跳转") {
				t.Fatal("quick jump did not take focus")
			}
			tester.Key(0, ui.KeyEscape)
			tester.Advance(250 * time.Millisecond)
			if !tester.Focused(trigger) {
				t.Fatal("Escape did not restore toolbar focus")
			}
		})
	}
}

func TestMotionReleaseIndicator(t *testing.T) {
	app := New(t.Context())
	app.docker.Set(dockerStatus{version: "test"})
	app.release.busy.Set(true)
	tester := ui.NewTester(app.View, 1440, 720)
	defer tester.Close()
	assertIndicator := func(visible bool) {
		t.Helper()
		tester.Frame()
		if tester.HasText("发布进行中") != visible {
			t.Fatalf("expected running release %t", visible)
		}
	}
	assertIndicator(false)
	app.release.active.Set(&localstate.ReleaseTask{BatchID: "demo", Result: "running"})
	assertIndicator(true)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Frame()
	captureDesktopLayout(t, tester, "motion-release.png")
	app.release.batchWaiting.Set("demo")
	assertIndicator(false)
	app.release.batchWaiting.Set("")
	assertIndicator(true)
	app.release.active.Set(&localstate.ReleaseTask{Result: "success"})
	assertIndicator(false)
}

func TestMotionProgress(t *testing.T) {
	percent := ui.NewSignal(float32(15))
	var ratio func() float64
	tester := ui.NewTester(func() {
		ratio = progressRatio(percent.Get)
		ui.ProgressBar(ratio)
	}, 300, 100)
	defer tester.Close()
	if ratio() != .15 {
		t.Fatal("first sample must appear without a ramp from zero")
	}
	percent.Set(70)
	tester.Frame()
	tester.Advance(35 * time.Millisecond)
	if ratio() <= .15 || ratio() >= .70 {
		t.Fatalf("expected intermediate progress, got %v", ratio())
	}
	percent.Set(85)
	tester.Advance(200 * time.Millisecond)
	if ratio() != .85 {
		t.Fatalf("did not finish at the latest value: %v", ratio())
	}
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	percent.Set(12)
	tester.Frame()
	if ratio() != .12 {
		t.Fatal("reduced motion must use the latest sample immediately")
	}
}

func TestMotionNavigation(t *testing.T) {
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.wide.Set(width >= 1100)
			app.dataStatus.Set("ready")
			app.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(app.View, float32(width), 850)
			defer tester.Close()
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			click("切换侧栏")
			tester.Advance(250 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("motion-sidebar-%d.png", width))
			if width < 768 {
				tester.Key(0, ui.KeyEscape)
				if app.menuOpen.Get() {
					t.Fatal("Escape did not close the navigation drawer")
				}
			}
			click("切换侧栏")
			click("主机")
			tester.Advance(250 * time.Millisecond)
			if app.menuOpen.Get() || app.page.Get() != hosts || !tester.HasText("还没有主机") {
				t.Fatal("navigation did not settle on hosts")
			}
			click("添加主机")
			tester.Advance(200 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("motion-dialog-%d.png", width))
			app.screenLock.locked.Set(true)
			tester.Frame()
			if tester.HasText("还没有主机") || tester.HasText("添加主机") {
				t.Fatal("lock did not immediately hide the previous workspace")
			}
		})
	}
}
