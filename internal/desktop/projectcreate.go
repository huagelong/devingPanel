package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (a *App) projectCreationDialog() {
	ui.DialogFor(a.projects.creationName, func(name *ui.Signal[string], dialog ui.Element) {
		a.renderDialog(dialog, dialogLayout{
			title:   func() string { return a.t("新建项目", "New project") },
			close:   func() { a.projects.creationName.Set(nil) },
			content: func() { a.buildField(name, "项目名", "Project name") },
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "plus", func() string { return a.t("创建项目", "Create project") }).
					Disabled(func() bool { return a.projectChangesBlocked() || strings.TrimSpace(name.Get()) == "" }).
					OnClick(func() { a.startProjectDraft(strings.TrimSpace(name.Get())) })
			},
		})
	})
}

func (a *App) startProjectDraft(name string) {
	if a.projectChangesBlocked() {
		return
	}
	manifest := projectconfig.Manifest{
		Version: projectconfig.CurrentVersion, Name: name, Tag: "{timestamp}",
		Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Platform: "auto"}},
		Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
	}
	editor := makeProjectEditor(localstate.Project{}, manifest, nil, nil)
	a.projects.creationName.Set(nil)
	a.finishProject(editor, projectNoMessage, "")
}

func (a *App) selectUnconfiguredDirectory(draft *projectEditor, directory string) {
	mygo.RunOnMain(func() {
		editor := *draft
		editor.record.Directory, editor.baseline = directory, nil
		a.finishProject(&editor, projectNoMessage, "")
	})
}

func (editor *projectEditor) adoptProjectDraft(draft *projectEditor) {
	if draft.environment.expanded.Get() {
		records := editor.environment.records
		editor.environment = draft.environment
		editor.environment.records = records
		editor.tab.Set("environment")
	}
	if draft.name.Get() != draft.manifest.Name {
		editor.name.Set(draft.name.Get())
	}
	if draft.tag.Get() != draft.manifest.Tag {
		editor.tag.Set(draft.tag.Get())
	}
	// 新建草稿只包含新增项。自动移除的空镜像行不能清掉目录中已有的 Docker 配置。
	if rows := draft.components.Get(); len(rows) > 0 {
		editor.components.Set(append(slices.Clone(editor.components.Get()), rows...))
	}
	composeChanged := !slices.Equal(draft.composeFiles(), draft.manifest.Deploy.Compose.Files)
	if rows := draft.builds.Get(); len(rows) > 0 {
		firstDocker := len(editor.manifest.Builds) == 0
		addBuilds := draft.dockerBuildsDirty() || (firstDocker && composeChanged)
		if addBuilds {
			editor.builds.Set(append(slices.Clone(editor.builds.Get()), rows...))
			if draft.dockerIndex.Get() > 0 {
				editor.dockerIndex.Set(len(editor.manifest.Components) + draft.dockerIndex.Get())
			}
		}
		if composeChanged || (firstDocker && addBuilds) {
			editor.compose = draft.compose
		}
	}
	if !slices.Equal(draft.targets.Get(), draft.targetDraft.Get()) {
		editor.targetDraft = draft.targetDraft
	}
}
