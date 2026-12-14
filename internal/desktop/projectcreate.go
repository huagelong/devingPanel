package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (a *App) projectCreationDialog() {
	ui.DialogFor(a.projects.creationName, func(name *ui.Signal[string], dialog ui.Element) {
		dialog.Style(panel, dialogMotion, s.Width(s.Fill), s.MaxWidth(512), s.Padding(24), s.Gap(20)).Children(func() {
			a.dialogHeader(func() string { return a.t("新建项目", "New project") }, func() { a.projects.creationName.Set(nil) })
			a.buildField(name, "项目名", "Project name")
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End)).Children(func() {
				ui.Button(func() string { return a.t("取消", "Cancel") }).
					OnClick(func() { a.projects.creationName.Set(nil) })
				ui.PrimaryButton(func() string { return a.t("创建项目", "Create project") }).
					Disabled(func() bool { return a.projectChangesBlocked() || strings.TrimSpace(name.Get()) == "" }).
					OnClick(func() { a.startProjectDraft(strings.TrimSpace(name.Get())) })
			})
		})
	})
}

func (a *App) startProjectDraft(name string) {
	if a.projectChangesBlocked() {
		return
	}
	manifest := projectconfig.Manifest{
		Version: 2, Name: name, Tag: "{timestamp}",
		Builds: []projectconfig.Build{{Service: "web", Dockerfile: "Dockerfile", Platform: "auto"}},
		Deploy: projectconfig.Deploy{Compose: projectconfig.Compose{Files: []string{"compose.yaml"}}},
	}
	editor := makeProjectEditor(localstate.Project{}, manifest, nil, nil)
	editor.environment = newEnvironmentEditor(a.t("项目通用", "Project-wide"), nil)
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
	if draft.name.Get() != draft.manifest.Name {
		editor.name.Set(draft.name.Get())
	}
	if draft.tag.Get() != draft.manifest.Tag {
		editor.tag.Set(draft.tag.Get())
	}
	if draft.buildItemsDirty() {
		editor.builds = draft.builds
	}
	if !slices.Equal(draft.composeFiles(), draft.manifest.Deploy.Compose.Files) {
		editor.compose = draft.compose
	}
	if !slices.Equal(draft.targets.Get(), draft.targetDraft.Get()) {
		editor.targetDraft = draft.targetDraft
	}
}
