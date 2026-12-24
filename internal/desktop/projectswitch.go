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
	a.confirmLeaveProject(next, false)
}

func (a *App) handleClose(event *mygo.CloseEvent) {
	quitRequested := a.windowBehavior.quitRequested
	a.windowBehavior.quitRequested = false
	if a.updater.relaunching || a.windowBehavior.forceQuit {
		return
	}
	if a.windowBehavior.settings.Peek().MinimizeToTray && !quitRequested {
		if a.hideToTray() {
			event.PreventDefault()
			return
		}
	}
	editor := a.projects.editor.Peek()
	unsaved := editor != nil && (editor.record.ID == 0 || editor.dirty())
	active := a.releaseWorkInProgress() || a.releaseRunning() || a.projects.busy.Peek()
	if !active && !unsaved {
		return
	}
	event.PreventDefault()
	if a.confirmingExit || a.confirmation.Peek() != nil || a.backupRestoring.Peek() || a.projects.busy.Peek() {
		return
	}
	if active || a.screenLock.locked.Peek() {
		detail := ""
		if unsaved {
			detail = a.t("退出会丢失未保存的修改。", "Quitting discards unsaved changes.")
		}
		if active {
			detail += a.t("操作尚未结束，退出可能中断任务。请重新打开客户端核实远端结果。", " An operation may be interrupted. Reopen the app to verify the remote result.")
		}
		options := mygo.MessageOptions{Parent: a.window, Title: a.t("退出客户端？", "Quit app?"), Message: detail, Buttons: []string{a.t("取消", "Cancel"), a.t("确认退出", "Quit")}, DestructiveButtons: []int{1}}
		a.confirmingExit = true
		go func() {
			reply, err := mygo.Dialog.Message(options)
			mygo.RunOnMain(func() {
				a.confirmingExit = false
				if err == nil && reply.Button == 1 && !a.backupRestoring.Peek() && !a.projects.busy.Peek() {
					a.window.Destroy()
				}
			})
		}()
		return
	}
	a.navigate(projects)
	a.confirmLeaveProject(func() { a.window.Destroy() }, true)
}

func (a *App) confirmLeaveProject(next func(), closing bool) {
	editor := a.projects.editor.Peek()
	if editor == nil || editor.record.ID != 0 && !editor.dirty() {
		next()
		return
	}
	buttons := []string{a.t("取消", "Cancel"), a.t("放弃修改", "Discard changes")}
	detail := a.t("切换项目后，未保存的修改将丢失。", "Switching projects discards unsaved changes.")
	save := a.t("保存并切换", "Save and switch")
	if closing {
		buttons[1] = a.t("放弃并退出", "Discard and quit")
		detail = a.t("退出后，未保存的项目修改将丢失。", "Quitting discards unsaved project changes.")
		save = a.t("保存并退出", "Save and quit")
	}
	if editor.environment.dirty() {
		detail = a.t("如需保留环境变量，请取消并先在环境变量页保存。", "To keep environment changes, cancel and save them in Environment first.")
	} else if editor.record.Directory != "" && !a.projectChangesBlocked() {
		buttons = append(buttons, save)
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
