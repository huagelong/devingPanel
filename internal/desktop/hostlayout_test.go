package desktop

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestHostTerminalDialog(t *testing.T) {
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			app.hosts.terminal.Set(&hostTerminal{
				host:   localstate.Host{Name: "web-1", Endpoint: hostcheck.Endpoint{Address: "203.0.113.10", Port: 22, User: "root"}},
				cancel: cancel,
				view:   ui.NewSignal[*terminal.Terminal](nil),
				status: ui.NewSignal("connecting"),
			})
			tester := ui.NewTester(app.renderHostTerminal, float32(width), 850)
			defer tester.Close()
			captureDesktopLayout(t, tester, fmt.Sprintf("terminal-%d.png", width))
			if tester.HasText("停靠到底部") || !tester.HasText("正在建立 SSH 会话…") {
				t.Fatalf("unexpected terminal actions or status: %v", tester.Texts())
			}
			if err := tester.Click("关闭"); err != nil {
				t.Fatal(err)
			}
			if app.hosts.terminal.Peek() != nil || ctx.Err() == nil {
				t.Fatal("closing the terminal did not cancel the pending session")
			}
		})
	}
}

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
			if !tt.HasText("资源监控") || !tt.HasText("web-1") {
				t.Fatal("first host not opened")
			}
			buttonHeight := float32(32)
			if width < 768 {
				if err := tt.Click("切换侧栏"); err != nil {
					t.Fatal(err)
				}
			}
			for _, label := range []string{"添加主机", "管理分组"} {
				bounds, found := tt.Find(label)
				if !found || bounds.H != buttonHeight || bounds.X+bounds.W > float32(width) {
					t.Fatalf("unexpected button bounds for %s: %v", label, bounds)
				}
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
