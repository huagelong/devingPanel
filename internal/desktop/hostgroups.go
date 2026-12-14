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

func (a *App) hostGroupToolbar() {
	ui.Show(func() bool { return a.dataStatus.Get() == "ready" && !a.hosts.loadFailed.Get() }, func() {
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				groups := a.hosts.groups.Get()
				all := distinctGroupOption(a.t("全部分组", "All groups"), groups)
				ungrouped := distinctGroupOption(a.hostGroupLabel(""), groups)
				options := append([]string{all}, groups...)
				if slices.ContainsFunc(a.hosts.entries.Get(), func(host localstate.Host) bool { return normalizedHostGroup(host.Group) == "" }) {
					options = append(options, ungrouped)
				}
				current := all
				if group := a.hosts.groupFilter.Get(); group != nil {
					current = *group
					if current == "" {
						current = ungrouped
					}
				}
				selected := ui.NewSignal(current)
				ui.Select(selected, options).Label(a.t("主机分组", "Host group")).Style(s.MaxWidth(160), a.projectFieldStyle()).OnChange(func() {
					value := selected.Get()
					if value == all {
						a.hosts.groupFilter.Set(nil)
						return
					}
					if value == ungrouped {
						value = ""
					}
					a.hosts.groupFilter.Set(&value)
				})
			})
			actionWithIcon(ui.Button(""), "settings", func() string { return a.t("管理分组", "Manage groups") }).
				Disabled(a.releaseWorkInProgress).OnClick(func() {
				a.hosts.groupDialog.Set(&hostGroupDialog{
					name: ui.NewSignal(""), editing: ui.NewSignal(""), rename: ui.NewSignal(""),
					issue: ui.NewSignal(""), busy: ui.NewSignal(false),
				})
			})
		})
	})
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
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Button(func() string { return a.hostGroupLabel(form.group.Get()) }).
				Style(s.Grow(1), s.MinWidth(0), s.Justify(s.Start)).Label(func() string { return a.t("分组", "Group") }).Disabled(form.busy).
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
			actionWithIcon(ui.Button(""), "plus", func() string { return a.t("创建分组", "Create group") }).Disabled(form.busy).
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
		dialog.Style(dialogMotion, s.Width(s.Fill), s.MaxWidth(512), s.MaxHeight(s.Percent(94)), s.Padding(24), s.Gap(16)).
			Children(func() {
				a.dialogHeader(func() string { return a.t("管理分组", "Manage groups") }, func() {
					if !form.busy.Get() {
						a.hosts.groupDialog.Set(nil)
					}
				})
				ui.ScrollView().Style(s.MinHeight(0), s.Shrink(1)).Children(func() {
					ui.Column().Style(s.Gap(10)).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							label := func() string { return a.t("新分组名称", "New group name") }
							create := func() {
								a.changeHostGroup("", form.name.Get(), false, form.busy, form.issue, func(string) { form.name.Set("") })
							}
							ui.TextInput(form.name).OnSubmit(create).Placeholder(label).Label(label).Style(a.projectFieldStyle(), s.Grow(1), s.MinWidth(0)).Disabled(form.busy)
							actionWithIcon(ui.PrimaryButton(""), "plus", func() string { return a.t("创建分组", "Create group") }).Disabled(form.busy).OnClick(create)
						})
						ui.Dynamic(func() {
							for _, group := range a.hosts.groups.Get() {
								a.hostGroupRow(form, group)
							}
						})
					})
				})
				ui.Show(func() bool { return form.issue.Get() != "" }, func() {
					ui.Text(func() string { return a.hostGroupIssue(form.issue.Get()) }).Style(s.TextColor(s.Palette.Danger))
				})
				ui.Button(func() string { return a.t("关闭", "Close") }).Style(s.AlignSelf(s.End)).Disabled(form.busy).
					OnClick(func() { a.hosts.groupDialog.Set(nil) })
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
	a.release.busy.Set(true)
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
			a.release.busy.Set(false)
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
	if filter := a.hosts.groupFilter.Get(); filter != nil && *filter == previous {
		if name == "" {
			a.hosts.groupFilter.Set(nil)
		} else {
			a.hosts.groupFilter.Set(&name)
		}
	}
	hosts := slices.Clone(a.hosts.entries.Get())
	for i := range hosts {
		if hosts[i].Group == previous {
			hosts[i].Group = name
		}
	}
	a.hosts.entries.Set(hosts)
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
