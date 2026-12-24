package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

type dockerContainer struct {
	ID, Names, Image, Status, State, Ports string
}

type dockerContainerUsage struct {
	ID, CPUPerc, MemUsage string
}

type dockerImage struct {
	ID, Repository, Tag, Size, CreatedAt string
}

type containerInventory struct {
	refreshing         *ui.Signal[bool]
	containers         []dockerContainer
	images             []dockerImage
	instance           string
	cleanupUnavailable bool
	imageProtection    map[string]bool
	retainedTagIDs     map[string]bool
	usedImages         map[string]bool
	usedImageRefs      map[string]map[string]bool
	usedTagIDs         map[string]bool
	usage              map[string]dockerContainerUsage
	status             hostcheck.Status
	err                string
}

func (inventory *containerInventory) updating() bool {
	return inventory != nil && inventory.refreshing != nil && inventory.refreshing.Get()
}

func readContainerInventory(ctx context.Context, store *localstate.Store, host localstate.Host, imagesTab bool) containerInventory {
	if host.Fingerprint == "" {
		return containerInventory{err: "fingerprint"}
	}
	auth, err := hostAuth(host, "", hostKey{})
	if err != nil {
		return containerInventory{err: hostCredentialError(host.Auth)}
	}
	client, closeClient, status, err := connectSSHHost(ctx, store, host, host.Fingerprint, auth)
	if err != nil {
		return containerInventory{err: "fingerprint"}
	}
	if client == nil {
		return containerInventory{status: status}
	}
	defer closeClient()
	containers, err := remoteCommand(client, "docker", "container", "ls", "--all", "--no-trunc", "--format", "{{json .}}")
	if err != nil {
		return containerInventory{err: "inventory"}
	}
	var inventory containerInventory
	if !decodeDockerRows(containers, &inventory.containers) {
		return containerInventory{err: "inventory"}
	}
	if imagesTab {
		images, err := remoteCommand(client, "docker", "image", "ls", "--no-trunc", "--format", "{{json .}}")
		if err != nil || !decodeDockerRows(images, &inventory.images) {
			return containerInventory{err: "images"}
		}
		inventory.usedImages, inventory.usedImageRefs = readUsedImages(client, inventory.containers)
		inventory.cleanupUnavailable = !inventory.addDanglingImages(func(args ...string) ([]byte, error) { return remoteCommand(client, args...) })
		if len(inventory.images) > 0 {
			inventory.instance, _ = dockerCleanupInstance(client)
			inventory.imageProtection, _ = store.ProtectedImageReferences(ctx, inventory.instance, 0)
		} else {
			inventory.imageProtection = map[string]bool{}
		}
		return inventory
	}
	if len(inventory.containers) > 0 {
		data, err := remoteCommand(client, "docker", "stats", "--no-stream", "--no-trunc", "--format", "{{json .}}")
		var usage []dockerContainerUsage
		if err == nil && decodeDockerRows(data, &usage) {
			inventory.usage = make(map[string]dockerContainerUsage, len(usage))
			for _, sample := range usage {
				inventory.usage[sample.ID] = sample
			}
		}
	}
	return inventory
}

func decodeDockerRows[T any](output []byte, rows *[]T) bool {
	for line := range bytes.SplitSeq(bytes.TrimSpace(output), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var row T
		if err := json.Unmarshal(line, &row); err != nil {
			return false
		}
		*rows = append(*rows, row)
	}
	return true
}

func (a *App) containersPage() {
	ui.Dynamic(func() {
		hosts := a.hosts.entries.Get()
		if len(hosts) == 0 {
			a.containerHeading(nil)
			switch {
			case a.dataStatus.Get() == "loading":
				a.loadingRows("正在读取主机", "Loading hosts", 3)
			case a.dataStatus.Get() == "error" || a.hosts.loadFailed.Get():
				a.notice("无法读取主机", "Could not read hosts")
			default:
				a.notice("当前没有容器或镜像", "No containers or images to show")
			}
			return
		}
		a.containerInventoryPanel(hosts)
	})
}

func (a *App) containerHeading(cleanup func()) {
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return a.t("容器", "Containers") }).Style(title, s.Grow(1))
		if cleanup != nil {
			a.namedAction(ui.Button(""), "clean", func() string { return a.t("清理所选主机磁盘", "Clean up selected host") }).
				Style(s.NoShrink(true)).Disabled(func() bool { return a.containerBusy.Get() || a.releaseWorkInProgress() }).OnClick(cleanup)
		}
	})
}

func (a *App) containerInventoryPanel(hosts []localstate.Host) {
	refresh := ui.NewSignal(0)
	selectedHost := func() localstate.Host {
		return selectedHostRecord(hosts, a.containerHost.Get())
	}
	result := a.watchContainerInventory(func() localstate.Host {
		refresh.Get()
		return selectedHost()
	}, a.containerImages.Get)
	page, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	review := ui.NewSignal[*cleanupReview](nil)
	a.diskCleanupDialog(review, a.executeDiskCleanup)
	a.containerHeading(func() { a.requestDiskCleanup(page, selectedHost(), review) })
	a.containerInventoryView(selectedHost, result, func() { refresh.Set(refresh.Get() + 1) }, func() {
		a.containerHostSelect(hosts)
	})
}

func (a *App) containerHostSelect(hosts []localstate.Host) {
	labels := hostChoiceLabels(hosts)
	if len(hosts) > hostPickerThreshold {
		for index, host := range hosts {
			labels[index] = fmt.Sprintf("%s · %s · #%d", environmentHostLabel(host), a.hostGroupLabel(host.Group), host.ID)
		}
	}
	selected := ui.NewSignal(labels[0])
	ui.Watch(a.containerHost.Get, func(id, _ int64) {
		index := slices.IndexFunc(hosts, func(host localstate.Host) bool { return host.ID == id })
		selected.Set(labels[max(0, index)])
	})
	label := func() string { return a.t("切换主机", "Switch host") }
	field := hostDropdown(selected, labels, len(hosts)).Label(label).Disabled(a.containerBusy).Style(a.projectFieldStyle())
	if len(hosts) > hostPickerThreshold {
		field.Style(s.Width(s.Fill), s.MaxWidth(406), s.MinWidth(0)).Tooltip(selected.Get)
	} else {
		field.Style(s.MinWidth(100), s.MaxWidth(180)).Tooltip(label)
	}
	field.OnChange(func() {
		if index := slices.Index(labels, selected.Peek()); index >= 0 {
			a.selectContainerHost(hosts[index].ID)
		}
	})
}

func (a *App) selectContainerHost(id int64) {
	if target := a.containerLog.Get(); target != nil && target.host.ID != id {
		a.containerLog.Set(nil)
	}
	a.feedback.Set(nil)
	a.containerHost.Set(id)
	a.menuOpen.Set(false)
}

func (a *App) containerInventoryView(selectedHost func() localstate.Host, result *ui.Signal[*containerInventory], refresh, hostControl func()) {
	query := ui.NewSignal("")
	imageQuery := ui.NewSignal("")
	imageFilter := ui.NewSignal(0)
	selected := ui.NewMemo(selectedHost)
	ui.Watch(selected.Get, func(_, _ localstate.Host) {
		query.Set("")
		imageQuery.Set("")
		imageFilter.Set(0)
	})
	ui.Row().Style(s.Gap(16), s.Wrap(true), s.Align(s.Center), s.Padding(0, 0, 8),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		hostControl()
		underlineTab(func() string { return a.t("容器", "Containers") }, func() bool { return !a.containerImages.Get() }, func() { a.containerImages.Set(false) })
		underlineTab(func() string { return a.t("镜像", "Images") }, a.containerImages.Get, func() { a.containerImages.Set(true) })
		ui.Box().Style(s.Grow(1))
		a.refreshControl(func() string { return a.t("刷新", "Refresh") }, refresh, func() bool { return result.Get() == nil || result.Get().updating() })
	})
	a.containerOperationFeedback()
	ui.Dynamic(func() {
		inventory := result.Get()
		if inventory != nil && (inventory.status != "" || inventory.err != "") {
			ui.Column().Style(panel, s.Align(s.Center)).Children(func() {
				a.renderContainerInventory(inventory, nil)
				a.namedAction(ui.Button(""), "refresh", func() string { return a.t("重试", "Retry") }).OnClick(refresh)
			})
			return
		}
		a.renderContainerInventory(inventory, func() {
			host := selectedHost()
			if a.containerImages.Get() {
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Row().Style(s.Gap(12), s.Wrap(true), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Basis(320), s.MinWidth(0), s.Gap(4)).Children(func() {
							ui.Text(a.t("镜像", "Images")).Style(section)
							ui.Text(func() string {
								return fmt.Sprintf(a.t("每个项目在此主机保留最近 %s 个可回滚版本。勾选未使用的标签可批量删除。", "Each project keeps its latest %s rollback versions on this host. Select unused tags to delete them."), a.retention.count.Get())
							}).Style(muted)
						})
						a.namedAction(ui.Button(""), "clean", func() string { return a.t("清理悬空镜像", "Prune dangling images") }).
							Style(s.NoShrink(true)).
							Disabled(func() bool { return inventory.updating() || a.containerBusy.Get() || a.releaseWorkInProgress() }).
							OnClick(func() { a.requestImageCleanup(host, inventory) })
					})
					a.filteredImageList(inventory, host, imageQuery, imageFilter)
				})
			} else if len(inventory.containers) == 0 {
				a.notice("此主机暂无容器", "No containers on this host")
			} else {
				a.filteredContainerList(inventory, host, query)
			}
		})
	})
}

func (a *App) filteredImageList(inventory *containerInventory, host localstate.Host, query *ui.Signal[string], filter *ui.Signal[int]) {
	inventory.retainedTagIDs = make(map[string]bool)
	inventory.usedTagIDs = make(map[string]bool)
	for _, image := range inventory.images {
		if !image.untagged() && protectedImageTag(inventory.imageProtection, image.reference()) {
			inventory.retainedTagIDs[image.ID] = true
		}
		if !image.untagged() && protectedImageTag(inventory.usedImageRefs[image.ID], image.reference()) {
			inventory.usedTagIDs[image.ID] = true
		}
	}
	ui.Column().Style(s.Padding(0), s.Gap(10)).Children(func() {
		a.inventorySearch(query, func() string { return a.t("搜索镜像名、标签或 ID", "Search image name, tag or ID") })
		labels := []string{a.t("全部", "All"), a.t("已引用", "Referenced"), a.t("未使用", "Unused"), a.t("悬空", "Dangling"), a.t("其他", "Other")}
		categories := make([]int, len(inventory.images))
		counts := make([]int, len(labels))
		counts[0] = len(inventory.images)
		for index, image := range inventory.images {
			category := 4
			switch {
			case inventory.containerUses(image) || inventory.releaseProtects(image):
				category = 1
			case image.untagged():
				category = 3
			case a.imageProtectionReason(image, inventory) == "":
				category = 2
			}
			categories[index] = category
			counts[category]++
		}
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			for index, label := range labels {
				underlineTab(func() string { return fmt.Sprintf("%s %d", label, counts[index]) }, func() bool { return filter.Get() == index }, func() { filter.Set(index) })
			}
		})
		ui.Dynamic(func() {
			terms := strings.Fields(strings.ToLower(query.Get()))
			current := *inventory
			current.images = nil
			for index, image := range inventory.images {
				if (filter.Get() == 0 || filter.Get() == categories[index]) && matchesInventory(image.reference()+" "+image.ID, terms) {
					current.images = append(current.images, image)
				}
			}
			if len(current.images) == 0 && len(inventory.images) > 0 {
				ui.Text(a.t("没有匹配的镜像", "No matching images")).Style(muted)
				return
			}
			a.containerInventoryRows(&current, true, host, false)
		})
	})
}

func filterContainers(containers []dockerContainer, query string) []dockerContainer {
	term := strings.ToLower(strings.TrimSpace(query))
	if term == "" {
		return containers
	}
	var matches []dockerContainer
	for _, container := range containers {
		for _, field := range []string{container.Names, container.Image, container.Ports} {
			if strings.Contains(strings.ToLower(field), term) {
				matches = append(matches, container)
				break
			}
		}
	}
	return matches
}

func (a *App) filteredContainerList(inventory *containerInventory, host localstate.Host, query *ui.Signal[string]) {
	filtered := ui.NewMemoFunc(func() []dockerContainer {
		return filterContainers(inventory.containers, query.Get())
	}, slices.Equal)
	var input ui.Element
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		input = ui.TextInput(query).Placeholder(func() string {
			return a.t("过滤容器名、镜像或端口…", "Filter by name, image, or port…")
		}).Label(func() string { return a.t("过滤容器", "Filter containers") }).Style(s.Width(220), s.MaxWidth(s.Fill), s.Height(36))
		ui.Box().Style(s.Grow(1))
		ui.Text(func() string {
			return fmt.Sprintf(a.t("容器 · %d 项", "Containers · %d items"), len(filtered.Get()))
		}).Style(muted, s.FontSize(13))
	})
	ui.Dynamic(func() {
		matches := filtered.Get()
		if len(matches) == 0 {
			ui.Column().Style(panel, s.Align(s.Center), s.Padding(32, 16)).Children(func() {
				ui.Text(func() string { return a.t("没有匹配项", "No matches") }).Style(section)
				a.primaryIcon("filterOff", "清除筛选", "Clear filter").OnClick(func() {
					query.Set("")
					input.Focus()
				})
			})
			return
		}
		visible := *inventory
		visible.containers = matches
		a.containerInventoryRows(&visible, false, host, false)
	})
}

func beginInventoryRead(result *ui.Signal[*containerInventory], previous, selected localstate.Host) {
	inventory := result.Peek()
	if previous != selected || selected.ID == 0 || inventory == nil || inventory.status != "" || inventory.err != "" {
		result.Set(nil)
		return
	}
	inventory.refreshing.Set(true)
}

func (a *App) watchContainerInventory(selected func() localstate.Host, showImages func() bool) *ui.Signal[*containerInventory] {
	result := ui.NewSignal[*containerInventory](nil)
	type selection struct {
		host   localstate.Host
		images bool
	}
	ui.WatchFunc(func() selection {
		a.containerUpdate.Get()
		return selection{selected(), showImages != nil && showImages()}
	}, func(current, previous selection) {
		host, store := current.host, a.store
		if previous.images != current.images {
			result.Set(nil)
		}
		beginInventoryRead(result, previous.host, host)
		if host.ID == 0 || store == nil {
			return
		}
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		active := true
		ui.OnCleanup(func() {
			active = false
			cancel()
		})
		go func() {
			inventory := readContainerInventory(ctx, store, host, current.images)
			mygo.RunOnMain(func() {
				if !active || ctx.Err() == context.Canceled {
					return
				}
				if ctx.Err() == context.DeadlineExceeded && (inventory.err != "" || inventory.status != "") {
					inventory = containerInventory{err: "timeout"}
				}
				inventory.refreshing = ui.NewSignal(false)
				if activeLog := a.containerLog.Peek(); activeLog != nil && activeLog.host == host && inventory.err == "" && inventory.status == "" {
					index := slices.IndexFunc(inventory.containers, func(row dockerContainer) bool { return row.ID == activeLog.container.ID })
					if index < 0 {
						a.containerLog.Set(nil)
					} else if row := inventory.containers[index]; row.State != activeLog.container.State {
						a.containerLog.Set(&containerLogTarget{host, row})
					}
				}
				result.Set(&inventory)
			})
		}()
	}, nil)
	return result
}

func (a *App) renderContainerInventory(inventory *containerInventory, content func()) {
	switch {
	case inventory == nil:
		a.loadingRows("正在读取容器和镜像", "Loading containers and images", 5)
	case inventory.status != "":
		ui.Text(func() string { return a.hostStatusLabel(inventory.status) }).Style(s.TextColor(s.Palette.Danger))
	case inventory.err == "images":
		ui.Text(a.t("无法读取镜像列表，请检查 Docker 权限后重试。", "Could not list images. Check Docker permissions and retry.")).Style(s.TextColor(s.Palette.Danger))
	case inventory.err == "inventory":
		ui.Text(func() string {
			return a.t("无法读取 Docker 列表。请检查所选主机的 Docker 服务和权限后刷新。", "Could not read Docker inventory. Check Docker and its permissions on the selected host, then refresh.")
		}).Style(muted)
	case inventory.err == "timeout":
		ui.Text(func() string {
			return a.t("读取超时，请刷新重试。", "The request timed out. Refresh to retry.")
		}).Style(muted)
	case inventory.err == "fingerprint":
		ui.Text(func() string {
			return a.t("请在主机详情测试连接并核对 SSH 指纹。", "Test the connection and verify the SSH fingerprint in host details.")
		}).Style(muted)
	case inventory.err != "":
		ui.Text(func() string { return a.hostErrorLabel(inventory.err) }).Style(s.TextColor(s.Palette.Danger))
	default:
		content()
	}
}

func (a *App) containerInventoryRows(inventory *containerInventory, images bool, host localstate.Host, summary bool) {
	labels := []string{a.t("名称", "Name"), a.t("状态", "Status"), a.t("镜像", "Image"), a.t("端口", "Ports"), "CPU", a.t("内存", "Memory")}
	list := inventory.containers
	if summary {
		labels = slices.Delete(labels, 3, 4)
		labels[1], labels[2] = labels[2], labels[1]
		list = slices.DeleteFunc(slices.Clone(list), func(container dockerContainer) bool { return container.State != "running" })
	}
	var rows [][]string
	var selection []*ui.Signal[bool]
	if images {
		labels = []string{a.t("仓库名与标签", "Repository and tag"), a.t("大小", "Size"), a.t("创建时间", "Created"), a.t("使用状态", "Usage")}
		selection = make([]*ui.Signal[bool], len(inventory.images))
		for i, image := range inventory.images {
			reason := a.imageProtectionReason(image, inventory)
			if reason == "" {
				reason = a.t("未使用", "Unused")
				selection[i] = ui.NewSignal(false)
			}
			rows = append(rows, []string{image.reference(), image.Size, image.CreatedAt, reason})
		}
	} else {
		for _, container := range list {
			cpu, memory := "—", "—"
			if sample, ok := inventory.usage[container.ID]; ok && sample.CPUPerc != "" && sample.MemUsage != "" {
				cpu, memory = sample.CPUPerc, sample.MemUsage
			}
			row := []string{container.Names, container.Status, container.Image, container.Ports, cpu, memory}
			if summary {
				row[1] = a.t("运行中", "Running")
				row[1], row[2] = row[2], row[1]
				row = slices.Delete(row, 3, 4)
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		if summary {
			a.notice("没有运行的容器", "No running containers")
		} else {
			a.notice("当前没有容器或镜像", "No containers or images to show")
		}
		return
	}
	wide := a.wide.Get()
	nameLink := func(name string, click func()) {
		if summary {
			click = func() { a.openHostContainers(host, false) }
		}
		ui.ButtonBase().Label(name).Style(ghostStyle, s.AlignSelf(s.Start), s.MaxWidth(s.Fill), s.MinWidth(0), s.Height(s.Auto), s.Padding(4, 0), s.Justify(s.Start)).OnClick(click).Children(func() {
			ui.Text(name).Style(s.BreakAll(true), s.MinWidth(0), s.Shrink(1), s.TextColor(a.linkColor))
		})
	}
	tracks := []s.Track{s.Fr(1.2).Min(80), s.Fr(1.2).Min(90), s.Fr(2.2).Min(0), s.Fr(1.8).Min(0), s.Fixed(64), s.Fr(1.1).Min(80), s.Fixed(84)}
	if summary {
		tracks = []s.Track{s.Fr(1.3).Min(80), s.Fr(2.4).Min(0), s.Fr(0.9).Min(72), s.Fixed(64), s.Fr(1.1).Min(80), s.Fixed(84)}
	} else if images {
		tracks = []s.Track{s.Fr(3.2).Min(0), s.Fixed(76), s.Fr(1.5).Min(110), s.Fr(1.1).Min(96), s.Fixed(56)}
	}
	table := ui.Column().Style(panel, s.Padding(0), s.Gap(0))
	table.Children(func() {
		if images {
			a.imageSelectionBar(host, inventory, selection)
		}
		if wide {
			ui.Box().Style(s.Columns(s.Tracks(tracks...)), s.GapX(12), s.Padding(10, 14), s.Align(s.Center), s.Background(s.Palette.Surface)).Children(func() {
				for _, label := range labels {
					ui.Text(label).Style(muted, s.FontSize(12), s.MinWidth(0))
				}
				ui.Text(a.t("操作", "Actions")).Style(muted, s.FontSize(12), s.JustifySelf(s.End))
			})
		}
		for i, row := range rows {
			style := s.Of(s.Padding(10, 14), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
			imageUsage := func() {
				tone := "muted"
				if selection[i] != nil {
					tone = "warning"
				}
				a.historyResultBadge(row[3], tone)
			}
			openLogs := func() { a.containerLog.Set(&containerLogTarget{host, list[i]}) }
			status := func() {
				tone := "muted"
				switch list[i].State {
				case "running":
					tone = "success"
				case "exited", "dead":
					tone = "danger"
				case "paused", "restarting":
					tone = "warning"
				}
				if summary {
					a.historyResultBadge(row[2], tone)
				} else {
					a.historyResultBadge(row[1], tone)
				}
			}
			actions := func() {
				if images {
					ui.Row().Style(s.Justify(s.End)).Children(func() { a.imageRowActions(host, inventory.images[i], inventory) })
					return
				}
				container := list[i]
				target := containerLogTarget{host, container}
				ui.Row().Style(s.Gap(4), s.Justify(s.End), s.Wrap(true)).Children(func() {
					a.iconAction(ui.ButtonBase().Style(ghostStyle), "logs", func() string { return a.t("日志", "Logs") + " · " + container.Names }).
						OnClick(openLogs)
					projectRowButton(shellIcons["more"], func() string { return a.t("更多操作", "More actions") + " · " + container.Names }).
						Disabled(func() bool { return inventory.updating() || a.releaseWorkInProgress() }).PopoverMenuButton(func(menu *ui.Menu) {
						for _, action := range []containerAction{containerStart, containerStop, containerRestart} {
							menu.Item(a.containerActionLabel(action)).
								Disabled(!containerActionAllowed(container.State, action)).
								OnClick(func() { a.requestContainerAction(target, action) })
						}
						deleteLabel := a.containerActionLabel(containerDelete)
						deletable := canDeleteContainer(container.State)
						if !deletable {
							deleteLabel = a.t("删除（请先停止容器）", "Delete (stop the container first)")
						}
						menu.Item(deleteLabel).Danger().Disabled(!deletable).
							OnClick(func() { a.requestContainerAction(target, containerDelete) })
					})
				})
			}
			if wide {
				ui.Box().Style(style, s.Columns(s.Tracks(tracks...)), s.GapX(12), s.Align(s.Center)).Children(func() {
					for index, value := range row {
						ui.Column().Style(s.MinWidth(0)).Children(func() {
							if images && index == 0 {
								a.imageSelectionCell(value, selection[i], inventory)
							} else if !images && index == 0 {
								nameLink(value, openLogs)
							} else if images && index == 3 {
								imageUsage()
							} else if !images && ((!summary && index == 1) || (summary && index == 2)) {
								status()
							} else {
								text := ui.Text(value).Style(s.BreakAll(true))
								if !images && ((!summary && (index == 2 || index == 3)) || (summary && index == 1)) {
									text.Style(s.Font("monospace"), s.FontSize(12))
								}
							}
						})
					}
					actions()
				})
			} else {
				ui.Column().Style(style, s.Gap(4)).Children(func() {
					if summary || images {
						for start := 0; start < len(row); start += 2 {
							ui.Row().Style(s.Gap(12), s.Padding(6, 0)).Children(func() {
								for index := start; index < min(start+2, len(row)); index++ {
									ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
										ui.Text(labels[index]).Style(muted)
										switch {
										case summary && index == 0:
											nameLink(row[0], openLogs)
										case summary && index == 2:
											status()
										case images && index == 0:
											a.imageSelectionCell(row[0], selection[i], inventory)
										case images && index == 3:
											imageUsage()
										default:
											ui.Text(row[index]).Style(s.BreakAll(true))
										}
									})
								}
							})
						}
						ui.Text(a.t("操作", "Actions")).Style(muted)
						actions()
						return
					}
					ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						nameLink(row[0], openLogs)
						status()
					})
					ui.Text(row[2]).Style(s.Font("monospace"), s.BreakAll(true))
					expanded := ui.NewSignal(false)
					ui.Row().Style(s.Gap(4), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center),
						s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(6, 0, 0)).Children(func() {
						actions()
						a.toolIcon("info", "更多容器信息", "More container details").
							OnClick(func() { expanded.Set(!expanded.Get()) })
					})
					ui.Show(expanded, func() {
						for index := 3; index < len(row); index++ {
							ui.Text(labels[index] + " · " + row[index]).Style(muted)
						}
					})

				})
			}
		}
	})
}
