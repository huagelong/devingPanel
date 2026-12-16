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
	"time"
)

func TestProjectResultCenteredInWindow(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.page.Set(projects)
			app.dataStatus.Set("ready")
			editor := makeProjectEditor(localstate.Project{ID: 1, Directory: `D:\code\store`}, projectconfig.Manifest{Name: "store"}, nil, nil)
			editor.tab.Set("targets")
			app.projects.editor.Set(editor)
			tester := ui.NewTester(app.View, float32(width), 850)
			defer tester.Close()
			app.projects.message.Set(projectSaved)
			tester.Frame()
			tester.Advance(250 * time.Millisecond)
			button, found := tester.Find("保存本机绑定")
			result, visible := tester.Find("项目配置已保存。")
			center := float32(width) / 2
			if !found || !visible || result.Y+result.H/2 < 423 || result.Y+result.H/2 > 427 || result.X+result.W/2 < center-8 || result.X+result.W/2 > center+8 {
				t.Fatalf("save button %v, result %v", button, result)
			}
			tester.Advance(4 * time.Second)
			if tester.HasText("项目配置已保存。") {
				t.Fatal("success did not expire")
			}
			app.projects.message.Set(projectSaved)
			tester.Frame()
			app.projects.message.Set(projectTargetSaveAfterYAML)
			tester.Frame()
			tester.Advance(5 * time.Second)
			if !tester.HasText("项目 YAML 已保存。目标主机绑定保存失败，请重试。") || tester.Click("关闭提示") != nil || app.projects.message.Get() != projectNoMessage {
				t.Fatal("failure must remain until dismissed", tester.Texts())
			}
			app.projects.message.Set(projectTargetsSaved)
			tester.Frame()
			if !tester.HasText("本机绑定已保存。") || tester.HasText("项目配置已保存。") {
				t.Fatal("incorrect save scope")
			}
			editor.tab.Set("environment")
			editor.environment.expanded.Set(true)
			editor.environment.name.Set("PORT")
			tester.Frame()
			if err := tester.Click("校验变量"); err != nil || !tester.HasText("变量校验通过，尚未保存。") {
				t.Fatalf("validation feedback: %v %v", err, tester.Texts())
			}
			editor.environment.name.Set("invalid name")
			tester.Frame()
			if err := tester.Click("校验变量"); err != nil || !tester.HasText("请检查变量名和单行变量值。该变量名可能为发布保留。") {
				t.Fatalf("validation error: %v %v", err, tester.Texts())
			}
		})
	}
}

func TestProjectEditorLayout(t *testing.T) {
	for _, width := range []int{1876, 1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(context.Background())
			a.page.Set(projects)
			a.compact.Set(width < 768)
			a.docker.Set(dockerStatus{version: "test"})
			a.dataStatus.Set("ready")
			e := makeProjectEditor(localstate.Project{Directory: `D:\code\devinggo`}, projectconfig.Manifest{Name: "devinggo", Tag: "{timestamp}", Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "devinggo", Platform: "auto"}}, Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}}}, nil, nil)
			a.projects.editor.Set(e)
			tt := ui.NewTester(a.View, float32(width), 850)
			defer tt.Close()
			tt.Frame()
			if width == 390 {
				if tt.HasText("项目文件") || tt.Click("配置摘要") != nil || !tt.HasText("项目文件") {
					t.Fatal("could not expand project summary")
				}
				if err := tt.Click("配置摘要"); err != nil || tt.HasText("项目文件") {
					t.Fatalf("could not collapse project summary: %v", err)
				}
			} else {
				field, found := tt.Find("选择目录")
				summary, visible := tt.Find("项目文件")
				if !found || !visible || summary.X <= field.X+field.W {
					t.Fatalf("summary should be beside the form: %v %v", field, summary)
				}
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
				tt.Advance(250 * time.Millisecond)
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
			if width == 390 && tt.Click("配置摘要") != nil {
				t.Fatal("could not reopen summary")
			}
			if err := tt.Click("查看目标主机"); err != nil || e.tab.Get() != "targets" || a.projectSummaryVisible.Get() {
				t.Fatalf("cannot open targets from summary: %v", err)
			}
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
				if tab.key == "history" && (tt.HasText("配置摘要") || tt.HasText("全部保存")) {
					t.Fatal("release history must not show editing controls")
				}
				if tab.key == "environment" {
					if _, ok := tt.Find("变量名"); ok {
						t.Fatal("variable editor visible on entry")
					}
					if _, ok := tt.Find("校验变量"); !ok {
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

func TestProjectDraftAcrossLayouts(t *testing.T) {
	app := New(t.Context())
	app.page.Set(projects)
	app.dataStatus.Set("ready")
	editor := makeProjectEditor(localstate.Project{ID: 1, Directory: `D:\code\store`}, projectconfig.Manifest{Name: "store"}, []byte("test"), []int64{1})
	app.projects.editor.Set(editor)
	tester := ui.NewTester(app.View, 1876, 850)
	defer tester.Close()
	for _, width := range []float32{1876, 1200, 390} {
		tester.Resize(width, 850)
		editor.name.Set("store-app")
		tester.Frame()
		tester.Advance(250 * time.Millisecond)
		if !tester.HasText("有未保存的修改") || !tester.HasText("请先保存项目修改") {
			t.Fatal("missing dirty state", tester.Texts())
		}
		for _, label := range []string{"重新读取", "全部保存", "放弃修改", "保存"} {
			bounds, found := tester.Find(label)
			if !found || bounds.X < 0 || bounds.X+bounds.W > width+1 || bounds.Y+bounds.H > 850 {
				t.Fatalf("%s outside %v window: %v", label, width, bounds)
			}
		}
		if err := tester.Click("放弃修改"); err != nil || editor.name.Get() != "store" || tester.HasText("有未保存的修改") {
			t.Fatalf("discard at width %v: %v %v", width, err, tester.Texts())
		}
	}
	if err := tester.Click("环境变量"); err != nil || tester.Click("添加变量") != nil {
		t.Fatal("cannot open variable editor")
	}
	editor.environment.name.Set("PORT")
	editor.environment.value.Set("8080")
	tester.Resize(1876, 850)
	tester.Frame()
	if !tester.HasText("项目文件") || editor.environment.value.Get() != "8080" || !tester.HasText("有未保存的修改") {
		t.Fatal("switching layouts lost the variable draft", tester.Texts())
	}
}
