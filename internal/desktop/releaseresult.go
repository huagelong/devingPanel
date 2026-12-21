package desktop

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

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
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(4), s.MinWidth(0), s.Grow(1)).Children(func() {
					ui.Text(active.Project).Style(section, s.FontSize(20), s.BreakAll(true)).Role(ui.RoleHeading).Focusable().AutoFocus().FocusRing(false)
					ui.Text(active.Tag).Style(muted, s.Font("monospace"), s.BreakAll(true))
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true), s.MaxWidth(s.Fill)).Children(func() {
					ui.Dynamic(func() { a.releaseOutcome(targets(), paused()) })
					ui.Show(func() bool {
						return active.BatchID != "" && (paused() || a.release.busy.Get() && slices.ContainsFunc(targets(), func(task localstate.ReleaseTask) bool {
							return task.Result == "pending" || (task.Phase == "building" || task.Phase == "exporting") && task.Result == "running"
						}))
					}, func() {
						a.namedAction(ui.ButtonBase().Style(ghostStyle), "stop", func() string { return a.t("终止", "Stop") }).Style(s.TextColor(s.Palette.Danger)).Disabled(a.release.stoppingBatch).
							OnClick(func() { a.confirmStopBatch(active.BatchID, false) })
					})
				})
			})
			ui.Dynamic(func() { a.releaseStages(targets()) })
		})
		ui.DynamicOn(func() int { return len(targets()) }, func(count int) {
			a.releaseScopeNotice(count, active.OmittedHosts)
		})
		a.releaseResultTable(targets)
		ui.Dynamic(func() {
			all := targets()
			for _, task := range all {
				if len(task.Components) > 0 {
					if len(all) > 1 {
						ui.Text(task.Host).Style(muted, s.BreakAll(true))
					}
					a.componentRows(task, false)
				}
			}
		})
		a.releaseResultIssues(id, targets)
		a.releaseResultLog(id, targets)
		ui.Show(func() bool { return !a.release.busy.Get() }, func() {
			ui.Row().Style(releaseActionBar).Children(func() {
				a.namedAction(ui.PrimaryButton(""), "rocket", func() string { return a.t("准备下一次发布", "Prepare another release") }).Disabled(a.releaseSelectionLocked).OnClick(func() {
					a.release.active.Set(nil)
					a.release.openReleaseLog.Set(0)
					a.release.message.Set("")
					a.release.step.Set(releaseProjectStep)
				})
			})
		})
	})
}

func (a *App) releaseOutcome(tasks []localstate.ReleaseTask, paused bool) {
	if len(tasks) == 0 {
		return
	}
	label, tone := a.historyResult(tasks)
	if slices.ContainsFunc(tasks, func(task localstate.ReleaseTask) bool { return task.Result == "unknown" }) {
		label, tone = a.t("待核实", "Needs verification"), "warning"
	} else if paused {
		label, tone = a.t("已暂停", "Paused"), "warning"
	} else if slices.ContainsFunc(tasks, func(task localstate.ReleaseTask) bool { return task.Result == "running" }) {
		loadingIndicator(a.releaseRunningLabel, a.linkColor())
		ui.Text(a.releaseRunningLabel).Style(s.TextColor(a.linkColor), s.FontWeight(s.Semibold))
		return
	} else if tone == "success" || tone == "danger" {
		if tasks[0].RollbackOf != 0 {
			label = a.t("回滚", "Rollback ") + label
		} else {
			label = a.t("发布", "Release ") + label
		}
	}
	color := func() s.Color { return a.historyResultColor(tone) }
	icon := "alert"
	if tone == "success" {
		icon = "check"
	}
	ui.Icon(actionIcon(icon)).Style(s.Width(20), s.Height(20), s.TextColor(color))
	ui.Text(label).Style(section, s.TextColor(color), s.MinWidth(0), s.Shrink(1))
}

func releaseStage(phase string) int {
	switch phase {
	case "building", "exporting":
		return 1
	case "connecting", "uploading", "loading", "registry-push", "registry-pull":
		return 2
	case "deploying":
		return 3
	case "verifying":
		return 4
	}
	return -1
}

func (a *App) releaseStages(tasks []localstate.ReleaseTask) {
	stages := [][2]string{{"预检", "Check"}, {"镜像", "Image"}, {"传输", "Transfer"}, {"部署", "Deploy"}, {"健康检查", "Health"}}
	if len(tasks) > 0 && len(tasks[0].Components) > 0 {
		stages[1] = [2]string{"构建", "Build"}
	}
	active := make([]bool, len(stages))
	first := len(stages)
	for _, task := range tasks {
		if stage := releaseStage(task.Phase); task.Result == "running" && stage >= 0 && task.RollbackOf == 0 {
			active[stage] = true
			first = min(first, stage)
		}
	}
	if first == len(stages) {
		return
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(12, 0)).Children(func() {
		for index, stage := range stages {
			if index > 0 {
				ui.Box().Style(s.Height(1), s.Grow(1), s.Background(s.Palette.Border))
			}
			color := a.theme.Get().TextMuted
			if active[index] {
				color = a.linkColor()
			} else if index < first {
				color = a.theme.Get().Success
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Dynamic(func() s.Attr {
				if a.compact.Get() {
					return s.Of(s.Direction(s.Vertical), s.Basis(0), s.Grow(6), s.MinWidth(0))
				}
				return s.Direction(s.Horizontal)
			})).Children(func() {
				if index < first {
					ui.Icon(actionIcon("check")).Style(s.Width(16), s.Height(16), s.TextColor(color))
				} else if active[index] {
					ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(color))
				} else {
					ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.BorderWidth(2), s.BorderColor(color))
				}
				ui.Text(a.t(stage[0], stage[1])).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(color))
			})
		}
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
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			expanded := ui.NewSignal(false)
			a.namedAction(ui.Button(""), "logs", func() string { return a.t("诊断与日志", "Diagnostics and logs") }).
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
		a.releaseFailureSummary(task)
		if task.BatchID != "" {
			a.batchTargetActions(task)
		}
		if task.Result == "unknown" && slices.Contains([]string{"uploading", "loading", "deploying", "verifying", "rollback"}, task.Phase) {
			a.namedAction(ui.Button(""), "verify", func() string {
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
	ui.Column().Style(s.Gap(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true), s.Padding(0, 0, 12, 0)).Children(func() {
			ui.Text(func() string { return a.t("目标主机", "Target hosts") }).Style(section, s.Grow(1))
			ui.Text(func() string { return a.releaseHealthCount(targets()) }).Style(muted)
			ui.Dynamic(func() {
				tasks := targets()
				if len(tasks) == 0 || tasks[0].StartedMS == 0 {
					return
				}
				if elapsed := releaseElapsed(tasks); elapsed != "—" {
					ui.Text(a.t("耗时 ", "Elapsed ") + elapsed).Style(muted)
				} else if a.release.busy.Get() {
					start := time.UnixMilli(tasks[0].StartedMS)
					clock := ui.NewSignal(time.Now())
					ui.Effect(func() {
						clock.Get()
						ui.OnCleanup(ui.Current().After(time.Second, func() { clock.Set(time.Now()) }))
					})
					ui.Text(func() string {
						return a.t("已用时 ", "Elapsed ") + max(0, clock.Get().Sub(start)).Truncate(time.Second).String()
					}).Style(muted)
				}
			})
		})
		ui.Show(a.wide.Get, func() {
			ui.Row().Style(s.Padding(8, 0), s.Gap(10)).Children(func() {
				for index, label := range labels {
					ui.Text(func() string { return a.t(label[0], label[1]) }).Style(cellStyle(index), muted, s.FontSize(12))
				}
			})
		})
		ui.ForStore(targets, func(task localstate.ReleaseTask) int64 { return task.ID }, func(row *ui.Store[localstate.ReleaseTask]) {
			ui.Column().Style(s.Gap(6), s.Padding(12, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.DynamicOn(a.wide.Get, func(wide bool) {
					ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
						for index := range labels {
							if !wide && (index == 3 || index == 4) {
								continue
							}
							style := cellStyle(index)
							if !wide && index != 1 {
								style = s.NoShrink(true)
							}
							ui.Column().Style(style, s.Gap(3)).Children(func() { a.releaseResultCell(index, row) })
						}
					})
					if !wide {
						a.releaseResultCell(3, row)
						ui.Show(func() bool { return row.Get().Result == "running" && row.Get().Phase == "uploading" }, func() {
							a.releaseUploadProgress(row.Get().ID)
						})
					}
				})
				ui.Dynamic(func() {
					task := row.Get()
					if task.Result == "failed" || task.Result == "unknown" || task.Result == "skipped" {
						a.releaseResultIssue(task)
					}
				})
			})
		})
	})
}

func (a *App) releaseResultCell(index int, row *ui.Store[localstate.ReleaseTask]) {
	switch index {
	case 0:
		ui.Text(func() string { return strconv.FormatInt(max(1, row.Get().Position), 10) })
	case 1:
		ui.Text(func() string { return row.Get().Host }).Style(section, s.FontSize(14), s.BreakAll(true))
		ui.Text(func() string { return row.Get().Platform }).Style(muted, s.FontSize(12), s.BreakAll(true))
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
			case "unknown", "started":
				return s.Palette.Warning
			default:
				return s.Palette.TextMuted
			}
		}))
	case 3:
		ui.Text(func() string { return a.buildResultLabel(row.Get()) }).Style(s.TextColor(func() s.Color {
			if row.Get().Result == "failed" {
				return s.Palette.Danger
			}
			return s.Palette.Text
		}))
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
