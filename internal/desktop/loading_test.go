package desktop

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestPreflightProgress(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.page.Set(deploy)
			app.docker.Set(dockerStatus{version: "test"})
			app.dataStatus.Set("ready")
			app.release.step.Set(releaseConfirmStep)
			app.release.busy.Set(true)
			project := projectSummary{Project: localstate.Project{ID: 1, Directory: `D:\code\demo`}, name: "demo"}
			app.projects.entries.Set([]projectSummary{project})
			targets := []localstate.Host{{ID: 1, Name: "vps1", Address: "192.0.2.1", Port: 22}, {ID: 2, Name: "vps2", Address: "192.0.2.2", Port: 22}}
			app.hosts.entries.Set(targets)
			app.prepareReleaseTargets(project, targets)
			tester := ui.NewTester(app.View, float32(width), 700)
			defer tester.Close()
			app.release.preflight.Set(&preflightProgress{stage: "project", checks: make([]preflightCheck, 2)})
			tester.Frame()
			tester.Advance(80 * time.Millisecond)
			if !tester.HasText("vps1 · 192.0.2.1") || tester.HasText("正在检查项目配置") {
				t.Fatalf("targets disappeared during loading delay: %v", tester.Texts())
			}
			tester.Advance(250 * time.Millisecond)
			if !tester.HasText("正在检查项目配置") || tester.HasText("正在检查项目与主机") {
				t.Fatalf("missing configuration stage: %v", tester.Texts())
			}
			app.release.preflight.Set(&preflightProgress{stage: "environment", index: 1, checks: []preflightCheck{{phase: "ready"}, {}}})
			tester.Frame()
			if !tester.HasText("环境就绪") || tester.HasText("已通过") {
				t.Fatalf("premature success: %v", tester.Texts())
			}
			app.release.preflight.Set(&preflightProgress{stage: "tags", index: 1, checks: []preflightCheck{{phase: "ready"}, {phase: "ready"}}})
			tester.Frame()
			for _, label := range []string{"正在核对镜像标签", "已检查 4/5 项", "已通过", "检查中…"} {
				bounds, ok := tester.Find(label)
				if !ok || bounds.X < 0 || bounds.X+bounds.W > float32(width)+1 {
					t.Fatalf("missing or clipped %s: %v %v", label, bounds, tester.Texts())
				}
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("preflight-%d.png", width))
			app.release.preflight.Set(&preflightProgress{stage: "tags", index: 1, checks: []preflightCheck{{phase: "remote-image"}, {phase: "ready"}}})
			tester.Frame()
			if !tester.HasText("未通过") || !tester.HasText("目标主机的同名标签") || tester.HasText("已通过") || !tester.HasText("已检查 4/5 项") {
				t.Fatalf("missing per-host error: %v", tester.Texts())
			}
			app.release.preflight.Set(nil)
			app.release.busy.Set(false)
			app.release.message.Set("manifest")
			tester.Frame()
			if tester.HasText("正在核对镜像标签") || !tester.HasText("无法读取或校验项目配置") || !tester.HasText("重新预检") {
				t.Fatalf("failed preflight: %v", tester.Texts())
			}
			app.release.message.Set("")
			app.release.busy.Set(true)
			app.release.starting.Set(true)
			tester.Frame()
			tester.Advance(250 * time.Millisecond)
			if !tester.HasText("正在复核发布配置和目标主机") || tester.HasText("正在核对镜像标签") {
				t.Fatalf("unexpected release start: %v", tester.Texts())
			}
		})
	}
}

func TestHostFormBusyFeedback(t *testing.T) {
	app := New(t.Context())
	form := newHostForm(localstate.Host{})
	tester := ui.NewTester(func() {
		ui.Themed(app.theme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12), s.Padding(16), s.Background(s.Palette.Background)).Children(func() {
			app.hostFeedback(form)
			ui.Row().Style(s.Gap(8)).Children(func() { app.hostFormActions(form) })
		})
	}, 390, 180)
	defer tester.Close()
	form.busy.Set(true)
	tester.Frame()
	tester.Advance(250 * time.Millisecond)
	if tester.HasText("正在测试主机连接") || tester.HasText("连接中") || tester.HasText("保存中") {
		t.Fatalf("other form actions triggered connection feedback: %v", tester.Texts())
	}
	for _, step := range []struct{ action, label, button string }{
		{"trust", "正在保存主机指纹", "测试连接"},
		{"test", "正在测试主机连接", "连接中"},
		{"save", "正在保存主机配置", "保存中"},
	} {
		form.operation.Set(step.action)
		tester.Frame()
		tester.Advance(250 * time.Millisecond)
		if !tester.HasText(step.label) || !tester.HasText(step.button) {
			t.Fatalf("wrong %s feedback: %v", step.action, tester.Texts())
		}
		captureDesktopLayout(t, tester, "host-wait-"+step.action+".png")
	}
	app.theme.Set(desktopTheme(true))
	tester.Frame()
	tester.Advance(250 * time.Millisecond)
	captureDesktopLayout(t, tester, "host-wait-dark.png")
}

func TestListFailureIsNotEmpty(t *testing.T) {
	for _, width := range []int{1200, 390} {
		for _, dest := range []page{overview, projects, deploy, containers} {
			t.Run(fmt.Sprintf("%v-%d", dest, width), func(t *testing.T) {
				app := New(t.Context())
				app.docker.Set(dockerStatus{version: "test"})
				app.page.Set(dest)
				app.dataStatus.Set("ready")
				app.projects.loadFailed.Set(true)
				app.hosts.loadFailed.Set(true)
				tester := ui.NewTester(app.View, float32(width), 700)
				defer tester.Close()
				tester.Advance(250 * time.Millisecond)
				want := "无法读取项目列表"
				if dest == containers {
					want = "无法读取主机"
				}
				if !tester.HasText(want) || tester.HasText("还没有项目") || tester.HasText("还没有可发布的项目") || tester.HasText("暂无项目") || tester.HasText("当前没有容器或镜像") {
					t.Fatalf("failed read presented as empty: %v", tester.Texts())
				}
			})
		}
	}
}

func TestDashboardHistoryAfterAppearanceSaveError(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	history := ui.NewSignal(&dashboardHistory{})
	tester := ui.NewTester(func() { app.dashboardRecentReleases(history) }, 390, 400)
	defer tester.Close()
	app.dataStatus.Set("save-error")
	tester.Frame()
	tester.Advance(250 * time.Millisecond)
	if !tester.HasText("暂无发布记录") || tester.HasText("正在读取发布历史") {
		t.Fatalf("save error hid loaded history: %v", tester.Texts())
	}
}

func TestLoadingReducedMotionAndResourceState(t *testing.T) {
	app := New(t.Context())
	app.theme.Set(desktopTheme(true))
	app.docker.Set(dockerStatus{version: "test"})
	tester := ui.NewTester(app.View, 1280, 780)
	defer tester.Close()
	tester.SetReduceMotion(true)
	tester.Advance(250 * time.Millisecond)
	if tester.HasText("暂无主机") || tester.HasText("暂无项目") || !tester.HasText("正在读取主机") || !tester.HasText("正在读取项目") {
		t.Fatalf("loading mistaken for empty resources: %v", tester.Texts())
	}
	captureDesktopLayout(t, tester, "dashboard-loading-dark.png")
	app.dataStatus.Set("ready")
	tester.Frame()
	if tester.HasText("正在读取主机") || !tester.HasText("暂无主机") || !tester.HasText("暂无项目") {
		t.Fatalf("resource loading did not finish: %v", tester.Texts())
	}
}

func TestPreflightCounts(t *testing.T) {
	for _, hosts := range []int{1, 3} {
		progress := preflightProgress{checks: make([]preflightCheck, hosts)}
		previous := 0
		for _, stage := range []string{"environment", "platform", "tags"} {
			progress.stage = stage
			for index := range hosts {
				progress.index = index
				completed, total := progress.counts()
				if completed < previous || completed == 0 || completed >= total {
					t.Fatalf("invalid progress at %s %d: %d/%d", stage, index, completed, total)
				}
				previous = completed
			}
		}
	}
	progress := preflightProgress{stage: "tags", index: 2, checks: []preflightCheck{
		{phase: "remote", skippedTags: true}, {phase: "remote-image"}, {phase: "ready"}, {phase: "platform", skippedTags: true},
	}}
	if completed, total := progress.counts(); completed != 6 || total != 7 {
		t.Fatalf("counted skipped tags or ignored a failed tag check: %d/%d", completed, total)
	}
}

func TestInventoryRefreshAndSwitch(t *testing.T) {
	app := New(t.Context())
	host := localstate.Host{ID: 1, Name: "vps1"}
	selected := ui.NewSignal(host)
	result := ui.NewSignal[*containerInventory](nil)
	tester := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(16)).Children(func() {
			app.containerInventoryView(selected.Get, result, func() { beginInventoryRead(result, selected.Get(), selected.Get()) }, func() { ui.Text(func() string { return selected.Get().Name }) })
		})
	}, 850, 420)
	defer tester.Close()
	tester.Advance(80 * time.Millisecond)
	if tester.HasText("正在读取容器和镜像") {
		t.Fatal("short request flashed")
	}
	tester.Advance(200 * time.Millisecond)
	if !tester.HasText("正在读取容器和镜像") {
		t.Fatal("slow request did not show placeholders")
	}
	captureDesktopLayout(t, tester, "inventory-loading.png")
	rows := []dockerContainer{{ID: "api", Names: "api-01"}, {ID: "db", Names: "db-01"}}
	result.Set(&containerInventory{refreshing: ui.NewSignal(false), containers: rows})
	tester.Frame()
	if err := tester.Focus("过滤容器"); err != nil {
		t.Fatal(err)
	}
	tester.Type("api")
	if err := tester.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(220 * time.Millisecond)
	if !tester.HasText("api-01") || !result.Get().updating() || tester.HasText("正在读取容器和镜像") {
		t.Fatal("same-host refresh discarded the list")
	}
	result.Set(&containerInventory{refreshing: ui.NewSignal(false), containers: rows})
	tester.Frame()
	if !tester.HasText("api-01") || tester.HasText("db-01") {
		t.Fatal("refresh lost filter")
	}
	next := localstate.Host{ID: 2, Name: "vps2"}
	selected.Set(next)
	beginInventoryRead(result, host, next)
	tester.Frame()
	if tester.HasText("api-01") || result.Get() != nil {
		t.Fatal("previous host still visible")
	}
	result.Set(&containerInventory{err: "timeout"})
	tester.Frame()
	if err := tester.Click("重试"); err != nil || result.Get() != nil {
		t.Fatalf("retry did not restart loading: %v", err)
	}
	result.Set(&containerInventory{refreshing: ui.NewSignal(false), containers: rows[1:]})
	tester.Frame()
	if !tester.HasText("db-01") || tester.HasText("没有匹配项") {
		t.Fatalf("previous host filter hid new results: %v", tester.Texts())
	}
	changed := next
	changed.Address = "192.0.2.3"
	beginInventoryRead(result, next, changed)
	tester.Frame()
	if result.Get() != nil || tester.HasText("db-01") {
		t.Fatal("previous endpoint still visible")
	}
}

func TestLoadingButtonKeepsSize(t *testing.T) {
	app := New(t.Context())
	busy := ui.NewSignal(false)
	tester := ui.NewTester(func() {
		ui.Row().Children(func() {
			app.actionButton(ui.PrimaryButton(""), "save", func() string { return "保存" }, func() string { return "正在保存配置" }, busy, func() { busy.Set(true) }).Disabled(busy)
		})
	}, 320, 100)
	defer tester.Close()
	before, _ := tester.Find("保存")
	if err := tester.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(80 * time.Millisecond)
	busy.Set(false)
	tester.Frame()
	tester.Advance(100 * time.Millisecond)
	if tester.HasText("正在保存配置") {
		t.Fatal("short action left a pending timer")
	}
	if err := tester.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(250 * time.Millisecond)
	during, ok := tester.Find("正在保存配置")
	if !ok || before != during {
		t.Fatalf("button moved: %v %v", before, during)
	}
	busy.Set(false)
	tester.Frame()
	if tester.HasText("正在保存配置") || !tester.HasText("保存") {
		t.Fatal("button did not reset")
	}
}
