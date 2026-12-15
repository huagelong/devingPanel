package desktop

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) notifyReleaseResult(tasks []localstate.ReleaseTask) {
	if len(tasks) == 0 {
		return
	}
	for _, task := range tasks {
		if task.Result == "running" || task.Result == "pending" {
			return
		}
	}
	label, tone := a.historyResult(tasks)
	if tone == "" {
		return
	}
	operation := a.t("发布", "Release ")
	if tasks[0].RollbackOf != 0 {
		operation = a.t("回滚", "Rollback ")
	}
	text := operation + label + " · " + tasks[0].Project
	for _, task := range tasks {
		if task.Result == "failed" {
			if len(tasks) > 1 {
				text += " · " + task.Host
			}
			text += "\n" + a.dashboardFailureReason(task)
			break
		}
	}
	a.notifyResult(text, tone)
}

func (a *App) releaseResult() {
	ui.DynamicOn(func() int64 {
		if active := a.release.active.Get(); active != nil {
			return active.ID
		}
		return 0
	}, func(id int64) {
		if id == 0 {
			return
		}
		active := a.release.active.Get()
		targets := func() []localstate.ReleaseTask {
			if active.BatchID == "" {
				if task := a.release.active.Get(); task != nil && task.ID == id {
					return []localstate.ReleaseTask{*task}
				}
				return nil
			}
			var batch []localstate.ReleaseTask
			for _, task := range a.release.tasks.Get() {
				if task.BatchID == active.BatchID {
					batch = append(batch, task)
				}
			}
			slices.SortFunc(batch, func(left, right localstate.ReleaseTask) int { return cmp.Compare(left.Position, right.Position) })
			return batch
		}
		paused := func() bool {
			return active.BatchID != "" && (a.release.batchWaiting.Get() == active.BatchID || a.release.batchVerifying.Get() == active.BatchID)
		}
		ui.Column().Style(panel, s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(4), s.MinWidth(0), s.Grow(1)).Children(func() {
					ui.Text(active.Project).Style(section, s.FontSize(20), s.AlignSelf(s.Start)).Role(ui.RoleHeading).Focusable().AutoFocus()
					ui.Text(active.Tag).Style(muted)
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return a.release.busy.Get() && !paused() }, func() {
						loadingIndicator(a.releaseRunningLabel, a.linkColor())
					})
					ui.Text(func() string {
						switch {
						case paused():
							return a.t("已暂停", "Paused")
						case a.release.busy.Get():
							return a.t("进行中", "In progress")
						}
						for _, target := range targets() {
							if target.Result == "unknown" {
								return a.t("待核实", "Needs verification")
							}
						}
						return a.t("已结束", "Finished")
					}).Style(releaseStatusBadge, s.TextColor(func() s.Color {
						if paused() {
							return s.Palette.Warning
						}
						if a.release.busy.Get() {
							return a.linkColor()
						}
						return s.Palette.TextMuted
					}))
					ui.Show(func() bool {
						return active.BatchID != "" && (paused() || a.release.busy.Get() && slices.ContainsFunc(targets(), func(task localstate.ReleaseTask) bool {
							return task.Result == "pending" || (task.Phase == "building" || task.Phase == "exporting") && task.Result == "running"
						}))
					}, func() {
						a.toolIcon("stop", "终止", "Stop").Style(s.TextColor(s.Palette.Danger)).Disabled(a.release.stoppingBatch).
							OnClick(func() { a.confirmStopBatch(active.BatchID, false) })
					})
				})
			})
			ui.Text(func() string {
				all := targets()
				if len(all) == 1 && active.BatchID == "" {
					return a.buildResultLabel(all[0])
				}
				if a.release.busy.Get() && !paused() {
					for _, task := range all {
						if task.Result == "running" {
							return a.buildResultLabel(task)
						}
					}
				}
				healthy := 0
				for _, task := range all {
					if task.Result == "healthy" {
						healthy++
					}
				}
				return fmt.Sprintf(a.t("%d/%d 台健康检查通过", "%d/%d hosts passed health checks"), healthy, len(all))
			}).Style(muted)
		})
		ui.DynamicOn(func() int { return len(targets()) }, func(count int) {
			a.releaseScopeNotice(count, active.OmittedHosts)
		})
		a.releaseResultIssues(id, targets)
		a.releaseResultTable(targets)
		a.releaseResultLog(id, targets)
		ui.Show(func() bool { return !a.release.busy.Get() }, func() {
			ui.Row().Style(releaseActionBar).Children(func() {
				a.primaryIcon("rocket", "准备下一次发布", "Prepare another release").OnClick(func() {
					a.release.active.Set(nil)
					a.release.openReleaseLog.Set(0)
					a.release.message.Set("")
					a.release.step.Set(releaseProjectStep)
				})
			})
		})
	})
}

var releaseStatusBadge = s.Of(controlMotion, s.Background(s.Palette.Surface), s.Padding(3, 8), s.Radius(12), s.FontSize(12))

func (a *App) releaseResultIssues(id int64, targets func() []localstate.ReleaseTask) {
	issues := func() []localstate.ReleaseTask {
		var affected []localstate.ReleaseTask
		for _, task := range targets() {
			if task.Result == "failed" || task.Result == "unknown" || task.Result == "skipped" {
				affected = append(affected, task)
			}
		}
		return affected
	}
	ui.Show(func() bool { return len(issues()) > 0 }, func() {
		ui.Column().Style(panel, s.Gap(10)).Children(func() {
			ui.Text(func() string { return a.t("发布异常", "Release issues") }).Style(section)
			ui.ForStore(issues, func(task localstate.ReleaseTask) int64 { return task.ID }, func(row *ui.Store[localstate.ReleaseTask]) {
				ui.Dynamic(func() { a.releaseResultIssue(row.Get()) })
			})
			expanded := ui.NewSignal(false)
			a.secondaryIcon("logs", "诊断与日志", "Diagnostics and logs").Style(s.AlignSelf(s.Start)).
				OnClick(func() { expanded.Set(!expanded.Get()) })
			ui.Show(expanded.Get, func() {
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					a.secondaryIcon("copy", "复制诊断", "Copy diagnostics").OnClick(func() {
						var lines []string
						for _, task := range issues() {
							lines = append(lines, task.Host+" · "+a.buildResultLabel(task))
							if task.ComposeFailure != "" {
								lines = append(lines, a.composeFailureText(task.ComposeFailure))
							}
						}
						if err := mygo.Clipboard.Write(transfer.TextData(strings.Join(lines, "\n"))); err != nil {
							a.notify(a.t("无法复制诊断。", "Could not copy diagnostics."), false)
							return
						}
						a.notify(a.t("诊断已复制。", "Diagnostics copied."), true)
					})
					a.secondaryIcon("logs", "查看日志", "View log").OnClick(func() {
						a.release.openReleaseLog.Set(id)
					})
				})
			})
		})
	})
}

func (a *App) releaseResultIssue(task localstate.ReleaseTask) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(func() string { return task.Host + " · " + a.buildResultLabel(task) })
		a.releaseFailureSummary(task)
		if task.BatchID != "" {
			a.batchTargetActions(task)
		}
		if task.Result == "unknown" && slices.Contains([]string{"uploading", "loading", "deploying", "verifying", "rollback"}, task.Phase) {
			a.iconAction(ui.Button(""), "verify", func() string {
				if a.release.verifying.Get() == task.ID {
					return a.t("正在核实", "Verifying")
				}
				return a.t("核实远端结果", "Verify remote result")
			}).Style(s.AlignSelf(s.Start)).
				Disabled(func() bool {
					return !a.releaseVerificationAvailable(task) || !slices.ContainsFunc(a.hosts.entries.Get(), func(host localstate.Host) bool { return host.ID == task.HostID })
				}).OnClick(func() { a.verifyReleaseTask(task, false) })
			ui.Show(func() bool { return a.release.verifiedTask.Get() == task.ID }, func() {
				ui.Text(a.verifyFeedbackLabel).Style(muted)
			})
		}
	})
}

func (a *App) releaseFailureSummary(task localstate.ReleaseTask) {
	if task.ComposeFailure == "" || task.Result != "failed" && task.Result != "unknown" {
		return
	}
	ui.Text(func() string { return a.composeDiagnosticText(task.ComposeFailure, false) }).Style(s.Width(s.Fill), s.BreakAll(true), s.TextColor(s.Palette.Danger)).Selectable()
}

func (a *App) releaseResultTable(targets func() []localstate.ReleaseTask) {
	labels := [6][2]string{{"顺序", "Order"}, {"主机", "Host"}, {"状态", "Status"}, {"阶段", "Stage"}, {"进度", "Progress"}, {"耗时", "Elapsed"}}
	widths := [6]float64{42, 0, 85, 0, 100, 52}
	cellStyle := func(index int) s.Attr {
		if widths[index] == 0 {
			return s.Of(s.Basis(0), s.Grow(1), s.MinWidth(0))
		}
		return s.Width(widths[index])
	}
	ui.Column().Style(panel, s.Padding(0), s.Gap(0)).Children(func() {
		ui.Show(a.wide.Get, func() {
			ui.Row().Style(s.Padding(10, 14), s.Gap(10), s.Background(s.Palette.Surface)).Children(func() {
				for index, label := range labels {
					ui.Text(func() string { return a.t(label[0], label[1]) }).Style(cellStyle(index), muted)
				}
			})
		})
		ui.ForStore(targets, func(task localstate.ReleaseTask) int64 { return task.ID }, func(row *ui.Store[localstate.ReleaseTask]) {
			ui.Row().Style(s.Padding(12, 14), s.Gap(10), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
				s.Dynamic(func() s.Attr {
					if a.wide.Get() {
						return s.Align(s.Center)
					}
					return s.Of(s.Columns(s.Repeat(2, s.Fr(1).Min(0))), s.GapX(14), s.GapY(10))
				})).Children(func() {
				for index, label := range labels {
					ui.Column().Style(s.Gap(3), s.Dynamic(func() s.Attr {
						if a.wide.Get() {
							return cellStyle(index)
						}
						return s.MinWidth(0)
					})).Children(func() {
						ui.Show(func() bool { return !a.wide.Get() }, func() {
							ui.Text(func() string { return a.t(label[0], label[1]) }).Style(muted, s.FontSize(12))
						})
						a.releaseResultCell(index, row)
					})
				}
			})
		})
	})
}

func (a *App) releaseResultCell(index int, row *ui.Store[localstate.ReleaseTask]) {
	switch index {
	case 0:
		ui.Text(func() string { return strconv.FormatInt(max(1, row.Get().Position), 10) })
	case 1:
		ui.Text(func() string { return row.Get().Host }).Style(section, s.FontSize(13))
		ui.Text(func() string { return row.Get().Platform }).Style(muted)
	case 2:
		ui.Text(func() string {
			switch row.Get().Result {
			case "healthy":
				return a.t("成功", "Success")
			case "started":
				return a.t("已启动", "Started")
			case "failed":
				return a.t("失败", "Failed")
			case "unknown":
				return a.t("待核实", "Needs verification")
			case "canceled":
				return a.t("已取消", "Canceled")
			case "skipped":
				return a.t("已跳过", "Skipped")
			case "pending":
				return a.t("等待", "Waiting")
			default:
				if row.Get().Phase == "uploading" {
					return a.t("传输中", "Transferring")
				}
				return a.t("进行中", "In progress")
			}
		}).Style(releaseStatusBadge, s.AlignSelf(s.Start), s.TextColor(func() s.Color {
			switch row.Get().Result {
			case "running":
				return a.linkColor()
			case "healthy":
				return s.Palette.Success
			case "failed":
				return s.Palette.Danger
			case "unknown":
				return s.Palette.Warning
			default:
				return s.Palette.TextMuted
			}
		}))
	case 3:
		ui.Text(func() string { return a.buildResultLabel(row.Get()) })
	case 4:
		taskID := row.Get().ID
		ui.Show(func() bool {
			_, present := a.release.uploadProgress.Get()[taskID]
			return row.Get().Result == "running" && row.Get().Phase == "uploading" && present
		}, func() { a.releaseUploadProgress(taskID) }, func() { ui.Text("—").Style(muted) })
	case 5:
		ui.Text(func() string { return releaseElapsed([]localstate.ReleaseTask{row.Get()}) }).Style(muted)
	}
}
