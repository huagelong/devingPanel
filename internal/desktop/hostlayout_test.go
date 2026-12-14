package desktop

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestHostListLayout(t *testing.T) {
	t.Setenv("DEVINGPANEL_BATCH_ACCEPTANCE", "")
	for _, width := range []int{1876, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.page.Set(hosts)
			a.compact.Set(width < 768)
			a.wide.Set(width >= 1100)
			a.docker.Set(dockerStatus{version: "test"})
			a.dataStatus.Set("ready")
			tt := ui.NewTester(a.View, float32(width), 850)
			defer tt.Close()
			if _, ok := tt.Find("还没有主机"); !ok {
				t.Fatal("missing host empty state")
			}
			a.hosts.entries.Set([]localstate.Host{{ID: 1, Name: "web-1", Endpoint: hostcheck.Endpoint{Address: "203.0.113.10", Port: 22, User: "root"}}})
			tt.Frame()
			if _, ok := tt.Find("共 1 台主机"); !ok {
				t.Fatal("missing host count")
			}
			buttonHeight := float32(36)
			if width < 768 {
				buttonHeight = 44
			}
			for _, label := range []string{"添加主机", "管理分组"} {
				bounds, found := tt.Find(label)
				if !found || bounds.H != buttonHeight || bounds.X+bounds.W > float32(width) {
					t.Fatalf("unexpected button bounds for %s: %v", label, bounds)
				}
			}
			if width < 768 {
				if err := tt.Click("更多主机信息"); err != nil {
					t.Fatal(err)
				}
				if _, ok := tt.Find("用户 · root"); !ok {
					t.Fatal("missing expanded fields")
				}
			}
			if !tt.HasText("容器数") {
				t.Fatalf("missing container count: %v", tt.Texts())
			}
			if dir := os.Getenv("PANEL_LAYOUT_CAPTURE"); dir != "" {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("hosts-%d.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, tt.Image())
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := tt.Click("web-1"); err != nil {
				t.Fatal(err)
			}
			if a.hosts.detailID.Get() != 1 {
				t.Fatal("host detail did not open")
			}
			if !tt.HasText("资源监控") || !tt.HasText("打开容器管理") {
				t.Fatalf("missing monitoring or container entry: %v", tt.Texts())
			}
			if err := tt.Click("基本信息"); err != nil || !tt.HasText("SSH 连接设置和远端信息") {
				t.Fatalf("basic information did not open: %v", err)
			}
		})
	}
}
