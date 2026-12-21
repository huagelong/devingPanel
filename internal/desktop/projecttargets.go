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
	adding := ui.NewSignal(false)
	query := ui.NewSignal("")
	editing := ui.NewSignal(int64(0))
	moving := ui.NewSignal(int64(0))
	destination := ui.NewSignal("")
	ui.DialogFor(moving, func(id int64, body ui.Element) {
		closeDialog := func() { moving.Set(0) }
		move := func(position int) {
			ids := slices.Clone(editor.targetDraft.Get())
			from := slices.Index(ids, id)
			if from < 0 || position < 1 || position > len(ids) || a.projectChangesBlocked() {
				return
			}
			ids = slices.Delete(ids, from, from+1)
			editor.targetDraft.Set(slices.Insert(ids, position-1, id))
			closeDialog()
		}
		total := len(editor.targetDraft.Peek())
		a.renderDialog(body, dialogLayout{title: func() string { return a.t("移动目标主机", "Move target host") }, close: closeDialog, content: func() {
			ui.Text(environmentHostLabel(selectedHostRecord(a.hosts.entries.Peek(), id)))
			ui.Text(a.t("目标位置", "Position") + " (1–" + strconv.Itoa(total) + ")")
			ui.TextInput(destination).Label(a.t("目标位置", "Position"))
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Button(a.t("移到顶部", "Move to top")).OnClick(func() { move(1) })
				ui.Button(a.t("移到底部", "Move to bottom")).OnClick(func() { move(total) })
			})
		}, actions: func() {
			ui.PrimaryButton(a.t("移动", "Move")).Disabled(func() bool {
				position, _ := strconv.Atoi(destination.Get())
				return position < 1 || position > total || a.projectChangesBlocked()
			}).OnClick(func() { position, _ := strconv.Atoi(destination.Get()); move(position) })
		}})
	})
	selected := ui.NewSignalFunc([]int64(nil), slices.Equal)
	ui.Dialog(adding, func(body ui.Element) {
		a.renderDialog(body, dialogLayout{
			title: func() string { return a.t("添加目标主机", "Add target hosts") }, close: func() { adding.Set(false) },
			content: func() {
				ui.Dynamic(func() {
					available := unboundHosts(a.hosts.entries.Get(), editor.targetDraft.Get())
					a.hostPicker(available, selected.Get, selected.Set, a.projectChangesBlocked)
				})
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "plus", func() string {
					return a.t("添加到列表", "Add to list") + " (" + strconv.Itoa(len(selected.Get())) + ")"
				}).Disabled(func() bool { return a.projectChangesBlocked() || len(selected.Get()) == 0 }).OnClick(func() {
					ids := slices.Clone(editor.targetDraft.Get())
					ids = append(ids, selected.Get()...)
					adding.Set(false)
					query.Set("")
					editor.targetDraft.Set(ids)
				})
			},
		})
	})
	ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
		ui.Text(func() string { return a.t("目标主机", "Target hosts") }).Style(section)
		ui.Text(func() string {
			if len(editor.targetDraft.Get()) > hostPickerThreshold {
				return a.t("按列表顺序发布。清除筛选后可调整顺序。", "Release in list order. Clear the filter to reorder hosts.")
			}
			return a.t("按列表顺序发布。切换分组后默认选中首台可用主机。", "Release in list order. Changing groups selects the first available host.")
		}).Style(muted)
		ui.Show(func() bool { return len(editor.targetDraft.Get()) > hostPickerThreshold }, func() {
			a.inventorySearch(query, func() string { return a.t("筛选列表中的主机", "Filter listed hosts") })
		})
		ui.Dynamic(func() {
			draft := editor.targetDraft.Get()
			hosts := a.hosts.entries.Get()
			available := unboundHosts(hosts, draft)
			byID := make(map[int64]localstate.Host, len(hosts))
			for _, host := range hosts {
				byID[host.ID] = host
			}
			large := len(draft) > hostPickerThreshold
			var terms []string
			if large {
				terms = strings.Fields(strings.ToLower(query.Get()))
			}
			if len(hosts) > hostPickerThreshold {
				ui.Row().Style(s.Gap(12), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						return a.t("目标主机", "Target hosts") + " · " + strconv.Itoa(len(draft)) + " / " + strconv.Itoa(len(hosts))
					}).Style(muted, s.Grow(1))
					a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加目标", "Add target") }).Disabled(func() bool { return a.projectChangesBlocked() || len(available) == 0 }).OnClick(func() { selected.Set(nil); adding.Set(true) })
				})
			}
			list := func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					found := false
					for position, id := range draft {
						host, exists := byID[id]
						if !exists || !a.matchesHost(host, terms) {
							continue
						}
						found = true
						ui.Row().Style(s.Gap(8), s.Align(s.End), s.Wrap(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Padding(0, 0, 12, 0)).Children(func() {
							ui.Text(strconv.Itoa(position+1) + ".").Style(s.Padding(8, 0))
							fields := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(12))
							if a.compact.Get() {
								fields.Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Basis(s.Percent(82)))
							}
							fields.Children(func() {
								selectors := func() {
									a.targetHostSelectors(host, hosts, draft, func(id int64) {
										next := slices.Clone(draft)
										next[position] = id
										editing.Set(id)
										editor.targetDraft.Set(next)
									})
								}
								if !large {
									selectors()
									return
								}
								ui.Show(func() bool { return editing.Get() == id }, selectors, func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
										ui.Text(host.Name + " · " + a.hostGroupLabel(host.Group)).Style(s.SingleLine(true)).TooltipTruncated()
										ui.Text(host.User+"@"+host.NetworkAddress()).Style(muted, s.SingleLine(true)).TooltipTruncated()
									})
								})
							})
							controls := ui.Row().Style(s.Gap(4), s.Justify(s.End))
							if a.compact.Get() {
								controls.Style(s.Width(s.Fill))
							}
							controls.Children(func() {
								if large {
									projectRowButton(shellIcons["more"], func() string { return a.t("移动到指定位置", "Move to position") }).Disabled(func() bool { return len(terms) > 0 || a.projectChangesBlocked() }).OnClick(func() { destination.Set(strconv.Itoa(position + 1)); moving.Set(id) })
									a.toggleIcon(ui.ButtonBase().Style(ghostStyle), "edit", "check", func() bool { return editing.Get() == id }, func() string {
										if editing.Get() == id {
											return a.t("完成编辑", "Done editing")
										}
										return a.t("更换主机", "Replace host")
									}).Disabled(a.projectChangesBlocked).OnClick(func() {
										if editing.Get() == id {
											editing.Set(0)
										} else {
											editing.Set(id)
										}
									})
								}
								projectRowButton(projectUp, func() string { return a.t("上移", "Move up") }).
									Disabled(func() bool { return len(terms) > 0 || position == 0 || a.projectChangesBlocked() }).
									OnClick(func() {
										next := slices.Clone(draft)
										next[position-1], next[position] = next[position], next[position-1]
										editor.targetDraft.Set(next)
									})
								projectRowButton(projectDown, func() string { return a.t("下移", "Move down") }).Disabled(func() bool { return len(terms) > 0 || position == len(draft)-1 || a.projectChangesBlocked() }).OnClick(func() {
									next := slices.Clone(draft)
									next[position], next[position+1] = next[position+1], next[position]
									editor.targetDraft.Set(next)
								})
								projectRowButton(projectRemove, func() string { return a.t("移除", "Remove") }).Disabled(a.projectChangesBlocked).
									OnClick(func() { editor.targetDraft.Set(slices.Delete(slices.Clone(draft), position, position+1)) })
							})
						})
					}
					if !found {
						ui.Text(a.t("没有匹配的主机", "No matching hosts")).Style(muted)
					}
				})
			}
			if large {
				ui.ScrollView().Style(s.MaxHeight(400), s.Width(s.Fill)).Children(list)
			} else if len(draft) > 0 {
				list()
			}
			if len(hosts) > hostPickerThreshold {
				return
			}
			a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加目标", "Add target") }).Style(s.AlignSelf(s.Start)).Disabled(func() bool { return a.projectChangesBlocked() || len(available) == 0 }).PopoverMenuButton(func(menu *ui.Menu) {
				for _, host := range available {
					menu.Item(a.hostGroupLabel(host.Group) + " · " + environmentHostLabel(host)).OnClick(func() { editor.targetDraft.Set(append(slices.Clone(draft), host.ID)) })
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

func unboundHosts(hosts []localstate.Host, bound []int64) []localstate.Host {
	used := make(map[int64]bool, len(bound))
	for _, id := range bound {
		used[id] = true
	}
	return slices.DeleteFunc(slices.Clone(hosts), func(host localstate.Host) bool { return used[host.ID] })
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
	editor.applyComponents(&manifest)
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
				message = projectTargetsFailed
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
				a.refreshReleaseBindings(record.ID, ids)
			}
			var saved *projectEditor
			if manifest == nil && message == projectSaved {
				message = projectTargetsSaved
			}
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
					names = append(names, environmentHostLabel(host))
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
