package desktop

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

type resourceState struct {
	width     *ui.Signal[int]
	temporary *ui.Signal[bool]
	queries   [len(pageNames)]*ui.Signal[string]
	scroll    [len(pageNames)]*ui.ScrollState
	closed    map[string]*ui.Signal[bool]
	projectID int64
}

func newResourceState() resourceState {
	state := resourceState{width: ui.NewSignal(260), temporary: ui.NewSignal(false), closed: map[string]*ui.Signal[bool]{}}
	for index := range state.queries {
		state.queries[index] = ui.NewSignal("")
		state.scroll[index] = ui.NewScrollState()
	}
	return state
}

func (a *App) restoreWorkspace(prefs localstate.Workspace) {
	if prefs.Width >= 220 && prefs.Width <= 360 {
		a.resources.width.Set(prefs.Width)
	}
	a.collapsed.Set(prefs.Collapsed)
	a.hosts.detailID.Set(prefs.HostID)
	a.containerHost.Set(prefs.ContainerHostID)
	a.resources.projectID = prefs.ProjectID
}

func (a *App) workspace() localstate.Workspace {
	return localstate.Workspace{Width: a.resources.width.Peek(), Collapsed: a.collapsed.Peek(), HostID: a.hosts.detailID.Peek(), ProjectID: a.resources.projectID, ContainerHostID: a.containerHost.Peek()}
}

func (a *App) showResources() {
	if a.resources.temporary.Peek() {
		a.menuOpen.Set(true)
	} else {
		a.collapsed.Set(false)
	}
}

func (a *App) navigation(drawer bool, quickJump func()) {
	ui.Column().Style(s.Width(48), s.NoShrink(true), s.Background(a.shellSurface), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(12, 5, 12, 6), s.Align(s.Center), s.Gap(8)).Children(func() {
		for index, name := range pageNames {
			dest := page(index)
			label := func() string { return a.t(name[0], name[1]) }
			if dest == settings {
				ui.Box().Style(s.Grow(1))
				if drawer {
					iconControl(func() *ui.SVG { return shellIcons["search"] }, func() string { return a.t("快速跳转", "Quick jump") }, quickJump).Style(muted)
				}
			}
			ui.ButtonBase().Label(label).Tooltip(label).Style(ghostStyle, s.Width(36), s.Height(36), s.Padding(0), a.resourceSelection(func() bool { return a.page.Get() == dest }, s.Palette.TextMuted)).OnClick(func() {
				a.navigate(dest)
				if !drawer && a.resources.temporary.Get() {
					a.showResources()
				}
			}).Children(func() { ui.Icon(shellIcons[pageIcons[index]]).Style(s.Width(19), s.Height(19)) })
		}
	})
}

func (a *App) resourcePane(drawer bool) {
	ui.Column().Style(s.Width(func() float32 {
		if drawer {
			return 260
		}
		return float32(a.resources.width.Get() - 6)
	}), s.NoShrink(true), s.Background(a.shellSurface), s.Gap(12), s.Padding(16, 10)).Children(func() {
		ui.Show(a.dockerReady, func() {
			ui.DynamicOn(a.page.Get, func(dest page) {
				ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Padding(0, 4)).Children(func() {
					ui.Text(func() string {
						if dest == overview {
							return a.t("快捷访问", "Quick access")
						}
						return a.t(pageNames[dest][0], pageNames[dest][1])
					}).Style(section, s.Grow(1))
					switch dest {
					case hosts:
						iconControl(func() *ui.SVG { return shellIcons["plus"] }, func() string { return a.t("添加主机", "Add host") }, func() { a.menuOpen.Set(false); a.hosts.form.Set(newHostForm(localstate.Host{})) }).Disabled(a.hostChangesBlocked)
						iconControl(func() *ui.SVG { return shellIcons["more"] }, func() string { return a.t("管理分组", "Manage groups") }, func() {
							a.menuOpen.Set(false)
							a.hosts.groupDialog.Set(&hostGroupDialog{name: ui.NewSignal(""), editing: ui.NewSignal(""), rename: ui.NewSignal(""), issue: ui.NewSignal(""), busy: ui.NewSignal(false)})
						}).Disabled(a.hostChangesBlocked)
					case projects:
						iconControl(func() *ui.SVG { return shellIcons["plus"] }, func() string { return a.t("新建项目", "New project") }, a.newProjectFromPane).Disabled(a.projectChangesBlocked)
						a.toolIcon("import", "导入", "Import").Disabled(a.projectChangesBlocked).OnClick(a.importFromPane)
					}
				})
				query := a.resources.queries[dest]
				if dest != settings {
					ui.TextInput(query).Placeholder(func() string { return a.t("搜索名称或地址", "Search name or address") }).Style(s.Height(34), s.Width(s.Fill))
				}
				ui.ScrollView().TrackScroll(a.resources.scroll[dest]).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
						if dest == settings {
							a.settingsResources()
							return
						}
						if dest == deploy {
							a.resourceRow("rocket", func() string { return a.t("全部发布历史", "All releases") }, nil, func() bool { return a.release.history.Get() && a.release.historyProject.Get() == 0 }, func() {
								a.release.historyProject.Set(0)
								a.release.historyDetails.Set(0)
								a.release.history.Set(true)
								a.menuOpen.Set(false)
							})
						}
						if dest == overview || dest == hosts || dest == containers {
							a.hostResources(dest, query)
						}
						if dest == overview || dest == projects || dest == deploy {
							a.projectResources(dest, query)
						}
					})
				})
			})
		})
	})
	if !drawer {
		a.resourceDivider()
	}
}

func (a *App) resourceDivider() {
	var start float32
	var width int
	ui.Box().Label(func() string { return a.t("调整资源栏宽度", "Resize resource pane") }).Style(s.Width(6), s.NoShrink(true), s.Cursor(s.CursorResizeEW), s.Background(a.shellSurface), s.Hover(s.Background(s.Palette.Focus))).OnPointer(func(event ui.PointerEvent) {
		if event.Button != 0 {
			return
		}
		switch event.Kind {
		case ui.PointerPress:
			if event.Clicks == 2 {
				a.resources.width.Set(260)
			}
			start, width = event.Window.X, a.resources.width.Peek()
		case ui.PointerMove:
			a.resources.width.Set(max(220, min(360, width+int(event.Window.X-start))))
		case ui.PointerCancel:
			a.resources.width.Set(width)
		}
	}).Children(func() { ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(s.Palette.Border)) })
}

func (a *App) resourceSelection(selected func() bool, idle s.Color) s.Attr {
	return s.Dynamic(func() s.Attr {
		if selected() {
			return s.Of(s.Background(a.theme.Get().Background.Mix(a.linkColor(), .13)), s.TextColor(a.linkColor()))
		}
		return s.TextColor(idle)
	})
}

func (a *App) resourceRow(icon string, label, detail func() string, selected func() bool, choose func()) ui.Element {
	height := float32(36)
	if detail != nil {
		height = 54
	}
	return ui.ButtonBase().Label(label).Style(ghostStyle, s.Width(s.Fill), s.Height(height), s.Justify(s.Start), s.Padding(0, 10), a.resourceSelection(selected, s.Palette.Text)).OnClick(choose).Children(func() {
		ui.Icon(shellIcons[icon]).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(3)).Children(func() {
			ui.Text(label).Style(s.FontWeight(s.Medium), s.SingleLine(true)).TooltipTruncated()
			if detail != nil {
				ui.Text(detail).Style(muted, s.FontSize(12), s.SingleLine(true)).TooltipTruncated()
			}
		})
	})
}

func selectedHostRecord(entries []localstate.Host, id int64) localstate.Host {
	for _, entry := range entries {
		if entry.ID == id {
			return entry
		}
	}
	if len(entries) > 0 {
		return entries[0]
	}
	return localstate.Host{}
}

func (a *App) hostResources(dest page, query *ui.Signal[string]) {
	ui.Dynamic(func() {
		if a.dataStatus.Get() == "loading" {
			a.loadingRows("正在读取主机", "Loading hosts", 3)
			return
		}
		if a.dataStatus.Get() == "error" || a.hosts.loadFailed.Get() {
			ui.Text(a.t("无法读取主机列表", "Could not load hosts")).Style(muted)
			return
		}
		entries := a.hosts.entries.Get()
		filter := strings.ToLower(strings.TrimSpace(query.Get()))
		groups := map[string][]localstate.Host{}
		var names []string
		for _, host := range entries {
			if !strings.Contains(strings.ToLower(host.Name+" "+host.NetworkAddress()+" "+host.User+" "+a.hostGroupLabel(host.Group)), filter) {
				continue
			}
			name := normalizedHostGroup(host.Group)
			if _, exists := groups[name]; !exists {
				names = append(names, name)
			}
			groups[name] = append(groups[name], host)
		}
		if dest == hosts {
			for _, name := range a.hosts.groups.Get() {
				if len(groups[name]) == 0 && strings.Contains(strings.ToLower(name), filter) {
					names = append(names, name)
				}
			}
		}
		if len(names) == 0 {
			if filter == "" {
				ui.Text(a.t("暂无主机", "No hosts yet")).Style(muted)
			} else {
				ui.Text(a.t("没有匹配的主机", "No matching hosts")).Style(muted)
			}
			return
		}
		for _, name := range names {
			label := func() string { return a.hostGroupLabel(name) }
			groupSummary := func() {
				ui.Text(label).Style(muted, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.Text(strconv.Itoa(len(groups[name]))).Style(muted)
			}
			if len(groups[name]) == 0 {
				ui.Row().Style(s.Height(32), s.Align(s.Center), s.Gap(8), s.Padding(0, 6)).Children(func() {
					ui.Box().Style(s.Width(13), s.NoShrink(true))
					groupSummary()
				})
				continue
			}
			closed := a.resources.closed[name]
			if closed == nil {
				closed = ui.NewSignal(false)
				a.resources.closed[name] = closed
			}
			ui.ButtonBase().Label(label).Style(ghostStyle, s.Justify(s.Start), s.Padding(0, 6)).OnClick(func() { closed.Set(!closed.Peek()) }).Children(func() {
				ui.Icon(projectDown).Style(s.Width(13), s.Height(13), s.Rotate(func() float32 {
					if closed.Get() {
						return -90
					}
					return 0
				}))
				groupSummary()
			})
			ui.Show(func() bool { return !closed.Get() }, func() {
				for _, host := range groups[name] {
					selected := func() bool {
						if dest == overview {
							return false
						}
						id := a.hosts.detailID.Get()
						if dest == containers {
							id = a.containerHost.Get()
						}
						return selectedHostRecord(entries, id).ID == host.ID
					}
					row := a.resourceRow("server", func() string { return host.Name }, func() string {
						snapshot := (*a.hostSnapshots.Get())[host.ID]
						status := a.t("未检测", "Unknown")
						if snapshotOnline(snapshot) {
							status = a.t("在线", "Online")
						} else if snapshot.Status != "" {
							status = a.t("离线", "Offline")
						}
						return host.NetworkAddress() + " · " + status
					}, selected, func() {
						if dest == containers {
							a.selectContainerHost(host.ID)
							return
						}
						a.openHostDetail(host.ID)
					})
					if dest == hosts {
						row.ContextMenu(func(menu *ui.Menu) { a.hostListMenu(menu, host) })
					}
					if dest == containers {
						row.Disabled(a.containerBusy)
					}
				}
			})
		}
	})
}

func projectName(entry projectSummary) string {
	if entry.name != "" {
		return entry.name
	}
	return filepath.Base(entry.Directory)
}

func (a *App) projectResources(dest page, query *ui.Signal[string]) {
	if dest == overview {
		ui.Text(func() string { return a.t("项目", "Projects") }).Style(muted, s.MarginTop(12), s.Padding(0, 8))
	}
	status := a.watchProjectListStatus()
	ui.Dynamic(func() {
		if a.dataStatus.Get() == "loading" {
			a.loadingRows("正在读取项目", "Loading projects", 2)
			return
		}
		if a.projectListFailed() {
			ui.Text(a.t("无法读取项目列表", "Could not load projects")).Style(muted)
			return
		}
		entries := a.projects.entries.Get()
		filter := strings.ToLower(strings.TrimSpace(query.Get()))
		found := false
		for _, entry := range entries {
			name := projectName(entry)
			if !strings.Contains(strings.ToLower(name+" "+entry.Directory), filter) {
				continue
			}
			found = true
			selected := func() bool {
				if dest == deploy {
					if a.release.history.Get() {
						return a.release.historyProject.Get() == entry.ID
					}
					return a.releaseSelection(entries).ID == entry.ID
				}
				editor := a.projects.editor.Get()
				return dest == projects && editor != nil && editor.record.ID == entry.ID
			}
			choose := func() {
				if dest == deploy {
					a.chooseRelease(entry)
					return
				}
				a.chooseProject(entry.Project)
			}
			row := a.resourceRow("folder", func() string { return name }, func() string {
				if loaded := status.Get(); loaded != nil && loaded.err == nil {
					for _, item := range loaded.projects {
						if item.entry.ID == entry.ID {
							if a.projectIssue(item) == "" {
								return fmt.Sprintf(a.t("就绪 · %d 台主机", "Ready · %d hosts"), item.targets)
							}
							return a.projectIssue(item)
						}
					}
				}
				return entry.Directory
			}, selected, choose).Tooltip(entry.Directory)
			if dest == deploy {
				row.Disabled(a.releaseSelectionLocked)
			} else {
				row.Disabled(a.projects.busy)
			}
			if dest == projects {
				row.ContextMenu(func(menu *ui.Menu) {
					menu.Item(a.t("编辑", "Edit")).OnClick(choose)
					menu.Item(a.t("删除", "Delete")).Danger().Disabled(a.projectChangesBlocked() || a.releaseProjectDirty(entry.ID)).OnClick(func() { a.menuOpen.Set(false); a.requestProjectDeletion(entry, name) })
				})
			}
		}
		if !found {
			if filter == "" {
				ui.Text(a.t("暂无项目", "No projects yet")).Style(muted)
			} else {
				ui.Text(a.t("没有匹配的项目", "No matching projects")).Style(muted)
			}
		}
	})
}

func (a *App) settingsResources() {
	for index, item := range a.settingsSections() {
		a.resourceRow(item.icon, func() string { return a.t(item.zh, item.en) }, nil, func() bool { return a.settingsSection.Get() == index }, func() { a.settingsSection.Set(index); a.menuOpen.Set(false) })
	}
}

type settingsItem struct {
	zh, en, icon string
	render       func()
}

func (a *App) settingsSections() []settingsItem {
	return []settingsItem{
		{"发布保留策略", "Release retention", "box", a.retentionPanel}, {"外观", "Appearance", "sun", a.appearanceSettings},
		{"镜像仓库", "Image registry", "server", a.registrySettings}, {"备份与恢复", "Backup and restore", "box", a.backupSettings},
		{"本地环境", "Local environment", "settings", a.localEnvironmentSettings}, {"安全", "Security", "lock", a.securitySettings},
	}
}
func (a *App) settingsPage() {
	items := a.settingsSections()
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(880), s.Gap(12)).Children(func() {
		ui.DynamicOn(a.settingsSection.Get, func(index int) { items[index].render() })
	})
}
