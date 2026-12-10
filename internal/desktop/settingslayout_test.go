package desktop

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestSettingsCategoryLayout(t *testing.T) {
	for _, width := range []int{1876, 1024, 1023, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.dataStatus.Set("ready")
			tester := ui.NewTester(a.settingsPage, float32(width), 850)
			defer tester.Close()
			_, dropdown := tester.Find("设置分类")
			if dropdown != (width < 1024) {
				t.Fatalf("unexpected category control at width %d", width)
			}
			if dropdown {
				if err := tester.Click("设置分类"); err != nil {
					t.Fatal(err)
				}
				tester.Key(0, ui.KeyDown)
				tester.Key(0, ui.KeyEnter)
				if !tester.Focused("设置分类") {
					t.Fatal("category select lost focus after choosing a category")
				}
			} else if err := tester.Click("外观"); err != nil {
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
			if _, ok := tester.Find("Appearance"); !ok || a.settingsSection.Get() != 1 {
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
