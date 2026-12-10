package desktop

import (
	"context"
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
		case task.Result == "running" || (task.BatchID != "" && a.release.busy.Get() &&
			slices.ContainsFunc(a.release.tasks.Get(), func(peer localstate.ReleaseTask) bool {
				return peer.BatchID == task.BatchID && (peer.Result == "running" || peer.Result == "pending")
			})):
			status = a.t("进行中", "In progress")
		default:
			return
		}
		ui.Column().Style(panel, s.Gap(8)).Children(func() {
			ui.Text(func() string { return a.t("当前发布任务", "Current release") }).Style(section)
			ui.Text(task.Project + " · " + task.Tag + " · " + status)
			ui.Button(func() string { return a.t("返回执行页", "Back to execution") }).Style(s.AlignSelf(s.Start)).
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
		if a.dataStatus.Get() != "ready" || a.store == nil {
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
		case history == nil:
			ui.Text(func() string { return a.t("正在读取发布历史", "Loading release history") }).Style(muted)
		case history.err != nil:
			ui.Text(func() string { return a.t("无法读取发布历史", "Could not read release history") }).Style(muted)
		case len(history.tasks) == 0:
			ui.Text(func() string { return a.t("暂无发布记录", "No releases yet") }).Style(muted)
		default:
			records := releaseHistoryRecords(history.tasks)
			for _, record := range records[:min(6, len(records))] {
				a.dashboardReleaseRow(record)
			}
		}
	})
}

func (a *App) dashboardAttention(result *ui.Signal[*dashboardHistory]) {
	ui.Dynamic(func() {
		type reminder struct {
			name   string
			reason func() string
			open   func()
		}
		var reminders []reminder
		for _, host := range a.hosts.entries.Get() {
			observation := a.currentHostObservation(host)
			if observation.fingerprint || observation.message != "" ||
				observation.result.Status != "" && observation.result.Status != hostcheck.Ready {
				reminders = append(reminders, reminder{host.Name, func() string {
					return a.hostObservationLabel(observation)
				}, func() { a.openHostDetail(host.ID) }})
			}
		}
		history := result.Get()
		if history != nil {
			for _, record := range releaseHistoryRecords(history.latest) {
				for _, task := range record {
					switch task.Result {
					case "failed", "unknown", "started":
						reminders = append(reminders, reminder{task.Project, func() string {
							return a.buildResultLabel(task)
						}, func() { a.openReleaseDetails(task.ID) }})
					default:
						continue
					}
					break
				}
			}
		}
		hasReadError := history != nil && history.latestErr != nil
		if len(reminders) == 0 && !hasReadError {
			return
		}
		ui.Column().Style(panel, s.BorderColor(func() s.Color { t := a.theme.Get(); return t.Background.Mix(t.Warning, 0.48) }), s.Background(func() s.Color { t := a.theme.Get(); return t.Background.Mix(t.Warning, 0.06) })).Children(func() {
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return a.t("需要处理", "Needs attention") }).Style(section, s.Grow(1))
				ui.Text(func() string {
					return fmt.Sprintf(a.t("%d 项待确认", "%d to review"), len(reminders))
				}).Style(muted)
			})
			columns := 1
			if a.wide.Get() {
				columns = 2
			}
			visible := reminders[:min(4, len(reminders))]
			for i := 0; i < len(visible); i += columns {
				ui.Row().Style(s.Gap(16), s.Align(s.Start)).Children(func() {
					for _, item := range visible[i:min(i+columns, len(visible))] {
						ui.ButtonBase().Style(ghostStyle, s.Height(48), s.Grow(1), s.MinWidth(0), s.Justify(s.Start)).Label(func() string { return item.name + " · " + item.reason() }).OnClick(item.open).Children(func() {
							ui.Icon(shellIcons["alert"]).Style(s.TextColor(s.Palette.Warning))
							ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
								ui.Text(item.name).Style(s.FontWeight(s.Semibold))
								ui.Text(item.reason).Style(muted, s.FontSize(12))
							})
						})
					}
				})
			}
			if hasReadError {
				ui.Text(func() string {
					return a.t("无法读取发布提醒，重新打开总览后再试。", "Could not read release reminders. Reopen the overview to retry.")
				}).Style(muted)
			}
			if len(reminders) > 4 {
				ui.Text(func() string { return fmt.Sprintf(a.t("还有 %d 项", "%d more"), len(reminders)-4) }).Style(muted)
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Button(func() string { return a.t("主机", "Hosts") }).OnClick(func() { a.navigate(hosts) })
					ui.Button(func() string { return a.t("发布历史", "Release history") }).OnClick(a.openReleaseHistory)
				})
			}
		})
	})
}

func (a *App) dashboardReleaseRow(record []localstate.ReleaseTask) {
	task := record[0]
	ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8), s.Padding(8, 0),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Text(task.Project).Style(s.FontWeight(s.Semibold))
				ui.Text(func() string {
					if len(record) > 1 {
						return a.projectBatchResult(record)
					}
					return a.buildResultLabel(task)
				}).Style(s.FontSize(12), s.Background(func() s.Color { t := a.theme.Get(); return t.Background.Mix(dashboardResultColor(record, t), 0.12) }), s.TextColor(func() s.Color { return dashboardResultColor(record, a.theme.Get()) }), s.Radius(8), s.Padding(2, 6))
			})
			ui.Text(task.Tag).Style(s.FontSize(12))
			ui.Text(func() string {
				return strings.Join([]string{task.CreatedAt, fmt.Sprintf(a.t("%d 台", "%d targets"), len(record)), releaseElapsed(record)}, " · ")
			}).Style(muted)
		})
		ghost(func() string { return a.t("详情", "Details") }).
			Label(func() string { return a.t("详情", "Details") + " · " + task.Project + " · " + task.Tag }).
			OnClick(func() { a.openReleaseDetails(task.ID) })
	})
}

func dashboardResultColor(record []localstate.ReleaseTask, theme *ui.Theme) s.Color {
	color := theme.TextMuted
	for _, task := range record {
		switch task.Result {
		case "failed":
			return theme.Danger
		case "unknown", "started":
			color = theme.Warning
		case "healthy", "success":
			if color == theme.TextMuted {
				color = theme.Success
			}
		}
	}
	return color
}
