package desktop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type hostGroupDialog struct {
	name, editing, rename, issue *ui.Signal[string]
	busy                         *ui.Signal[bool]
}

func normalizedHostGroup(group string) string {
	if group == "未分组" {
		return ""
	}
	return group
}

// 特殊选项与用户创建的同名分组要能分别选中。
func distinctGroupOption(label string, groups []string) string {
	for slices.Contains(groups, label) {
		label = "(" + label + ")"
	}
	return label
}

func (a *App) hostGroupLabel(group string) string {
	if normalizedHostGroup(group) == "" {
		return a.t("未分组", "Ungrouped")
	}
	return group
}

func (a *App) hostGroupField(form *hostForm) {
	creating := ui.NewSignal(false)
	name := ui.NewSignal("")
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(func() string { return a.t("分组", "Group") })
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return a.hostGroupLabel(form.group.Get()) }).Style(s.Grow(1), s.MinWidth(0), s.BreakAll(true))
			projectRowButton(projectDown, func() string { return a.t("选择分组", "Select group") }).Disabled(form.busy).
				PopoverMenuButton(func(menu *ui.Menu) {
					menu.Item(a.hostGroupLabel("")).OnClick(func() { form.group.Set("") })
					for _, group := range a.hosts.groups.Get() {
						menu.Item(group).OnClick(func() { form.group.Set(group) })
					}
				})
			projectRowButton(shellIcons["plus"], func() string { return a.t("新建分组", "New group") }).Disabled(form.busy).
				OnClick(func() { creating.Set(!creating.Get()) })
		})
		ui.Show(creating.Get, func() {
			a.hostField(name, form.busy, "新分组名称", "New group name", false)
			a.secondaryIcon("plus", "创建分组", "Create group").Disabled(form.busy).
				OnClick(func() {
					a.changeHostGroup("", name.Get(), false, form.busy, form.message, func(group string) {
						form.group.Set(group)
						name.Set("")
						creating.Set(false)
					})
				})
		})
	})
}

func (a *App) renderHostGroupDialog() {
	ui.DialogFor(a.hosts.groupDialog, func(form *hostGroupDialog, dialog ui.Element) {
		a.renderDialog(dialog, dialogLayout{
			title:          func() string { return a.t("管理分组", "Manage groups") },
			cancelLabel:    func() string { return a.t("关闭", "Close") },
			cancelIconOnly: true,
			close:          func() { a.hosts.groupDialog.Set(nil) }, busy: form.busy,
			content: func() {
				ui.Column().Style(s.Gap(10)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						label := func() string { return a.t("新分组名称", "New group name") }
						create := func() {
							a.changeHostGroup("", form.name.Get(), false, form.busy, form.issue, func(string) { form.name.Set("") })
						}
						ui.TextInput(form.name).OnSubmit(create).Placeholder(label).Label(label).Style(a.projectFieldStyle(), s.Grow(1), s.MinWidth(0)).Disabled(form.busy)
						a.primaryIcon("plus", "创建分组", "Create group").Disabled(form.busy).OnClick(create)
					})
					ui.Dynamic(func() {
						for _, group := range a.hosts.groups.Get() {
							a.hostGroupRow(form, group)
						}
					})
				})
			},
			feedback: func() {
				ui.Show(func() bool { return form.issue.Get() != "" }, func() {
					ui.Text(func() string { return a.hostGroupIssue(form.issue.Get()) }).Style(s.TextColor(s.Palette.Danger))
				})
			},
		})
	})
}

func (a *App) hostGroupRow(form *hostGroupDialog, group string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		if form.editing.Get() == group {
			save := func() {
				a.changeHostGroup(group, form.rename.Get(), false, form.busy, form.issue, func(string) { form.editing.Set("") })
			}
			ui.TextInput(form.rename).OnSubmit(save).Label(func() string { return a.t("分组名称", "Group name") }).
				Style(a.projectFieldStyle(), s.Grow(1), s.MinWidth(0)).Disabled(form.busy).AutoFocus()
			projectRowButton(shellIcons["check"], func() string { return a.t("保存", "Save") }).Disabled(form.busy).OnClick(save)
			projectRowButton(shellIcons["close"], func() string { return a.t("取消", "Cancel") }).Disabled(form.busy).
				OnClick(func() {
					form.issue.Set("")
					form.editing.Set("")
				})
			return
		}
		count := 0
		for _, host := range a.hosts.entries.Get() {
			if host.Group == group {
				count++
			}
		}
		ui.Text(group).Style(s.Grow(1), s.MinWidth(0), s.BreakAll(true))
		ui.Text(func() string { return fmt.Sprintf(a.t("%d 台主机", "%d hosts"), count) }).Style(muted)
		projectRowButton(shellIcons["edit"], func() string { return a.t("重命名分组", "Rename group") }).Disabled(form.busy).
			OnClick(func() { form.rename.Set(group); form.issue.Set(""); form.editing.Set(group) })
		projectRowButton(projectRemove, func() string { return a.t("删除分组", "Delete group") }).Disabled(form.busy).
			OnClick(func() { a.changeHostGroup(group, "", true, form.busy, form.issue, nil) })
	})
}

func (a *App) changeHostGroup(previous, input string, deleting bool, busy *ui.Signal[bool], issue *ui.Signal[string], done func(string)) {
	if a.store == nil || busy.Get() || a.releaseWorkInProgress() {
		return
	}
	if !deleting && strings.TrimSpace(input) != previous && slices.Contains(a.hosts.groups.Get(), strings.TrimSpace(input)) {
		issue.Set("group-duplicate")
		return
	}
	store := a.store
	busy.Set(true)
	issue.Set("")
	a.maintenanceBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		var name string
		var err error
		switch {
		case deleting:
			err = store.DeleteHostGroup(ctx, previous)
		case previous != "":
			name, err = store.RenameHostGroup(ctx, previous, input)
		default:
			name, err = store.CreateHostGroup(ctx, input)
		}
		mygo.RunOnMain(func() {
			a.maintenanceBusy.Set(false)
			busy.Set(false)
			if err != nil {
				switch {
				case errors.Is(err, localstate.ErrHostGroupName):
					issue.Set("group-name")
				case errors.Is(err, localstate.ErrHostGroupExists):
					issue.Set("group-duplicate")
				case errors.Is(err, localstate.ErrHostGroupUnavailable) && deleting:
					issue.Set("group-delete")
				case errors.Is(err, localstate.ErrHostGroupUnavailable):
					issue.Set("group-rename")
				default:
					issue.Set("group-save")
				}
				return
			}
			a.updateHostGroup(previous, name)
			switch {
			case deleting:
				a.notify(a.t("已删除分组 ", "Group deleted · ")+previous, true)
			case previous == "":
				a.notify(a.t("已创建分组 ", "Group created · ")+name, true)
			default:
				a.notify(a.t("分组已重命名为 ", "Group renamed to ")+name, true)
			}
			if done != nil {
				done(name)
			}
		})
	}()
}

func (a *App) updateHostGroup(previous, name string) {
	groups := slices.DeleteFunc(slices.Clone(a.hosts.groups.Get()), func(group string) bool { return group == previous })
	if name != "" {
		groups = append(groups, name)
	}
	slices.Sort(groups)
	a.hosts.groups.Set(groups)
	if previous == "" {
		return
	}
	if closed := a.resources.closed[previous]; closed != nil {
		delete(a.resources.closed, previous)
		if name != "" {
			a.resources.closed[name] = closed
		}
	}
	hosts := slices.Clone(a.hosts.entries.Get())
	for i := range hosts {
		if hosts[i].Group == previous {
			hosts[i].Group = name
		}
	}
	a.hosts.entries.Set(hosts)
	a.refreshReleaseLabels(hosts)
}

func (a *App) hostGroupIssue(issue string) string {
	switch issue {
	case "group-name":
		return a.t("请输入 1 到 64 个字符。未分组是保留名称。", "Enter 1 to 64 characters. The name 未分组 is reserved.")
	case "group-duplicate":
		return a.t("分组名称已存在。", "This group name already exists.")
	case "group-delete":
		return a.t("请先移出组内主机，再删除分组。", "Move hosts out of the group before deleting it.")
	case "group-rename":
		return a.t("无法重命名分组。请检查项目目标绑定和分组名称。", "Could not rename the group. Check project targets and the group name.")
	default:
		return a.t("无法保存分组，请重试。", "Could not save the group. Try again.")
	}
}
