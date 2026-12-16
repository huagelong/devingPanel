package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestRetentionPanelExplainsPerHostPolicy(t *testing.T) {
	for _, width := range []int{1200, 390} {
		app := New(t.Context())
		tester := ui.NewTester(app.retentionPanel, float32(width), 660)
		tester.Frame()
		for _, label := range []string{"每个项目在每台主机上分别保留最近的可回滚版本。超出保留数的镜像标签，如无容器引用，可在镜像页删除。", "预览可清理的历史镜像"} {
			bounds, ok := tester.Find(label)
			if !ok || bounds.X < 0 || bounds.X+bounds.W > float32(width)+1 || bounds.Y+bounds.H > 660 {
				t.Fatalf("clipped retention setting %s at %d: %v", label, width, bounds)
			}
		}
		captureDesktopLayout(t, tester, fmt.Sprintf("retention-panel-%d.png", width))
		tester.Close()
	}
}

func TestRetentionConfirmation(t *testing.T) {
	for _, sample := range []struct {
		width, height, count int
		dark                 bool
	}{{1200, 720, 1, false}, {390, 700, 1, false}, {1200, 720, 10, true}, {390, 560, 10, true}} {
		name := fmt.Sprintf("retention-%d-%d", sample.width, sample.count)
		t.Run(name, func(t *testing.T) {
			app := New(t.Context())
			app.page.Set(settings)
			app.theme.Set(desktopTheme(sample.dark))
			app.dataStatus.Set("ready")
			app.docker.Set(dockerStatus{version: "test"})
			versions := make([]localstate.RetentionVersion, sample.count)
			for index := range versions {
				versions[index].Project = "devinggo"
				versions[index].Host = fmt.Sprintf("vps%d · 192.0.2.%d:22", index+1, index+1)
				versions[index].Tag = strings.Repeat("a1b2c3d4", 5) + fmt.Sprintf("-20261210-0612%02d", index)
			}
			tester := ui.NewTester(app.View, float32(sample.width), float32(sample.height))
			defer tester.Close()
			for _, action := range []string{"取消", "关闭", "Escape", "确认清理", "锁屏"} {
				chosen := -1
				preview := app.retentionConfirmation(versions, 7)
				preview.onResult = func(choice int) { chosen = choice }
				app.presentConfirmation(preview)
				tester.Frame()
				tester.Advance(300 * time.Millisecond)
				if action == "取消" {
					captureDesktopLayout(t, tester, name+".png")
				}
				for _, label := range []string{fmt.Sprintf("待清理 %d 个版本", sample.count), "已保护或跳过 7 个", versions[0].Host, versions[0].Tag, "清理后无法回滚到这些版本。", "确认清理"} {
					bounds, ok := tester.Find(label)
					if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > float32(sample.width)+1 || bounds.Y+bounds.H > float32(sample.height)+1 {
						t.Fatalf("missing or clipped %q: %v %v", label, bounds, tester.Texts())
					}
				}
				if sample.count > 1 && action == "取消" {
					first, _ := tester.Find(versions[0].Tag)
					button, _ := tester.Find("确认清理")
					tester.Scroll(ui.Point{X: first.X + 8, Y: first.Y + 4}, 0, 2000)
					tester.Advance(300 * time.Millisecond)
					last, found := tester.Find(versions[sample.count-1].Tag)
					warning, _ := tester.Find("清理后无法回滚到这些版本。")
					after, _ := tester.Find("确认清理")
					if !found || last.Y < first.Y || last.Y+last.H > warning.Y || after != button {
						t.Fatalf("last version %v, warning %v, button %v -> %v", last, warning, button, after)
					}
				}
				switch action {
				case "Escape":
					tester.Key(0, ui.KeyEscape)
				case "锁屏":
					app.screenLock.locked.Set(true)
				default:
					if err := tester.Click(action); err != nil {
						t.Fatal(err)
					}
				}
				tester.Frame()
				tester.Advance(200 * time.Millisecond)
				if chosen < 0 || (chosen == 1) != (action == "确认清理") || app.confirmation.Peek() != nil {
					t.Fatalf("%s returned %d", action, chosen)
				}
			}
		})
	}
}
