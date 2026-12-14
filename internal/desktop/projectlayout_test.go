package desktop

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectEditorLayout(t *testing.T) {
	for _, width := range []int{1876, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.page.Set(projects)
			a.compact.Set(width < 768)
			a.docker.Set(dockerStatus{version: "test"})
			a.dataStatus.Set("ready")
			e := makeProjectEditor(localstate.Project{Directory: `D:\code\devinggo`}, projectconfig.Manifest{Name: "devinggo", Tag: "{timestamp}", Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "devinggo", Platform: "auto"}}, Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}}}, nil, nil)
			e.environment = newEnvironmentEditor("项目通用", nil)
			a.projects.editor.Set(e)
			tt := ui.NewTester(a.View, float32(width), 850)
			defer tt.Close()
			if err := tt.Click("配置摘要"); err != nil || !tt.HasText("项目文件") {
				t.Fatalf("could not expand project summary: %v", err)
			}
			if err := tt.Click("配置摘要"); err != nil || tt.HasText("项目文件") {
				t.Fatalf("could not collapse project summary: %v", err)
			}
			for _, label := range []string{"选择目录", "全部保存", "Compose"} {
				r, ok := tt.Find(label)
				if !ok || r.X < 0 || r.X+r.W > float32(width)+1 {
					t.Fatalf("%s out of bounds: %v", label, r)
				}
			}
			capture := func(tab string) {
				dir := os.Getenv("PANEL_LAYOUT_CAPTURE")
				if dir == "" {
					return
				}
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("project-%s-%d.png", tab, width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, tt.Image())
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			capture("general")
			if err := tt.Click("Compose"); err != nil || e.tab.Get() != "compose" {
				t.Fatal("cannot switch to Compose")
			}
			tt.Frame()
			capture("compose")
			for _, tab := range []struct{ label, key, content string }{
				{"环境变量", "environment", "添加变量"},
				{"发布历史", "history", "暂无发布记录"},
				{"目标主机", "targets", "添加目标"},
				{"构建配置", "build", "添加构建"},
			} {
				if err := tt.Click(tab.label); err != nil || e.tab.Get() != tab.key {
					t.Fatalf("cannot open %s: %v", tab.label, err)
				}
				tt.Frame()
				capture(tab.key)
				if tab.key == "environment" {
					if _, ok := tt.Find("变量名"); ok {
						t.Fatal("variable editor visible on entry")
					}
					if _, ok := tt.Find("校验变量名"); !ok {
						t.Fatal("missing validation action")
					}
					if err := tt.Click("添加变量"); err != nil || !e.environment.expanded.Get() {
						t.Fatal("could not add variable")
					}
					tt.Frame()
					if _, ok := tt.Find("变量名"); !ok {
						t.Fatal("missing variable editor")
					}
					e.environment.resetDraft()
					tt.Frame()
				}
				if _, ok := tt.Find(tab.content); !ok {
					t.Fatalf("missing %s", tab.content)
				}
			}
		})
	}
}
