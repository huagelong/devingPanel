package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) newProjectFromPane() {
	a.leaveProject(func() { a.projects.creation.Set(newProjectCreationDraft()) })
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
	if a.confirmation.Peek() != nil || a.backupRestoring.Peek() || a.projects.busy.Peek() {
		return
	}
	if active || a.screenLock.locked.Peek() {
		a.confirmExit(unsaved, active)
		return
	}
	a.navigate(projects)
	a.confirmLeaveProject(func() { a.destroyWindow() }, true)
}

func (a *App) confirmExit(unsaved, active bool) {
	var headline, detail string
	switch {
	case active && unsaved:
		headline = a.t("操作尚未结束，退出可能中断任务。", "An operation is still running and may be interrupted.")
		detail = a.t("退出会丢失未保存的修改。请重新打开客户端核实远端结果。", "Quitting discards unsaved changes. Reopen the app to verify the remote result.")
	case active:
		headline = a.t("操作尚未结束，退出可能中断任务。", "An operation is still running and may be interrupted.")
		detail = a.t("请重新打开客户端核实远端结果。", "Reopen the app to verify the remote result.")
	case unsaved:
		headline = a.t("退出会丢失未保存的修改。", "Quitting discards unsaved changes.")
	}
	options := mygo.MessageOptions{
		Title:              a.t("退出客户端？", "Quit app?"),
		Message:            headline,
		Detail:             detail,
		Buttons:            []string{a.t("取消", "Cancel"), a.t("确认退出", "Quit")},
		DestructiveButtons: []int{1},
	}
	a.presentConfirmation(&confirmation{
		options:         options,
		allowWhenLocked: true,
		render: func(body ui.Element, choose func(int)) {
			a.renderDialog(body, dialogLayout{
				title:       func() string { return options.Title },
				close:       func() { choose(0) },
				cancelLabel: func() string { return options.Buttons[0] },
				content:     func() { dialogWarning(headline, detail) },
				actions: func() {
					a.namedAction(ui.PrimaryButton(""), "check", func() string { return options.Buttons[1] }).
						Style(destructiveAction).
						OnClick(func() { choose(1) })
				},
			})
		},
		onResult: func(choice int) {
			if choice == 1 && !a.backupRestoring.Peek() && !a.projects.busy.Peek() {
				a.destroyWindow()
			}
		},
	})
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
