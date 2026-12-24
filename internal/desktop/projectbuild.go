package desktop

import (
	"maps"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/projectconfig"
)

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
	return e.tag.Get() != e.manifest.Tag || e.componentChanges() || e.dockerBuildsDirty()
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
			return a.t("所有组件共用项目绑定的目标主机。", "All components use the same project targets.")
		}).Style(muted)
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
		a.componentForm(editor)
		ui.Text("Docker Compose").Style(section)
		ui.Dynamic(func() {
			builds := editor.builds.Get()
			for index, build := range builds {
				ui.Column().Style(panel, s.Padding(20), s.Gap(16), s.MinWidth(0)).Children(func() {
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
	})
}

func (a *App) saveProjectBuilds(editor *projectEditor) {
	builds, unique := editor.buildConfiguration()
	if !unique {
		a.projects.message.Set(projectDuplicateBuildArg)
		return
	}
	manifest := editor.manifest
	manifest.Tag, manifest.Builds = editor.tag.Get(), builds
	editor.applyComponents(&manifest)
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
			if len(editor.manifest.Builds) == 0 || len(editor.compose.Get()) == 0 {
				editor.compose.Set(composeInputs(editor.manifest.Deploy.Compose.Files))
			}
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
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return a.t("构建 ", "Build ") + strconv.Itoa(index+1) }).Style(section, s.Grow(1))
		projectRowButton(projectUp, func() string { return a.t("上移", "Move up") }).
			Disabled(func() bool { return index == 0 || a.projectChangesBlocked() }).OnClick(func() { move(index - 1) })
		projectRowButton(projectDown, func() string { return a.t("下移", "Move down") }).
			Disabled(func() bool { return index == len(builds)-1 || a.projectChangesBlocked() }).OnClick(func() { move(index + 1) })
		projectRowButton(projectRemove, func() string { return a.t("删除构建", "Remove build") }).
			Disabled(func() bool { return len(builds) == 1 && len(editor.components.Get()) == 0 || a.projectChangesBlocked() }).OnClick(func() {
			if len(builds) == 1 {
				editor.compose.Set(nil)
				editor.dockerIndex.Set(0)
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
