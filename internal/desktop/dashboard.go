package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) releaseRunning() bool {
	task := a.release.active.Get()
	if task == nil || (task.BatchID != "" && (a.release.batchWaiting.Get() == task.BatchID || a.release.batchVerifying.Get() == task.BatchID)) {
		return false
	}
	return task.Result == "running" || (task.BatchID != "" && a.release.busy.Get() &&
		slices.ContainsFunc(a.release.tasks.Get(), func(peer localstate.ReleaseTask) bool {
			return peer.BatchID == task.BatchID && (peer.Result == "running" || peer.Result == "pending")
		}))
}

func (a *App) dashboardCurrentRelease() {
	ui.Dynamic(func() {
		task := a.release.active.Get()
		if task == nil {
			return
		}
		status := ""
		switch {
		case task.BatchID != "" && (a.release.batchWaiting.Get() == task.BatchID || a.release.batchVerifying.Get() == task.BatchID):
			status = a.t("已暂停", "Paused")
			if a.release.batchVerifying.Get() == task.BatchID {
				status = a.t("待核实", "Needs verification")
			}
		case a.releaseRunning():
			status = a.t("进行中", "In progress")
		default:
			return
		}
		ui.Column().Style(panel, s.Gap(8)).Children(func() {
			ui.Text(func() string { return a.t("当前发布任务", "Current release") }).Style(section)
			ui.Text(task.Project + " · " + task.Tag + " · " + status)
			a.secondaryIcon("back", "返回执行页", "Back to execution").Style(s.AlignSelf(s.Start)).
				OnClick(func() {
					a.release.history.Set(false)
					a.navigate(deploy)
				})
		})
	})
}

type dashboardHistory struct {
	tasks, latest  []localstate.ReleaseTask
	err, latestErr error
}

func (a *App) loadDashboardHistory() *ui.Signal[*dashboardHistory] {
	result := ui.NewSignal[*dashboardHistory](nil)
	ui.Effect(func() {
		if !a.dataReady() || a.store == nil {
			return
		}
		store := a.store
		a.release.tasks.Get()
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		ui.OnCleanup(cancel)
		go func() {
			tasks, err := store.ReadReleaseHistory(ctx)
			latest, latestErr := store.ReadLatestProjectReleases(ctx)
			mygo.RunOnMain(func() {
				if ctx.Err() != context.Canceled {
					result.Set(&dashboardHistory{tasks: tasks, latest: latest, err: err, latestErr: latestErr})
				}
			})
		}()
	})
	return result
}

func (a *App) dashboardRecentReleases(result *ui.Signal[*dashboardHistory]) {
	ui.Dynamic(func() {
		history := result.Get()
		switch {
		case a.dataStatus.Get() == "error" || history != nil && history.err != nil:
			ui.Text(func() string { return a.t("无法读取发布历史", "Could not read release history") }).Style(muted)
		case !a.dataReady() || history == nil:
			a.loadingRows("正在读取发布历史", "Loading release history", 5)
		case len(history.tasks) == 0:
			ui.Text(func() string { return a.t("暂无发布记录", "No releases yet") }).Style(muted)
		default:
			records := releaseHistoryRecords(history.tasks)
			visible := records[:min(6, len(records))]
			ui.Column().Style(panel, s.Gap(0), s.Padding(8, 12)).Children(func() {
				for index, record := range visible {
					a.dashboardReleaseRow(record, index == len(visible)-1)
				}
			})
		}
	})
}

var releaseAttentionPriority = map[string]int{"unknown": 3, "failed": 2, "started": 1}

func attentionTask(record []localstate.ReleaseTask) (localstate.ReleaseTask, int) {
	var worst localstate.ReleaseTask
	count := 0
	for _, task := range record {
		if releaseAttentionPriority[task.Result] > 0 {
			count++
		}
		if releaseAttentionPriority[task.Result] > releaseAttentionPriority[worst.Result] {
			worst = task
		}
	}
	return worst, count
}

func (a *App) dashboardFailureReason(task localstate.ReleaseTask) string {
	var report composeDiagnostic
	if task.ComposeFailure != "" && json.Unmarshal([]byte(task.ComposeFailure), &report) == nil {
		if api := report.apiMismatch(); api.Maximum != "" {
			return fmt.Sprintf(a.t("Docker 版本不兼容，客户端请求 %s，主机最高支持 %s", "Docker API mismatch. Client requested %s, host supports up to %s."), api.Requested, api.Maximum)
		}
		if reason := a.composeReason(report); reason != "" && report.Reason != "status-unavailable" && report.Reason != "direct-status" && report.Reason != "no-containers" {
			return reason
		}
		for _, container := range report.Containers {
			if container.OOMKilled {
				return fmt.Sprintf(a.t("内存不足，服务 %s 被系统终止", "Service %s ran out of memory and was stopped."), container.Service)
			}
			if container.Exit != nil {
				return fmt.Sprintf(a.t("服务 %s 已退出，退出码 %d", "Service %s exited with code %d."), container.Service, *container.Exit)
			}
		}
		if message := report.lastCommandError(); message != "" {
			message = strings.TrimPrefix(message, "Error response from daemon: ")
			if chars := []rune(message); len(chars) > 88 {
				return string(chars[:88]) + "…"
			}
			return message
		}
	}
	if len(task.Components) > 0 {
		return a.buildResultLabel(task)
	}
	if task.Phase == "deploying" {
		return a.t("容器未能正常启动", "Containers did not start successfully.")
	}
	return a.buildResultLabel(task)
}

func (a *App) saveDismissedReminders(dismissed map[string]bool) {
	a.dismissedReminders.Set(dismissed)
	if a.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, 500*time.Millisecond)
	defer cancel()
	if err := a.store.SaveWorkspace(ctx, a.workspace()); err != nil {
		a.notify(a.t("已隐藏提醒，但保存失败。重启后可能再次显示。", "Reminders hidden but not saved. They may reappear after restart."), false)
	}
}

func (a *App) dashboardAttention(result *ui.Signal[*dashboardHistory]) {
	expanded := ui.NewSignal(false)
	ui.Dynamic(func() {
		type reminder struct {
			key      string
			priority int
			failed   bool
			name     string
			reason   func() string
			open     func()
		}
		var reminders []reminder
		for _, host := range a.hosts.entries.Get() {
			observation := a.currentHostObservation(host)
			if observation.fingerprint || observation.message != "" ||
				observation.result.Status != "" && observation.result.Status != "online" && observation.result.Status != hostcheck.Ready {
				key := fmt.Sprintf("host/%s/%s/%t/%s", hostResourceSource(host), observation.result.Status, observation.fingerprint, observation.message)
				reminders = append(reminders, reminder{key, 0, false, host.Name, func() string {
					return a.hostObservationLabel(observation)
				}, func() { a.openHostDetail(host.ID) }})
			}
		}
		history := result.Get()
		if history != nil {
			for _, record := range releaseHistoryRecords(history.latest) {
				if task, count := attentionTask(record); count > 0 {
					priority := releaseAttentionPriority[task.Result]
					failed := task.Result == "failed"
					name := task.Project
					if failed {
						name = a.t("发布失败 · ", "Release failed · ") + task.Project
					}
					key := fmt.Sprintf("release/%d/%s/%s/%d", task.ID, task.Result, task.Phase, count)
					reminders = append(reminders, reminder{key, priority, failed, name, func() string {
						var reason string
						if failed {
							reason = a.dashboardFailureReason(task)
						} else {
							reason = a.buildResultLabel(task)
						}
						if len(record) > 1 {
							return fmt.Sprintf(a.t("%d 台待处理 · %s", "%d to review · %s"), count, reason)
						}
						return reason
					}, func() { a.openReleaseDetails(task.ID) }})
				}
			}
		}
		hidden := a.dismissedReminders.Get()
		reminders = slices.DeleteFunc(reminders, func(item reminder) bool { return hidden[item.key] })
		readErrorKey := ""
		if history != nil && history.latestErr != nil {
			readErrorKey = fmt.Sprintf("read-error/%x", sha256.Sum256([]byte(history.latestErr.Error())))
		}
		hasReadError := readErrorKey != "" && !hidden[readErrorKey]
		slices.SortStableFunc(reminders, func(left, right reminder) int { return right.priority - left.priority })
		if len(reminders) == 0 && !hasReadError {
			return
		}
		ui.Column().Style(panel, s.BorderColor(func() s.Color { t := a.theme.Get(); return t.Background.Mix(t.Warning, 0.48) }), s.Background(func() s.Color { t := a.theme.Get(); return t.Background.Mix(t.Warning, 0.06) })).Children(func() {
			showTitle := len(reminders) > 1 || len(reminders) == 1 && (!reminders[0].failed || hasReadError)
			a.toolIcon("close", "关闭提醒", "Dismiss reminders").Style(muted, s.Position(s.Absolute), s.Top(4), s.Right(4)).OnClick(func() {
				dismissed := make(map[string]bool, len(hidden)+len(reminders)+1)
				maps.Copy(dismissed, hidden)
				for _, item := range reminders {
					dismissed[item.key] = true
				}
				if hasReadError {
					dismissed[readErrorKey] = true
				}
				expanded.Set(false)
				a.saveDismissedReminders(dismissed)
			})
			if showTitle {
				ui.Text(func() string {
					return fmt.Sprintf(a.t("需要处理 · %d 项", "Needs attention · %d"), len(reminders))
				}).Style(section, s.MarginRight(40))
			}
			columns := 1
			if a.wide.Get() {
				columns = 2
			}
			visible := reminders[:min(4, len(reminders))]
			if expanded.Get() {
				visible = reminders
			}
			for i := 0; i < len(visible); i += columns {
				row := ui.Row().Style(s.Gap(16), s.Align(s.Start))
				if !showTitle {
					row.Style(s.MarginRight(40))
				}
				row.Children(func() {
					for _, item := range visible[i:min(i+columns, len(visible))] {
						tone := s.Palette.Warning
						if item.failed {
							tone = s.Palette.Danger
						}
						ui.ButtonBase().Style(ghostStyle, s.Height(s.Auto), s.MinHeight(48), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.Start), s.Align(s.Center)).Label(func() string { return a.t("查看", "View") + " · " + item.name + " · " + item.reason() }).OnClick(item.open).Children(func() {
							ui.Icon(shellIcons["alert"]).Style(s.TextColor(tone), s.NoShrink(true))
							ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
								title := ui.Text(item.name).Style(s.FontWeight(s.Semibold), s.SingleLine(true)).TooltipTruncated()
								if item.failed {
									title.Style(s.TextColor(tone))
								}
								ui.Text(item.reason).Style(s.FontSize(13), s.Width(s.Fill))
							})
							ui.Text(func() string { return a.t("查看", "View") }).Style(s.TextColor(a.linkColor), s.NoShrink(true))
							ui.Icon(dashboardDetailsIcon).Style(s.TextColor(a.linkColor), s.Width(14), s.Height(14), s.NoShrink(true))
						})
					}
				})
			}
			if hasReadError {
				ui.Text(func() string {
					return a.t("无法读取发布提醒，重新打开总览后再试。", "Could not read release reminders. Reopen the overview to retry.")
				}).Style(muted, s.MarginRight(40))
			}
			if len(reminders) > 4 {
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Button(func() string {
						if expanded.Get() {
							return a.t("收起", "Collapse")
						}
						return fmt.Sprintf(a.t("展开其余 %d 项", "Show %d more"), len(reminders)-4)
					}).OnClick(func() { expanded.Set(!expanded.Peek()) })
					a.secondaryIcon("server", "主机", "Hosts").OnClick(func() { a.navigate(hosts) })
					a.secondaryIcon("history", "发布历史", "Release history").OnClick(a.openReleaseHistory)
				})
			}
		})
	})
}

var dashboardDetailsIcon = svg(`<path d="M9 5l7 7-7 7"/>`)

func shortReleaseTag(tag string) string {
	runes := []rune(tag)
	if len(runes) > 28 {
		return string(runes[:8]) + "…" + string(runes[len(runes)-15:])
	}
	return tag
}

func (a *App) dashboardReleaseRow(record []localstate.ReleaseTask, last bool) {
	task := record[0]
	label, tone := a.historyResult(record)
	color := func() s.Color { return a.historyResultColor(tone) }
	tag := shortReleaseTag(task.Tag)
	ui.ButtonBase().Style(s.Align(s.Stretch), s.Justify(s.Start), s.Gap(12), s.Padding(0, 8), s.Radius(6), s.Hover(s.Background(s.Palette.Surface))).
		Label(func() string {
			return a.t("详情", "Details") + " · " + task.Project + " · " + task.Tag + " · " + label
		}).
		OnClick(func() { a.openReleaseDetails(task.ID) }).Children(func() {
		ui.Column().Style(s.Width(14), s.Align(s.Center), s.Padding(23, 0, 0), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Width(13), s.Height(13), s.Radius(7), s.BorderWidth(3), s.BorderColor(func() s.Color { return color().Alpha(0.18) })).Children(func() {
				ui.Box().Style(s.Height(7), s.Width(7), s.Background(color), s.Radius(4))
			})
			if !last {
				ui.Box().Style(s.Width(1), s.Grow(1), s.MarginBottom(-17), s.Background(s.Palette.Border))
			}
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(8), s.Padding(18, 0)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true), s.MinWidth(0)).Children(func() {
					ui.Text(task.Project).Style(s.FontWeight(s.Semibold), s.FontSize(15), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
					ui.Text(label).Style(s.TextColor(func() s.Color { return color().Mix(a.theme.Get().Text, 0.25) }), s.FontSize(13))
				})
				ui.Text(tag).Style(muted, s.FontSize(12), s.SingleLine(true), s.MinWidth(0), s.Background(s.Palette.Surface), s.Padding(3, 7), s.Radius(4)).Tooltip(task.Tag)
			})
			ui.Text(func() string {
				return fmt.Sprintf(a.t("%s  ·  %d 台  ·  %s", "%s  ·  %d targets  ·  %s"), task.CreatedAt, len(record), releaseElapsed(record))
			}).Style(muted, s.FontSize(13))
		})
		ui.Icon(dashboardDetailsIcon).Style(muted, s.AlignSelf(s.Center), s.Width(16), s.Height(16), s.NoShrink(true))
	})
}
