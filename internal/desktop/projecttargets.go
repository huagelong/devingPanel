package desktop

import (
	"context"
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

func (a *App) projectTargetForm(editor *projectEditor) {
	ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
		ui.Text(func() string { return a.t("目标主机", "Target hosts") }).Style(section)
		ui.Text(func() string {
			return a.t("按列表顺序发布。切换分组后默认选中首台可用主机。", "Release in list order. Changing groups selects the first available host.")
		}).Style(muted)
		ui.Dynamic(func() {
			draft := editor.targetDraft.Get()
			hosts := a.hosts.entries.Get()
			for position, id := range draft {
				index := slices.IndexFunc(hosts, func(h localstate.Host) bool { return h.ID == id })
				if index < 0 {
					continue
				}
				host := hosts[index]
				ui.Row().Style(s.Gap(8), s.Align(s.End), s.Wrap(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Padding(0, 0, 12, 0)).Children(func() {
					ui.Text(strconv.Itoa(position+1) + ".").Style(s.Padding(8, 0))
					fields := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(12))
					if a.compact.Get() {
						fields.Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Basis(s.Percent(82)))
					}
					fields.Children(func() {
						a.targetHostSelectors(host, hosts, draft, func(id int64) {
							next := slices.Clone(draft)
							next[position] = id
							editor.targetDraft.Set(next)
						})
					})
					controls := ui.Row().Style(s.Gap(4), s.Justify(s.End))
					if a.compact.Get() {
						controls.Style(s.Width(s.Fill))
					}
					controls.Children(func() {
						projectRowButton(projectUp, func() string { return a.t("上移", "Move up") }).
							Disabled(func() bool { return position == 0 || a.projectChangesBlocked() }).
							OnClick(func() {
								next := slices.Clone(draft)
								next[position-1], next[position] = next[position], next[position-1]
								editor.targetDraft.Set(next)
							})
						projectRowButton(projectDown, func() string { return a.t("下移", "Move down") }).Disabled(func() bool { return position == len(draft)-1 || a.projectChangesBlocked() }).OnClick(func() {
							next := slices.Clone(draft)
							next[position], next[position+1] = next[position+1], next[position]
							editor.targetDraft.Set(next)
						})
						projectRowButton(projectRemove, func() string { return a.t("移除", "Remove") }).Disabled(a.projectChangesBlocked).
							OnClick(func() { editor.targetDraft.Set(slices.Delete(slices.Clone(draft), position, position+1)) })
					})
				})
			}
			available := slices.DeleteFunc(slices.Clone(hosts), func(host localstate.Host) bool { return slices.Contains(draft, host.ID) })
			a.secondaryIcon("plus", "添加目标", "Add target").Style(s.AlignSelf(s.Start)).Disabled(func() bool { return a.projectChangesBlocked() || len(available) == 0 }).PopoverMenuButton(func(menu *ui.Menu) {
				for _, host := range available {
					menu.Item(a.hostGroupLabel(host.Group) + " · " + host.Name + " · " + host.NetworkAddress()).OnClick(func() { editor.targetDraft.Set(append(slices.Clone(draft), host.ID)) })
				}
			})
			if len(hosts) == 0 {
				a.notice("请先添加主机。", "Add a host first.")
			}
		})
		ui.Text(func() string {
			return a.t("目标绑定只保存在本机，项目配置文件不含主机信息。", "Target bindings are stored locally, outside the project file.")
		}).Style(muted, s.Background(s.Palette.Surface), s.Padding(12, 16), s.Radius(6))
	})
}

// 每台主机只能绑定一次，切换分组时排除其他行已选的主机。
func (a *App) targetHostSelectors(current localstate.Host, hosts []localstate.Host, bound []int64, replace func(int64)) {
	groups := []string{}
	available := map[string][]localstate.Host{}
	for _, h := range hosts {
		if h.ID != current.ID && slices.Contains(bound, h.ID) {
			continue
		}
		group := normalizedHostGroup(h.Group)
		if len(available[group]) == 0 {
			groups = append(groups, group)
		}
		available[group] = append(available[group], h)
	}
	ungrouped := distinctGroupOption(a.hostGroupLabel(""), groups)
	if i := slices.Index(groups, ""); i >= 0 {
		groups[i] = ungrouped
		available[ungrouped] = available[""]
	}
	currentGroup := normalizedHostGroup(current.Group)
	if currentGroup == "" {
		currentGroup = ungrouped
	}
	group := ui.NewSignal(currentGroup)
	field := func(label string, selected *ui.Signal[string], options []string, change func()) {
		col := ui.Column().Style(s.Gap(6), s.MinWidth(0))
		if a.compact.Get() {
			col.Style(s.Width(s.Fill))
		} else {
			col.Style(s.Grow(1), s.Basis(0))
		}
		col.Children(func() {
			ui.Text(label)
			ui.Combobox(selected, options).Label(label).Style(a.projectFieldStyle(), s.Width(s.Fill)).Disabled(a.projectChangesBlocked).OnChange(change)
		})
	}
	field(a.t("主机组", "Host group"), group, groups, func() {
		if candidates := available[group.Get()]; len(candidates) > 0 && group.Get() != currentGroup {
			replace(candidates[0].ID)
		}
	})
	ui.DynamicOn(group.Get, func(name string) {
		candidates := available[name]
		aliases := hostChoiceLabels(candidates)
		selected := ""
		for i, h := range candidates {
			if h.ID == current.ID {
				selected = aliases[i]
				break
			}
		}
		alias := ui.NewSignal(selected)
		field(a.t("主机别名", "Host alias"), alias, aliases, func() {
			if i := slices.Index(aliases, alias.Get()); i >= 0 {
				replace(candidates[i].ID)
			}
		})
	})
}

func (a *App) projectTargetActionsBar(editor *projectEditor) {
	locked := func() bool {
		return a.projectChangesBlocked() || slices.Equal(editor.targets.Get(), editor.targetDraft.Get())
	}
	a.actionButton(ui.PrimaryButton(""), "save", func() string { return a.t("保存本机绑定", "Save local targets") }, func() string { return a.t("正在保存绑定", "Saving targets") }, a.projects.busy, func() {
		if editor.record.ID == 0 {
			a.saveAllProject(editor)
			return
		}
		a.saveProjectSettings(editor, nil, true)
	}).Disabled(func() bool { return a.projectChangesBlocked() || editor.record.Directory == "" })
	ui.Show(func() bool { return !slices.Equal(editor.targets.Get(), editor.targetDraft.Get()) }, func() {
		a.secondaryIcon("undo", "放弃修改", "Discard changes").
			Disabled(locked).OnClick(func() { editor.targetDraft.Set(slices.Clone(editor.targets.Get())) })
	})
}

func (a *App) saveAllProject(editor *projectEditor) {
	a.saveProjectDraft(editor, true)
}

func (a *App) saveProjectDraft(editor *projectEditor, bindTargets bool) {
	builds, unique := editor.buildConfiguration()
	if !unique {
		editor.tab.Set("build")
		a.projects.message.Set(projectDuplicateBuildArg)
		return
	}
	manifest := editor.manifest
	manifest.Name, manifest.Tag, manifest.Builds = editor.name.Get(), editor.tag.Get(), builds
	manifest.Deploy.Compose.Files = editor.composeFiles()
	a.saveProjectSettings(editor, &manifest, bindTargets)
}

func (a *App) saveProjectSettings(editor *projectEditor, manifest *projectconfig.Manifest, bindTargets bool) {
	if a.projectChangesBlocked() || editor.record.Directory == "" || (editor.record.ID == 0 && manifest == nil) {
		return
	}
	a.projects.operation.Set(a.t("正在保存项目", "Saving project"))
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	ids := slices.Clone(editor.targetDraft.Get())
	targetsChanged := bindTargets && !slices.Equal(editor.targets.Get(), ids)
	var confirmation mygo.MessageOptions
	if targetsChanged {
		if scope := editor.environment.scope.Get(); scope != 0 && !slices.Contains(ids, scope) && editor.environment.dirty() {
			editor.tab.Set("environment")
			editor.environment.message.Set(a.t("解绑前，请先保存或放弃此主机的变量修改。", "Save or discard this host's variable changes before unbinding."))
			a.projects.operation.Set("")
			a.projects.busy.Set(false)
			return
		}
		confirmation = a.projectTargetsConfirmation(editor.targets.Get(), ids)
		for _, variable := range editor.environment.records.Get() {
			if !slices.Contains(editor.targets.Get(), variable.HostID) && slices.Contains(ids, variable.HostID) {
				for _, host := range a.hosts.entries.Get() {
					if host.ID == variable.HostID {
						confirmation.Detail += "\n" + a.t("重新生效：", "Reactivating: ") + environmentHostLabel(host) + " · " + variable.Name
					}
				}
			}
		}
	}
	store := a.store
	go func() {
		if targetsChanged {
			reply, err := a.confirmAction(confirmation, "save")
			if err != nil {
				a.finishProject(nil, projectTargetConfirmError, "")
				return
			}
			if reply.Button != 1 {
				a.finishProject(nil, projectNoMessage, "")
				return
			}
		}
		var source []byte
		if manifest != nil {
			var err error
			source, err = projectconfig.Save(editor.record.Directory, editor.baseline, *manifest)
			if err != nil {
				a.finishProjectError(err)
				return
			}
		}
		message := projectSaved
		record := editor.record
		var initialTargets []int64
		var variables []localstate.EnvironmentVariable
		if record.ID == 0 {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			var err error
			record, err = store.ImportProject(ctx, record.Directory)
			if err == nil {
				initialTargets, err = store.ProjectTargets(ctx, record.ID)
			}
			if err == nil {
				variables, err = store.ProjectEnvironment(ctx, record.ID)
			}
			cancel()
			if err != nil {
				message = projectIndexAfterYAML
				record = editor.record
			}
		}
		if targetsChanged && message == projectSaved {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			err := store.SaveProjectTargets(ctx, record.ID, ids)
			cancel()
			if err != nil {
				message = projectDatabaseError
				if manifest != nil {
					message = projectTargetSaveAfterYAML
				}
			}
		}
		mygo.RunOnMain(func() {
			if editor.record.ID == 0 && record.ID != 0 {
				editor.targets.Set(initialTargets)
				if bindTargets && !targetsChanged {
					editor.targetDraft.Set(slices.Clone(initialTargets))
				}
			}
			if targetsChanged && message == projectSaved {
				editor.targets.Set(ids)
			}
			var saved *projectEditor
			if manifest != nil {
				updated := *editor
				updated.manifest, updated.baseline = *manifest, source
				updated.record = record
				if editor.record.ID == 0 && record.ID != 0 {
					updated.environment.records.Set(variables)
				}
				saved = &updated
			}
			a.finishProject(saved, message, "")
		})
	}()
}

func (a *App) projectTargetsConfirmation(previous, next []int64) mygo.MessageOptions {
	hosts := a.hosts.entries.Get()
	hostList := func(ids []int64) string {
		names := make([]string, 0, len(ids))
		for _, id := range ids {
			for _, host := range hosts {
				if host.ID == id {
					names = append(names, host.Name+" · "+host.NetworkAddress())
					break
				}
			}
		}
		if len(names) == 0 {
			return a.t("无", "None")
		}
		return strings.Join(names, "\n")
	}
	removed := slices.DeleteFunc(slices.Clone(previous), func(id int64) bool { return slices.Contains(next, id) })
	detail := a.t("保存后的发布顺序", "Release order after saving") + "\n" + hostList(next)
	if len(removed) > 0 {
		detail += "\n\n" + a.t("将取消绑定", "Hosts to unbind") + "\n" + hostList(removed)
		detail += "\n" + a.t("解绑后保留主机专属变量，可在环境变量页删除。重新绑定后会再次生效。", "Host variables are retained until deleted in Environment. Rebinding activates them again.")
	}
	return mygo.MessageOptions{
		Parent: a.window, Title: a.t("确认目标主机绑定", "Confirm target hosts"),
		Message: a.t("保存这次目标主机变更？", "Save these changes to the target hosts?"),
		Detail:  detail, Buttons: []string{a.t("取消", "Cancel"), a.t("确认保存", "Confirm save")},
		DefaultButton: 0, CancelButton: 0,
	}
}
