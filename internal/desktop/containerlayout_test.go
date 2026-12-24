package desktop

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestContainerNavigationInNormalMode(t *testing.T) {
	t.Setenv("DEVINGPANEL_BATCH_ACCEPTANCE", "")
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.compact.Set(width < 768)
			a.dataStatus.Set("ready")
			a.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(a.View, float32(width), 850)
			defer tester.Close()
			if width < 768 {
				if err := tester.Click("切换侧栏"); err != nil {
					t.Fatal(err)
				}
			}
			if err := tester.Click("容器"); err != nil {
				t.Fatal(err)
			}
			if a.page.Get() != containers || !tester.HasText("当前没有容器或镜像") {
				t.Fatalf("container page did not open: %v", tester.Texts())
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("container-navigation-%d.png", width))
			a.navigate(overview)
			tester.Frame()
			tester.Key(ui.Cmd, ui.KeyK)
			tester.Type("容器")
			tester.Key(0, ui.KeyEnter)
			if a.page.Get() != containers {
				t.Fatalf("quick jump did not open containers: %v", tester.Texts())
			}
		})
	}
}

func TestHostDetailOpensContainerAndImageTabsInNormalMode(t *testing.T) {
	t.Setenv("DEVINGPANEL_BATCH_ACCEPTANCE", "")
	for _, entry := range []struct {
		label  string
		images bool
	}{{"打开容器管理", false}, {"镜像管理", true}} {
		t.Run(entry.label, func(t *testing.T) {
			a := New(context.Background())
			host := localstate.Host{ID: 2, Name: "test-host", Address: "203.0.113.10", Port: 22}
			tester := ui.NewTester(func() { a.hostDetail(host) }, 1440, 850)
			defer tester.Close()
			if err := tester.Click(entry.label); err != nil {
				t.Fatal(err)
			}
			if a.page.Get() != containers || a.containerHost.Get() != host.ID || a.containerImages.Get() != entry.images {
				t.Fatal("host detail did not open the requested host and tab")
			}
		})
	}
}

func TestContainerLogSheetTitleBar(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			target := &containerLogTarget{host: localstate.Host{Name: "web-1"}, container: dockerContainer{Names: "web-api", Image: "app:v1"}}
			tester := ui.NewTester(func() {
				ui.DynamicOn(a.containerLog.Get, func(current *containerLogTarget) {
					if current != nil {
						a.containerLogPanel(*current)
					}
				})
			}, float32(width), 840)
			defer tester.Close()
			tester.SetTitleBar(ui.TitleBar{Height: 44, Right: 138, Bottom: 44})
			a.containerLog.Set(target)
			tester.Frame()
			tester.Advance(300 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("log-sheet-%d.png", width))
			if name, ok := tester.Find(target.container.Names); !ok || name.Y < 44 {
				t.Fatalf("container name overlaps title bar: %v", name)
			}
			if err := tester.Click("关闭"); err != nil || a.containerLog.Get() != nil {
				t.Fatalf("could not close logs: %v", err)
			}
		})
	}
}

func TestContainerHostSwitch(t *testing.T) {
	app := New(context.Background())
	records := []localstate.Host{{ID: 1, Name: "web-1"}, {ID: 2, Name: "web-2"}}
	app.page.Set(containers)
	app.hosts.entries.Set(records)
	app.dataStatus.Set("ready")
	app.docker.Set(dockerStatus{version: "test"})
	tester := ui.NewTester(app.View, 390, 850)
	defer tester.Close()
	if err := tester.Click("切换侧栏"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("web-2"); err != nil {
		t.Fatal(err)
	}
	if app.containerHost.Get() != records[1].ID {
		t.Fatalf("wrong host after switching: %v", tester.Texts())
	}
	if err := tester.Click("镜像"); err != nil || !app.containerImages.Get() || app.containerHost.Get() != records[1].ID {
		t.Fatalf("image tab lost selected host: %v", err)
	}
}

func TestContainerToolbarHostSwitch(t *testing.T) {
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.page.Set(containers)
			app.hosts.entries.Set([]localstate.Host{
				{ID: 11, Name: "vps1", Address: "192.0.2.1", Port: 22},
				{ID: 22, Name: "vps2", Address: "192.0.2.2", Port: 22},
			})
			app.containerHost.Set(11)
			app.dataStatus.Set("ready")
			app.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(app.View, float32(width), 720)
			defer tester.Close()
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err, tester.Texts())
				}
			}
			click("镜像")
			app.notify("vps1 操作结果", true)
			click("切换主机")
			tester.Advance(300 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("container-host-menu-%d.png", width))
			click("vps2")
			if app.containerHost.Peek() != 22 || !app.containerImages.Peek() || app.feedback.Peek() != nil || app.menuOpen.Peek() {
				t.Fatal("toolbar did not switch hosts on the image tab", tester.Texts())
			}
			click("切换主机")
			tester.Key(0, ui.KeyEscape)
			if app.containerHost.Peek() != 22 {
				t.Fatal("dismissing the selector changed hosts")
			}
			if width < 1100 {
				click("切换侧栏")
			}
			click("vps1")
			if app.containerHost.Peek() != 11 {
				t.Fatal("sidebar did not switch back to vps1")
			}
			click("切换主机")
			click("vps2")
			if app.containerHost.Peek() != 22 {
				t.Fatal("selector did not follow the sidebar")
			}
			app.containerBusy.Set(true)
			tester.Frame()
			selector, found := tester.Find("切换主机")
			if !found {
				t.Fatal("busy host selector disappeared")
			}
			tester.ClickAt(ui.Point{X: selector.X + selector.W/2, Y: selector.Y + selector.H/2})
			tester.Key(0, ui.KeyUp)
			tester.Key(0, ui.KeyEnter)
			if app.containerHost.Peek() != 22 {
				t.Fatal("host changed while a container operation was running")
			}
		})
	}
}

func TestFilterContainers(t *testing.T) {
	web := dockerContainer{ID: "1", Names: "web", Image: "example/app:v1", Ports: "8080/tcp"}
	db := dockerContainer{ID: "2", Names: "data", Image: "postgres:17"}
	containers := []dockerContainer{web, db}
	for _, test := range []struct {
		query string
		want  []dockerContainer
	}{
		{"  ", containers},
		{" WEB ", []dockerContainer{web}},
		{"POSTGRES", []dockerContainer{db}},
		{"8080", []dockerContainer{web}},
		{"absent", nil},
	} {
		t.Run(test.query, func(t *testing.T) {
			if got := filterContainers(containers, test.query); !slices.Equal(got, test.want) {
				t.Fatalf("filter returned %v, want %v", got, test.want)
			}
		})
	}
}

func TestContainerInventoryLayout(t *testing.T) {
	for _, width := range []int{1876, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.wide.Set(width >= 1100)
			host := localstate.Host{ID: 1, Name: "test-host"}
			inventory := &containerInventory{
				containers: []dockerContainer{
					{ID: "web", Names: "web", Image: "app:v1", State: "running", Status: "Up", Ports: "8080/tcp"},
					{ID: "db", Names: "db", Image: "postgres:17", State: "exited", Status: "Exited"},
				},
				images: []dockerImage{{Repository: "postgres", Tag: "17"}},
			}
			result := ui.NewSignal(inventory)
			refreshed := false
			tester := ui.NewTester(func() {
				a.containerHeading(func() {})
				a.containerInventoryView(func() localstate.Host { return host }, result, func() { refreshed = true }, func() {
					a.containerHostSelect([]localstate.Host{host})
				})
			}, float32(width), 850)
			defer tester.Close()
			cleanup, ok := tester.Find("清理所选主机磁盘")
			selectHost, found := tester.Find("切换主机")
			if !ok || !found || cleanup.Y >= selectHost.Y {
				t.Fatalf("cleanup and host selector order: %v %v", cleanup, selectHost)
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("containers-%d.png", width))
			if err := tester.Focus("过滤容器"); err != nil {
				t.Fatal(err)
			}
			tester.Type("8080")
			if _, ok := tester.Find("容器 · 1 项"); !ok || !tester.Focused("过滤容器") {
				t.Fatalf("filter lost focus or count: %v", tester.Texts())
			}
			if _, ok := tester.Find("db"); ok {
				t.Fatal("unmatched container remained visible")
			}
			if width < 768 {
				if err := tester.Click("更多容器信息"); err != nil {
					t.Fatal(err)
				}
				if _, ok := tester.Find("端口 · 8080/tcp"); !ok {
					t.Fatal("missing expanded ports")
				}
			}
			if err := tester.Click("web"); err != nil || a.containerLog.Get() == nil || a.containerLog.Get().container.ID != "web" {
				t.Fatalf("click did not open logs for the filtered container: %v", err)
			}
			if err := tester.Focus("过滤容器"); err != nil {
				t.Fatal(err)
			}
			tester.Type("absent")
			if err := tester.Click("清除筛选"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tester.Find("容器 · 2 项"); !ok || !tester.Focused("过滤容器") {
				t.Fatal("clearing the filter did not restore the count and input focus")
			}
			if err := tester.Click("镜像"); err != nil {
				t.Fatal(err)
			}
			if _, ok := tester.Find("postgres:17"); !ok || !a.containerImages.Get() {
				t.Fatal("images tab did not display the image")
			}
			result.Set(&containerInventory{status: hostcheck.SSHFailed})
			tester.Frame()
			if err := tester.Click("重试"); err != nil || !refreshed {
				t.Fatalf("retry did not reload the inventory: %v", err)
			}
		})
	}
}

func captureDesktopLayout(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("PANEL_LAYOUT_CAPTURE")
	if dir == "" {
		return
	}
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tester.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestDiskCleanupDialog(t *testing.T) {
	for _, width := range []int{1216, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			item := &cleanupReview{host: localstate.Host{Name: "web-1", Address: "203.0.113.10", Port: 22}, instance: "engine-1", rows: []dockerDiskUsage{{"Images", "427.4MB (70%)"}, {"Containers", "0B (0%)"}, {"Build Cache", "0B"}}}
			review := ui.NewSignal[*cleanupReview](nil)
			var calls []*cleanupReview
			tester := ui.NewTester(func() { a.diskCleanupDialog(review, func(target *cleanupReview) { calls = append(calls, target) }) }, float32(width), 740)
			defer tester.Close()
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err, tester.Texts())
				}
			}
			review.Set(item)
			tester.Frame()
			tester.Advance(300 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("preview-%d.png", width))
			for _, label := range []string{"web-1", item.host.NetworkAddress(), "未使用网络", "427.4MB (70%)", "继续确认"} {
				r, ok := tester.Find(label)
				if !ok || r.X < 0 || r.X+r.W > float32(width) || r.Y+r.H > 740 {
					t.Fatalf("%s outside preview: %v", label, r)
				}
			}
			click("取消")
			if review.Get() != nil {
				t.Fatal("cancel did not close preview")
			}
			review.Set(item)
			tester.Frame()
			click("继续确认")
			tester.Advance(300 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("confirm-%d.png", width))
			if !tester.HasText(item.host.NetworkAddress()) || !tester.HasText("web-1") {
				t.Fatal(tester.Texts())
			}
			tester.Key(0, ui.KeyEscape)
			if review.Get() != nil || len(calls) != 0 {
				t.Fatal("escape must cancel cleanup")
			}
			review.Set(item)
			tester.Frame()
			click("继续确认")
			if len(calls) != 0 {
				t.Fatal("cleanup ran before confirmation")
			}
			click("确认清理")
			if review.Get() != nil || len(calls) != 1 || !calls[0].confirming || calls[0].host != item.host || calls[0].instance != item.instance {
				t.Fatal("wrong cleanup target or count")
			}
		})
	}
}

func TestContainerLongName(t *testing.T) {
	for _, width := range []int{1216, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.wide.Set(width > 1100)
			host := localstate.Host{ID: 7}
			record := dockerContainer{ID: "web", Names: "dp-abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz-web-1", Image: "example/registry:123456789abcdefghijklmnop", State: "running", Status: "Up 3 days (healthy)"}
			inventory := &containerInventory{containers: []dockerContainer{record}}
			tester := ui.NewTester(func() { a.containerInventoryRows(inventory, false, host, false) }, float32(width), 420)
			defer tester.Close()
			captureDesktopLayout(t, tester, fmt.Sprintf("name-%d.png", width))
			name, found := tester.Find(record.Names)
			status, ok := tester.Find(record.Status)
			if !found || !ok || name.H < 32 || name.X+name.W > float32(width) || (name.X+name.W > status.X && name.Y+name.H > status.Y) {
				t.Fatalf("name %v overlaps status %v or fails to wrap", name, status)
			}
			if err := tester.Click(record.Names); err != nil || a.containerLog.Get() == nil || a.containerLog.Get().container.ID != record.ID {
				t.Fatalf("wrong log target: %v", err)
			}
			summary := ui.NewTester(func() { a.containerInventoryRows(inventory, false, host, true) }, float32(width), 420)
			defer summary.Close()
			captureDesktopLayout(t, summary, fmt.Sprintf("summary-name-%d.png", width))
			link, found := summary.Find(record.Names)
			if !found || link.H < 32 || link.X+link.W > float32(width) {
				t.Fatalf("host summary name did not wrap: %v", link)
			}
			if err := summary.Click(record.Names); err != nil || a.page.Get() != containers || a.containerHost.Get() != host.ID {
				t.Fatalf("wrong host from summary: %v", err)
			}
		})
	}
}

func TestContainerWideTableFitsAt1100ContentWidth(t *testing.T) {
	const width = 728
	host := localstate.Host{ID: 1, Name: "test-host"}
	inventory := &containerInventory{
		containers: []dockerContainer{
			{ID: "web", Names: "web", Image: "example/app:20261224-150000", State: "running", Status: "Up 3 days (healthy)", Ports: "0.0.0.0:8080->8080/tcp"},
		},
		images: []dockerImage{
			{ID: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Repository: "example/app", Tag: "20261224-150000", Size: "144MB", CreatedAt: "2026-12-24 15:00:00"},
		},
		imageProtection: map[string]bool{},
		usedImages:      map[string]bool{},
	}
	for _, tc := range []struct {
		name   string
		images bool
		check  []string
	}{
		{"containers", false, []string{"操作", "日志 · web", "更多操作 · web"}},
		{"images", true, []string{"操作", "删除镜像 · example/app:20261224-150000"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := New(context.Background())
			a.wide.Set(true)
			tester := ui.NewTester(func() { a.containerInventoryRows(inventory, tc.images, host, false) }, width, 420)
			defer tester.Close()
			tester.Frame()
			captureDesktopLayout(t, tester, fmt.Sprintf("%s-wide-728.png", tc.name))
			for _, label := range tc.check {
				bounds, ok := tester.Find(label)
				if !ok || bounds.X < 0 || bounds.X+bounds.W > width+1 {
					t.Fatalf("%s overflows %dpx wide table: %v", label, width, bounds)
				}
			}
		})
	}
}
