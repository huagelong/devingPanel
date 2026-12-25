package desktop

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type hostGroupDialog struct {
	name, editing, rename, envCode, issue *ui.Signal[string]
	busy                                  *ui.Signal[bool]
}

func (a *App) hostGroupEnvCode(group string) string {
	g := normalizedHostGroup(group)
	if g == "" || a.hosts.groupEnvCodes == nil {
		return ""
	}
	return a.hosts.groupEnvCodes.Get()[g]
}

func (a *App) hostGroupDisplay(group string) string {
	g := normalizedHostGroup(group)
	if g == "" {
		return a.t("默认（未分组）", "Default (Ungrouped)")
	}
	if code := a.hostGroupEnvCode(g); code != "" {
		return g + " (" + code + ")"
	}
	return g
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
				a.saveHostGroupEdit(form, group, form.rename.Get(), form.envCode.Get())
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.TextInput(form.rename).Placeholder(func() string { return a.t("分组名称", "Group name") }).OnSubmit(save).Label(func() string { return a.t("分组名称", "Group name") }).
					Style(a.projectFieldStyle(), s.Width(s.Fill)).Disabled(form.busy).AutoFocus()
				ui.TextInput(form.envCode).Placeholder(func() string { return a.t("环境代号，如 test / prod", "Env code, e.g. test / prod") }).OnSubmit(save).Label(func() string { return a.t("环境代号（可选）", "Environment code (optional)") }).
					Style(a.projectFieldStyle(), s.Width(s.Fill)).Disabled(form.busy)
			})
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
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(group).Style(s.BreakAll(true))
			code := a.hostGroupEnvCode(group)
			if code != "" {
				ui.Text(a.t("环境代号：", "Env code: ") + code + " · .devingpanel/" + code + "/").Style(muted, s.FontSize(12))
			} else {
				ui.Text(a.t("未设环境代号（默认共用根目录配置）", "No env code (uses root config)")).Style(muted, s.FontSize(12))
			}
		})
		ui.Text(func() string { return fmt.Sprintf(a.t("%d 台主机", "%d hosts"), count) }).Style(muted)
		projectRowButton(shellIcons["edit"], func() string { return a.t("编辑分组", "Edit group") }).Disabled(form.busy).
			OnClick(func() {
				form.rename.Set(group)
				form.envCode.Set(a.hostGroupEnvCode(group))
				form.issue.Set("")
				form.editing.Set(group)
			})
		projectRowButton(projectRemove, func() string { return a.t("删除分组", "Delete group") }).Disabled(form.busy).
			OnClick(func() { a.changeHostGroup(group, "", true, form.busy, form.issue, nil) })
	})
}

func (a *App) saveHostGroupEdit(form *hostGroupDialog, previous, nextName, nextEnvCode string) {
	if a.store == nil || form.busy.Get() || a.releaseWorkInProgress() {
		return
	}
	trimmedName := strings.TrimSpace(nextName)
	if trimmedName != previous && slices.Contains(a.hosts.groups.Get(), trimmedName) {
		form.issue.Set("group-duplicate")
		return
	}
	store := a.store
	form.busy.Set(true)
	form.issue.Set("")
	a.maintenanceBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		name := previous
		var err error
		if trimmedName != previous {
			name, err = store.RenameHostGroup(ctx, previous, trimmedName)
		}
		if err == nil {
			err = store.SetHostGroupEnvCode(ctx, name, nextEnvCode)
		}
		codes, _ := store.HostGroupEnvCodes(ctx)
		mygo.RunOnMain(func() {
			a.maintenanceBusy.Set(false)
			form.busy.Set(false)
			if err != nil {
				switch {
				case errors.Is(err, localstate.ErrHostGroupName):
					form.issue.Set("group-name")
				case errors.Is(err, localstate.ErrHostGroupExists):
					form.issue.Set("group-duplicate")
				case errors.Is(err, localstate.ErrHostGroupEnvCode):
					form.issue.Set("group-env-code")
				case errors.Is(err, localstate.ErrHostGroupUnavailable):
					form.issue.Set("group-rename")
				default:
					form.issue.Set("group-save")
				}
				return
			}
			if name != previous {
				a.updateHostGroup(previous, name)
			}
			if codes != nil {
				a.hosts.groupEnvCodes.Set(codes)
			}
			form.editing.Set("")
			a.notify(a.t("分组已保存 · ", "Group saved · ")+name, true)
		})
	}()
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
		codes, _ := store.HostGroupEnvCodes(ctx)
		mygo.RunOnMain(func() {
			a.maintenanceBusy.Set(false)
			busy.Set(false)
			if err != nil {
				switch {
				case errors.Is(err, localstate.ErrHostGroupName):
					issue.Set("group-name")
				case errors.Is(err, localstate.ErrHostGroupExists):
					issue.Set("group-duplicate")
				case errors.Is(err, localstate.ErrHostGroupEnvCode):
					issue.Set("group-env-code")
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
			if codes != nil {
				a.hosts.groupEnvCodes.Set(codes)
			}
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
	if a.hosts.groupEnvCodes != nil && name != "" {
		nextCodes := maps.Clone(a.hosts.groupEnvCodes.Peek())
		if code, ok := nextCodes[previous]; ok {
			delete(nextCodes, previous)
			nextCodes[name] = code
			a.hosts.groupEnvCodes.Set(nextCodes)
		}
	}
	projects := slices.Clone(a.projects.entries.Get())
	changed := false
	for i := range projects {
		if projects[i].HostGroup == previous {
			projects[i].HostGroup = name
			changed = true
		}
	}
	if changed {
		a.projects.entries.Set(projects)
	}
	if editor := a.projects.editor.Peek(); editor != nil {
		if editor.record.HostGroup == previous {
			editor.record.HostGroup = name
		}
		if editor.envGroup != nil && editor.envGroup.Peek() == previous {
			editor.envGroup.Set(name)
		}
		if editor.envRecords != nil {
			nextRecords := maps.Clone(editor.envRecords.Peek())
			if rec, ok := nextRecords[previous]; ok {
				delete(nextRecords, previous)
				rec.HostGroup = name
				nextRecords[name] = rec
				editor.envRecords.Set(nextRecords)
			}
		}
		if editor.envTargetMap != nil {
			nextTargets := maps.Clone(editor.envTargetMap.Peek())
			if ids, ok := nextTargets[previous]; ok {
				delete(nextTargets, previous)
				nextTargets[name] = ids
				editor.envTargetMap.Set(nextTargets)
			}
		}
		if editor.enabledGroups != nil {
			nextEnabled := slices.Clone(editor.enabledGroups.Peek())
			updatedEnabled := false
			for i, g := range nextEnabled {
				if g == previous {
					nextEnabled[i] = name
					updatedEnabled = true
				}
			}
			if updatedEnabled {
				editor.enabledGroups.Set(nextEnabled)
			}
		}
		if editor.envVarCountMap != nil {
			nextCounts := maps.Clone(editor.envVarCountMap.Peek())
			if count, ok := nextCounts[previous]; ok {
				delete(nextCounts, previous)
				nextCounts[name] = count
				editor.envVarCountMap.Set(nextCounts)
			}
		}
	}
}

func (a *App) hostGroupIssue(issue string) string {
	switch issue {
	case "group-name":
		return a.t("请输入 1 到 64 个字符。未分组是保留名称。", "Enter 1 to 64 characters. The name 未分组 is reserved.")
	case "group-duplicate":
		return a.t("分组名称已存在。", "This group name already exists.")
	case "group-env-code":
		return a.t("环境代号须为 1–32 位小写字母、数字、连字符或下划线，且不能与其他分组重复。", "Env code must be 1–32 lowercase letters, digits, hyphens, or underscores, and must be unique.")
	case "group-in-use":
		return a.t("该主机已绑定到项目环境，无法更换分组。请先在项目中解绑。", "This host is bound to a project environment. Unbind it before changing its group.")
	case "group-delete":
		return a.t("请先移出组内主机，再删除分组。", "Move hosts out of the group before deleting it.")
	case "group-rename":
		return a.t("无法重命名分组。请检查项目目标绑定和分组名称。", "Could not rename the group. Check project targets and the group name.")
	default:
		return a.t("无法保存分组，请重试。", "Could not save the group. Try again.")
	}
}
