package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestNewProjectDialogCustomConfigAndMode(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			draft := newProjectCreationDraft()
			draft.name.Set("devinggo-test")
			app.projects.creation.Set(draft)

			tester := ui.NewTester(func() {
				app.projectCreationDialog()
				ui.DynamicOn(app.projects.editor.Get, func(editor *projectEditor) {
					if editor == nil {
						return
					}
					app.projectHeader(editor)
					app.projectTabs(editor, app.compact.Get)
					app.projectGeneral(editor)
				})
			}, width, 850)
			defer tester.Close()
			tester.Frame()

			if tester.HasText("配置文件路径（相对代码目录）") {
				t.Fatalf("creation dialog should not show config file path: %v", tester.Texts())
			}
			if err := tester.Click("直接编译发布"); err != nil {
				t.Fatalf("select direct mode: %v", err)
			}
			// 核对窄屏和宽屏下方式卡片和主按钮未溢出窗口。
			for _, label := range []string{"直接编译发布", "Docker Compose", "混合发布", "创建项目"} {
				if rect, ok := tester.Find(label); !ok || rect.X < 0 || rect.X+rect.W > width+1 {
					t.Fatalf("button %q out of bounds at width %.0f: %v", label, width, rect)
				}
			}
			if err := tester.Click("创建项目"); err != nil {
				t.Fatalf("create project: %v", err)
			}
			tester.Frame()
			editor := app.projects.editor.Get()
			if editor == nil {
				t.Fatal("editor not opened")
			}
			if editor.record.ManifestFile() != projectconfig.DirectFilename || editor.releaseMode.Get() != "direct" || len(editor.builds.Get()) != 0 {
				t.Fatalf("unexpected draft: file=%q mode=%q builds=%d", editor.record.ManifestFile(), editor.releaseMode.Get(), len(editor.builds.Get()))
			}
			if tester.HasText("配置文件路径（相对代码目录）") {
				t.Fatalf("general tab should not show config file path: %v", tester.Texts())
			}
			if !tester.HasText("部署主机分组") || tester.HasText("部署环境") {
				t.Fatalf("expected host group section without standalone 部署环境 tab: %v", tester.Texts())
			}
		})
	}
}

func TestBuildModeSwitchConfirmationAndDiscard(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			manifest := projectconfig.Manifest{
				Version: 1,
				Name:    "demo",
				Tag:     "{timestamp}",
				Builds:  []projectconfig.Build{{Service: "api", Dockerfile: "Dockerfile", Image: "demo/api", Platform: "auto"}},
				Deploy:  projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
			}
			editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir(), ConfigFile: "devingpanel.yaml"}, manifest, []byte("old"), nil)
			editor.tab.Set("build")
			app.projects.editor.Set(editor)

			tester := ui.NewTester(func() {
				app.confirmationDialog()
				ui.DynamicOn(app.projects.editor.Get, func(current *projectEditor) {
					if current == nil {
						return
					}
					app.projectTabs(current, app.compact.Get)
					app.projectBuildForm(current)
					app.projectBuildActionsBar(current)
				})
			}, width, 900)
			defer tester.Close()
			tester.Frame()

			if !tester.HasText("Compose 文件") || !tester.HasText("Docker Compose") {
				t.Fatalf("expected inline Compose and docker controls: %v", tester.Texts())
			}
			if slices.Contains(tester.Texts(), "Compose") {
				t.Fatalf("standalone Compose tab should not exist: %v", tester.Texts())
			}
			for _, label := range []string{"直接编译发布", "Docker Compose", "混合发布"} {
				if rect, ok := tester.Find(label); !ok || rect.X < 0 || rect.X+rect.W > width+1 {
					t.Fatalf("mode button %q out of bounds at width %.0f: %v", label, width, rect)
				}
			}
			// 修改当前草稿后切换发布方式，应先弹出放弃未保存修改的确认框。
			editor.name.Set("demo-edited")
			tester.Frame()
			if err := tester.Click("直接编译发布"); err != nil {
				t.Fatalf("click direct mode: %v", err)
			}
			tester.Frame()
			if !tester.HasText("切换发布方式？") {
				t.Fatalf("expected unsaved-change confirmation dialog: %v", tester.Texts())
			}
			if err := tester.Click("放弃并切换"); err != nil {
				t.Fatalf("confirm mode switch: %v", err)
			}
			tester.Frame()
			switched := app.projects.editor.Get()
			if switched.releaseMode.Get() != "direct" || switched.record.ManifestFile() != projectconfig.DirectFilename || len(switched.builds.Get()) != 0 {
				t.Fatalf("expected direct mode file draft, got mode=%q file=%q builds=%d", switched.releaseMode.Get(), switched.record.ManifestFile(), len(switched.builds.Get()))
			}
			// 切到混合模式进入 devingpanel.mixed.yaml 草稿，不会清空其他模式文件。
			if err := tester.Click("混合发布"); err != nil {
				t.Fatalf("click mixed mode: %v", err)
			}
			tester.Frame()
			mixed := app.projects.editor.Get()
			if mixed.releaseMode.Get() != "mixed" || mixed.record.ManifestFile() != projectconfig.MixedFilename || len(mixed.builds.Get()) != 1 {
				t.Fatalf("expected mixed mode file draft: mode=%q file=%q builds=%d", mixed.releaseMode.Get(), mixed.record.ManifestFile(), len(mixed.builds.Get()))
			}
		})
	}
}

func TestConfigPickerDialogDisablesImportedConfigs(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			picker := &projectConfigPicker{
				directory: `D:\code\devinggo`,
				configs: []projectconfig.DiscoveredConfig{
					{Path: "devingpanel.yaml", Name: "devinggo-dev", Mode: "docker"},
					{Path: "deploy/prod.yaml", Name: "devinggo-prod", Mode: "direct"},
					{Path: "deploy/staging.yaml", Name: "devinggo-staging", Mode: "mixed"},
				},
				imported: map[string]bool{"devingpanel.yaml": true},
				selected: ui.NewSignal("deploy/prod.yaml"),
				issue:    ui.NewSignal(""),
			}
			app.projects.configPicker.Set(picker)

			tester := ui.NewTester(app.projectConfigPickerDialog, width, 800)
			defer tester.Close()
			tester.Frame()

			for _, want := range []string{"选择项目配置文件", "代码目录", "发现 3 份配置文件", "Docker Compose", "直接编译", "混合发布", "devinggo-dev", "已导入", "devinggo-prod", "deploy/prod.yaml", "devinggo-staging", "deploy/staging.yaml", "选择目录内其他 YAML 文件", "确认导入"} {
				if !tester.HasText(want) {
					t.Fatalf("missing %q in picker texts: %v", want, tester.Texts())
				}
			}
			for _, card := range []struct {
				label, name, path string
			}{
				{"devinggo-dev devingpanel.yaml", "devinggo-dev", "devingpanel.yaml"},
				{"devinggo-prod deploy/prod.yaml", "devinggo-prod", "deploy/prod.yaml"},
				{"devinggo-staging deploy/staging.yaml", "devinggo-staging", "deploy/staging.yaml"},
			} {
				cardRect, okCard := tester.Find(card.label)
				nameRect, okName := tester.Find(card.name)
				pathRect, okPath := tester.Find(card.path)
				if !okCard || !okName || !okPath {
					t.Fatalf("missing card geometry for %q: card=%v name=%v path=%v", card.label, okCard, okName, okPath)
				}
				if cardRect.H < 52 || cardRect.X < 0 || cardRect.X+cardRect.W > width+1 {
					t.Fatalf("card %q geometry invalid at width %.0f: %v", card.label, width, cardRect)
				}
				if nameRect.Y+nameRect.H > pathRect.Y+1 {
					t.Fatalf("card %q name overlaps path at width %.0f: name=%v path=%v", card.label, width, nameRect, pathRect)
				}
				if pathRect.Y+pathRect.H > cardRect.Y+cardRect.H-4 {
					t.Fatalf("card %q path clipped against bottom border at width %.0f: path=%v card=%v", card.label, width, pathRect, cardRect)
				}
			}
			pickRect, okPick := tester.Find("选择目录内其他 YAML 文件")
			if !okPick || pickRect.X < 0 || pickRect.X+pickRect.W > width+1 {
				t.Fatalf("manual picker button out of bounds at width %.0f: ok=%v rect=%v", width, okPick, pickRect)
			}
			// 点击已导入的禁用卡片不应改变当前选中项。
			_ = tester.Click("devinggo-dev devingpanel.yaml")
			tester.Frame()
			if picker.selected.Get() != "deploy/prod.yaml" {
				t.Fatalf("disabled imported card changed selection to %q", picker.selected.Get())
			}
			if err := tester.Click("devinggo-staging deploy/staging.yaml"); err != nil {
				t.Fatalf("select staging config: %v", err)
			}
			tester.Frame()
			if picker.selected.Get() != "deploy/staging.yaml" {
				t.Fatalf("expected staging selected, got %q", picker.selected.Get())
			}
			if dir := os.Getenv("PANEL_LAYOUT_CAPTURE"); dir != "" {
				for _, dark := range []bool{false, true} {
					name := fmt.Sprintf("config-picker-light-%.0f.png", width)
					if dark {
						name = fmt.Sprintf("config-picker-dark-%.0f.png", width)
					}
					capApp := New(t.Context())
					capApp.page.Set(projects)
					capApp.compact.Set(width < 768)
					capApp.dataStatus.Set("ready")
					capApp.theme.Set(desktopTheme(dark))
					capApp.projects.configPicker.Set(&projectConfigPicker{
						directory: `D:\code\devinggo`,
						configs: []projectconfig.DiscoveredConfig{
							{Path: "devingpanel.yaml", Name: "devinggo-dev", Mode: "docker"},
							{Path: "deploy/prod.yaml", Name: "devinggo-prod", Mode: "direct"},
							{Path: "deploy/staging.yaml", Name: "devinggo-staging", Mode: "mixed"},
						},
						imported: map[string]bool{"devingpanel.yaml": true},
						selected: ui.NewSignal("deploy/prod.yaml"),
						issue:    ui.NewSignal(""),
					})
					capTester := ui.NewTester(capApp.View, width, 800)
					capTester.Frame()
					capTester.Advance(250 * time.Millisecond)
					f, err := os.Create(filepath.Join(dir, name))
					if err != nil {
						capTester.Close()
						t.Fatal(err)
					}
					err = png.Encode(f, capTester.Image())
					f.Close()
					capTester.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
				// Capture user's exact scenario: two configs with identical project name "devinggo".
				if width == 1200 {
					capApp := New(t.Context())
					capApp.page.Set(projects)
					capApp.dataStatus.Set("ready")
					capApp.theme.Set(desktopTheme(false))
					capApp.projects.configPicker.Set(&projectConfigPicker{
						directory: `D:\code\devinggo`,
						configs: []projectconfig.DiscoveredConfig{
							{Path: "devingpanel.docker.yaml", Name: "devinggo", Mode: "docker"},
							{Path: "devingpanel.direct.yaml", Name: "devinggo", Mode: "direct"},
						},
						imported: map[string]bool{},
						selected: ui.NewSignal("devingpanel.direct.yaml"),
						issue:    ui.NewSignal(""),
					})
					capTester := ui.NewTester(capApp.View, width, 800)
					capTester.Frame()
					capTester.Advance(250 * time.Millisecond)
					f, err := os.Create(filepath.Join(dir, "config-picker-same-name-light-1200.png"))
					if err != nil {
						capTester.Close()
						t.Fatal(err)
					}
					err = png.Encode(f, capTester.Image())
					f.Close()
					capTester.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
	t.Run("empty", func(t *testing.T) {
		app := New(t.Context())
		app.dataStatus.Set("ready")
		app.projects.configPicker.Set(&projectConfigPicker{
			directory: `D:\code\empty-repo`,
			selected:  ui.NewSignal(""),
			issue:     ui.NewSignal(""),
		})
		tester := ui.NewTester(app.projectConfigPickerDialog, 390, 800)
		defer tester.Close()
		tester.Frame()
		for _, want := range []string{"未自动发现有效的 devingPanel 配置文件，请手动选择目录内的 YAML 文件。", "选择目录内其他 YAML 文件", "确认导入"} {
			if !tester.HasText(want) {
				t.Fatalf("missing %q in empty picker: %v", want, tester.Texts())
			}
		}
		if rect, ok := tester.Find("选择目录内其他 YAML 文件"); !ok || rect.X < 0 || rect.X+rect.W > 391 {
			t.Fatalf("manual picker button out of bounds in empty state: ok=%v rect=%v", ok, rect)
		}
	})
}

func TestMixedModeAddingComponentKeepsDockerBuildAndDeletingLastBuildSwitchesToDirect(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	app.startProjectDraft("demo", "deploy/mixed.yaml", "mixed")
	editor := app.projects.editor.Get()
	if editor == nil {
		t.Fatal("editor not initialized")
	}
	editor.tab.Set("build")

	tester := ui.NewTester(func() {
		app.projectTabs(editor, app.compact.Get)
		app.projectBuildForm(editor)
	}, 1200, 1900)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("Go 程序"); err != nil {
		t.Fatalf("add Go component: %v", err)
	}
	tester.Frame()
	if len(editor.components.Get()) != 1 || len(editor.builds.Get()) != 1 || editor.releaseMode.Get() != "mixed" {
		t.Fatalf("expected mixed mode to keep Docker build: components=%d builds=%d mode=%q", len(editor.components.Get()), len(editor.builds.Get()), editor.releaseMode.Get())
	}
	if err := tester.Click("编辑 Docker Compose"); err != nil {
		t.Fatalf("expand Docker Compose card: %v", err)
	}
	tester.Frame()
	if err := tester.Click("删除构建"); err != nil {
		t.Fatalf("delete last build: %v", err)
	}
	tester.Frame()
	if len(editor.builds.Get()) != 0 || editor.releaseMode.Get() != "direct" {
		t.Fatalf("expected direct mode after deleting last build: builds=%d mode=%q", len(editor.builds.Get()), editor.releaseMode.Get())
	}
	if slices.Contains(tester.Texts(), "Compose") {
		t.Fatalf("Compose tab should be hidden after deleting last build: %v", tester.Texts())
	}
}

func TestDiscardOnNewDirectProjectPreservesDirectMode(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	app.startProjectDraft("direct-demo", "deploy/direct.yaml", "direct")
	editor := app.projects.editor.Get()
	if editor == nil {
		t.Fatal("editor not initialized")
	}
	editor.tab.Set("build")

	tester := ui.NewTester(func() {
		app.projectTabs(editor, app.compact.Get)
		app.projectBuildForm(editor)
		app.projectBuildActionsBar(editor)
	}, 1200, 1900)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("Go 程序"); err != nil {
		t.Fatalf("add Go component: %v", err)
	}
	tester.Frame()
	if err := tester.Click("放弃修改"); err != nil {
		t.Fatalf("discard changes: %v", err)
	}
	tester.Frame()
	if editor.releaseMode.Get() != "direct" || len(editor.components.Get()) != 0 {
		t.Fatalf("discard flipped new direct project mode: mode=%q components=%d", editor.releaseMode.Get(), len(editor.components.Get()))
	}
	if slices.Contains(tester.Texts(), "Compose") {
		t.Fatalf("Compose tab should remain hidden after discard: %v", tester.Texts())
	}
}

func TestAddTargetsByGroupAndHostPickerGroupFilter(t *testing.T) {
	app := New(t.Context())
	app.hosts.groups.Set([]string{"测试", "生产"})
	var hosts []localstate.Host
	for i := 1; i <= 10; i++ {
		group := "测试"
		if i > 5 {
			group = "生产"
		}
		hosts = append(hosts, localstate.Host{ID: int64(i), Name: fmt.Sprintf("node-%d", i), Group: group})
	}
	app.hosts.entries.Set(hosts)

	// 1. hostPicker 大列表应提供按分组筛选，并能仅选中目标分组。
	selected := ui.NewSignalFunc([]int64(nil), slices.Equal)
	tester := ui.NewTester(func() {
		app.hostPicker(hosts, selected.Get, selected.Set, func() bool { return false })
	}, 900, 600)
	defer tester.Close()
	tester.Frame()
	if !tester.HasText("已选 0/10 台") {
		t.Fatalf("missing count: %v", tester.Texts())
	}
	if _, ok := tester.Find("按分组筛选"); !ok {
		t.Fatalf("missing group filter in hostPicker: %v", tester.Texts())
	}

	// 2. addAllGroupTargetsButton 只添加当前单分组内的未绑定主机。
	editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir(), HostGroup: "测试"}, projectconfig.Manifest{Name: "demo"}, nil, []int64{1, 2})
	targetTester := ui.NewTester(func() {
		app.addAllGroupTargetsButton(editor, unboundHostsInGroup(hosts, editor.targetDraft.Get(), "测试"))
	}, 600, 300)
	defer targetTester.Close()
	targetTester.Frame()
	if !targetTester.HasText("添加本组全部主机 (3)") {
		t.Fatalf("missing add all in group button: %v", targetTester.Texts())
	}
	if err := targetTester.Click("添加本组全部主机 (3)"); err != nil {
		t.Fatal(err)
	}
	if got := editor.targetDraft.Get(); !slices.Equal(got, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("expected only test group hosts bound, got %v", got)
	}
	// 3. 混合分组检测应阻止保存并提示用户。
	editor.targetDraft.Set([]int64{1, 6})
	if _, mixed := editorTargetGroup(editor, hosts); !mixed {
		t.Fatal("expected mixed group conflict to be detected")
	}
}

func TestSwitchModeAutoLoadsFixedConfigFile(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  web:\n    image: demo/web\n"), 0644); err != nil {
		t.Fatal(err)
	}
	dockerManifest := projectconfig.Manifest{
		Version: 1, Name: "demo-docker", Tag: "{timestamp}",
		Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "demo/web", Platform: "auto"}},
		Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
	}
	directManifest := projectconfig.Manifest{
		Version: 1, Name: "demo-direct", Tag: "{timestamp}",
		Components: []projectconfig.Component{{
			Name: "api", Kind: "go", Workdir: ".", Command: "go build -o dist/api .",
			Output: "dist/api", Directory: "/opt/apps/demo/api", Unit: "demo-api", User: "nobody",
		}},
	}
	dockerBytes, err := projectconfig.SaveFile(dir, projectconfig.DockerFilename, nil, dockerManifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projectconfig.SaveFile(dir, projectconfig.DirectFilename, nil, directManifest); err != nil {
		t.Fatal(err)
	}
	app := New(ctx)
	editor := makeProjectEditor(localstate.Project{ID: 1, Directory: dir, ConfigFile: projectconfig.DockerFilename}, dockerManifest, dockerBytes, nil)
	app.projects.editor.Set(editor)
	targetFile, exists := projectconfig.ResolveModeConfigFile(dir, "", "direct")
	if !exists || targetFile != projectconfig.DirectFilename {
		t.Fatalf("expected direct file to resolve: %q, %v", targetFile, exists)
	}
	loaded, _, err := projectconfig.LoadFile(dir, targetFile)
	if err != nil || loaded.Name != "demo-direct" || len(loaded.Components) != 1 {
		t.Fatalf("unexpected loaded direct manifest: %+v, %v", loaded, err)
	}
	// 原 Docker 配置文件仍完好保留。
	dockerLoaded, _, err := projectconfig.LoadFile(dir, projectconfig.DockerFilename)
	if err != nil || dockerLoaded.Name != "demo-docker" || len(dockerLoaded.Builds) != 1 {
		t.Fatalf("docker config file was altered: %+v, %v", dockerLoaded, err)
	}
}

func TestSidebarGroupsMultipleEnvsIntoSingleProjectRow(t *testing.T) {
	app := New(t.Context())
	app.dataStatus.Set("ready")
	app.hosts.groups.Set([]string{"测试", "生产"})
	dir := t.TempDir()
	app.projects.entries.Set([]projectSummary{
		{Project: localstate.Project{ID: 1, Directory: dir, HostGroup: "测试", ConfigFile: ".devingpanel/test/devingpanel.docker.yaml"}, name: "demo"},
		{Project: localstate.Project{ID: 2, Directory: dir, HostGroup: "生产", ConfigFile: ".devingpanel/prod/devingpanel.direct.yaml"}, name: "demo"},
	})
	q := ui.NewSignal("")
	tester := ui.NewTester(func() { app.projectResources(projects, q) }, 300, 400)
	defer tester.Close()
	tester.Frame()
	if !tester.HasText("2 个环境 · 0 台主机") {
		t.Fatalf("expected grouped single row summary: %v", tester.Texts())
	}
}

func TestMCPSnapshotIsolatesMultiConfigProjects(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  web:\n    image: demo/web\n"), 0644); err != nil {
		t.Fatal(err)
	}
	testManifest := projectconfig.Manifest{
		Version: 1,
		Name:    "demo-test",
		Tag:     "{timestamp}",
		Components: []projectconfig.Component{{
			Name:      "api",
			Kind:      "go",
			Workdir:   ".",
			Command:   "go build -o dist/api .",
			Output:    "dist/api",
			Directory: "/opt/apps/demo-test/api",
			Unit:      "demo-test-api",
			User:      "nobody",
		}},
	}
	prodManifest := projectconfig.Manifest{
		Version: 1,
		Name:    "demo-prod",
		Tag:     "{timestamp}",
		Builds:  []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "demo/web", Platform: "auto"}},
		Deploy:  projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
	}
	if _, err := projectconfig.SaveFile(dir, "devingpanel.test.yaml", nil, testManifest); err != nil {
		t.Fatal(err)
	}
	if _, err := projectconfig.SaveFile(dir, "deploy/prod.yaml", nil, prodManifest); err != nil {
		t.Fatal(err)
	}
	pTest, err := store.ImportProjectEnv(ctx, dir, "test", "devingpanel.test.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pProd, err := store.ImportProjectEnv(ctx, dir, "prod", "deploy/prod.yaml")
	if err != nil {
		t.Fatal(err)
	}
	hTest, err := store.AddHost(ctx, localstate.Host{Name: "vps-test", Group: "test", Fingerprint: "SHA256:fixture1", Endpoint: hostcheck.Endpoint{Address: "192.0.2.1", Port: 22, User: "root"}})
	if err != nil {
		t.Fatal(err)
	}
	hProd, err := store.AddHost(ctx, localstate.Host{Name: "vps-prod", Group: "prod", Fingerprint: "SHA256:fixture2", Endpoint: hostcheck.Endpoint{Address: "192.0.2.2", Port: 22, User: "root"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProjectTargets(ctx, pTest.ID, []int64{hTest.ID}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProjectTargets(ctx, pProd.ID, []int64{hProd.ID}); err != nil {
		t.Fatal(err)
	}

	snapTest, err := readMCPSnapshot(ctx, store, mcpTarget{ProjectID: pTest.ID, HostID: hTest.ID})
	if err != nil {
		t.Fatalf("test snapshot failed: %v", err)
	}
	snapProd, err := readMCPSnapshot(ctx, store, mcpTarget{ProjectID: pProd.ID, HostID: hProd.ID})
	if err != nil {
		t.Fatalf("prod snapshot failed: %v", err)
	}
	if snapTest.manifest.Name != "demo-test" || snapProd.manifest.Name != "demo-prod" {
		t.Fatalf("snapshots mixed configs: %q vs %q", snapTest.manifest.Name, snapProd.manifest.Name)
	}
	if snapTest.digest == snapProd.digest || strings.TrimSpace(snapTest.digest) == "" {
		t.Fatalf("expected distinct non-empty digests: %q vs %q", snapTest.digest, snapProd.digest)
	}
}

func TestProjectHeaderHasNoEnvDropdownAndCleanLayout(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			app.hosts.groups.Set([]string{"测试", "生产"})
			dir := t.TempDir()
			manifest := projectconfig.Manifest{
				Version: 1,
				Name:    "devinggo",
				Tag:     "{timestamp}",
				Builds:  []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "devinggo/web", Platform: "auto"}},
				Deploy:  projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
			}
			recDefault := localstate.Project{ID: 1, Directory: dir, HostGroup: "", ConfigFile: "devingpanel.yaml"}
			recTest := localstate.Project{ID: 2, Directory: dir, HostGroup: "测试", ConfigFile: "devingpanel.yaml"}
			editor := makeProjectEditor(recDefault, manifest, []byte("ok"), nil)
			editor.envRecords.Set(map[string]localstate.Project{"": recDefault, "测试": recTest})
			editor.envTargetMap.Set(map[string][]int64{"测试": {10}})
			app.projects.editor.Set(editor)

			tester := ui.NewTester(func() { app.projectHeader(editor) }, width, 240)
			defer tester.Close()
			tester.Frame()

			if tester.HasText("环境（目标主机组）") || tester.HasText("未设环境代号") {
				t.Fatalf("header should not contain environment dropdown: %v", tester.Texts())
			}
			if !tester.HasText("就绪") {
				t.Fatalf("header should show Ready when another env has bound targets: %v", tester.Texts())
			}
			pathText := dir + " · devingpanel.yaml"
			pathRect, okPath := tester.Find(pathText)
			releaseRect, okRelease := tester.Find("发布")
			if !okPath || !okRelease {
				t.Fatalf("missing header elements path=%v release=%v texts=%v", okPath, okRelease, tester.Texts())
			}
			if pathRect.X+pathRect.W > releaseRect.X+1 && pathRect.Y < releaseRect.Y+releaseRect.H && releaseRect.Y < pathRect.Y+pathRect.H {
				t.Fatalf("header path overlaps release button at width %.0f: path=%v release=%v", width, pathRect, releaseRect)
			}
		})
	}
}

func TestTargetsAndEnvironmentSwitchEnvGroupsWithoutResettingProject(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			app.hosts.groups.Set([]string{"测试", "生产"})
			hosts := []localstate.Host{
				{ID: 1, Name: "test-1", Group: "测试", Endpoint: hostcheck.Endpoint{Address: "192.0.2.1", Port: 22, User: "root"}},
				{ID: 2, Name: "prod-1", Group: "生产", Endpoint: hostcheck.Endpoint{Address: "192.0.2.2", Port: 22, User: "root"}},
			}
			app.hosts.entries.Set(hosts)
			dir := t.TempDir()
			manifest := projectconfig.Manifest{Version: 1, Name: "demo", Tag: "{timestamp}"}
			recTest := localstate.Project{ID: 1, Directory: dir, HostGroup: "测试", ConfigFile: "devingpanel.yaml"}
			editor := makeProjectEditor(recTest, manifest, []byte("ok"), []int64{1})
			editor.enabledGroups.Set([]string{"测试", "生产"})
			editor.environment.records.Set([]localstate.EnvironmentVariable{{Name: "API_ENV", Value: "test"}})
			app.projects.editor.Set(editor)

			tester := ui.NewTester(func() {
				app.confirmationDialog()
				app.projectGroupPickerDialog()
				app.projectEnvDialog()
				app.projectGeneral(editor)
			}, width, 1100)
			defer tester.Close()
			tester.Frame()

			for _, label := range []string{"编辑 测试", "编辑 生产"} {
				rect, ok := tester.Find(label)
				if !ok || rect.X < 0 || rect.X+rect.W > width+1 {
					t.Fatalf("group edit button %q out of bounds at width %.0f: ok=%v rect=%v", label, width, ok, rect)
				}
			}
			// 点击测试分组的「编辑」按钮弹出部署环境对话框。
			if err := tester.Click("编辑 测试"); err != nil {
				t.Fatalf("open test env dialog: %v", err)
			}
			tester.Frame()
			if !tester.HasText("部署环境 · 测试") || !tester.HasText("API_ENV") {
				t.Fatalf("expected test env dialog with API_ENV: %v", tester.Texts())
			}
			if tester.HasText("配置范围") || tester.HasText("项目通用") {
				t.Fatalf("Scope dropdown should be removed: %v", tester.Texts())
			}
			if tester.HasText("本组主机") || tester.HasText("添加目标") || tester.HasText("保存本机绑定") {
				t.Fatalf("host list and manual target selection should be removed from deploy env dialog: %v", tester.Texts())
			}
			if err := tester.Click("关闭"); err != nil {
				t.Fatalf("close test env dialog: %v", err)
			}
			tester.Frame()
			if app.projects.envDialog.Get() != "" {
				t.Fatalf("expected env dialog closed, got %q", app.projects.envDialog.Get())
			}

			// 切到生产分组时，应保留原项目 ID 和目录，并隔离变量列表。
			if err := tester.Click("编辑 生产"); err != nil {
				t.Fatalf("open prod env dialog: %v", err)
			}
			tester.Frame()
			if !tester.HasText("部署环境 · 生产") {
				t.Fatalf("expected prod env dialog: %v", tester.Texts())
			}
			if editor.record.ID != 1 || editor.record.Directory != dir {
				t.Fatalf("opening prod env reset project record: %+v", editor.record)
			}
			if editor.currentEnvGroup() != "生产" || len(editor.environment.records.Get()) != 0 {
				t.Fatalf("env state not isolated: group=%q vars=%v", editor.currentEnvGroup(), editor.environment.records.Get())
			}

			// 修改变量后关闭弹窗，应先弹窗确认。
			editor.environment.expanded.Set(true)
			editor.environment.name.Set("PROD_ONLY")
			tester.Frame()
			if err := tester.Click("关闭"); err != nil {
				t.Fatalf("click close with dirty var: %v", err)
			}
			tester.Frame()
			if !tester.HasText("关闭部署环境？") {
				t.Fatalf("expected confirmation dialog when closing dirty env dialog: %v", tester.Texts())
			}
			if err := tester.Click("放弃并关闭"); err != nil {
				t.Fatalf("confirm close dirty env dialog: %v", err)
			}
			tester.Frame()
			if app.projects.envDialog.Get() != "" || editor.environment.dirty() {
				t.Fatalf("expected env dialog closed and draft cleared: dialog=%q dirty=%v", app.projects.envDialog.Get(), editor.environment.dirty())
			}
		})
	}
}

func TestReleasePageShowsEnvironmentSelector(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services:\n  web:\n    image: demo/web\n"), 0644); err != nil {
		t.Fatal(err)
	}
	manifest := projectconfig.Manifest{
		Version: 1,
		Name:    "demo",
		Tag:     "{timestamp}",
		Builds:  []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "demo/web", Platform: "auto"}},
		Deploy:  projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
	}
	if _, err := projectconfig.SaveFile(dir, projectconfig.Filename, nil, manifest); err != nil {
		t.Fatal(err)
	}

	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			app.hosts.groups.Set([]string{"测试", "生产"})
			testEnv := projectSummary{Project: localstate.Project{ID: 1, Directory: dir, HostGroup: "测试", ConfigFile: projectconfig.Filename}, name: "demo"}
			app.projects.entries.Set([]projectSummary{testEnv})
			app.release.project.Set(testEnv)

			tester := ui.NewTester(app.releaseProjects, width, 900)
			defer tester.Close()
			tester.Frame()
			if !tester.HasText("主机分组") || !tester.HasText("测试") {
				t.Fatalf("single env release page should show host group selector: %v", tester.Texts())
			}
			if !tester.HasText("可在「项目 → 基本信息」添加更多主机分组") {
				t.Fatalf("missing hint for adding more host groups: %v", tester.Texts())
			}

			prodEnv := projectSummary{Project: localstate.Project{ID: 2, Directory: dir, HostGroup: "生产", ConfigFile: projectconfig.Filename}, name: "demo"}
			app.projects.entries.Set([]projectSummary{testEnv, prodEnv})
			tester.Frame()
			for _, label := range []string{"测试", "生产"} {
				rect, ok := tester.Find(label)
				if !ok || rect.X < 0 || rect.X+rect.W > width+1 {
					t.Fatalf("release env button %q out of bounds at width %.0f: ok=%v rect=%v", label, width, ok, rect)
				}
			}
			if err := tester.Click("生产"); err != nil {
				t.Fatalf("click prod env on release page: %v", err)
			}
			tester.Frame()
			if app.release.project.Get().ID != prodEnv.ID {
				t.Fatalf("expected release project switched to prod (%d), got %d", prodEnv.ID, app.release.project.Get().ID)
			}

			// 超过 8 个分组时，发布页应自动切换为下拉框且不溢出窗口。
			var manyEnvs []projectSummary
			var manyGroups []string
			for i := 1; i <= 9; i++ {
				g := fmt.Sprintf("环境-%d", i)
				manyGroups = append(manyGroups, g)
				manyEnvs = append(manyEnvs, projectSummary{Project: localstate.Project{ID: int64(i), Directory: dir, HostGroup: g, ConfigFile: projectconfig.Filename}, name: "demo"})
			}
			app.hosts.groups.Set(manyGroups)
			app.projects.entries.Set(manyEnvs)
			app.release.project.Set(manyEnvs[0])
			tester.Frame()
			if rect, ok := tester.Find("主机分组"); !ok || rect.X < 0 || rect.X+rect.W > width+1 {
				t.Fatalf("release host group dropdown missing or out of bounds at width %.0f: ok=%v rect=%v texts=%v", width, ok, rect, tester.Texts())
			}
			if tester.HasText("环境-9") {
				t.Fatalf("release page should collapse >8 groups into dropdown instead of pill buttons: %v", tester.Texts())
			}
		})
	}
}

func TestProjectGroupPickerAndChecklistNavigation(t *testing.T) {
	// 1. 项目不再包含「默认（未分组）」，即使存在未分组主机或历史空分组记录。
	t.Run("ExcludesDefaultUngroupedGroup", func(t *testing.T) {
		app := New(t.Context())
		app.page.Set(projects)
		app.dataStatus.Set("ready")
		app.hosts.groups.Set([]string{"测试", "线上"})
		app.hosts.entries.Set([]localstate.Host{
			{ID: 1, Name: "test-1", Group: "测试"},
			{ID: 2, Name: "prod-1", Group: "线上"},
			{ID: 3, Name: "ungrouped-1", Group: ""},
		})
		editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir(), HostGroup: "线上"}, projectconfig.Manifest{Version: 1, Name: "demo"}, []byte("ok"), []int64{2})
		editor.enabledGroups.Set([]string{"线上"})
		app.projects.editor.Set(editor)

		tester := ui.NewTester(app.View, 1200, 900)
		defer tester.Close()
		tester.Frame()
		if tester.HasText("默认（未分组）") {
			t.Fatalf("general/checklist should exclude default ungrouped group: %v", tester.Texts())
		}
		if err := tester.Click("添加主机分组"); err != nil {
			t.Fatalf("open group picker: %v", err)
		}
		tester.Frame()
		if tester.HasText("默认（未分组）") {
			t.Fatalf("group picker should exclude default ungrouped group: %v", tester.Texts())
		}
		for _, want := range []string{"搜索主机分组", "测试", "线上", "确认 (1)"} {
			if !tester.HasText(want) {
				t.Fatalf("missing %q in group picker: %v", want, tester.Texts())
			}
		}
	})

	// 2. 分组超过 6 个时提供搜索、计数和批量操作，并支持右侧清单跳转。
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.page.Set(projects)
			app.dataStatus.Set("ready")
			groups := []string{"测试", "预发", "线上", "北京", "上海", "杭州", "深圳"}
			app.hosts.groups.Set(groups)
			var hosts []localstate.Host
			for i, g := range groups {
				hosts = append(hosts, localstate.Host{ID: int64(i + 1), Name: fmt.Sprintf("node-%d", i+1), Group: g})
			}
			app.hosts.entries.Set(hosts)
			dir := t.TempDir()
			manifest := projectconfig.Manifest{Version: 1, Name: "demo", Tag: "{timestamp}"}
			editor := makeProjectEditor(localstate.Project{ID: 1, Directory: dir, HostGroup: "测试"}, manifest, []byte("ok"), []int64{1})
			editor.enabledGroups.Set([]string{"测试"})
			app.projects.editor.Set(editor)

			tester := ui.NewTester(app.View, width, 900)
			defer tester.Close()
			tester.Frame()

			if err := tester.Click("添加主机分组"); err != nil {
				t.Fatalf("open group picker: %v", err)
			}
			tester.Frame()
			for _, want := range []string{"选择主机分组", "搜索主机分组", "已选 1 / 7", "只看已选", "全选匹配", "取消匹配"} {
				if !tester.HasText(want) {
					t.Fatalf("missing %q when >6 groups: %v", want, tester.Texts())
				}
			}
			if err := tester.Click("搜索主机分组"); err != nil {
				t.Fatalf("focus group search: %v", err)
			}
			tester.Type("北京")
			tester.Frame()
			if !tester.HasText("北京") || tester.HasText("深圳") {
				t.Fatalf("group picker search did not filter reactively: %v", tester.Texts())
			}
			if err := tester.Click("全选匹配"); err != nil {
				t.Fatalf("select matches: %v", err)
			}
			tester.Frame()
			if !tester.HasText("已选 2 / 7") {
				t.Fatalf("expected 2 / 7 selected after 全选匹配: %v", tester.Texts())
			}
			if err := tester.Click("取消匹配"); err != nil {
				t.Fatalf("clear matches: %v", err)
			}
			tester.Frame()
			if !tester.HasText("已选 1 / 7") {
				t.Fatalf("expected 1 / 7 selected after 取消匹配: %v", tester.Texts())
			}
			if err := tester.Click("确认 (1)"); err != nil {
				t.Fatalf("confirm group picker: %v", err)
			}
			tester.Frame()
			if !slices.Equal(editor.envTargetMap.Get()["测试"], []int64{1}) {
				t.Fatalf("confirming group picker should auto-bind all hosts in group: %v", editor.envTargetMap.Get())
			}
			// 右侧清单点击构建配置应直接跳转，且宽屏下清单项不越界。
			if width >= 1200 {
				if err := tester.Click("构建配置 待配置构建内容"); err != nil || editor.tab.Get() != "build" {
					t.Fatalf("checklist click did not jump to build: err=%v tab=%q", err, editor.tab.Get())
				}
			}
		})
	}
}

func TestBuildCommandTextAreaDoesNotOverlapAdjacentFields(t *testing.T) {
	longCmd := `(if not exist hack\config.yaml copy /y hack\config.docker.yaml hack\config.yaml) && set "GOOS=" && set "GOARCH=" && make build && powershell -NoProfile -Command "$v=(git describe --tags --always --match='v*'); New-Item -ItemType directory -Force dist | Out-Null; Copy-Item -Force bin/$v/linux_amd64/devinggo dist/devinggo"`
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			comp := projectconfig.Component{
				Name: "devinggo", Kind: "go", Workdir: ".", Command: longCmd,
				Output: "dist/devinggo", Directory: "/opt/apps/devinggo/devinggo",
				Unit: "devinggo", User: "nobody", Args: "--gf.gmod=product", Timeout: "60",
			}
			editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir(), HostGroup: "线上"}, projectconfig.Manifest{
				Version: 1, Name: "devinggo", Tag: "{timestamp}", Components: []projectconfig.Component{comp},
			}, []byte("ok"), nil)
			editor.components.Get()[0].expanded.Set(true)
			editor.tab.Set("build")
			app.projects.editor.Set(editor)

			tester := ui.NewTester(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					app.projectBuildForm(editor)
				})
			}, width, 1200)
			defer tester.Close()
			tester.Frame()

			var labelRect, areaRect, hintRect, nextLabelRect ui.Rect
			var hasLabel, hasArea, hasHint, hasNext bool
			for _, info := range tester.AccessAll() {
				switch info.Name {
				case "本机构建命令":
					if info.Bounds.H >= 90 {
						areaRect, hasArea = info.Bounds, true
					} else if !hasLabel {
						labelRect, hasLabel = info.Bounds, true
					}
				case "长命令自动折行显示；多步命令请用 && 连接（不含换行符）。":
					hintRect, hasHint = info.Bounds, true
				case "产物路径（相对于工作目录）":
					if !hasNext {
						nextLabelRect, hasNext = info.Bounds, true
					}
				}
			}
			if !hasLabel || !hasArea || !hasHint || !hasNext {
				t.Fatalf("missing elements label=%v area=%v hint=%v next=%v", hasLabel, hasArea, hasHint, hasNext)
			}
			if labelRect.Y+labelRect.H > areaRect.Y+1 {
				t.Fatalf("command label overlaps TextArea at width %.0f: label=%v area=%v", width, labelRect, areaRect)
			}
			if areaRect.H < 90 {
				t.Fatalf("TextArea too short at width %.0f: %v", width, areaRect)
			}
			if areaRect.Y+areaRect.H > hintRect.Y+1 {
				t.Fatalf("TextArea overlaps hint at width %.0f: area=%v hint=%v", width, areaRect, hintRect)
			}
			if hintRect.Y+hintRect.H > nextLabelRect.Y+1 {
				t.Fatalf("hint overlaps next field label at width %.0f: hint=%v next=%v", width, hintRect, nextLabelRect)
			}
			if dir := os.Getenv("PANEL_LAYOUT_CAPTURE"); dir != "" {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("component-command-%.0f.png", width)))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tester.Image()); err != nil {
					f.Close()
					t.Fatal(err)
				}
				f.Close()
			}
		})
	}
}

func TestStreamingBuildWriterStreamsAndRedacts(t *testing.T) {
	var emitted []string
	writer := newStreamingBuildWriter(nil, func(chunk string) {
		emitted = append(emitted, chunk)
	})
	_, _ = writer.Write([]byte("step 1\n"))
	if len(emitted) != 1 || !strings.Contains(emitted[0], "step 1") {
		t.Fatalf("expected immediate first line emission, got %v", emitted)
	}
	_, _ = writer.Write([]byte("TOKEN=super-secret-value\n"))
	if len(emitted) != 2 || strings.Contains(emitted[1], "super-secret-value") || !strings.Contains(emitted[1], "[redacted]") {
		t.Fatalf("expected redacted second line, got %v", emitted)
	}
	_, _ = writer.Write([]byte("trailing-no-newline"))
	if len(emitted) != 2 {
		t.Fatalf("expected trailing line buffered until Flush, got %v", emitted)
	}
	writer.Flush()
	if len(emitted) != 3 || !strings.Contains(emitted[2], "trailing-no-newline") {
		t.Fatalf("expected trailing line flushed, got %v", emitted)
	}
}

func TestComponentTestBuildLogPanel(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			row := componentInputs([]projectconfig.Component{{
				Name: "devinggo", Kind: "go", Workdir: ".", Command: "make build",
				Output: "dist/devinggo", Directory: "/opt/apps/devinggo/devinggo",
				Unit: "devinggo", User: "nobody", Timeout: "60",
			}})[0]
			dir := t.TempDir()

			tester := ui.NewTester(func() {
				app.componentTestControls(dir, row)
				app.componentTestLogDialog()
			}, width, 700)
			defer tester.Close()
			tester.Frame()

			if !tester.HasText("测试构建") {
				t.Fatalf("expected visible 测试构建 button label: %v", tester.Texts())
			}
			// 卡片内只显示简短状态与「查看日志」，不直接内联铺开日志正文。
			row.testStatus.Set("running")
			row.testSummary.Set("正在测试构建…")
			row.testLog.Set("$ make build\nbuilding ui...\n")
			tester.Frame()
			if tester.HasText("building ui...") {
				t.Fatalf("raw log should not be rendered inline in card: %v", tester.Texts())
			}
			if err := tester.Click("查看日志"); err != nil {
				t.Fatalf("open test log dialog: %v", err)
			}
			tester.Frame()
			for _, want := range []string{"测试构建日志 · devinggo", "正在测试构建…", "终止", "building ui..."} {
				if !tester.HasText(want) {
					t.Fatalf("missing %q in running log dialog: %v", want, tester.Texts())
				}
			}
			// 失败态应显示复制日志、清空和关闭按钮，点击清空后清空并关闭弹窗。
			row.testStatus.Set("error")
			row.testSummary.Set("测试构建失败 · exit 1")
			tester.Frame()
			for _, want := range []string{"测试构建失败 · exit 1", "复制日志", "清空", "关闭"} {
				if rect, ok := tester.Find(want); !ok || rect.X < 0 || rect.X+rect.W > width+1 {
					t.Fatalf("control %q missing or out of bounds at width %.0f: ok=%v rect=%v", want, width, ok, rect)
				}
			}
			if err := tester.Click("清空"); err != nil {
				t.Fatalf("click clear log: %v", err)
			}
			tester.Frame()
			if app.projects.testLogDialog.Get() != nil || tester.HasText("building ui...") || tester.HasText("测试构建失败") {
				t.Fatalf("expected log dialog closed and cleared: %v", tester.Texts())
			}
		})
	}
}

func TestDockerBuildCardCollapseAndExpand(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")

			// 纯 Docker Compose 模式：构建与 Compose 文件直接展开显示，不出现编辑/收起按钮。
			dockerManifest := projectconfig.Manifest{
				Version: 1,
				Name:    "devinggo",
				Tag:     "{timestamp}",
				Builds:  []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "devinggo/web", Platform: "auto"}},
				Deploy:  projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
			}
			dockerEditor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir(), ConfigFile: projectconfig.DockerFilename}, dockerManifest, []byte("ok"), nil)
			dockerEditor.tab.Set("build")
			app.projects.editor.Set(dockerEditor)

			dockerTester := ui.NewTester(func() { app.projectBuildForm(dockerEditor) }, width, 1200)
			dockerTester.Frame()
			if !dockerTester.HasText("Dockerfile") || !dockerTester.HasText("Build args") || !dockerTester.HasText("Compose 文件") {
				t.Fatalf("docker mode should show builds and compose directly: %v", dockerTester.Texts())
			}
			if dockerTester.HasText("编辑") || dockerTester.HasText("收起") {
				t.Fatalf("docker mode must not show collapse/edit toggle: %v", dockerTester.Texts())
			}
			dockerTester.Close()

			// 混合发布模式：Docker Compose（构建 + Compose 文件）合并为一张可排序、可折叠卡片，放进组件列表。
			mixedManifest := projectconfig.Manifest{
				Version:     1,
				Name:        "devinggo",
				Tag:         "{timestamp}",
				DockerIndex: 0,
				Builds:      []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "devinggo/web", Platform: "auto"}},
				Deploy:      projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
				Components:  []projectconfig.Component{sampleComponent("go")},
			}
			mixedEditor := makeProjectEditor(localstate.Project{ID: 2, Directory: t.TempDir(), ConfigFile: projectconfig.MixedFilename}, mixedManifest, []byte("ok"), nil)
			mixedEditor.tab.Set("build")
			mixedEditor.releaseMode.Set("mixed")
			app.projects.editor.Set(mixedEditor)

			mixedTester := ui.NewTester(func() { app.projectBuildForm(mixedEditor) }, width, 1200)
			defer mixedTester.Close()
			mixedTester.Frame()

			if !mixedTester.HasText("1 · Docker Compose · 1 个服务 · 1 个文件") || !mixedTester.HasText("2 · go / go") {
				t.Fatalf("expected unified ordered Docker Compose card in mixed mode: %v", mixedTester.Texts())
			}
			if mixedTester.HasText("Dockerfile") || mixedTester.HasText("Build args") || mixedTester.HasText("Compose 文件") {
				t.Fatalf("expected mixed mode Docker Compose card collapsed by default: %v", mixedTester.Texts())
			}
			if err := mixedTester.Click("编辑 Docker Compose"); err != nil {
				t.Fatalf("expand mixed Docker Compose card: %v", err)
			}
			mixedTester.Frame()
			if !mixedTester.HasText("Dockerfile") || !mixedTester.HasText("Build args") || !mixedTester.HasText("Compose 文件") {
				t.Fatalf("expected both builds and Compose files inside expanded card: %v", mixedTester.Texts())
			}
			if err := mixedTester.Click("收起 Docker Compose"); err != nil {
				t.Fatalf("collapse mixed Docker Compose card: %v", err)
			}
			mixedTester.Frame()
			if mixedTester.HasText("Dockerfile") || mixedTester.HasText("Compose 文件") {
				t.Fatalf("expected mixed Docker Compose card collapsed again: %v", mixedTester.Texts())
			}
			if err := mixedTester.Click("推后部署 Compose"); err != nil {
				t.Fatalf("move Docker Compose card down: %v", err)
			}
			mixedTester.Frame()
			if !mixedTester.HasText("1 · go / go") || !mixedTester.HasText("2 · Docker Compose · 1 个服务 · 1 个文件") {
				t.Fatalf("expected Docker Compose moved to position 2: %v", mixedTester.Texts())
			}
			if err := mixedTester.Click("移除 Docker Compose"); err != nil {
				t.Fatalf("remove Docker Compose card: %v", err)
			}
			mixedTester.Frame()
			if len(mixedEditor.builds.Get()) != 0 || len(mixedEditor.compose.Get()) != 0 || mixedEditor.releaseMode.Get() != "direct" {
				t.Fatalf("expected direct mode after removing Docker Compose: builds=%d compose=%d mode=%q", len(mixedEditor.builds.Get()), len(mixedEditor.compose.Get()), mixedEditor.releaseMode.Get())
			}
			if mixedTester.HasText("Docker Compose ·") {
				t.Fatalf("expected Docker Compose card removed: %v", mixedTester.Texts())
			}
		})
	}
}

func TestComponentEnvHintDoesNotOverlapHealthLabel(t *testing.T) {
	const envHintText = "只填变量名（不填值），多个用空格分隔；改名写成「程序变量名=分组变量名」。实际值在「基本信息 → 主机分组 → 编辑」中配置，留空表示不注入。"
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			c := sampleComponent("custom")
			manifest := projectconfig.Manifest{
				Version:    1,
				Name:       "devinggo",
				Tag:        "{timestamp}",
				Components: []projectconfig.Component{c},
			}
			editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir(), ConfigFile: projectconfig.DirectFilename}, manifest, []byte("ok"), nil)
			editor.components.Get()[0].expanded.Set(true)
			editor.tab.Set("build")
			app.projects.editor.Set(editor)

			tester := ui.NewTester(func() {
				app.projectBuildForm(editor)
			}, width, 1600)
			defer tester.Close()
			tester.Frame()

			envHint, ok1 := tester.Find(envHintText)
			healthLabel, ok2 := tester.Find("健康检查（可选）")
			if !ok1 || !ok2 {
				t.Fatalf("missing labels: envHint=%v healthLabel=%v texts=%v", ok1, ok2, tester.Texts())
			}
			if envHint.X < 0 || envHint.X+envHint.W > width+1 {
				t.Fatalf("env hint out of horizontal bounds at width %.0f: %+v", width, envHint)
			}
			if envHint.Y+envHint.H > healthLabel.Y+1 {
				t.Fatalf("env hint overlaps health label at width %.0f: envHint=%+v healthLabel=%+v", width, envHint, healthLabel)
			}
		})
	}
}

func TestRemoveHostGroupWithVariablesConfirmationAndCleanup(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			ctx := t.Context()
			dir := t.TempDir()
			recOnline := localstate.Project{ID: 1, Directory: dir, HostGroup: "线上", ConfigFile: projectconfig.DirectFilename}
			recTest := localstate.Project{ID: 2, Directory: dir, HostGroup: "测试", ConfigFile: projectconfig.DirectFilename}

			app := New(ctx)
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			app.hosts.groups.Set([]string{"线上", "测试"})

			manifest := projectconfig.Manifest{Version: 1, Name: "devinggo", Tag: "{timestamp}"}
			editor := makeProjectEditor(recOnline, manifest, []byte("ok"), nil)
			editor.envRecords.Set(map[string]localstate.Project{"线上": recOnline, "测试": recTest})
			editor.envVarCountMap.Set(map[string]int{"线上": 1, "测试": 0})
			editor.enabledGroups.Set([]string{"线上", "测试"})
			editor.environment.records.Set([]localstate.EnvironmentVariable{{Name: "API_ENV", Value: "prod"}})
			app.projects.editor.Set(editor)
			app.projects.entries.Set([]projectSummary{{Project: recOnline, name: "devinggo", valid: true}, {Project: recTest, name: "devinggo", valid: true}})

			tester := ui.NewTester(func() {
				app.confirmationDialog()
				app.projectGeneral(editor)
			}, width, 1000)
			defer tester.Close()
			tester.Frame()

			// 两个分组都应显示移出按钮。
			for _, label := range []string{"移出项目 线上", "移出项目 测试"} {
				rect, ok := tester.Find(label)
				if !ok || rect.X < 0 || rect.X+rect.W > width+1 {
					t.Fatalf("missing or clipped %q at width %.0f: ok=%v rect=%+v", label, width, ok, rect)
				}
			}

			// 无变量的「测试」分组直接移出，不弹确认框。
			if err := tester.Click("移出项目 测试"); err != nil {
				t.Fatalf("click remove test group: %v", err)
			}
			tester.Frame()
			if tester.HasText("移出主机分组？") {
				t.Fatalf("empty group removal should not ask for confirmation: %v", tester.Texts())
			}
			if !slices.Equal(editor.enabledGroups.Get(), []string{"线上"}) {
				t.Fatalf("expected only 线上 remaining, got %v", editor.enabledGroups.Get())
			}

			// 有变量的「线上」分组应弹出确认框；取消后保留。
			if err := tester.Click("移出项目 线上"); err != nil {
				t.Fatalf("click remove online group: %v", err)
			}
			tester.Frame()
			if !tester.HasText("移出主机分组？") || !tester.HasText("该分组下的 1 个环境变量及对应凭据将一并删除，无法恢复。") {
				t.Fatalf("expected destructive confirmation with var count: %v", tester.Texts())
			}
			if err := tester.Click("取消"); err != nil {
				t.Fatalf("cancel remove online group: %v", err)
			}
			tester.Frame()
			if !slices.Equal(editor.enabledGroups.Get(), []string{"线上"}) {
				t.Fatalf("cancel should keep 线上: %v", editor.enabledGroups.Get())
			}

			// 再次点击并确认移出后，清空已启用分组。
			if err := tester.Click("移出项目 线上"); err != nil {
				t.Fatalf("click remove online group again: %v", err)
			}
			tester.Frame()
			if err := tester.Click("确认移出"); err != nil {
				t.Fatalf("confirm remove online group: %v", err)
			}
			tester.Frame()
			if len(editor.enabledGroups.Get()) != 0 || len(editor.environment.records.Get()) != 0 {
				t.Fatalf("expected no enabled groups or vars left, got groups=%v vars=%v", editor.enabledGroups.Get(), editor.environment.records.Get())
			}
		})
	}

	// 真实 SQLite 持久化验证：移除最后一个带变量的分组后删除记录及变量并保留空分组锚点。
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	dir := t.TempDir()
	recOnline, err := store.ImportProjectEnv(ctx, dir, "线上", projectconfig.DirectFilename)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveEnvironmentVariable(ctx, recOnline.ID, localstate.EnvironmentVariable{Name: "API_ENV", Value: "prod"}); err != nil {
		t.Fatal(err)
	}
	nextRecords, removedIDs, _, err := persistEnabledGroups(ctx, store, dir, projectconfig.DirectFilename, map[string]localstate.Project{"线上": recOnline}, map[string]string{}, map[string][]int64{}, nil, map[string]bool{}, "")
	if err != nil {
		t.Fatalf("persistEnabledGroups failed: %v", err)
	}
	if !slices.Equal(removedIDs, []int64{recOnline.ID}) {
		t.Fatalf("expected removedIDs=[%d], got %v", recOnline.ID, removedIDs)
	}
	vars, err := store.ProjectEnvironment(ctx, recOnline.ID)
	if err != nil || len(vars) != 0 {
		t.Fatalf("expected online vars deleted, got vars=%v err=%v", vars, err)
	}
	projectsNow, err := store.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projectsNow) != 1 || projectsNow[0].HostGroup != "" || nextRecords[""].ID != projectsNow[0].ID {
		t.Fatalf("expected single ungrouped anchor record, got projects=%+v nextRecords=%+v", projectsNow, nextRecords)
	}
}
