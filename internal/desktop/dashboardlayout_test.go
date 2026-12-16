package desktop

import (
	"context"
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDashboardPopulatedPanels(t *testing.T) {
	for _, width := range []int{1480, 724, 358} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.dataStatus.Set("ready")
			app.wide.Set(width >= 724)
			app.theme.Set(desktopTheme(width == 724))
			app.hosts.entries.Set([]localstate.Host{
				{ID: 1, Name: "vps1", Address: "203.0.113.10", Port: 22},
				{ID: 2, Name: "vps2", Address: "203.0.113.11", Port: 22},
			})
			count := 1
			app.hostSnapshots = ui.NewSignal(&map[int64]localstate.HostSnapshot{
				1: {Status: "online", HostResourceSample: localstate.HostResourceSample{CollectedAt: time.Now(), CPUPercent: 2, MemoryPercent: 33, RootDiskPercent: 23, RunningContainers: &count}},
				2: {Status: "online", HostResourceSample: localstate.HostResourceSample{CollectedAt: time.Now(), CPUPercent: 12, MemoryPercent: 47, RootDiskPercent: 21, RunningContainers: &count}},
			})
			entry := projectSummary{Project: localstate.Project{ID: 1, Directory: `D:\code\devinggo`}, name: "devinggo"}
			status := ui.NewSignal(&projectListStatus{projects: []dashboardProject{{entry: entry, targets: 2, valid: true}}})
			history := &dashboardHistory{}
			for index, result := range []string{"healthy", "healthy", "healthy", "failed", "unknown", "canceled", "started"} {
				history.tasks = append(history.tasks, localstate.ReleaseTask{
					ID: int64(7 - index), Project: entry.name, Result: result, StartedMS: 1000, FinishedMS: int64(120000 + index*37000),
					Tag: fmt.Sprintf("6a9090818bb197019473a70cc386d6323001988-20261214-%02d4628", 13-index), CreatedAt: fmt.Sprintf("2026-12-14 %02d:46:33", 13-index),
				})
			}
			records := ui.NewSignal(history)
			tester := ui.NewTester(func() {
				ui.Themed(app.theme).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(20)).Children(func() {
					app.dashboardPanels(records, status)
				})
			}, float32(width+32), 760)
			defer tester.Close()
			captureDesktopLayout(t, tester, fmt.Sprintf("dashboard-%d.png", width))
			if !tester.HasText("6a909081…20261214-134628") || tester.HasText("已启动，未验证就绪") || !tester.HasText("就绪") {
				t.Fatalf("unexpected overview: %v", tester.Texts())
			}
			if err := tester.Click("6a909081…20261214-134628"); err != nil || app.page.Get() != deploy || app.release.historyDetails.Get() != 7 {
				t.Fatalf("first release did not open: %v", err)
			}
		})
	}
}

func TestDashboardLayout(t *testing.T) {
	t.Setenv("DEVINGPANEL_BATCH_ACCEPTANCE", "")
	for _, width := range []int{1876, 1100, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.compact.Set(width < 768)
			a.wide.Set(width >= 1100)
			a.docker.Set(dockerStatus{version: "test"})
			a.dataStatus.Set("ready")
			tt := ui.NewTester(a.View, float32(width), 850)
			defer tt.Close()
			if toggle, ok := tt.Find("切换侧栏"); tt.HasText("devingPanel") || !ok || toggle.X+toggle.W > 48 {
				t.Fatalf("expected only the logo or menu on the left of the title bar, got %v", toggle)
			}
			host, ok := tt.Find("主机概览")
			recent, found := tt.Find("最近发布")
			if !ok || !found {
				t.Fatalf("sections missing: %v", tt.Texts())
			}
			if width >= 1100 && (host.X >= recent.X || host.X < 220) || width < 768 && (recent.Y <= host.Y || host.X > 60) {
				t.Fatalf("unexpected layout: hosts %v recent %v", host, recent)
			}
			if _, ok := tt.Find("添加你的第一台 VPS"); !ok {
				t.Fatal("missing empty state")
			}
			if dir := os.Getenv("PANEL_LAYOUT_CAPTURE"); dir != "" {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("overview-%d.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, tt.Image())
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, ok := tt.Find("运行容器"); !ok {
				t.Fatal("missing container metric")
			}
			if width == 1876 {
				if _, ok := tt.Find("快速跳转"); !ok {
					t.Fatal("missing quick jump in desktop toolbar")
				}
				add, ok := tt.Find("添加主机")
				if !ok || add.Y-host.Y < 240 {
					t.Fatalf("empty host panel collapsed: %v %v", host, add)
				}

				if err := tt.Click("切换侧栏"); err != nil {
					t.Fatal(err)
				}
				if !a.collapsed.Get() {
					t.Fatal("sidebar did not collapse")
				}
				tt.Click("切换侧栏")
			}
			a.hosts.entries.Set([]localstate.Host{{ID: 1, Name: "web-1", Address: "203.0.113.10", Port: 22}})
			count := 0
			a.hostSnapshots.Set(&map[int64]localstate.HostSnapshot{1: {Status: "online", HostResourceSample: localstate.HostResourceSample{
				CollectedAt: time.Now(), RunningContainers: &count, ContainerCountCurrent: true, CPUPercent: 23, MemoryPercent: 37, RootDiskPercent: 41,
			}}})
			tt.Frame()
			for _, value := range []string{"0 容器", "CPU 23%", "内存 37%", "磁盘 41%"} {
				if !tt.HasText(value) {
					t.Fatalf("missing %s in dashboard: %v", value, tt.Texts())
				}
			}
			if _, ok := tt.Find("web-1"); !ok {
				t.Fatal("missing host")
			}
			tt.Key(ui.Cmd, ui.KeyK)
			if _, ok := tt.Find("203.0.113.10:22"); !ok {
				t.Fatal("missing host search result")
			}
			tt.Key(0, ui.KeyEscape)
			if err := tt.Click("web-1"); err != nil {
				t.Fatal(err)
			}
			if a.page.Get() != hosts || a.hosts.detailID.Get() != 1 {
				t.Fatal("host details did not open")
			}
		})
	}
}
