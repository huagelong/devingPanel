package desktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"golang.org/x/net/http/httpproxy"
)

func TestDockerProxyCommandScope(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	t.Setenv("HTTPS_PROXY", "http://old.invalid:9999")
	cmd := exec.Command("docker", "buildx", "build")
	if err := applyDockerProxy(ctx, store, cmd); err != nil || cmd.Env != nil {
		t.Fatal("default must inherit", err)
	}
	p := localstate.DockerProxy{Mode: "manual", Address: "127.0.0.1:7890", Bypass: "example.test,localhost"}
	if err := store.SaveDockerProxy(ctx, p); err != nil {
		t.Fatal(err)
	}
	cmd.Env = []string{"https_proxy=old", "HTTP_PROXY=old", "NO_PROXY=*", "ALL_PROXY=old", "KEEP=yes"}
	if err := applyDockerProxy(ctx, store, cmd); err != nil {
		t.Fatal(err)
	}
	// Windows adds SYSTEMROOT to child processes even when cmd.Env is explicit.
	filtered := slices.DeleteFunc(slices.Clone(cmd.Env), func(kv string) bool { return strings.HasPrefix(strings.ToUpper(kv), "SYSTEMROOT=") })
	if !slices.Equal(filtered, []string{"KEEP=yes", "HTTP_PROXY=http://127.0.0.1:7890", "HTTPS_PROXY=http://127.0.0.1:7890", "NO_PROXY=example.test,localhost"}) || os.Getenv("HTTPS_PROXY") != "http://old.invalid:9999" {
		t.Fatal("unexpected proxy scope")
	}
	p.Mode = "direct"
	if err := store.SaveDockerProxy(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := applyDockerProxy(ctx, store, cmd); err != nil {
		t.Fatal(err)
	}
	for _, item := range cmd.Env {
		if strings.Contains(strings.ToUpper(item), "_PROXY=") {
			t.Fatal("direct mode inherited a proxy")
		}
	}
	p.Mode = ""
	if err := store.SaveDockerProxy(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got, err := store.DockerProxy(ctx); err != nil || got != (localstate.DockerProxy{}) {
		t.Fatal("stale manual values", err)
	}
}

func TestDockerProxyInput(t *testing.T) {
	for _, addr := range []string{"", "http://user@host", "http://proxy:99999", "http://host/path", "ftp://host", "host?a=b", "host#token", "host\nX=1"} {
		if _, err := dockerProxyURL(addr); err == nil {
			t.Errorf("accepted %q", addr)
		}
	}
	if got, err := dockerProxyURL("https://[::1]:8443/"); err != nil || got != "https://[::1]:8443" {
		t.Fatal(got, err)
	}
}

func TestDockerProxyProbe(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/blocked" {
			w.WriteHeader(407)
			return
		}
		w.WriteHeader(401)
	}))
	defer proxy.Close()
	cfg := httpproxy.Config{HTTPProxy: proxy.URL}
	for path, want := range map[string]string{"/v2/": "ok", "/token": "HTTP 401", "/blocked": "HTTP 407"} {
		if got := checkDockerProxy(t.Context(), cfg, "http://registry.invalid"+path); got != want {
			t.Errorf("%s got %s", path, got)
		}
	}
	cfg.NoProxy = "registry.invalid"
	req, _ := http.NewRequest("GET", "http://registry.invalid", nil)
	if p, err := cfg.ProxyFunc()(req.URL); err != nil || p != nil {
		t.Fatal("bypass ignored")
	}
}

func TestDockerProxyLayout(t *testing.T) {
	for _, w := range []float32{1200, 390} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			a := New(t.Context())
			a.page.Set(settings)
			a.dataStatus.Set("ready")
			a.compact.Set(w < 768)
			tester := ui.NewTester(func() { a.dockerProxyForm(t.Context(), localstate.DockerProxy{}); a.operationFeedback() }, w, 750)
			defer tester.Close()
			tester.Frame()
			for _, choice := range []string{"直连", "沿用环境", "系统代理", "手动配置"} {
				if err := tester.Click(choice); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			for _, label := range []string{"代理地址", "排除地址（逗号分隔）", "测试连接", "保存设置"} {
				rect, ok := tester.Find(label)
				if !ok || rect.X < 0 || rect.X+rect.W > w {
					t.Fatalf("missing or clipped %s %v", label, rect)
				}
			}
			if err := tester.Click("保存设置"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if !strings.Contains(strings.Join(tester.Texts(), ""), "请填写 HTTP") {
				t.Fatal(tester.Texts())
			}
			captureDesktopLayout(t, tester, fmt.Sprintf("proxy-%v.png", w))
			msg, ok := a.dockerProbeSummary([3]string{"ok", "timeout", "failed"})
			a.notify(msg, ok)
			tester.Frame()
			tester.Advance(250 * time.Millisecond)
			rect, visible := tester.Find(msg)
			if ok || !visible || rect.X < 0 || rect.X+rect.W > w || rect.Y+rect.H/2 < 372 || rect.Y+rect.H/2 > 378 {
				t.Fatalf("feedback not centered %v %v", visible, rect)
			}
			if err := tester.Click("关闭提示"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
