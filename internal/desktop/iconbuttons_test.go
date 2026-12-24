package desktop

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestHostIconTooltips(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.page.Set(hosts)
			app.docker.Set(dockerStatus{version: "test"})
			app.dataStatus.Set("ready")
			app.hosts.entries.Set([]localstate.Host{{ID: 1, Name: "web-1", Address: "192.0.2.1", Port: 22}})
			app.hosts.detailID.Set(1)
			tester := ui.NewTester(app.View, float32(width), 700)
			defer tester.Close()
			tester.Advance(300 * time.Millisecond)
			var prev ui.Rect
			for i, name := range []string{"连接", "编辑", "刷新", "打开容器管理", "镜像管理", "更多操作"} {
				bounds, found := tester.Find(name)
				if !found || bounds.H < 32 || bounds.X < 0 || bounds.X+bounds.W > float32(width) {
					t.Fatalf("invalid action button %q: %v, %v", name, bounds, tester.Texts())
				}
				if i < 2 {
					if bounds.W <= bounds.H {
						t.Fatalf("expected named button %q to be wider than tall: %v", name, bounds)
					}
				} else if bounds.W != bounds.H {
					t.Fatalf("expected square icon button %q: %v", name, bounds)
				}
				if i > 0 && !(bounds.Y > prev.Y || (bounds.Y == prev.Y && bounds.X > prev.X)) {
					t.Fatalf("icon button %q out of order: got %v after %v", name, bounds, prev)
				}
				prev = bounds
			}
			if err := tester.Hover("打开容器管理"); err != nil {
				t.Fatal(err)
			}
			tester.Advance(750 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("icon-tip-%d.png", width))
			assertTipText(t, tester, "打开容器管理", 2)
			tester.Key(0, ui.KeyEscape)
			tester.Advance(200 * time.Millisecond)
			assertTipText(t, tester, "打开容器管理", 1)
			if err := tester.Click("打开容器管理"); err != nil || app.page.Get() != containers || app.containerHost.Get() != 1 {
				t.Fatalf("host action did not navigate to containers: %v", err)
			}
		})
	}
}

func TestIconKeyboardAndDisabledTips(t *testing.T) {
	app := New(t.Context())
	app.theme.Set(desktopTheme(true))
	clicked := false
	tester := ui.NewTester(func() {
		ui.Themed(app.theme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Padding(48)).Children(func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				app.primaryIcon("save", "保存", "Save").OnClick(func() { clicked = true })
				app.secondaryIcon("undo", "放弃修改", "Discard changes").Disabled(true).OnClick(func() { clicked = true })
			})
		})
	}, 390, 160)
	defer tester.Close()
	tester.Key(0, ui.KeyTab)
	tester.Advance(200 * time.Millisecond)
	assertTipText(t, tester, "保存", 2)
	app.english.Set(true)
	tester.Frame()
	assertTipText(t, tester, "Save", 2)
	if err := tester.Hover("Discard changes"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(750 * time.Millisecond)
	captureDesktopLayout(t, tester, "icon-disabled-dark.png")
	assertTipText(t, tester, "Discard changes", 2)
	if clicked {
		t.Fatal("focusing or hovering a button triggered its action")
	}
}

func assertTipText(t *testing.T, tester *ui.Tester, label string, want int) {
	t.Helper()
	count := 0
	for _, text := range tester.Texts() {
		if text == label {
			count++
		}
	}
	if count != want {
		t.Fatalf("expected %d occurrences of %q including the accessibility label, got %v", want, label, tester.Texts())
	}
}
