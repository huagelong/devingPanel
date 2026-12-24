package desktop

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestSettingsCategoryLayout(t *testing.T) {
	for _, width := range []int{1876, 1024, 1023, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.dataStatus.Set("ready")
			a.page.Set(settings)
			a.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(a.View, float32(width), 850)
			defer tester.Close()
			if width < 1100 {
				if err := tester.Click("切换侧栏"); err != nil {
					t.Fatal(err)
				}
			}
			if err := tester.Click("外观与窗口"); err != nil {
				t.Fatal(err)
			}
			if a.settingsSection.Get() != 1 {
				t.Fatalf("appearance category did not open: %v", tester.Texts())
			}
			for _, label := range []string{"主题", "浅色", "深色", "跟随系统", "语言"} {
				if _, ok := tester.Find(label); !ok {
					t.Fatalf("missing %s", label)
				}
			}
			if width == 1876 || width == 390 {
				captureDesktopLayout(t, tester, fmt.Sprintf("settings-%d.png", width))
			}
			a.english.Set(true)
			tester.Frame()
			if _, ok := tester.Find("Theme"); !ok || a.settingsSection.Get() != 1 {
				t.Fatal("language change lost the active category")
			}
		})
	}
}

func TestLocalEnvironmentShowsSavedCollectionInterval(t *testing.T) {
	t.Setenv("DEVINGPANEL_BATCH_ACCEPTANCE", "")
	ctx := context.Background()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.SetHostCollectionSeconds(ctx, 17); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(ctx)
			a.store = store
			seconds, err := store.HostCollectionSeconds(ctx)
			if err != nil {
				t.Fatal(err)
			}
			a.resourceInterval.Set(seconds)
			a.docker.Set(dockerStatus{version: "28.0", path: "C:/Docker/docker.exe"})
			a.dataStatus.Set("ready")
			a.settingsSection.Set(settingsEnvironment)
			tester := ui.NewTester(a.settingsPage, float32(width), 850)
			defer tester.Close()
			for _, label := range []string{"主机数据采集间隔", "自定义间隔（秒）", "应用", "重新检测", "打开所在文件夹"} {
				rect, ok := tester.Find(label)
				if !ok || rect.X < 0 || rect.X+rect.W > float32(width)+1 {
					t.Fatalf("%q missing or out of bounds: %v", label, rect)
				}
			}
			a.settingsSection.Set(1)
			tester.Frame()
			a.settingsSection.Set(settingsEnvironment)
			tester.Frame()
			for _, node := range tester.Access().Nodes {
				if node.Label == "自定义间隔（秒）" && node.Value == "17" {
					captureDesktopLayout(t, tester, fmt.Sprintf("local-environment-%d.png", width))
					return
				}
			}
			t.Fatal("saved custom interval did not reappear")
		})
	}
}

func TestLocalDockerOptionalByDefault(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	a := New(ctx)
	if a.docker.Get() != (dockerStatus{}) {
		t.Fatalf("expected unchecked initial docker state, got %+v", a.docker.Get())
	}
	a.store = store
	a.dataStatus.Set("ready")

	// Top bar should not render local Docker status indicator in wide or narrow windows.
	for _, width := range []int{1200, 390} {
		a.compact.Set(width < 768)
		a.wide.Set(width >= 1100)
		tt := ui.NewTester(a.View, float32(width), 800)
		for _, text := range []string{"Docker 可用", "Docker 不可用", "未检测 Docker", "正在检测 Docker"} {
			if _, ok := tt.AccessNamed(text); ok {
				tt.Close()
				t.Fatalf("width %d: unexpected top-bar docker control %q", width, text)
			}
		}
		tt.Close()
	}

	// Local environment settings show optional/unchecked state first, then missing state once checked.
	a.settingsSection.Set(settingsEnvironment)
	tt := ui.NewTester(a.settingsPage, 1200, 850)
	defer tt.Close()
	tt.Frame()
	for _, text := range []string{"Docker（仅构建镜像需要）", "未检测", "检测 Docker"} {
		if !tt.HasText(text) {
			t.Fatalf("expected %q in unchecked local environment settings: %v", text, tt.Texts())
		}
	}
	a.docker.Set(dockerStatus{failure: "missing"})
	tt.Frame()
	for _, text := range []string{"未安装", "重新检测"} {
		if !tt.HasText(text) {
			t.Fatalf("expected %q in missing local environment settings: %v", text, tt.Texts())
		}
	}

	// Release confirmation: pure component review does not show Docker setup; Docker review with missing engine does.
	a.docker.Set(dockerStatus{})
	a.page.Set(deploy)
	a.release.step.Set(releaseConfirmStep)
	a.release.review.Set(&releaseReview{
		projectName:     "web-only",
		components:      []projectconfig.Component{sampleComponent("static")},
		check:           releaseCheck{phase: "ready", platform: "linux/amd64"},
		autoRollback:    ui.NewSignal(true),
		approveCommands: ui.NewSignal(false),
	})
	rt := ui.NewTester(a.releaseExecution, 1200, 850)
	defer rt.Close()
	rt.Frame()
	if rt.HasText("找不到本机 Docker 命令") || rt.HasText("无法连接 Docker 引擎") {
		t.Fatalf("pure component release should not prompt for local Docker: %v", rt.Texts())
	}
	a.docker.Set(dockerStatus{failure: "missing"})
	a.release.review.Set(&releaseReview{
		projectName:     "docker-app",
		check:           releaseCheck{phase: "docker", localDocker: dockerStatus{failure: "missing"}},
		autoRollback:    ui.NewSignal(true),
		approveCommands: ui.NewSignal(false),
	})
	rt.Frame()
	if !rt.HasText("找不到本机 Docker 命令") || !rt.HasText("构建 Docker 镜像需要本机 Docker") {
		t.Fatalf("expected Docker setup guide for Docker release: %v", rt.Texts())
	}
}
