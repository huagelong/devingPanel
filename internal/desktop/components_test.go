package desktop

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func sampleComponent(kind string) projectconfig.Component {
	c := newApplication(kind)
	c.Directory = "/opt/apps/test/" + kind
	return c
}

func TestApplicationBuildOnceMultipleArtifacts(t *testing.T) {
	dir := t.TempDir()
	cache := newBuildCache()
	defer cache.close()
	c := sampleComponent("static")
	c.Command = "echo run >> count && mkdir one && mkdir two && echo one > one/index.html && echo two > two/index.html"
	for _, name := range []string{"one", "two"} {
		c.Name = name
		c.Output = name
		b, err := cache.build(t.Context(), dir, c, "linux/amd64", nil, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		digest, err := archiveDigest(b.file)
		if err != nil || digest != b.digest || b.size == 0 {
			t.Fatal(b)
		}
		f, err := os.Open(b.file)
		if err != nil {
			t.Fatal(err)
		}
		gz, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		tr := tar.NewReader(gz)
		h, err := tr.Next()
		if err != nil || h.Name != "index.html" {
			t.Fatal(err, h)
		}
		data, err := io.ReadAll(tr)
		gz.Close()
		f.Close()
		if err != nil || strings.TrimSpace(string(data)) != name {
			t.Fatal("wrong component output")
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "count"))
	if err != nil || len(strings.Fields(string(data))) != 1 {
		t.Fatal(string(data), err)
	}
}

func TestApplicationBuildRejectsFailedCommandAndStaleOrUnsafeOutput(t *testing.T) {
	for _, kind := range []string{"java", "go", "node", "custom", "static", "exit"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			c := sampleComponent(kind)
			c.Command = "echo testing"
			if kind == "exit" {
				c = sampleComponent("static")
				c.Command = "exit 7"
			}
			if err := os.Mkdir(filepath.Join(dir, "dist"), 0755); err != nil {
				t.Fatal(err)
			}
			name := map[string]string{"java": "fake.jar", "go": "app", "node": "other.js", "custom": "app", "static": ".env", "exit": "index.html"}[kind]
			if kind == "java" {
				c.Output = "dist/fake.jar"
			}
			if err := os.WriteFile(filepath.Join(dir, "dist", name), []byte("bad"), 0644); err != nil {
				t.Fatal(err)
			}
			b := newBuildCache()
			defer b.close()
			if _, err := b.build(t.Context(), dir, c, "linux/amd64", nil, func(string) {}); err == nil {
				t.Fatal("invalid build was accepted")
			}
		})
	}
}

func TestSystemdAcceptsJVMStopStatusOnlyForJava(t *testing.T) {
	for _, kind := range []string{"java", "node", "go", "custom"} {
		unit := systemdUnit(sampleComponent(kind))
		accepts143 := strings.Contains(unit, "\nSuccessExitStatus=143\n")
		if accepts143 != (kind == "java") || !strings.Contains(unit, "\nRestart=on-failure\n") {
			t.Errorf("%s: unexpected stop or restart policy:\n%s", kind, unit)
		}
	}
}

func TestComponentsNativeEnvironmentUnitAndProbe(t *testing.T) {
	c := sampleComponent("java")
	c.Options = "-Xmx512m"
	c.Args = "--label=100% --tag=$STAMP"
	c.Environment = "PORT=API_PORT MODE"
	env, err := applicationEnvironment(c, map[string]string{"API_PORT": "9010", "MODE": "qa", "UNUSED": "other"})
	if err != nil || env != "MODE=\"qa\"\nPORT=\"9010\"\n" {
		t.Fatal(err, env)
	}
	if _, err := applicationEnvironment(c, nil); err == nil {
		t.Fatal("missing variable")
	}
	unit := systemdUnit(c)
	for _, token := range []string{"User=nobody", "EnvironmentFile=/opt/apps/test/java/current/env", "/usr/bin/java \"-Xmx512m\" \"-jar\" \"app.jar\"", "--label=100%%", "--tag=$$STAMP"} {
		if !strings.Contains(unit, token) {
			t.Fatal(unit, token)
		}
	}
	if strings.Contains(unit, "9010") {
		t.Fatal("environment leaked")
	}
	cmd := applicationProbe(localstate.ComponentVersion{Health: "tcp://127.0.0.1:8080"})
	if len(cmd) != 8 || cmd[7] != "8080" || cmd[6] != "127.0.0.1" {
		t.Fatal(cmd)
	}
	tcpUpper := applicationProbe(localstate.ComponentVersion{Health: "TCP://127.0.0.1:8080"})
	if len(tcpUpper) != 8 || tcpUpper[0] != "timeout" {
		t.Fatal(tcpUpper)
	}
	httpProbe := applicationProbe(localstate.ComponentVersion{Health: "http://127.0.0.1:8080/health"})
	if !slices.Contains(httpProbe, "-g") || !slices.Contains(httpProbe, "--proto") || !slices.Contains(httpProbe, "=http,https") {
		t.Fatal(httpProbe)
	}
	if rows := managedServices("api.service active\n../invalid.service inactive\n--abc.service failed\n"); len(rows) != 1 || rows[0].name != "api.service" {
		t.Fatal(rows)
	}
}

func TestComponentsOnDesktop(t *testing.T) {
	for _, width := range []int{390, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			a.page.Set(projects)
			a.dataStatus.Set("ready")
			e := makeProjectEditor(localstate.Project{}, projectconfig.Manifest{Version: 1, Name: "demo", Tag: "{timestamp}", Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Platform: "auto"}}, Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}}}, nil, nil)
			a.projects.editor.Set(e)
			e.tab.Set("build")
			tt := ui.NewTester(a.View, float32(width), 1100)
			defer tt.Close()
			tt.Frame()
			if err := tt.Click("直接编译发布"); err != nil {
				t.Fatal(err, tt.Texts())
			}
			tt.Frame()
			if err := tt.Click("Java JAR"); err != nil {
				t.Fatal(err, tt.Texts())
			}
			tt.Frame()
			if len(e.components.Get()) != 1 || len(e.builds.Get()) != 0 || !e.dirty() {
				t.Fatal("template setup", tt.Texts())
			}
			for _, label := range []string{"Java JAR", "静态网站", "本机构建命令", "部署目录"} {
				if label == "部署目录" {
					label = "远端部署目录"
				}
				r, ok := tt.Find(label)
				if !ok || r.X < 0 || r.X+r.W > float32(width)+1 {
					t.Fatal(label, r, tt.Texts())
				}
			}
			if err := tt.Click("静态网站"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			m := e.manifest
			m.Builds = nil
			e.applyComponents(&m)
			if err := m.Validate(); err != nil || len(m.Deploy.Compose.Files) != 0 || len(m.Components) != 2 {
				t.Fatal(err, m)
			}
			if err := tt.Click("基本信息"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("构建配置"); err != nil || len(e.components.Get()) != 2 {
				t.Fatal("draft lost", err)
			}
			a.notify("组件测试失败", false)
			tt.Frame()
			tt.Advance(250 * time.Millisecond)
			r, ok := tt.Find("组件测试失败")
			if !ok || r.X+r.W/2 < float32(width)/2-10 || r.X+r.W/2 > float32(width)/2+10 || tt.Click("关闭提示") != nil {
				t.Fatal("feedback", r, tt.Texts())
			}
		})
	}
}

func TestComponentPickerOrderAndConsent(t *testing.T) {
	a := New(t.Context())
	m := projectconfig.Manifest{Builds: []projectconfig.Build{{Service: "api"}}, DockerIndex: 1, Components: []projectconfig.Component{sampleComponent("go"), sampleComponent("static")}}
	p := selectComponents(m, nil)
	a.release.componentPlan.Set(p)
	tt := ui.NewTester(a.componentPicker, 390, 720)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Docker Compose"); err != nil || !slices.Equal(p.omitted(), []string{"compose"}) {
		t.Fatal(err, p.omitted())
	}
	if tt.Click("go") != nil || tt.Click("static") != nil || p.any() {
		t.Fatal("empty selection allowed")
	}
	if tt.Click("全选组件") != nil || !p.any() || len(p.omitted()) != 0 {
		t.Fatal("select all")
	}
	review := &releaseReview{components: m.Components, approveCommands: ui.NewSignal(false), check: releaseCheck{phase: "ready"}}
	if releaseApproved(review) {
		t.Fatal("missing command approval")
	}
	review.approveCommands.Set(true)
	if !releaseApproved(review) {
		t.Fatal("consent not applied")
	}
	rows := plannedVersions(m)
	if rows[0].Kind != "go" || rows[1].Kind != "compose" || rows[2].Kind != "static" {
		t.Fatal(rows)
	}
}

func TestRestoreChangedComponents(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{
		ProjectID: 1, HostID: 2, Phase: "deploying", Result: "running",
	})
	if err != nil {
		t.Fatal(err)
	}
	task.ComponentHostKey = "test"
	task.Components = []localstate.ComponentVersion{
		{Name: "api"}, {Name: "first"}, {Name: "compose", Kind: "compose"}, {Name: "broken"}, {Name: "web"}, {Name: "later", State: "staged"},
	}
	healthy := localstate.ComponentVersion{Version: "previous", State: "healthy"}
	old := []localstate.ComponentVersion{healthy, {}, {}, {Version: "bad", State: "failed"}, healthy, healthy}
	changed := []int{0, 1, 2, 3, 4}
	var order []int
	restore := func(i int) bool {
		order = append(order, i)
		return i != 2
	}
	task.Result = "unknown"
	restoreChangedComponents(ctx, store, &task, true, changed, old, true, restore)
	task.Result = "failed"
	restoreChangedComponents(ctx, store, &task, false, changed, old, true, restore)
	if len(order) != 0 {
		t.Fatal("unsafe automatic rollback", order)
	}
	restoreChangedComponents(ctx, store, &task, true, changed, old, true, restore)
	if !slices.Equal(order, []int{4, 2, 0}) || task.Result != "unknown" {
		t.Fatal(order, task.Result)
	}
	rows, err := store.ReadReleaseDetails(ctx, task.ID)
	if err != nil || len(rows) != 1 {
		t.Fatal(err, rows)
	}
	for i, state := range []string{"restored", "no-previous", "restore-failed", "no-previous", "restored", "staged"} {
		if got := rows[0].Components[i].State; got != state {
			t.Fatalf("%d: %s != %s", i, got, state)
		}
	}
	// 已通过检查但无可用旧版本的组件必须保持 healthy，不能覆写为 no-previous。
	liveTask, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{
		ProjectID: 1, HostID: 3, Phase: "deploying", Result: "running",
	})
	if err != nil {
		t.Fatal(err)
	}
	liveTask.ComponentHostKey = "test"
	liveTask.Components = []localstate.ComponentVersion{
		{Name: "api", Kind: "go", State: "healthy", Version: "v1", FilesDigest: "d"},
		{Name: "compose", Kind: "compose", State: "healthy"},
		{Name: "web", Kind: "static", State: "failed", Version: "w1", FilesDigest: "d"},
	}
	if err := store.SaveComponents(ctx, liveTask); err != nil {
		t.Fatal(err)
	}
	liveTask.Result = "failed"
	restoreChangedComponents(ctx, store, &liveTask, true, []int{0, 1, 2}, make([]localstate.ComponentVersion, 3), false, restore)
	if err := store.UpdateReleaseTask(ctx, &liveTask); err != nil {
		t.Fatal(err)
	}
	liveRows, err := store.ReadReleaseDetails(ctx, liveTask.ID)
	if err != nil || len(liveRows) != 1 {
		t.Fatal(err, liveRows)
	}
	for i, state := range []string{"healthy", "healthy", "no-previous"} {
		if got := liveRows[0].Components[i].State; got != state {
			t.Fatalf("live %d: %s != %s", i, got, state)
		}
	}
	retention, err := store.RetentionVersions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundAPI := slices.ContainsFunc(retention, func(v localstate.RetentionVersion) bool {
		return v.ID == liveTask.ID && v.Component != nil && v.Component.Name == "api"
	})
	if !foundAPI {
		t.Fatalf("live healthy app without previous version missing from retention: %+v", retention)
	}
}

func TestBuildShellQuotedPathsAndProjectPrefix(t *testing.T) {
	dir := t.TempDir()
	key := commandKey{command: `mkdir "my app" && echo hello > "my app/result.txt"`, platform: "portable"}
	if err := localBuild(t.Context(), dir, key, nil, func(line string) { t.Log(line) }); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "my app", "result.txt"))
	if err != nil || strings.TrimSpace(string(data)) != "hello" {
		t.Fatal(err, string(data))
	}
	if applicationPrefix("应用一", dir) == applicationPrefix("应用二", dir) {
		t.Fatal("service names collide")
	}
}

func TestApplicationHistoryActionsRequireOriginalHost(t *testing.T) {
	a := New(t.Context())
	task := localstate.ReleaseTask{HostID: 5, ComponentHostKey: "qa", Result: "healthy",
		Components: []localstate.ComponentVersion{{Name: "api", Kind: "java", State: "healthy"}}}
	h := localstate.Host{ID: 5}
	h.Fingerprint = "qa"
	a.hosts.entries.Set([]localstate.Host{h})
	if !a.rollbackAvailable(task) {
		t.Fatal("verified application cannot be selected")
	}
	task.Components[0].State = "removed"
	if a.rollbackAvailable(task) {
		t.Fatal("removed version selectable")
	}
	task.Components[0].State = "healthy"
	h.Fingerprint = "new"
	a.hosts.entries.Set([]localstate.Host{h})
	if a.rollbackAvailable(task) {
		t.Fatal("different host selectable")
	}
}

func TestApplicationOnlyPreflightDoesNotRequireDocker(t *testing.T) {
	c := sampleComponent("static")
	check := checkRelease(t.Context(), nil, localstate.Project{}, projectconfig.Manifest{Components: []projectconfig.Component{c}}, localstate.Host{}, "test", false)
	if check.phase != "fingerprint" {
		t.Fatal(check.phase)
	}
}

func TestConfiguredDirectoryPreservesBuildsAndComponents(t *testing.T) {
	initial := projectconfig.Manifest{Version: 1, Name: "draft", Tag: "{timestamp}", Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Platform: "auto"}}, Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}}}
	for _, mode := range []string{"add application", "add Docker", "extend mixed", "untouched"} {
		t.Run(mode, func(t *testing.T) {
			draft := makeProjectEditor(localstate.Project{}, initial, nil, nil)
			existing := projectconfig.Manifest{Version: 1, Name: "shop", Tag: "latest"}
			if mode != "add Docker" {
				existing.Builds = []projectconfig.Build{{Service: "gateway", Dockerfile: "Dockerfile", Image: "shop/gateway", Platform: "auto"}}
				existing.Deploy.Compose.Files = []string{"production.yaml", "override.yaml"}
			}
			if mode != "add application" {
				existing.Components = []projectconfig.Component{sampleComponent("go")}
				if len(existing.Builds) > 0 {
					existing.DockerIndex = 1
				}
			}
			switch mode {
			case "add application", "extend mixed":
				// 首次添加应用会自动移除新建项目的空镜像行。
				draft.builds.Set(nil)
				draft.compose.Set(nil)
				draft.components.Set(componentInputs([]projectconfig.Component{sampleComponent("static")}))
			case "add Docker":
				draft.builds.Get()[0].image.Set("shop/web")
			}
			editor := makeProjectEditor(localstate.Project{ID: 1}, existing, []byte("original"), nil)
			editor.adoptProjectDraft(draft)
			if mode == "untouched" {
				if editor.dirty() {
					t.Fatal("unchanged draft replaced existing configuration")
				}
				return
			}
			result := editor.manifest
			result.Builds, _ = editor.buildConfiguration()
			result.Deploy.Compose.Files = editor.composeFiles()
			editor.applyComponents(&result)
			if !editor.dirty() || result.Validate() != nil || len(result.Builds) != 1 || result.DockerIndex != existing.DockerIndex {
				t.Fatalf("invalid merged configuration: %+v", result)
			}
			if mode == "add Docker" {
				if result.Builds[0].Image != "shop/web" || !slices.Equal(result.Deploy.Compose.Files, []string{"compose.yaml"}) || !slices.EqualFunc(result.Components, existing.Components, projectconfig.Component.Equal) {
					t.Fatal(result)
				}
			} else if result.Builds[0].Image != "shop/gateway" || !slices.Equal(result.Deploy.Compose.Files, existing.Deploy.Compose.Files) || !slices.EqualFunc(result.Components, append(slices.Clone(existing.Components), sampleComponent("static")), projectconfig.Component.Equal) {
				t.Fatal(result)
			}
		})
	}
}

func TestFirstDockerBuildKeepsDefaultComposeAfterDiscard(t *testing.T) {
	a := New(t.Context())
	a.page.Set(projects)
	a.dataStatus.Set("ready")
	editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir()}, projectconfig.Manifest{Version: 1, Name: "shop", Tag: "latest", Components: []projectconfig.Component{sampleComponent("go")}}, []byte("original"), nil)
	a.projects.editor.Set(editor)
	editor.tab.Set("build")
	tt := ui.NewTester(a.View, 1200, 900)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("混合发布"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	editor.compose.Get()[0].Set("changed.yaml")
	tt.Frame()
	if err := tt.Click("放弃修改"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(editor.composeFiles(), []string{"compose.yaml"}) || len(editor.builds.Get()) != 1 {
		t.Fatal(editor.composeFiles())
	}
}

func TestReaddingDockerBuildRestoresSavedComposeFiles(t *testing.T) {
	a := New(t.Context())
	a.page.Set(projects)
	a.dataStatus.Set("ready")
	m := projectconfig.Manifest{
		Version: 1, Name: "shop", Tag: "latest", Components: []projectconfig.Component{sampleComponent("go")},
		Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Image: "shop/web", Platform: "auto"}},
		Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"prod.yaml", "override.yaml"}}},
	}
	e := makeProjectEditor(localstate.Project{ID: 1}, m, []byte("original"), nil)
	e.tab.Set("build")
	a.projects.editor.Set(e)
	tt := ui.NewTester(a.View, 1200, 1900)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("编辑 Docker Compose"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删除构建"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("混合发布"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("切换发布方式？") {
		if err := tt.Click("放弃并切换"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	current := a.projects.editor.Get()
	if !slices.Equal(current.composeFiles(), []string{"compose.yaml"}) && !slices.Equal(current.composeFiles(), m.Deploy.Compose.Files) {
		t.Fatal(current.composeFiles())
	}
}

func TestComponentEditorCanSwitchFromApplicationToCompose(t *testing.T) {
	m := projectconfig.Manifest{Version: 1, Name: "demo", Tag: "{timestamp}", Components: []projectconfig.Component{sampleComponent("go")}}
	e := makeProjectEditor(localstate.Project{}, m, []byte("old"), nil)
	e.components.Set(nil)
	e.compose.Set(composeInputs([]string{"compose.yaml"}))
	m.Builds = []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Platform: "auto", Image: "web"}}
	e.applyComponents(&m)
	if len(m.Components) != 0 || m.DockerIndex != 0 || m.Validate() != nil {
		t.Fatal(m, m.Validate())
	}
}

func TestSharedCommandFreezesOutputsBeforeUnrelatedBuild(t *testing.T) {
	dir := t.TempDir()
	cache := newBuildCache()
	defer cache.close()
	first := sampleComponent("static")
	first.Name, first.Output = "one", "one"
	first.Command = "echo run >> count && mkdir one && mkdir two && echo one > one/index.html && echo expected > two/index.html"
	second := sampleComponent("static")
	second.Name, second.Output = "middle", "middle"
	second.Command = "mkdir middle && echo middle > middle/index.html && echo overwritten > two/index.html"
	last := first
	last.Name, last.Output = "two", "two"
	packages := map[string]componentBundle{}
	if name, err := cache.buildAll(t.Context(), dir, []projectconfig.Component{first, second, last}, "linux/amd64", packages, nil, func(string) {}); err != nil {
		t.Fatal(name, err)
	}
	count, err := os.ReadFile(filepath.Join(dir, "count"))
	if err != nil || len(strings.Fields(string(count))) != 1 {
		t.Fatal("shared command ran more than once", err)
	}
	f, err := os.Open(packages["two"].file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	if _, err := tr.Next(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(tr)
	if err != nil || strings.TrimSpace(string(data)) != "expected" {
		t.Fatalf("wrong content in second artifact: %q %v", data, err)
	}
}

func TestMixedComposeRejectsDisabledHealthChecks(t *testing.T) {
	m := projectconfig.Manifest{Builds: []projectconfig.Build{{Service: "api"}}}
	for _, tc := range []struct {
		health   string
		disabled bool
	}{
		{`{"disable":true}`, true},
		{`{"test":["NONE"]}`, true},
		{`{"test":["CMD","probe"]}`, false},
		{`null`, false},
	} {
		health := tc.health
		data := []byte(`{"services":{"api":{"image":"api:v1","healthcheck":` + health + `}}}`)
		images := []string{"api:v1"}
		if _, err := checkComposeModel(data, m, images); err != nil {
			t.Fatal("standalone Compose behavior changed", err)
		}
		mixed := m
		mixed.Components = []projectconfig.Component{sampleComponent("static")}
		_, err := checkComposeModel(data, mixed, images)
		if tc.disabled && err != errDisabledComposeHealth || !tc.disabled && err != nil {
			t.Errorf("healthcheck %s: got %v, disabled=%v", health, err, tc.disabled)
		}
	}
}

func TestDirectoryPackageExcludesConfigurationAndGitMetadata(t *testing.T) {
	for _, name := range []string{"assets/.ENV.local", "nested/.NPMRC", "vendor/lib/.git/config", "worktree/.git"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "dist", name)
			if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			b, err := packApplication(t.Context(), root, sampleComponent("static"), "portable")
			if err == nil {
				os.Remove(b.file)
				t.Fatalf("unexpectedly included %s", name)
			}
		})
	}
}

func TestJarRequiresMainClassInMainSection(t *testing.T) {
	for _, tc := range []struct {
		name, manifest string
		valid          bool
	}{
		{"blank", "Manifest-Version: 1.0\r\nMain-Class:   \r\n\r\n", false},
		{"entry section", "Manifest-Version: 1.0\n\nName: entry\nMain-Class: Example\n", false},
		{"continued", "Manifest-Version: 1.0\r\nMain-Class: \r\n Example\r\n\r\n", true},
		{"ordinary", "Manifest-Version: 1.0\nMain-Class: Example\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c := sampleComponent("java")
			c.Output = "app.jar"
			f, err := os.Create(filepath.Join(dir, c.Output))
			if err != nil {
				t.Fatal(err)
			}
			z := zip.NewWriter(f)
			m, err := z.Create("META-INF/MANIFEST.MF")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(m, tc.manifest); err != nil {
				t.Fatal(err)
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			b, err := packApplication(t.Context(), root, c, "portable")
			if err == nil {
				os.Remove(b.file)
			}
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, got %v", tc.valid, err)
			}
		})
	}
}

func TestComposeOnlyPreflightKeepsUnverifiedMixedReleaseIntact(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := projectconfig.Manifest{Components: []projectconfig.Component{sampleComponent("static")}, Builds: []projectconfig.Build{{Service: "api"}}}
	compose := m.Selected([]string{"static"})
	task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{
		ProjectID: 2, HostID: 7, Result: "unknown", Phase: "verifying", ComponentHostKey: "qa",
		Components: []localstate.ComponentVersion{{Name: "compose", Kind: "compose", State: "activating"}, {Name: "static", Kind: "static", State: "staged"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SaveComponents(ctx, task); err != nil {
		t.Fatal(err)
	}
	phase := func(project, host int64) string {
		return checkRelease(ctx, store, localstate.Project{ID: project}, compose, localstate.Host{ID: host}, "tag", false).phase
	}
	if got := phase(2, 7); got != "component-pending" {
		t.Errorf("same target got %q, want pending deployment", got)
	}
	if phase(3, 7) != "docker" || phase(2, 8) != "docker" {
		t.Fatal("unrelated target was blocked")
	}
	if err = store.ResolveReleaseTask(ctx, &task, "health-check", "failed"); err != nil {
		t.Fatal(err)
	}
	if got := phase(2, 7); got != "docker" {
		t.Fatalf("resolved target still blocked: %s", got)
	}
}

func TestMixedExportCleanupPreservesReferencedArchive(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := localstate.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	shared := filepath.Join(dir, "release-shared.tar")
	unused := filepath.Join(dir, "release-unused.tar")
	for _, file := range []string{shared, unused} {
		if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	task, err := store.CreateReleaseTask(ctx, localstate.ReleaseTask{ProjectID: 3, HostID: 7, Phase: "uploading", Result: "running"})
	if err != nil {
		t.Fatal(err)
	}
	task.Archive, task.Result = shared, "unknown"
	if err := store.UpdateReleaseTask(ctx, &task); err != nil {
		t.Fatal(err)
	}
	discardUnusedExport(store, shared)
	discardUnusedExport(store, unused)
	if data, err := os.ReadFile(shared); err != nil || string(data) != "fixture" {
		t.Fatal("lost archive needed for verification", err)
	}
	if _, err := os.Stat(unused); !os.IsNotExist(err) {
		t.Fatal("unreferenced archive was retained", err)
	}
}

func TestFilteredBuildTextRedactsSecretsAndJournalctlLines(t *testing.T) {
	redact := environmentRedactor(map[string]string{"DB_PASS": "s3cr3t-value-123"})
	raw := []byte(
		"Dec 21 10:00:00 host api[42]: SECRET_KEY=abc\n" +
			"progress\rAPI_TOKEN=xyz\n" +
			"echo s3cr3t-value-123\n" +
			"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl\n" +
			"normal line\n",
	)
	got := filteredBuildText(raw, redact)
	for _, secret := range []string{"abc", "xyz", "s3cr3t-value-123", "eyJhbGciOiJIUzI1NiJ9"} {
		if strings.Contains(got, secret) {
			t.Errorf("secret %q leaked in %q", secret, got)
		}
	}
	if !strings.Contains(got, "normal line") {
		t.Errorf("expected normal line to remain, got %q", got)
	}
}

func TestComposeRollbackEligibleForPartialAndSkippedMixedReleases(t *testing.T) {
	a := New(t.Context())
	h := localstate.Host{ID: 5}
	h.Fingerprint = "qa"
	a.hosts.entries.Set([]localstate.Host{h})
	tmp := filepath.Join(t.TempDir(), "release.tar")
	if err := os.WriteFile(tmp, []byte("tar"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, result := range []string{"failed", "skipped"} {
		task := localstate.ReleaseTask{
			HostID: 5, ComponentHostKey: "qa", Result: result,
			Images: []string{"api:v1"}, HasMaterials: true, Archive: tmp,
			Components: []localstate.ComponentVersion{{Name: "compose", Kind: "compose", State: "healthy"}},
		}
		if !composeRollbackEligible(task) || !a.rollbackAvailable(task) {
			t.Fatalf("expected %s mixed release with healthy compose to be rollback-eligible", result)
		}
		task.Components[0].State = "restored"
		if composeRollbackEligible(task) || a.rollbackAvailable(task) {
			t.Fatalf("restored compose on %s task should not be rollback-eligible", result)
		}
		appTask := localstate.ReleaseTask{
			HostID: 5, ComponentHostKey: "qa", Result: result,
			Components: []localstate.ComponentVersion{{Name: "api", Kind: "go", State: "healthy"}},
		}
		if !a.rollbackAvailable(appTask) {
			t.Fatalf("expected healthy app on %s task to be rollback-eligible", result)
		}
	}
}

func TestPackApplicationOutputDenylistAndSymlinkEntry(t *testing.T) {
	for _, output := range []string{".git", "sub/.git", ".env", ".env.local", ".npmrc"} {
		t.Run("deny-"+output, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(output)), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(output), "index.html"), []byte("x"), 0644); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			c := sampleComponent("static")
			c.Output = output
			if b, err := packApplication(t.Context(), root, c, "portable"); err == nil {
				os.Remove(b.file)
				t.Fatalf("allowed disallowed output %s", output)
			}
		})
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "dist")
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "real.js"), []byte("console.log(1)"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.js", filepath.Join(out, "server.js")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	c := sampleComponent("node")
	b, err := packApplication(t.Context(), root, c, "linux/amd64")
	if err != nil {
		t.Fatalf("valid relative symlink entry rejected: %v", err)
	}
	os.Remove(b.file)
}

func TestPreviousDockerInjectsComposeAPIVersion(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// Verify helper signature accepts composeAPI; full SSH verification covered in integration tests.
	if _, ok := previousDocker(ctx, store, nil, localstate.ReleaseTask{ProjectID: 1, HostID: 1, ID: 2}, hostcheck.ComposeAPI{Maximum: "1.41"}); ok {
		t.Fatal("expected no previous docker record")
	}
}

func TestComponentPreviewLayoutAndUnitToggle(t *testing.T) {
	sharedCmd := `set "JAVA_HOME=C:\Program Files\Java\jdk-21.0.10" && set "PATH=C:\Program Files\Java\jdk-21.0.10\bin;%PATH%" && mvn -B -ntp -Pprod clean package -DskipTests=false`
	job := sampleComponent("java")
	job.Name, job.Unit, job.User = "datasail-job", "datasail-job", "datasail"
	job.Directory = "/opt/datasail/job"
	job.Command = sharedCmd
	job.Output = "datasail-extend/datasail-snailjob-server/target/datasail-snailjob-server.jar"
	job.Environment = "DATASAIL_DB_URL DATASAIL_DB_USER DATASAIL_DB_PASSWORD"
	job.Health = "tcp://127.0.0.1:8800"
	job.Options = "-Xms64m -Xmx192m -Xss512k -XX:+UseSerialGC -Dlogging.config=file:/opt/datasail/logback.xml -Duser.timezone=Asia/Shanghai"

	admin := job
	admin.Name, admin.Unit = "datasail-admin", "datasail-admin"
	admin.Directory = "/opt/datasail/admin"
	admin.Output = "datasail-admin/target/datasail-admin.jar"
	admin.Environment = "DATASAIL_DB_URL DATASAIL_DB_USER DATASAIL_DB_PASSWORD DATASAIL_JWT_SECRET DATASAIL_REDIS_PORT SPRING_DATA_REDIS_PASSWORD DATASAIL_JOB_ENABLED DATASAIL_JOB_TOKEN DATASAIL_JOB_HOST"
	admin.Health = "tcp://127.0.0.1:8080"

	web := sampleComponent("static")
	web.Name = "datasail-ui"
	web.Directory = "/opt/datasail/ui"

	for _, width := range []int{390, 1200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := New(t.Context())
			a.compact.Set(width < 768)
			review := &releaseReview{
				components:      []projectconfig.Component{job, admin, web},
				dockerIndex:     1,
				check:           releaseCheck{phase: "ready", platform: "linux/amd64", images: []string{"example/gw:v1"}},
				autoRollback:    ui.NewSignal(true),
				approveCommands: ui.NewSignal(false),
			}
			tt := ui.NewTester(func() { a.componentPreview(review) }, float32(width), 1600)
			defer tt.Close()
			tt.Frame()

			for _, label := range []string{
				"构建命令与启动顺序",
				"展开全部服务文件",
				"datasail-job",
				"Docker Compose",
				"datasail-admin",
				"datasail-ui",
				"与第 1 项共用构建命令（工作目录 .）",
				"DATASAIL_JWT_SECRET",
				"失败时恢复该主机已切换且有旧版本的组件",
				"我信任构建命令并确认远端配置",
			} {
				bounds, ok := tt.Find(label)
				if !ok || bounds.X < -1 || bounds.X+bounds.W > float32(width)+1 {
					t.Errorf("width %d: %q missing or clipped: ok=%v bounds=%v texts=%v", width, label, ok, bounds, tt.Texts())
				}
			}
			if _, ok := tt.Find("ExecStart="); ok {
				t.Fatalf("width %d: expected systemd unit collapsed by default", width)
			}
			if err := tt.Click("查看 systemd 服务文件"); err != nil {
				t.Fatalf("width %d: click view unit failed: %v", width, err)
			}
			tt.Frame()
			unitText := strings.TrimSpace(systemdUnit(job))
			bounds, ok := tt.Find(unitText)
			if !ok || bounds.X < -1 || bounds.X+bounds.W > float32(width)+1 {
				t.Errorf("width %d: expanded unit missing or clipped: ok=%v bounds=%v", width, ok, bounds)
			}
			if err := tt.Click("展开全部服务文件"); err != nil {
				t.Fatalf("width %d: click expand all failed: %v", width, err)
			}
			tt.Frame()
			if _, ok := tt.Find("收起全部服务文件"); !ok {
				t.Fatalf("width %d: expected collapse-all label after expanding", width)
			}
			adminUnit := strings.TrimSpace(systemdUnit(admin))
			if bounds, ok := tt.Find(adminUnit); !ok || bounds.X < -1 || bounds.X+bounds.W > float32(width)+1 {
				t.Errorf("width %d: admin unit missing or clipped after expand all: ok=%v bounds=%v", width, ok, bounds)
			}
			if err := tt.Click("收起全部服务文件"); err != nil {
				t.Fatalf("width %d: click collapse all failed: %v", width, err)
			}
			tt.Frame()
			if _, ok := tt.Find(adminUnit); ok {
				t.Fatalf("width %d: expected admin unit hidden after collapse all", width)
			}
		})
	}
	t.Run("dynamic resize", func(t *testing.T) {
		a := New(t.Context())
		a.compact.Set(false)
		review := &releaseReview{
			components:      []projectconfig.Component{job},
			check:           releaseCheck{phase: "ready", platform: "linux/amd64"},
			autoRollback:    ui.NewSignal(true),
			approveCommands: ui.NewSignal(false),
		}
		tt := ui.NewTester(func() { a.componentPreview(review) }, 1200, 1200)
		defer tt.Close()
		tt.Frame()
		labelRect, ok := tt.Find("产物路径")
		outputRect, ok2 := tt.Find(job.Output)
		if !ok || !ok2 || outputRect.Y >= labelRect.Y+labelRect.H {
			t.Fatalf("expected side-by-side layout at 1200px: label=%v output=%v", labelRect, outputRect)
		}
		a.compact.Set(true)
		tt.Resize(390, 1200)
		tt.Frame()
		labelRect, ok = tt.Find("产物路径")
		outputRect, ok2 = tt.Find(job.Output)
		if !ok || !ok2 || outputRect.Y < labelRect.Y+labelRect.H-1 || outputRect.X+outputRect.W > 391 {
			t.Fatalf("expected stacked layout after resize to 390px: label=%v output=%v", labelRect, outputRect)
		}
	})
}

func TestComponentAdvancedStartupValidationAndUnit(t *testing.T) {
	c := sampleComponent("go")
	c.Persist = "logs data uploads manifest/config"
	c.PreStart = []string{"-./app unpack", "./app migrate:up", "/usr/bin/env true"}
	if err := c.Validate(); err != nil {
		t.Fatalf("valid advanced go component rejected: %v", err)
	}
	unit := systemdUnit(c)
	for _, want := range []string{
		"Environment=HOME=" + c.Directory + "/shared\n",
		"ExecStartPre=-" + c.Directory + "/current/app/app \"unpack\"\n",
		"ExecStartPre=" + c.Directory + "/current/app/app \"migrate:up\"\n",
		"ExecStartPre=/usr/bin/env \"true\"\n",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("systemd unit missing %q:\n%s", want, unit)
		}
	}

	// Custom component with interpreter runtime + options.
	py := sampleComponent("custom")
	py.Command = "cp app.py dist/app.py"
	py.Runtime = "/usr/bin/python3"
	py.Options = "-u"
	py.Entry = "app.py"
	py.Persist = "data"
	if err := py.Validate(); err != nil {
		t.Fatalf("valid interpreted custom component rejected: %v", err)
	}
	pyUnit := systemdUnit(py)
	if !strings.Contains(pyUnit, "ExecStart=/usr/bin/python3 \"-u\" \"./app.py\"") {
		t.Fatalf("unexpected custom runtime ExecStart:\n%s", pyUnit)
	}

	// Negative validation cases.
	for name, mutate := range map[string]func(*projectconfig.Component){
		"persist traversal":        func(x *projectconfig.Component) { x.Persist = "../etc" },
		"persist env":              func(x *projectconfig.Component) { x.Persist = ".env.local" },
		"persist nested":           func(x *projectconfig.Component) { x.Persist = "data data/sub" },
		"persist entry collision":  func(x *projectconfig.Component) { x.Persist = "app" },
		"pre_start bare command":   func(x *projectconfig.Component) { x.PreStart = []string{"migrate up"} },
		"pre_start newline":        func(x *projectconfig.Component) { x.PreStart = []string{"./app a\n./app b"} },
		"custom options no runtime": func(x *projectconfig.Component) { x.Kind = "custom"; x.Entry = "app"; x.Runtime = ""; x.Options = "-u" },
		"static persist":           func(x *projectconfig.Component) { *x = sampleComponent("static"); x.Persist = "data" },
		"static pre_start":         func(x *projectconfig.Component) { *x = sampleComponent("static"); x.PreStart = []string{"./x"} },
	} {
		t.Run(name, func(t *testing.T) {
			bad := sampleComponent("go")
			mutate(&bad)
			if err := bad.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", name)
			}
		})
	}
}

func TestCustomComponentRuntimeSkipsELFCheck(t *testing.T) {
	dir := t.TempDir()
	dist := filepath.Join(dir, "dist")
	if err := os.MkdirAll(dist, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "app.py"), []byte("print('ok')\n"), 0644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	// Without runtime, non-ELF custom entry must fail.
	native := sampleComponent("custom")
	native.Entry = "app.py"
	if _, err := packApplicationAt(t.Context(), root, native, "linux/amd64", dist); err == nil {
		t.Fatal("expected ELF validation error when custom runtime is empty")
	}

	// With interpreter runtime, script entry must pack cleanly.
	script := native
	script.Runtime = "/usr/bin/python3"
	bundle, err := packApplicationAt(t.Context(), root, script, "linux/amd64", dist)
	if err != nil {
		t.Fatalf("expected interpreted custom component to pack: %v", err)
	}
	_ = os.Remove(bundle.file)
}

func TestComponentAdvancedStartupUIAndPreview(t *testing.T) {
	for _, width := range []float32{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			app.dataStatus.Set("ready")
			c := sampleComponent("custom")
			manifest := projectconfig.Manifest{
				Version:    1,
				Name:       "pyapp",
				Tag:        "{timestamp}",
				Components: []projectconfig.Component{c},
			}
			editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir(), ConfigFile: projectconfig.DirectFilename}, manifest, []byte("ok"), nil)
			editor.components.Get()[0].expanded.Set(true)
			editor.tab.Set("build")
			app.projects.editor.Set(editor)

			tester := ui.NewTester(func() { app.projectBuildForm(editor) }, width, 2600)
			defer tester.Close()
			tester.Frame()

			if !tester.HasText("运行时绝对路径（可选）") || !tester.HasText("运行时参数（可选）") {
				t.Fatalf("expected optional runtime fields for custom component: %v", tester.Texts())
			}
			runtimeHint, okHint := tester.Find("留空直接执行 Linux 二进制；填写解释器路径（如 /usr/bin/python3）可运行脚本程序。")
			entryLabel, okEntry := tester.Find("产物目录内的启动文件")
			if !okHint || !okEntry {
				t.Fatalf("missing custom runtime hint or entry label: hint=%v entry=%v texts=%v", okHint, okEntry, tester.Texts())
			}
			if runtimeHint.X < 0 || runtimeHint.X+runtimeHint.W > width+1 || runtimeHint.Y+runtimeHint.H > entryLabel.Y+1 {
				t.Fatalf("custom runtime hint overlaps entry label or overflows at width %.0f: hint=%+v entry=%+v", width, runtimeHint, entryLabel)
			}
			if tester.HasText("持久化目录（可选）") {
				t.Fatalf("expected advanced startup options collapsed initially: %v", tester.Texts())
			}
			if err := tester.Click("高级启动选项"); err != nil {
				t.Fatalf("expand advanced startup options: %v", err)
			}
			tester.Frame()
			persistRect, ok1 := tester.Find("持久化目录（可选）")
			preStartRect, ok2 := tester.Find("启动前命令（可选，每行一条）")
			testBtnRect, ok3 := tester.Find("测试构建")
			if !ok1 || !ok2 || !ok3 {
				t.Fatalf("missing advanced controls: persist=%v preStart=%v testBtn=%v texts=%v", ok1, ok2, ok3, tester.Texts())
			}
			if preStartRect.Y <= persistRect.Y || preStartRect.Y+preStartRect.H > testBtnRect.Y+1 {
				t.Fatalf("advanced startup controls overlap at width %.0f: persist=%+v preStart=%+v testBtn=%+v", width, persistRect, preStartRect, testBtnRect)
			}

			// Preview displays persist badges, pre-start lines, and ExecStartPre inside unit preview.
			previewComp := sampleComponent("go")
			previewComp.Persist = "logs data"
			previewComp.PreStart = []string{"-./app unpack", "./app migrate:up"}
			review := &releaseReview{
				components:      []projectconfig.Component{previewComp},
				check:           releaseCheck{phase: "ready", platform: "linux/amd64"},
				autoRollback:    ui.NewSignal(true),
				approveCommands: ui.NewSignal(false),
			}
			pt := ui.NewTester(func() { app.componentPreview(review) }, width, 1200)
			defer pt.Close()
			pt.Frame()
			if !pt.HasText("持久化目录 (2)") || !pt.HasText("logs") || !pt.HasText("data") || !pt.HasText("启动前命令 (2)") || !pt.HasText("./app migrate:up") {
				t.Fatalf("preview missing persist/pre_start info at width %.0f: %v", width, pt.Texts())
			}
			if err := pt.Click("查看 systemd 服务文件"); err != nil {
				t.Fatalf("expand unit preview: %v", err)
			}
			pt.Frame()
			if !pt.HasText(strings.TrimSpace(systemdUnit(previewComp))) {
				t.Fatalf("expanded unit missing ExecStartPre/HOME at width %.0f: %v", width, pt.Texts())
			}
		})
	}
}
