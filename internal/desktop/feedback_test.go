package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestOperationResultCenteredAcrossPages(t *testing.T) {
	for index, names := range pageNames {
		for _, width := range []int{1200, 390} {
			t.Run(fmt.Sprintf("%s-%d", names[1], width), func(t *testing.T) {
				app := New(t.Context())
				app.page.Set(page(index))
				tester := ui.NewTester(app.View, float32(width), 850)
				defer tester.Close()
				tester.Frame()
				if app.page.Get() == hosts {
					app.hosts.form.Set(newHostForm(localstate.Host{}))
					tester.Frame()
				}
				app.notify(app.containerActionResult(containerDelete, "devinggo-app"), true)
				tester.Frame()
				tester.Advance(250 * time.Millisecond)
				position, found := tester.Find("已删除容器 devinggo-app")
				center := float32(width) / 2
				if !found || position.Y+position.H/2 < 423 || position.Y+position.H/2 > 427 || position.X+position.W/2 < center-8 || position.X+position.W/2 > center+8 {
					t.Fatalf("operation result outside window center: %v", position)
				}
				failure := "无法连接主机 " + strings.Repeat("long-host-name-", 5) + "，请检查连接配置。"
				app.notify(failure, false)
				tester.Frame()
				tester.Advance(5 * time.Second)
				position, found = tester.Find(failure)
				if !found || position.X < 0 || position.X+position.W > float32(width) || position.Y+position.H/2 < 423 || position.Y+position.H/2 > 427 {
					t.Fatalf("error disappeared or was clipped: %v", position)
				}
				if err := tester.Click("关闭提示"); err != nil || app.feedback.Get() != nil {
					t.Fatalf("cannot dismiss error: %v", err)
				}
			})
		}
	}
}

func TestOperationFeedbackTimerAndNavigation(t *testing.T) {
	app := New(t.Context())
	app.page.Set(containers)
	tester := ui.NewTester(app.View, 1200, 850)
	defer tester.Close()
	for range 2 {
		app.notify("已保存", true)
		tester.Frame()
		tester.Advance(3 * time.Second)
		if !tester.HasText("已保存") {
			t.Fatal("earlier timer dismissed a new result")
		}
	}
	tester.Advance(1100 * time.Millisecond)
	if tester.HasText("已保存") {
		t.Fatal("success did not expire")
	}
	for _, change := range []func(){func() { app.containerImages.Set(true) }, func() { app.navigate(settings) }, func() { app.settingsSection.Set(1) }} {
		app.notify("操作失败", false)
		tester.Frame()
		change()
		tester.Frame()
		if tester.HasText("操作失败") || app.feedback.Peek() != nil {
			t.Fatal("navigation left stale feedback")
		}
	}
	app.notify("操作失败", false)
	app.screenLock.config.Set(localstate.ScreenLock{Minutes: 5})
	app.lockScreen()
	app.notify("锁屏期间完成", true)
	if app.feedback.Peek() != nil {
		t.Fatal("screen lock retained a notification")
	}
}

func TestOperationFeedbackReplacesOldProjectResult(t *testing.T) {
	app := New(t.Context())
	app.page.Set(projects)
	tester := ui.NewTester(app.View, 390, 850)
	defer tester.Close()
	app.projects.message.Set(projectTargetsFailed)
	tester.Frame()
	if !tester.HasText("本机绑定保存失败，请重试。") {
		t.Fatal("missing initial project error")
	}
	app.notify("外观设置已保存。", true)
	tester.Frame()
	tester.Advance(5 * time.Second)
	if tester.HasText("本机绑定保存失败，请重试。") {
		t.Fatal("old project error resurfaced after the newer result expired")
	}
}

func TestOperationFeedbackReleaseOutcome(t *testing.T) {
	app := New(t.Context())
	failed := localstate.ReleaseTask{Project: "demo", Host: "host-2", Phase: "health-check", Result: "failed"}
	app.notifyReleaseResult([]localstate.ReleaseTask{failed, {Result: "pending"}})
	if app.feedback.Peek() != nil {
		t.Fatal("unfinished batch reported a final result")
	}
	app.notifyReleaseResult([]localstate.ReleaseTask{failed})
	if notice := app.feedback.Peek(); notice == nil || notice.tone != "danger" || notice.text != "发布失败 · demo\n容器已启动，但健康检查未通过。" {
		t.Fatalf("missing failure reason: %+v", notice)
	}
	app.notifyReleaseResult([]localstate.ReleaseTask{{Project: "demo", Result: "healthy"}, failed})
	if notice := app.feedback.Peek(); notice == nil || notice.tone != "warning" || !strings.Contains(notice.text, "发布部分成功 · demo · host-2") {
		t.Fatalf("missing failed host: %+v", notice)
	}
}
