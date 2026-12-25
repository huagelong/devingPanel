package desktop

import (
	"context"
	"errors"
	"fmt"
	"maps"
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

func resolveEnvConfigFile(dir, envCode, fallback string) string {
	if envCode != "" && dir != "" {
		if _, discovered, found := projectconfig.DiscoverEnvConfig(dir, envCode); found && strings.HasPrefix(discovered, projectconfig.EnvDir+"/") {
			return discovered
		}
	}
	return fallback
}

func (a *App) allSelectableHostGroups() []string {
	groups := a.hosts.groups.Get()
	seen := make(map[string]bool, len(groups))
	var all []string
	for _, g := range groups {
		n := normalizedHostGroup(g)
		if n != "" && !seen[n] {
			seen[n] = true
			all = append(all, n)
		}
	}
	return all
}

func hostsInGroup(hosts []localstate.Host, group string) []localstate.Host {
	target := normalizedHostGroup(group)
	result := make([]localstate.Host, 0)
	for _, h := range hosts {
		if normalizedHostGroup(h.Group) == target {
			result = append(result, h)
		}
	}
	return result
}

func groupHostIDs(hosts []localstate.Host, group string) []int64 {
	matched := hostsInGroup(hosts, group)
	ids := make([]int64, 0, len(matched))
	for _, h := range matched {
		ids = append(ids, h.ID)
	}
	return ids
}

func (a *App) groupHostCount(editor *projectEditor, group string) int {
	allHosts := a.hosts.entries.Get()
	if n := len(groupHostIDs(allHosts, group)); n > 0 {
		return n
	}
	if len(allHosts) == 0 && editor != nil {
		return editor.envTargetCount(group)
	}
	return 0
}

func persistEnabledGroups(ctx context.Context, store *localstate.Store, dir, configFile string, envRecordsSnap map[string]localstate.Project, envCodes map[string]string, targetByGroup map[string][]int64, next []string, seen map[string]bool, activeGroup string) (map[string]localstate.Project, []int64, []localstate.EnvironmentVariable, error) {
	nextRecords := make(map[string]localstate.Project, len(next))
	var firstErr error
	for _, g := range next {
		rec, ok := envRecordsSnap[g]
		if !ok || rec.ID == 0 {
			var err error
			rec, err = store.ImportProjectEnv(ctx, dir, g, resolveEnvConfigFile(dir, envCodes[g], configFile))
			if err != nil {
				firstErr = err
				break
			}
		}
		if err := store.SaveProjectTargets(ctx, rec.ID, targetByGroup[g]); err != nil {
			firstErr = err
			break
		}
		nextRecords[g] = rec
	}
	var removedIDs []int64
	if firstErr == nil && len(next) == 0 {
		anchor, err := store.ImportProjectEnv(ctx, dir, "", configFile)
		if err != nil {
			firstErr = err
		} else {
			nextRecords[""] = anchor
		}
	}
	if firstErr == nil {
		anchorID := int64(0)
		if len(next) == 0 {
			anchorID = nextRecords[""].ID
		}
		for oldG, oldRec := range envRecordsSnap {
			if seen[normalizedHostGroup(oldG)] || oldRec.ID == 0 || (anchorID != 0 && oldRec.ID == anchorID) {
				continue
			}
			if err := store.DeleteProject(ctx, oldRec.ID); err != nil {
				firstErr = err
				nextRecords[normalizedHostGroup(oldG)] = oldRec
			} else {
				removedIDs = append(removedIDs, oldRec.ID)
			}
		}
	}
	if len(removedIDs) > 0 {
		_ = removeQueuedHostCredentials(ctx, store, removeHostCredential)
	}
	if firstErr != nil && len(next) == 0 {
		if anchor, ok := nextRecords[""]; ok && anchor.ID != 0 {
			if _, existed := envRecordsSnap[""]; !existed {
				_ = store.DeleteProject(ctx, anchor.ID)
			}
		}
	}
	var activeVars []localstate.EnvironmentVariable
	if firstErr == nil && activeGroup != "" {
		if rec, ok := nextRecords[activeGroup]; ok && rec.ID != 0 {
			if vars, err := store.ProjectEnvironment(ctx, rec.ID); err == nil {
				activeVars = vars
			}
		}
	}
	return nextRecords, removedIDs, activeVars, firstErr
}

func (a *App) applyEnabledGroups(editor *projectEditor, chosen []string) {
	if editor == nil || a.projectChangesBlocked() {
		return
	}
	seen := make(map[string]bool, len(chosen))
	next := make([]string, 0, len(chosen))
	for _, g := range chosen {
		n := normalizedHostGroup(g)
		if n != "" && !seen[n] {
			seen[n] = true
			next = append(next, n)
		}
	}
	allHosts := slices.Clone(a.hosts.entries.Peek())
	targetByGroup := make(map[string][]int64, len(next))
	for _, g := range next {
		targetByGroup[g] = groupHostIDs(allHosts, g)
	}
	prevActive := editor.currentEnvGroupPeek()
	activeGroup := ""
	if len(next) > 0 {
		if slices.Contains(next, prevActive) {
			activeGroup = prevActive
		} else {
			activeGroup = next[0]
		}
	}
	projectSaved := editor.record.ID != 0
	if !projectSaved || a.store == nil {
		if editor.enabledGroups != nil {
			editor.enabledGroups.Set(next)
		}
		if editor.envTargetMap != nil {
			editor.envTargetMap.Set(targetByGroup)
		}
		if editor.envGroup != nil {
			editor.envGroup.Set(activeGroup)
		}
		if editor.targets != nil {
			editor.targets.Set(slices.Clone(targetByGroup[activeGroup]))
		}
		if editor.targetDraft != nil {
			editor.targetDraft.Set(slices.Clone(targetByGroup[activeGroup]))
		}
		if activeGroup != prevActive || activeGroup == "" {
			editor.environment.resetDraft()
			editor.environment.records.Set(nil)
		}
		if editor.envVarCountMap != nil {
			counts := make(map[string]int, len(next))
			oldCounts := editor.envVarCountMap.Peek()
			for _, g := range next {
				counts[g] = oldCounts[g]
			}
			editor.envVarCountMap.Set(counts)
		}
		if a.projects.envDialog.Peek() != "" && !slices.Contains(next, normalizedHostGroup(a.projects.envDialog.Peek())) {
			a.projects.envDialog.Set("")
		}
		return
	}
	store := a.store
	dir := editor.record.Directory
	configFile := editor.configFilePath()
	envName := editor.manifest.Name
	valid := editor.baseline != nil
	var envRecordsSnap map[string]localstate.Project
	if editor.envRecords != nil {
		envRecordsSnap = maps.Clone(editor.envRecords.Peek())
	}
	envCodes := make(map[string]string, len(next))
	for _, g := range next {
		envCodes[g] = a.hostGroupEnvCode(g)
	}
	a.projects.operation.Set(a.t("正在更新主机分组", "Updating host groups"))
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		nextRecords, removedIDs, activeVars, firstErr := persistEnabledGroups(ctx, store, dir, configFile, envRecordsSnap, envCodes, targetByGroup, next, seen, activeGroup)
		mygo.RunOnMain(func() {
			a.projects.operation.Set("")
			a.projects.busy.Set(false)
			if firstErr != nil {
				a.projects.message.Set(projectTargetsFailed)
				return
			}
			if editor.enabledGroups != nil {
				editor.enabledGroups.Set(next)
			}
			if editor.envRecords != nil {
				editor.envRecords.Set(nextRecords)
			}
			if editor.envTargetMap != nil {
				editor.envTargetMap.Set(targetByGroup)
			}
			if editor.envGroup != nil {
				editor.envGroup.Set(activeGroup)
			}
			if editor.targets != nil {
				editor.targets.Set(slices.Clone(targetByGroup[activeGroup]))
			}
			if editor.targetDraft != nil {
				editor.targetDraft.Set(slices.Clone(targetByGroup[activeGroup]))
			}
			if activeGroup != prevActive || activeGroup == "" {
				editor.environment.resetDraft()
			}
			editor.environment.records.Set(activeVars)
			if editor.envVarCountMap != nil {
				oldCounts := editor.envVarCountMap.Peek()
				counts := make(map[string]int, len(next))
				for _, g := range next {
					counts[g] = oldCounts[g]
				}
				if activeGroup != "" {
					counts[activeGroup] = len(activeVars)
				}
				editor.envVarCountMap.Set(counts)
			}
			if a.projects.envDialog.Peek() != "" && !slices.Contains(next, normalizedHostGroup(a.projects.envDialog.Peek())) {
				a.projects.envDialog.Set("")
			}
			if len(removedIDs) > 0 {
				entries := slices.DeleteFunc(slices.Clone(a.projects.entries.Get()), func(entry projectSummary) bool {
					return slices.Contains(removedIDs, entry.ID)
				})
				a.projects.entries.Set(entries)
				if slices.Contains(removedIDs, editor.record.ID) {
					if rec, ok := nextRecords[activeGroup]; ok && rec.ID != 0 {
						editor.record = rec
					} else {
						for _, rec := range nextRecords {
							editor.record = rec
							break
						}
					}
					a.resources.projectID = editor.record.ID
				}
			}
			for _, rec := range nextRecords {
				if rec.ID != 0 {
					a.upsertProjectEntry(rec, envName, valid)
				}
			}
		})
	}()
}

func (a *App) removeEnabledGroup(editor *projectEditor, group string) {
	if editor == nil || editor.enabledGroups == nil || a.projectChangesBlocked() {
		return
	}
	g := normalizedHostGroup(group)
	next := slices.DeleteFunc(slices.Clone(editor.enabledGroups.Peek()), func(item string) bool {
		return normalizedHostGroup(item) == g
	})
	if vCount := editor.envVarCount(g); vCount > 0 {
		a.showConfirmation(mygo.MessageOptions{
			Title:              a.t("移出主机分组？", "Remove host group?"),
			Message:            a.hostGroupDisplay(g),
			Detail:             fmt.Sprintf(a.t("该分组下的 %d 个环境变量及对应凭据将一并删除，无法恢复。", "%d environment variables and their credentials in this group will also be deleted and cannot be recovered."), vCount),
			Buttons:            []string{a.t("取消", "Cancel"), a.t("确认移出", "Remove")},
			DestructiveButtons: []int{1},
		}, []string{"delete"}, func(choice int) {
			if choice == 1 && a.projects.editor.Peek() == editor {
				a.applyEnabledGroups(editor, next)
			}
		})
		return
	}
	a.applyEnabledGroups(editor, next)
}

func (a *App) projectGroupPickerDialog() {
	ui.Dialog(a.projects.groupPicker, func(body ui.Element) {
		editor := a.projects.editor.Peek()
		if editor == nil {
			a.projects.groupPicker.Set(false)
			return
		}
		initial := slices.DeleteFunc(slices.Clone(editor.projectEnabledGroups()), func(g string) bool {
			return normalizedHostGroup(g) == ""
		})
		draft := ui.NewSignalFunc(slices.Clone(initial), slices.Equal)
		query := ui.NewSignal("")
		onlySelected := ui.NewSignal(false)
		hasVars := func(g string) bool {
			return editor.envVarCount(g) > 0
		}
		a.renderDialog(body, dialogLayout{
			title: func() string { return a.t("选择主机分组", "Select host groups") },
			close: func() { a.projects.groupPicker.Set(false) },
			content: func() {
				ui.Column().Style(s.Gap(10), s.MinWidth(0)).Children(func() {
					all := a.allSelectableHostGroups()
					// 确保项目已启用的命名分组（即使当前组内暂无主机）也在列表中可见并可取消勾选。
					for _, g := range initial {
						n := normalizedHostGroup(g)
						if n != "" && !slices.Contains(all, n) {
							all = append(all, n)
						}
					}
					if len(all) == 0 {
						ui.Text(a.t("还没有可用的主机或分组。请先前往「主机」页添加。", "No hosts or groups available yet. Add them on the Hosts page first.")).Style(muted)
						a.namedAction(ui.Button(""), "server", func() string { return a.t("前往主机页", "Go to Hosts") }).
							Style(s.AlignSelf(s.Start)).
							OnClick(func() {
								a.projects.groupPicker.Set(false)
								a.navigate(hosts)
							})
						return
					}
					matchingGroups := func() []string {
						q := strings.ToLower(strings.TrimSpace(query.Get()))
						selectedOnly := onlySelected.Get()
						draftNow := draft.Get()
						var matched []string
						for _, g := range all {
							if selectedOnly && !slices.Contains(draftNow, g) {
								continue
							}
							display := a.hostGroupDisplay(g)
							if q != "" && !strings.Contains(strings.ToLower(display), q) && !strings.Contains(strings.ToLower(g), q) {
								continue
							}
							matched = append(matched, g)
						}
						return matched
					}
					a.inventorySearch(query, func() string { return a.t("搜索主机分组", "Search host groups") })
					if len(all) > 6 {
						ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.Text(func() string {
								return fmt.Sprintf(a.t("已选 %d / %d", "%d / %d selected"), len(draft.Get()), len(all))
							}).Style(muted, s.FontSize(12), s.Grow(1), s.MinWidth(0))
							ui.ButtonBase().Label(func() string { return a.t("只看已选", "Selected only") }).
								Style(ghostStyle, s.Height(28), s.Padding(0, 8), s.BorderWidth(1), s.Radius(6),
									s.Dynamic(func() s.Attr {
										if onlySelected.Get() {
											return s.Of(s.BorderColor(a.linkColor()), s.Background(a.theme.Get().Background.Mix(a.linkColor(), .12)), s.TextColor(a.linkColor()))
										}
										return s.Of(s.BorderColor(s.Palette.Border), s.TextColor(s.Palette.Text))
									})).
								OnClick(func() { onlySelected.Set(!onlySelected.Peek()) }).
								Children(func() { ui.Text(func() string { return a.t("只看已选", "Selected only") }).Style(s.FontSize(12)) })
							ui.ButtonBase().Label(func() string { return a.t("全选匹配", "Select matches") }).
								Style(ghostStyle, s.Height(28), s.Padding(0, 8)).
								Disabled(a.projectChangesBlocked).
								OnClick(func() {
									cur := slices.Clone(draft.Peek())
									for _, g := range matchingGroups() {
										if !slices.Contains(cur, g) {
											cur = append(cur, g)
										}
									}
									draft.Set(cur)
								}).
								Children(func() { ui.Text(func() string { return a.t("全选匹配", "Select matches") }).Style(s.FontSize(12)) })
							ui.ButtonBase().Label(func() string { return a.t("取消匹配", "Clear matches") }).
								Style(ghostStyle, s.Height(28), s.Padding(0, 8)).
								Disabled(a.projectChangesBlocked).
								OnClick(func() {
									matched := matchingGroups()
									cur := slices.DeleteFunc(slices.Clone(draft.Peek()), func(g string) bool {
										return slices.Contains(matched, g)
									})
									draft.Set(cur)
								}).
								Children(func() { ui.Text(func() string { return a.t("取消匹配", "Clear matches") }).Style(s.FontSize(12)) })
						})
					}
					ui.ScrollView().Style(s.MaxHeight(340), s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6)).Children(func() {
						ui.Dynamic(func() {
							draftNow := draft.Get()
							matched := matchingGroups()
							hosts := a.hosts.entries.Get()
							ui.Column().Style(s.Width(s.Fill)).Children(func() {
								if len(matched) == 0 {
									ui.Text(a.t("没有匹配的主机分组", "No matching host groups")).Style(muted, s.Padding(12))
									return
								}
								for i, g := range matched {
									group := g
									display := a.hostGroupDisplay(group)
									hostCount := 0
									for _, h := range hosts {
										if normalizedHostGroup(h.Group) == group {
											hostCount++
										}
									}
									groupHasVars := hasVars(group)
									checked := ui.NewSignal(slices.Contains(draftNow, group))
									row := ui.Row().Style(s.Padding(8, 12), s.Align(s.Center), s.Gap(10), s.MinWidth(0))
									if i < len(matched)-1 {
										row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
									}
									row.Children(func() {
										ui.Checkbox(checked, "").Disabled(a.projectChangesBlocked).
											OnChange(func() {
												cur := slices.Clone(draft.Peek())
												if checked.Peek() {
													if !slices.Contains(cur, group) {
														cur = append(cur, group)
													}
												} else {
													cur = slices.DeleteFunc(cur, func(item string) bool { return item == group })
												}
												draft.Set(cur)
											})
										ui.Text(display).Style(s.FontWeight(s.Medium), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).TooltipTruncated()
										detail := fmt.Sprintf(a.t("%d 台主机", "%d hosts"), hostCount)
										if groupHasVars {
											detail += a.t(" · 已有变量", " · Has vars")
										}
										ui.Text(detail).Style(muted, s.FontSize(12), s.NoShrink(true))
									})
								}
							})
						})
					})
				})
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "check", func() string {
					return fmt.Sprintf(a.t("确认 (%d)", "Confirm (%d)"), len(draft.Get()))
				}).Disabled(a.projectChangesBlocked).OnClick(func() {
					chosen := slices.Clone(draft.Peek())
					var removedWithVars []string
					totalVars := 0
					for _, g := range initial {
						if !slices.Contains(chosen, g) {
							if vCount := editor.envVarCount(g); vCount > 0 {
								removedWithVars = append(removedWithVars, a.hostGroupDisplay(g))
								totalVars += vCount
							}
						}
					}
					a.projects.groupPicker.Set(false)
					if len(removedWithVars) > 0 {
						a.showConfirmation(mygo.MessageOptions{
							Title:              a.t("移出主机分组？", "Remove host group?"),
							Message:            strings.Join(removedWithVars, "、"),
							Detail:             fmt.Sprintf(a.t("所选移出分组下的 %d 个环境变量及对应凭据将一并删除，无法恢复。", "%d environment variables and their credentials in the removed groups will also be deleted and cannot be recovered."), totalVars),
							Buttons:            []string{a.t("取消", "Cancel"), a.t("确认移出", "Remove")},
							DestructiveButtons: []int{1},
						}, []string{"delete"}, func(choice int) {
							if choice == 1 && a.projects.editor.Peek() == editor {
								a.applyEnabledGroups(editor, chosen)
							}
						})
						return
					}
					a.applyEnabledGroups(editor, chosen)
				})
			},
		})
	})
}

func (a *App) editorEnvOptions(editor *projectEditor) []string {
	return editor.projectEnabledGroups()
}

func (a *App) selectEditorEnvGroup(editor *projectEditor, targetGroup string) {
	a.switchEditorEnvGroup(editor, targetGroup, nil)
}

func (a *App) switchEditorEnvGroup(editor *projectEditor, targetGroup string, onReady func()) {
	targetGroup = normalizedHostGroup(targetGroup)
	if a.projectChangesBlocked() {
		return
	}
	if targetGroup == editor.currentEnvGroupPeek() {
		if onReady != nil {
			onReady()
		}
		return
	}
	perform := func() {
		if editor.envGroup != nil {
			editor.envGroup.Set(targetGroup)
		}
		editor.environment.resetDraft()
		editor.environment.scope.Set(0)
		var saved []int64
		if editor.envTargetMap != nil {
			saved = editor.envTargetMap.Peek()[targetGroup]
		}
		if editor.targets != nil {
			editor.targets.Set(slices.Clone(saved))
		}
		if editor.targetDraft != nil {
			editor.targetDraft.Set(slices.Clone(saved))
		}
		rec := editor.activeEnvRecordPeek()
		if rec.ID == 0 || a.store == nil {
			editor.environment.records.Set(nil)
			if onReady != nil {
				onReady()
			}
			return
		}
		if onReady != nil {
			onReady()
		}
		store := a.store
		a.projects.operation.Set(a.t("正在切换环境", "Switching environment"))
		a.projects.busy.Set(true)
		a.projects.message.Set(projectNoMessage)
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			variables, err := store.ProjectEnvironment(ctx, rec.ID)
			cancel()
			mygo.RunOnMain(func() {
				if a.projects.editor.Peek() == editor && editor.currentEnvGroupPeek() == targetGroup {
					if err != nil {
						a.projects.message.Set(projectDatabaseError)
					} else {
						editor.environment.records.Set(variables)
					}
				}
				a.projects.operation.Set("")
				a.projects.busy.Set(false)
			})
		}()
	}
	if editor.envDirty() {
		a.showConfirmation(mygo.MessageOptions{
			Title:   a.t("切换环境？", "Switch environment?"),
			Message: a.t("当前环境有未保存的目标主机或环境变量修改，切换将放弃未保存修改。", "Current environment has unsaved target host or variable changes. Switching will discard them."),
			Buttons: []string{a.t("取消", "Cancel"), a.t("放弃并切换", "Discard and switch")},
		}, []string{"check"}, func(choice int) {
			if choice == 1 && a.projects.editor.Peek() == editor {
				perform()
			}
		})
		return
	}
	perform()
}

func editorTargetGroup(editor *projectEditor, hosts []localstate.Host) (allowed string, mixed bool) {
	byID := make(map[int64]localstate.Host, len(hosts))
	for _, h := range hosts {
		byID[h.ID] = h
	}
	projectGroup := editor.currentEnvGroup()
	draftGroups := map[string]bool{}
	for _, id := range editor.targetDraft.Get() {
		if h, ok := byID[id]; ok {
			draftGroups[normalizedHostGroup(h.Group)] = true
		}
	}
	if len(draftGroups) > 1 {
		return projectGroup, true
	}
	if projectGroup != "" {
		if len(draftGroups) == 1 && !draftGroups[projectGroup] {
			return projectGroup, true
		}
		return projectGroup, false
	}
	for g := range draftGroups {
		return g, false
	}
	return "", false
}

func (a *App) projectTargetForm(editor *projectEditor) {
	a.projectTargetSection(editor)
}

func (a *App) projectTargetSection(editor *projectEditor) {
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
							group, _ := editorTargetGroup(editor, a.hosts.entries.Get())
							available := unboundHostsInGroup(a.hosts.entries.Get(), editor.targetDraft.Get(), group)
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
			return a.t("按列表顺序发布，仅可选当前主机分组内的主机。", "Release in list order. Only hosts in this group can be selected.")
		}).Style(muted)
		ui.Show(func() bool { return len(editor.targetDraft.Get()) > hostPickerThreshold }, func() {
			a.inventorySearch(query, func() string { return a.t("筛选列表中的主机", "Filter listed hosts") })
		})
		ui.Dynamic(func() {
			draft := editor.targetDraft.Get()
			hosts := a.hosts.entries.Get()
			allowedGroup, mixedGroups := editorTargetGroup(editor, hosts)
			available := unboundHostsInGroup(hosts, draft, allowedGroup)
			byID := make(map[int64]localstate.Host, len(hosts))
			for _, host := range hosts {
				byID[host.ID] = host
			}
			if mixedGroups {
				ui.Column().Style(s.Padding(12, 16), s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Warning)).Children(func() {
					ui.Text(a.t("同一项目环境只能绑定同一分组的主机，请移除其他分组主机后再保存。", "A project environment can only bind hosts from the same group. Remove hosts from other groups before saving.")).Style(s.TextColor(s.Palette.Warning))
				})
			}
			large := len(draft) > hostPickerThreshold
			var terms []string
			if large {
				terms = strings.Fields(strings.ToLower(query.Get()))
			}
			if len(hosts) > hostPickerThreshold {
				ui.Row().Style(s.Gap(12), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						return a.t("目标主机", "Target hosts") + " · " + a.hostGroupDisplay(allowedGroup) + " · " + strconv.Itoa(len(draft))
					}).Style(muted, s.Grow(1))
					ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
						a.addAllGroupTargetsButton(editor, available)
						a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加目标", "Add target") }).Disabled(func() bool { return a.projectChangesBlocked() || len(available) == 0 }).OnClick(func() { selected.Set(nil); adding.Set(true) })
					})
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
									a.targetHostSelectors(host, hosts, draft, allowedGroup, func(id int64) {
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
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				a.addAllGroupTargetsButton(editor, available)
				a.namedAction(ui.Button(""), "plus", func() string { return a.t("添加目标", "Add target") }).Style(s.AlignSelf(s.Start)).Disabled(func() bool { return a.projectChangesBlocked() || len(available) == 0 }).PopoverMenuButton(func(menu *ui.Menu) {
					for _, host := range available {
						menu.Item(environmentHostLabel(host)).OnClick(func() { editor.targetDraft.Set(append(slices.Clone(draft), host.ID)) })
					}
				})
			})
			if len(hosts) == 0 {
				a.notice("请先添加主机。", "Add a host first.")
			} else if len(draft) == 0 && len(available) == 0 {
				a.notice("当前主机分组下没有可用主机，请在「主机」页添加或切换分组。", "No hosts in this group. Add hosts on the Hosts page or switch groups.")
			}
		})
		ui.Text(func() string {
			return a.t("目标绑定只保存在本机，项目配置文件不含主机信息。", "Target bindings are stored locally, outside the project file.")
		}).Style(muted, s.Background(s.Palette.Surface), s.Padding(12, 16), s.Radius(6))
	})
}

func (a *App) addAllGroupTargetsButton(editor *projectEditor, available []localstate.Host) {
	if len(available) <= 1 {
		return
	}
	a.namedAction(ui.Button(""), "layers", func() string {
		return fmt.Sprintf(a.t("添加本组全部主机 (%d)", "Add all in group (%d)"), len(available))
	}).Disabled(a.projectChangesBlocked).OnClick(func() {
		current := slices.Clone(editor.targetDraft.Peek())
		for _, host := range available {
			if !slices.Contains(current, host.ID) {
				current = append(current, host.ID)
			}
		}
		editor.targetDraft.Set(current)
	})
}

func unboundHostsInGroup(hosts []localstate.Host, bound []int64, group string) []localstate.Host {
	used := make(map[int64]bool, len(bound))
	for _, id := range bound {
		used[id] = true
	}
	target := normalizedHostGroup(group)
	return slices.DeleteFunc(slices.Clone(hosts), func(host localstate.Host) bool {
		return used[host.ID] || normalizedHostGroup(host.Group) != target
	})
}

func unboundHosts(hosts []localstate.Host, bound []int64) []localstate.Host {
	used := make(map[int64]bool, len(bound))
	for _, id := range bound {
		used[id] = true
	}
	return slices.DeleteFunc(slices.Clone(hosts), func(host localstate.Host) bool { return used[host.ID] })
}

// 同一项目环境只允许绑定同一分组的主机。
func (a *App) targetHostSelectors(current localstate.Host, hosts []localstate.Host, bound []int64, allowedGroup string, replace func(int64)) {
	candidates := make([]localstate.Host, 0, len(hosts))
	for _, h := range hosts {
		if h.ID != current.ID && slices.Contains(bound, h.ID) {
			continue
		}
		if normalizedHostGroup(h.Group) != normalizedHostGroup(allowedGroup) {
			continue
		}
		candidates = append(candidates, h)
	}
	aliases := hostChoiceLabels(candidates)
	selected := ""
	for i, h := range candidates {
		if h.ID == current.ID {
			selected = aliases[i]
			break
		}
	}
	col := ui.Column().Style(s.Gap(6), s.MinWidth(0))
	if a.compact.Get() {
		col.Style(s.Width(s.Fill))
	} else {
		col.Style(s.Grow(1), s.Basis(0))
	}
	col.Children(func() {
		label := a.t("主机别名", "Host alias") + " · " + a.hostGroupDisplay(current.Group)
		alias := ui.NewSignal(selected)
		ui.Text(label)
		ui.Combobox(alias, aliases).Label(label).Style(a.projectFieldStyle(), s.Width(s.Fill)).Disabled(a.projectChangesBlocked).OnChange(func() {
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
	}).Disabled(func() bool {
		_, mixed := editorTargetGroup(editor, a.hosts.entries.Get())
		return a.projectChangesBlocked() || editor.record.Directory == "" || mixed
	})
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
	editor.applyModeToManifest(&manifest)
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
		if _, mixed := editorTargetGroup(editor, a.hosts.entries.Get()); mixed {
			a.projects.operation.Set("")
			a.projects.busy.Set(false)
			a.projects.message.Set(projectMixedHostGroups)
			return
		}
		confirmation = a.projectTargetsConfirmation(editor.targets.Get(), ids)
	}
	store := a.store
	configFile := editor.configFilePath()
	envGroup := editor.currentEnvGroupPeek()
	activeRec := editor.activeEnvRecordPeek()
	envCode := a.hostGroupEnvCode(envGroup)
	enabledSnap := slices.Clone(editor.projectEnabledGroups())
	hostsSnap := slices.Clone(a.hosts.entries.Peek())
	envCodesByGroup := make(map[string]string, len(enabledSnap))
	for _, g := range enabledSnap {
		envCodesByGroup[g] = a.hostGroupEnvCode(g)
	}
	var envRecordsSnap map[string]localstate.Project
	if editor.envRecords != nil {
		envRecordsSnap = maps.Clone(editor.envRecords.Peek())
	}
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
			configFile, err = projectconfig.NormalizeConfigFile(configFile)
			if err != nil {
				a.finishProjectError(err)
				return
			}
			source, err = projectconfig.SaveFile(editor.record.Directory, configFile, editor.baseline, *manifest)
			if err != nil {
				a.finishProjectError(err)
				return
			}
		}
		message := projectSaved
		record := editor.record
		var initialTargets []int64
		var variables []localstate.EnvironmentVariable
		var synced map[string]localstate.Project
		createdTargets := make(map[string][]int64)
		createdRecords := make(map[string]localstate.Project)
		if record.ID == 0 {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			var err error
			if len(enabledSnap) > 0 && !slices.Contains(enabledSnap, envGroup) {
				envGroup = enabledSnap[0]
				envCode = envCodesByGroup[envGroup]
			}
			record, err = store.ImportProjectEnv(ctx, record.Directory, envGroup, resolveEnvConfigFile(record.Directory, envCode, configFile))
			if err == nil {
				activeRec = record
				createdRecords[envGroup] = record
				autoIDs := groupHostIDs(hostsSnap, envGroup)
				if targetsChanged {
					autoIDs = ids
				}
				if len(autoIDs) > 0 {
					err = store.SaveProjectTargets(ctx, record.ID, autoIDs)
					createdTargets[envGroup] = autoIDs
				}
				if err == nil {
					initialTargets, err = store.ProjectTargets(ctx, record.ID)
				}
			}
			if err == nil {
				for _, g := range enabledSnap {
					if g == envGroup {
						continue
					}
					rec, gErr := store.ImportProjectEnv(ctx, record.Directory, g, resolveEnvConfigFile(record.Directory, envCodesByGroup[g], configFile))
					if gErr != nil {
						err = gErr
						break
					}
					gIDs := groupHostIDs(hostsSnap, g)
					if len(gIDs) > 0 {
						if gErr = store.SaveProjectTargets(ctx, rec.ID, gIDs); gErr != nil {
							err = gErr
							break
						}
					}
					createdRecords[g] = rec
					createdTargets[g] = gIDs
				}
			}
			if err == nil {
				variables, err = store.ProjectEnvironment(ctx, record.ID)
			}
			cancel()
			if err != nil {
				message = projectIndexAfterYAML
				record = editor.record
			}
		} else if manifest != nil {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			var err error
			synced, err = a.syncRootConfigFiles(ctx, store, envRecordsSnap, record.ID, configFile)
			cancel()
			if err != nil {
				message = projectIndexAfterYAML
			}
		}
		if targetsChanged && message == projectSaved {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			var err error
			if activeRec.ID == 0 {
				envCfg := resolveEnvConfigFile(record.Directory, envCode, configFile)
				activeRec, err = store.ImportProjectEnv(ctx, record.Directory, envGroup, envCfg)
			}
			if err == nil {
				err = store.SaveProjectTargets(ctx, activeRec.ID, ids)
			}
			cancel()
			if err != nil {
				if errors.Is(err, localstate.ErrMixedHostGroups) {
					message = projectMixedHostGroups
				} else {
					message = projectTargetsFailed
					if manifest != nil {
						message = projectTargetSaveAfterYAML
					}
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
			if editor.envRecords != nil {
				nextRecords := maps.Clone(editor.envRecords.Peek())
				if nextRecords == nil {
					nextRecords = make(map[string]localstate.Project)
				}
				if synced != nil {
					for g, rec := range synced {
						nextRecords[g] = rec
					}
				}
				for g, rec := range createdRecords {
					nextRecords[g] = rec
				}
				if activeRec.ID != 0 {
					nextRecords[envGroup] = activeRec
				}
				editor.envRecords.Set(nextRecords)
			}
			if editor.enabledGroups != nil && activeRec.ID != 0 {
				curEnabled := editor.enabledGroups.Peek()
				if !slices.Contains(curEnabled, envGroup) {
					editor.enabledGroups.Set(append(slices.Clone(curEnabled), envGroup))
				}
			}
			if synced != nil {
				a.applySyncedConfigEntries(synced)
			}
			entryName := editor.manifest.Name
			if manifest != nil {
				entryName = manifest.Name
			}
			for _, rec := range createdRecords {
				if rec.ID != 0 {
					a.upsertProjectEntry(rec, entryName, editor.baseline != nil || manifest != nil)
				}
			}
			if activeRec.ID != 0 {
				a.upsertProjectEntry(activeRec, entryName, editor.baseline != nil || manifest != nil)
			}
			if targetsChanged && message == projectSaved {
				editor.targets.Set(ids)
				if editor.envTargetMap != nil {
					nextTargets := maps.Clone(editor.envTargetMap.Peek())
					if nextTargets == nil {
						nextTargets = make(map[string][]int64)
					}
					nextTargets[envGroup] = slices.Clone(ids)
					for g, gIDs := range createdTargets {
						if g != envGroup {
							nextTargets[g] = slices.Clone(gIDs)
						}
					}
					editor.envTargetMap.Set(nextTargets)
				}
				a.refreshReleaseBindings(activeRec.ID, ids)
			} else if editor.record.ID == 0 && record.ID != 0 && editor.envTargetMap != nil {
				nextTargets := maps.Clone(editor.envTargetMap.Peek())
				if nextTargets == nil {
					nextTargets = make(map[string][]int64)
				}
				for g, gIDs := range createdTargets {
					nextTargets[g] = slices.Clone(gIDs)
				}
				nextTargets[envGroup] = slices.Clone(initialTargets)
				editor.envTargetMap.Set(nextTargets)
			}
			var saved *projectEditor
			if manifest == nil && message == projectSaved {
				message = projectTargetsSaved
			}
			if manifest != nil {
				record.ConfigFile = configFile
				updated := *editor
				updated.manifest, updated.baseline = *manifest, source
				updated.initialMode = deriveReleaseMode(manifest.Components, manifest.Builds)
				updated.record = record
				updated.configFile.Set(record.ManifestFile())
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
	}
	return mygo.MessageOptions{
		Parent: a.window, Title: a.t("确认目标主机绑定", "Confirm target hosts"),
		Message: a.t("保存这次目标主机变更？", "Save these changes to the target hosts?"),
		Detail:  detail, Buttons: []string{a.t("取消", "Cancel"), a.t("确认保存", "Confirm save")},
		DefaultButton: 0, CancelButton: 0,
	}
}
