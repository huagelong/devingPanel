package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) newProjectFromPane() {
	a.leaveProject(func() { a.projects.creationName.Set(ui.NewSignal("")) })
}

func (a *App) importFromPane() { a.leaveProject(a.importProject) }

func (a *App) chooseProject(record localstate.Project) {
	if a.projects.busy.Peek() {
		return
	}
	if editor := a.projects.editor.Peek(); editor != nil && editor.record.ID == record.ID {
		a.navigate(projects)
		return
	}
	a.leaveProject(func() { a.openProject(record); a.navigate(projects) })
}

func (a *App) leaveProject(next func()) {
	if a.projects.busy.Peek() {
		return
	}
	a.menuOpen.Set(false)
	editor := a.projects.editor.Peek()
	if editor == nil || editor.record.ID != 0 && !editor.dirty() {
		next()
		return
	}
	buttons := []string{a.t("取消", "Cancel"), a.t("放弃修改", "Discard changes")}
	detail := a.t("切换项目后，未保存的修改将丢失。", "Switching projects discards unsaved changes.")
	if editor.environment.name.Get() != "" || editor.environment.value.Get() != "" {
		detail = a.t("如需保留环境变量，请取消切换，先在环境变量页保存。", "To keep environment changes, cancel and save them in Environment first.")
	} else if editor.record.Directory != "" && !a.projectChangesBlocked() {
		buttons = append(buttons, a.t("保存并切换", "Save and switch"))
	}
	a.showConfirmation(mygo.MessageOptions{
		Title: a.t("项目有未保存的修改", "Unsaved project changes"), Message: editor.name.Get(),
		Detail: detail, Buttons: buttons, DestructiveButtons: []int{1},
	}, []string{"undo", "save"}, func(choice int) {
		if a.projects.editor.Peek() != editor || a.projects.busy.Peek() {
			return
		}
		switch choice {
		case 1:
			next()
		case 2:
			a.projects.afterSave = next
			a.saveAllProject(editor)
			if !a.projects.busy.Peek() {
				a.projects.afterSave = nil
			}
		}
	})
}
