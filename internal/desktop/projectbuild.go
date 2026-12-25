package desktop

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func deriveReleaseMode(components []projectconfig.Component, builds []projectconfig.Build) string {
	switch {
	case len(components) > 0 && len(builds) > 0:
		return "mixed"
	case len(components) > 0:
		return "direct"
	default:
		return "docker"
	}
}

func (e *projectEditor) hasFilledDockerBuilds() bool {
	builds := e.builds.Peek()
	if len(builds) > 1 {
		return true
	}
	if len(builds) == 1 {
		b := builds[0]
		if b.image.Peek() != "" || b.service.Peek() != "web" || b.dockerfile.Peek() != "Dockerfile" ||
			b.platform.Peek() != "auto" || len(b.args.Peek()) > 0 {
			return true
		}
	}
	files := make([]string, 0, len(e.compose.Peek()))
	for _, f := range e.compose.Peek() {
		files = append(files, f.Peek())
	}
	return len(files) > 0 && !slices.Equal(files, []string{"compose.yaml"})
}

func (a *App) releaseModeCards(current func() string, selectMode func(string), disabled func() bool) {
	options := []struct {
		mode, icon, zhTitle, enTitle, zhDesc, enDesc string
	}{
		{"direct", "layers", "直接编译发布", "Direct compile", "本机编译后直接上传运行", "Compile locally and upload directly"},
		{"docker", "box", "Docker Compose", "Docker Compose", "镜像构建与 Compose 部署", "Build images and deploy via Compose"},
		{"mixed", "grid", "混合发布", "Mixed", "同时发布编译组件和容器", "Direct components plus containers"},
	}
	ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Stretch), s.MinWidth(0)).Children(func() {
		for _, opt := range options {
			item := opt
			titleText := func() string { return a.t(item.zhTitle, item.enTitle) }
			descText := func() string { return a.t(item.zhDesc, item.enDesc) }
			active := func() bool { return current() == item.mode }
			card := ui.ButtonBase().Label(titleText).Disabled(disabled).
				Style(pressMotion, s.Padding(12), s.BorderWidth(1), s.Radius(8), s.Justify(s.Start), s.Align(s.Start), s.MinWidth(0),
					s.Dynamic(func() s.Attr {
						width := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(160))
						if a.compact.Get() {
							width = s.Of(s.Width(s.Fill))
						}
						if active() {
							return s.Of(width, s.BorderColor(a.linkColor()), s.Background(a.theme.Get().Background.Mix(a.linkColor(), .10)))
						}
						return s.Of(width, s.BorderColor(s.Palette.Border), s.Background(s.Palette.Background))
					})).
				OnClick(func() { selectMode(item.mode) })
			card.Children(func() {
				ui.Column().Style(s.Gap(6), s.MinWidth(0), s.Width(s.Fill)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
						ui.Icon(actionIcon(item.icon)).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(func() s.Color {
							if active() {
								return a.linkColor()
							}
							return s.Palette.TextMuted
						}))
						ui.Text(titleText).Style(s.FontSize(14), s.MinWidth(0), s.SingleLine(true), s.Dynamic(func() s.Attr {
							if active() {
								return s.Of(s.FontWeight(s.Semibold), s.TextColor(a.linkColor()))
							}
							return s.Of(s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
						}))
					})
					ui.Text(descText).Style(muted, s.FontSize(12), s.MinWidth(0))
				})
			})
		}
	})
}

func (a *App) switchReleaseMode(editor *projectEditor, next string) {
	if a.projectChangesBlocked() || editor.releaseMode.Peek() == next {
		return
	}
	envCode := ""
	if strings.HasPrefix(editor.record.ManifestFile(), projectconfig.EnvDir+"/") {
		envCode = a.hostGroupEnvCode(editor.record.HostGroup)
	}
	dir := editor.record.Directory
	targetFile := projectconfig.ModeConfigFile(envCode, next)
	exists := false
	if dir != "" {
		targetFile, exists = projectconfig.ResolveModeConfigFile(dir, envCode, next)
	}
	perform := func() {
		if exists && dir != "" {
			a.projects.operation.Set(a.t("正在切换发布方式", "Switching release mode"))
			a.projects.busy.Set(true)
			a.projects.message.Set(projectNoMessage)
			store := a.store
			projectID := editor.record.ID
			var envRecordsSnap map[string]localstate.Project
			if editor.envRecords != nil {
				envRecordsSnap = maps.Clone(editor.envRecords.Peek())
			}
			go func() {
				manifest, baseline, err := projectconfig.LoadFile(dir, targetFile)
				if err != nil {
					a.finishProjectError(err)
					return
				}
				var synced map[string]localstate.Project
				if projectID != 0 && store != nil {
					ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
					synced, err = a.syncRootConfigFiles(ctx, store, envRecordsSnap, projectID, targetFile)
					cancel()
					if err != nil {
						a.finishProject(nil, projectDatabaseError, "")
						return
					}
				}
				mygo.RunOnMain(func() {
					updated := *editor
					updated.record.ConfigFile = targetFile
					updated.manifest = manifest
					updated.baseline = baseline
					updated.name.Set(manifest.Name)
					updated.tag.Set(manifest.Tag)
					updated.components.Set(componentInputs(manifest.Components))
					updated.dockerIndex.Set(manifest.DockerIndex)
					updated.builds.Set(buildInputs(manifest.Builds))
					updated.compose.Set(composeInputs(manifest.Deploy.Compose.Files))
					updated.configFile.Set(targetFile)
					updated.releaseMode.Set(next)
					updated.initialMode = next
					if synced != nil {
						updated.envRecords.Set(synced)
						a.applySyncedConfigEntries(synced)
					}
					a.applyProjectResult(&updated, projectNoMessage, "")
				})
			}()
			return
		}
		// 目标模式文件尚未创建时，切到该模式的空白草稿，不清空已保存的其他模式文件。
		updated := *editor
		updated.record.ConfigFile = targetFile
		updated.baseline = nil
		manifest := editor.manifest
		manifest.Version = projectconfig.CurrentVersion
		if manifest.Name == "" {
			manifest.Name = editor.name.Peek()
		}
		if manifest.Tag == "" {
			manifest.Tag = "{timestamp}"
		}
		manifest.DockerIndex = 0
		manifest.Components = nil
		if next == "direct" {
			manifest.Builds = nil
			manifest.Deploy = projectconfig.Deploy{}
		} else {
			manifest.Builds = []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Platform: "auto"}}
			manifest.Deploy = projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}}
		}
		updated.manifest = manifest
		updated.name.Set(manifest.Name)
		updated.tag.Set(manifest.Tag)
		updated.components.Set(componentInputs(manifest.Components))
		updated.dockerIndex.Set(0)
		updated.builds.Set(buildInputs(manifest.Builds))
		updated.compose.Set(composeInputs(manifest.Deploy.Compose.Files))
		updated.configFile.Set(targetFile)
		updated.releaseMode.Set(next)
		updated.initialMode = next
		a.applyProjectResult(&updated, projectNoMessage, "")
	}
	if editor.yamlDirty() {
		a.showConfirmation(mygo.MessageOptions{
			Title:   a.t("切换发布方式？", "Switch release mode?"),
			Message: a.t("当前配置有未保存修改，切换将放弃当前未保存修改。", "Current configuration has unsaved changes. Switching will discard them."),
			Detail:  a.t("各发布方式使用独立配置文件（devingpanel.docker.yaml / devingpanel.direct.yaml / devingpanel.mixed.yaml），不会清空已保存的其他方式配置。", "Each release mode uses its own file (devingpanel.docker.yaml / devingpanel.direct.yaml / devingpanel.mixed.yaml) and does not erase other saved modes."),
			Buttons: []string{a.t("取消", "Cancel"), a.t("放弃并切换", "Discard and switch")},
		}, []string{"check"}, func(choice int) {
			if choice == 1 && a.projects.editor.Peek() == editor {
				perform()
			}
		})
		return
	}
	perform()
}

type buildArgInput struct {
	name, value *ui.Signal[string]
}

type buildInput struct {
	service, dockerfile, image, platform *ui.Signal[string]
	args                                 *ui.Signal[[]buildArgInput]
}

func buildInputs(builds []projectconfig.Build) []*buildInput {
	inputs := make([]*buildInput, 0, len(builds))
	for _, build := range builds {
		inputs = append(inputs, newBuildInput(build))
	}
	return inputs
}

func newBuildInput(build projectconfig.Build) *buildInput {
	args := make([]buildArgInput, 0, len(build.Args))
	for _, key := range slices.Sorted(maps.Keys(build.Args)) {
		args = append(args, buildArgInput{ui.NewSignal(key), ui.NewSignal(build.Args[key])})
	}
	return &buildInput{
		service: ui.NewSignal(build.Service), dockerfile: ui.NewSignal(build.Dockerfile),
		image: ui.NewSignal(build.Image), platform: ui.NewSignal(build.Platform),
		args: ui.NewSignalFunc(args, slices.Equal),
	}
}

func (e *projectEditor) buildConfiguration() ([]projectconfig.Build, bool) {
	inputs := e.builds.Get()
	builds := make([]projectconfig.Build, 0, len(inputs))
	for _, input := range inputs {
		args := make(map[string]string)
		for _, arg := range input.args.Get() {
			name := arg.name.Get()
			if _, duplicate := args[name]; duplicate {
				return nil, false
			}
			args[name] = arg.value.Get()
		}
		builds = append(builds, projectconfig.Build{
			Service: input.service.Get(), Dockerfile: input.dockerfile.Get(),
			Image: input.image.Get(), Platform: input.platform.Get(), Args: args,
		})
	}
	return builds, true
}

func (e *projectEditor) buildsDirty() bool {
	mode := e.releaseMode.Get()
	composeDirty := (mode == "docker" || mode == "mixed") && !slices.Equal(e.composeFiles(), e.manifest.Deploy.Compose.Files)
	return e.tag.Get() != e.manifest.Tag || e.componentChanges() || e.dockerBuildsDirty() || composeDirty
}

func (e *projectEditor) dockerBuildsDirty() bool {
	builds, unique := e.buildConfiguration()
	return !unique ||
		!slices.EqualFunc(builds, e.manifest.Builds, func(a, b projectconfig.Build) bool {
			return a.Service == b.Service && a.Dockerfile == b.Dockerfile && a.Image == b.Image &&
				a.Platform == b.Platform && maps.Equal(a.Args, b.Args)
		})
}

func (a *App) projectBuildForm(editor *projectEditor) {
	ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
		ui.Text(func() string { return a.t("构建配置", "Build configuration") }).Style(section)
		ui.Text(func() string {
			return a.t("选择发布方式并配置构建内容。各主机分组共用同一套构建配置。", "Choose a release mode and configure build items. Shared across all host groups.")
		}).Style(muted)
		ui.Column().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
			ui.Text(func() string { return a.t("发布方式", "Release mode") }).Style(s.FontWeight(s.Medium))
			a.releaseModeCards(editor.releaseMode.Get, func(mode string) { a.switchReleaseMode(editor, mode) }, a.projectChangesBlocked)
		})
		ui.Column().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(360)).Children(func() {
				a.buildField(editor.tag, "Tag 规则", "Tag pattern")
			})
			for _, hint := range [][2]string{
				{"{timestamp} 是默认规则。没有 Git 仓库时也能按发布时间生成标签。", "{timestamp} is the default. It uses the release time and works without a Git repository."},
				{"{git-sha} 使用当前 Git 提交号。", "{git-sha} uses the current Git commit ID."},
				{"{git-sha}-{timestamp} 为同一提交生成不同的版本。", "{git-sha}-{timestamp} creates distinct tags for the same commit."},
			} {
				ui.Text(func() string { return a.t(hint[0], hint[1]) }).Style(muted, s.FontSize(12))
			}
		})
		ui.Show(func() bool {
			mode := editor.releaseMode.Get()
			return mode == "direct" || mode == "mixed"
		}, func() {
			a.componentForm(editor)
		})
		ui.Show(func() bool {
			return editor.releaseMode.Get() == "docker"
		}, func() {
			ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
				ui.Text("Docker Compose").Style(section)
				a.projectDockerComposeContent(editor)
			})
		})
	})
}

func (a *App) projectDockerComposeContent(editor *projectEditor) {
	ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
		ui.Dynamic(func() {
			builds := editor.builds.Get()
			for index, build := range builds {
				ui.Column().Style(panel, s.Padding(16), s.Gap(12), s.MinWidth(0)).Children(func() {
					a.projectBuildActions(editor, builds, index)
					ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
						a.buildField(build.service, "构建服务", "Build service")
						a.buildField(build.dockerfile, "Dockerfile", "Dockerfile")
					})
					ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
						a.buildField(build.image, "镜像名", "Image name")
						ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(180)).Children(func() {
							label := func() string { return a.t("目标平台（auto 按主机）", "Target platform (auto uses the host)") }
							ui.Text(label)
							ui.Select(build.platform, []string{"auto", "linux/amd64", "linux/arm64"}).
								Style(a.projectFieldStyle(), s.Width(s.Fill)).Label(label).Disabled(a.projectChangesBlocked)
						})
					})
					a.projectBuildArgs(build)
				})
			}
			a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加构建", "Add build") }).
				Disabled(func() bool { return len(builds) >= 30 || a.projectChangesBlocked() }).
				Style(s.AlignSelf(s.Start)).OnClick(func() {
				draft := newBuildInput(projectconfig.Build{Dockerfile: "Dockerfile", Platform: "auto"})
				if len(editor.compose.Get()) == 0 {
					editor.compose.Set(composeInputs(editor.initialComposeFiles()))
				}
				editor.builds.Set(append(slices.Clone(builds), draft))
			})
		})
		ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
		a.projectComposeSection(editor)
	})
}

func (e *projectEditor) applyModeToManifest(manifest *projectconfig.Manifest) {
	switch e.releaseMode.Get() {
	case "direct":
		manifest.Builds = nil
		manifest.Deploy.Compose.Files = nil
		manifest.DockerIndex = 0
	case "docker":
		manifest.Components = nil
		manifest.DockerIndex = 0
	}
}

func (a *App) saveProjectBuilds(editor *projectEditor) {
	builds, unique := editor.buildConfiguration()
	if !unique {
		a.projects.message.Set(projectDuplicateBuildArg)
		return
	}
	manifest := editor.manifest
	manifest.Tag, manifest.Builds = editor.tag.Get(), builds
	manifest.Deploy.Compose.Files = editor.composeFiles()
	editor.applyComponents(&manifest)
	editor.applyModeToManifest(&manifest)
	a.saveProjectManifest(editor, manifest)
}

func (a *App) projectBuildActionsBar(editor *projectEditor) {
	locked := func() bool { return a.projectChangesBlocked() || !editor.buildsDirty() }
	a.projectSaveButton(editor, func() {
		a.saveProjectBuilds(editor)
	})
	ui.Show(editor.buildsDirty, func() {
		a.secondaryIcon("undo", "放弃修改", "Discard changes").Disabled(locked).OnClick(func() {
			editor.tag.Set(editor.manifest.Tag)
			editor.builds.Set(buildInputs(editor.manifest.Builds))
			editor.components.Set(componentInputs(editor.manifest.Components))
			editor.dockerIndex.Set(editor.manifest.DockerIndex)
			editor.releaseMode.Set(editor.initialMode)
			editor.compose.Set(composeInputs(editor.manifest.Deploy.Compose.Files))
			a.projects.message.Set(projectNoMessage)
		})
	})
}

func (a *App) buildField(value *ui.Signal[string], zh, en string) {
	ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(180)).Children(func() {
		label := func() string { return a.t(zh, en) }
		ui.Text(label)
		ui.TextInput(value).Style(a.projectFieldStyle()).Label(label).Disabled(a.projectChangesBlocked).Style(s.Width(s.Fill))
	})
}

func (a *App) projectBuildActions(editor *projectEditor, builds []*buildInput, index int) {
	move := func(to int) {
		reordered := slices.Clone(builds)
		reordered[index], reordered[to] = reordered[to], reordered[index]
		editor.builds.Set(reordered)
	}
	build := builds[index]
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(func() string {
			label := a.t("构建 ", "Build ") + strconv.Itoa(index+1)
			if svc := strings.TrimSpace(build.service.Get()); svc != "" {
				label += " · " + svc
			}
			if img := strings.TrimSpace(build.image.Get()); img != "" {
				label += " / " + img
			}
			return label
		}).Style(s.FontWeight(s.Semibold), s.Grow(1), s.MinWidth(0), s.BreakAll(true))
		projectRowButton(projectUp, func() string { return a.t("上移", "Move up") }).
			Disabled(func() bool { return index == 0 || a.projectChangesBlocked() }).OnClick(func() { move(index - 1) })
		projectRowButton(projectDown, func() string { return a.t("下移", "Move down") }).
			Disabled(func() bool { return index == len(builds)-1 || a.projectChangesBlocked() }).OnClick(func() { move(index + 1) })
		projectRowButton(projectRemove, func() string { return a.t("删除构建", "Remove build") }).
			Disabled(func() bool { return len(builds) == 1 && len(editor.components.Get()) == 0 || a.projectChangesBlocked() }).OnClick(func() {
			if len(builds) == 1 {
				editor.compose.Set(nil)
				editor.dockerIndex.Set(0)
				if len(editor.components.Peek()) > 0 {
					editor.releaseMode.Set("direct")
				}
			}
			editor.builds.Set(slices.Delete(slices.Clone(builds), index, index+1))
		})
	})
}

func (a *App) projectBuildArgs(build *buildInput) {
	ui.Text("Build args")
	ui.Text(func() string {
		return a.t("构建参数会以明文写入项目文件。请勿填写密码或令牌。", "Build arguments are written to the project file in plain text. Keep passwords and tokens out of these fields.")
	}).Style(muted)
	ui.Dynamic(func() {
		args := build.args.Get()
		for index, arg := range args {
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.TextInput(arg.name).Placeholder("KEY").Label(func() string {
					return a.t("参数名 ", "Argument name ") + strconv.Itoa(index+1)
				}).Style(a.projectFieldStyle()).Disabled(a.projectChangesBlocked).Style(s.MinWidth(120), s.Grow(1))
				ui.TextInput(arg.value).Placeholder("VALUE").Label(func() string {
					return a.t("参数值 ", "Argument value ") + strconv.Itoa(index+1)
				}).Style(a.projectFieldStyle()).Disabled(a.projectChangesBlocked).Style(s.MinWidth(120), s.Grow(1))
				projectRowButton(projectRemove, func() string { return a.t("删除参数", "Remove argument") }).Disabled(a.projectChangesBlocked).
					OnClick(func() { build.args.Set(slices.Delete(slices.Clone(args), index, index+1)) })
			})
		}
		a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加参数", "Add argument") }).Disabled(a.projectChangesBlocked).
			Style(s.AlignSelf(s.Start)).OnClick(func() {
			build.args.Set(append(slices.Clone(args), buildArgInput{ui.NewSignal(""), ui.NewSignal("")}))
		})
	})
}
