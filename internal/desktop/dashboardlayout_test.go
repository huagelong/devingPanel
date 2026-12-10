package desktop

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestDashboardLayout(t *testing.T) {
	for _, width := range []int{1876, 1100, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.compact.Set(width < 768)
			a.wide.Set(width >= 1100)
			a.docker.Set(dockerStatus{version: "test"})
			a.dataStatus.Set("ready")
			tt := ui.NewTester(a.View, float32(width), 850)
			defer tt.Close()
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
				if _, ok := tt.Find("原型预览选项"); ok {
					t.Fatal("unexpected prototype preview")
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
			tt.Frame()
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
