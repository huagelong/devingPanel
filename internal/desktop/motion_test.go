package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
