package desktop

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestShellThemeAndAlignment(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	app.docker.Set(dockerStatus{version: "test"})
	app.hosts.entries.Set([]localstate.Host{{ID: 1, Name: "vps1", Address: "192.0.2.1", Port: 22}})
	tester := ui.NewTester(app.View, 1200, 680)
	defer tester.Close()
	if err := tester.Click("容器"); err != nil {
		t.Fatal(err)
	}
	tester.MoveTo(ui.Point{X: 650, Y: 340})
	for _, dark := range []bool{false, true} {
		app.theme.Set(desktopTheme(dark))
		tester.Frame()
		tester.Advance(300 * time.Millisecond)
		brand, found := tester.Find("切换侧栏")
		status, visible := tester.Find("在线主机 0/1")
		if tester.HasText("devingPanel") || !found || brand.X+brand.W/2 != 24 || !visible || status.X < 48 {
			t.Fatalf("misaligned toolbar and status: %v %v", brand, status)
		}
		image := tester.Image()
		background := image.At(24, 400)
		if background != image.At(400, 20) || background != image.At(400, 664) || background != image.At(160, 400) {
			t.Fatalf("shell surfaces differ in dark mode %t", dark)
		}
		if background == image.At(12, 250) || background != image.At(12, 74) {
			t.Fatal("selection did not move from overview to containers")
		}
		captureDesktopLayout(t, tester, fmt.Sprintf("shell-dark-%t.png", dark))
	}
}

func TestResourcePaneResizeAndSelection(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	app.docker.Set(dockerStatus{version: "test"})
	app.hosts.entries.Set([]localstate.Host{{ID: 1, Name: "api-01", Address: "192.0.2.1", Group: "prod"}, {ID: 2, Name: "api-02", Address: "192.0.2.2", Group: "prod"}})
	tester := ui.NewTester(app.View, 1200, 850)
	defer tester.Close()
	if err := tester.Click("api-02"); err != nil || app.page.Get() != hosts || app.hosts.detailID.Get() != 2 {
		t.Fatalf("quick access: %v", err)
	}
	divider, found := tester.Find("调整资源栏宽度")
	if !found || divider.X+divider.W != 308 {
		t.Fatalf("unexpected rail or pane width: %v", divider)
	}
	tester.Drag(ui.Point{X: divider.X + 3, Y: 240}, ui.Point{X: divider.X + 65, Y: 240})
	tester.Frame()
	if app.resources.width.Get() != 322 {
		t.Fatalf("drag width: %d", app.resources.width.Get())
	}
	if err := tester.Click("切换侧栏"); err != nil {
		t.Fatal(err)
	}
	if !app.workspace().Collapsed || app.workspace().Width != 322 {
		t.Fatal("collapse discarded size")
	}
	if err := tester.Click("切换侧栏"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(300 * time.Millisecond)
	divider, _ = tester.Find("调整资源栏宽度")
	tester.ClickCount(ui.Point{X: divider.X + 3, Y: 240}, 1)
	tester.ClickCount(ui.Point{X: divider.X + 3, Y: 240}, 2)
	if app.resources.width.Get() != 260 {
		t.Fatalf("double click did not reset width: %d %+v", app.resources.width.Get(), divider)
	}
	app.resources.queries[hosts].Set("api-02")
	tester.Frame()
	if tester.HasText("api-01") {
		t.Fatal("filter did not narrow list")
	}
	app.removeDeletedHost(app.hosts.entries.Peek()[1])
	tester.Frame()
	if app.hosts.detailID.Get() != 1 {
		t.Fatal("did not select neighbor")
	}
	tester.Resize(960, 850)
	tester.Frame()
	if _, found := tester.Find("调整资源栏宽度"); found {
		t.Fatal("middle width left resource pane open")
	}
}

func TestHostPaneTracksEmptyGroups(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	app.hostSnapshots = ui.NewSignal(&map[int64]localstate.HostSnapshot{})
	app.hosts.entries.Set([]localstate.Host{{ID: 1, Name: "vps1", Group: "测试"}})
	app.hosts.groups.Set([]string{"测试"})
	app.hosts.detailID.Set(1)
	query := app.resources.queries[hosts]
	tester := ui.NewTester(func() { app.hostResources(hosts, query) }, 260, 600)
	defer tester.Close()
	tester.Frame()
	app.updateHostGroup("", "线上")
	tester.Frame()
	if !tester.HasText("线上") || !tester.HasText("0") || !tester.HasText("vps1") || tester.HasText("暂无主机") {
		t.Fatalf("new empty group missing from the host pane: %v", tester.Texts())
	}
	query.Set(" 线上 ")
	tester.Frame()
	if !tester.HasText("线上") || tester.HasText("测试") || tester.HasText("没有匹配的主机") {
		t.Fatalf("unexpected group search results: %v", tester.Texts())
	}
	app.updateHostGroup("线上", "生产")
	tester.Frame()
	if !tester.HasText("没有匹配的主机") || tester.HasText("线上") {
		t.Fatalf("stale search results after rename: %v", tester.Texts())
	}
	query.Set("")
	tester.Frame()
	if !tester.HasText("生产") || !tester.HasText("0") {
		t.Fatalf("renamed empty group missing: %v", tester.Texts())
	}
	app.updateHostGroup("生产", "")
	tester.Frame()
	if tester.HasText("生产") || !tester.HasText("vps1") || app.hosts.detailID.Get() != 1 {
		t.Fatalf("deleting an empty group changed the host selection or left a stale row: %v", tester.Texts())
	}
}

func TestTrendConnectionsFollowSamplingInterval(t *testing.T) {
	previous := localstate.HostResourcePoint{Run: "first", Sequence: 6, CollectedAt: time.Unix(0, 0)}
	for _, test := range []struct {
		name          string
		run           string
		sequence      int64
		interval, gap time.Duration
		want          bool
	}{
		{"restart", "second", 1, time.Minute, 49600 * time.Millisecond, true},
		{"manual refresh", "manual", 0, time.Minute, 10 * time.Second, true},
		{"boundary", "second", 1, time.Minute, 90 * time.Second, true},
		{"missed sample", "first", 7, time.Minute, 90*time.Second + time.Millisecond, false},
		{"custom interval", "first", 7, 15 * time.Second, 23 * time.Second, false},
		{"custom boundary", "first", 7, 15 * time.Second, 22500 * time.Millisecond, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			current := localstate.HostResourcePoint{Run: test.run, Sequence: test.sequence, CollectedAt: previous.CollectedAt.Add(test.gap)}
			if got := connectTrendPoints(previous, current, test.interval); got != test.want {
				t.Fatalf("interval %v, gap %v: connected = %t, want %t", test.interval, test.gap, got, test.want)
			}
		})
	}
}

func TestTrendReadings(t *testing.T) {
	until := time.Date(2026, 12, 14, 14, 30, 0, 0, time.Local)
	var points []localstate.HostResourcePoint
	for index := 0; index <= 10; index++ {
		value := float64(index)
		points = append(points, localstate.HostResourcePoint{Run: "run", Sequence: int64(index), CollectedAt: until.Add(time.Duration(index-10) * time.Minute), Percent: value * 3, Sample: &localstate.HostResourceSample{MemoryPercent: 51 + value, ReceiveBytesPerSecond: value * 1e6, TransmitBytesPerSecond: value * 2e6, Disk: &localstate.DiskRates{Read: value * 3e6, Write: value * 4e6}}})
	}
	points[2].Run, points[2].Sequence = "restart", 1
	points[2].CollectedAt = points[2].CollectedAt.Add(-10 * time.Second)
	for _, width := range []int{850, 358} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			tester := ui.NewTester(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(12)).Children(func() { app.hostTrends(points, until) })
			}, float32(width), 780)
			defer tester.Close()
			tester.Frame()
			cpu, found := tester.Find("CPU 使用率")
			memory, ok := tester.Find("内存使用率")
			if !found || !ok || (width > 580) != (cpu.Y == memory.Y) {
				t.Fatalf("trend layout: %v %v", cpu, memory)
			}
			left, _ := tester.Find("14:20")
			right, _ := tester.Find("14:30")
			tester.MoveTo(ui.Point{X: (left.X + right.X + right.W) / 2, Y: cpu.Y + 60})
			tester.Frame()
			for _, label := range []string{"14:25:00", "15.0%", "56.0%", "接收 5.0", "发送 10.0", "读取 15.0", "写入 20.0"} {
				if !tester.HasText(label) {
					t.Fatalf("missing %s: %v", label, tester.Texts())
				}
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("trends-%d.png", width))
			tester.MoveTo(ui.Point{})
			tester.Frame()
			if !tester.HasText("14:30:00") {
				t.Fatal("latest sample not restored")
			}
		})
	}
}

func TestLeaveProjectWithDraft(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	app.docker.Set(dockerStatus{version: "test"})
	editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir()}, projectconfig.Manifest{Name: "original"}, nil, nil)
	editor.name.Set("edited")
	app.projects.editor.Set(editor)
	tester := ui.NewTester(app.View, 1200, 850)
	defer tester.Close()
	left := false
	for _, choice := range []string{"取消", "放弃修改"} {
		app.leaveProject(func() { left = true })
		tester.Frame()
		if !tester.HasText("保存并切换") {
			t.Fatal("missing save option")
		}
		if err := tester.Click(choice); err != nil {
			t.Fatal(err)
		}
		tester.Advance(time.Second)
		if left != (choice == "放弃修改") {
			t.Fatal("unexpected switch")
		}
	}
}

func TestReleaseResourceScope(t *testing.T) {
	app := New(t.Context())
	first := projectSummary{Project: localstate.Project{ID: 1}, name: "first"}
	second := projectSummary{Project: localstate.Project{ID: 2}, name: "second"}
	app.projects.entries.Set([]projectSummary{first, second})
	app.release.step.Set(releaseResultStep)
	app.release.project.Set(first)
	app.release.active.Set(&localstate.ReleaseTask{Result: "running"})
	app.chooseRelease(second)
	if app.release.project.Get() != first || app.release.step.Get() != releaseResultStep {
		t.Fatal("changed a running release")
	}
	app.release.active.Set(nil)
	app.chooseRelease(second)
	if app.releaseSelection(app.projects.entries.Get()) != second || app.release.step.Get() != releaseProjectStep {
		t.Fatal("failed to select the next project")
	}
	app.release.historyProject.Set(second.ID)
	app.openReleaseDetails(31)
	if app.release.historyProject.Get() != 0 || app.release.historyDetails.Get() != 31 || !app.release.history.Get() {
		t.Fatal("global details retained the per-project filter")
	}
}
