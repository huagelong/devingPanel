package desktop

import (
	"fmt"
	"os"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) releaseHistoryTable(records [][]localstate.ReleaseTask, showProject bool) {
	targets := ui.NewSignal[*[]localstate.ReleaseTask](nil)
	ui.DialogFor(targets, func(tasks *[]localstate.ReleaseTask, dialog ui.Element) {
		a.renderDialog(dialog, dialogLayout{
			title: func() string { return a.t("选择回滚主机", "Choose a rollback host") },
			close: func() { targets.Set(nil) }, list: true,
			content: func() {
				ui.Column().Style(s.Gap(12), s.Padding(10, 14)).Children(func() {
					first := (*tasks)[0]
					ui.Text(first.Project).Style(section, s.BreakAll(true))
					ui.Text(first.Tag).Style(muted, s.Font("monospace"), s.BreakAll(true))
					for _, task := range *tasks {
						ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(8, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Text(task.Host).Style(s.Grow(1), s.MinWidth(0), s.BreakAll(true))
							a.iconAction(ui.Button(""), "undo", func() string { return a.t("回滚", "Rollback") + " · " + task.Host }).OnClick(func() {
								targets.Set(nil)
								a.requestRollback(task)
							})
						})
					}
				})
			},
		})
	})

	targetLabel := a.t("目标主机数", "Targets")
	if showProject {
		targetLabel = a.t("目标主机", "Targets")
	}
	labels := []string{a.t("时间", "Time"), a.t("发布标识", "Release tag"), targetLabel,
		a.t("结果", "Result"), a.t("耗时", "Elapsed"), a.t("操作", "Actions")}
	tracks := []s.Track{s.Fixed(146), s.Fr(2).Min(0), s.Fixed(80), s.Fr(1).Min(105), s.Fixed(60), s.Fixed(54)}
	if showProject {
		labels = slices.Insert(labels, 1, a.t("项目", "Project"))
		tracks = []s.Track{
			s.Fr(2.3).Min(130), s.Fr(0.9).Min(60), s.Fr(2.1).Min(0), s.Fr(1).Min(65),
			s.Fr(2.3).Min(92), s.Fr(1.2).Min(48), s.Fixed(108),
		}
	}
	table := ui.Column().Style(panel, s.Padding(0), s.Gap(0), s.MinWidth(0))
	size := table.Size()
	window := ui.Current().Size()
	table.Children(func() {
		ui.DynamicOn(func() bool { return window.Get().Width >= 1024 && size.Get().Width >= 650 }, func(wide bool) {
			rowStyle := s.Of(s.Padding(10, 14), s.GapX(12), s.GapY(8), s.Align(s.Center), s.MinWidth(0))
			if wide {
				rowStyle = s.Of(rowStyle, s.Columns(s.Tracks(tracks...)))
				ui.Box().Style(rowStyle, s.MinHeight(40), s.Background(s.Palette.Surface)).Children(func() {
					for i, label := range labels {
						cell := ui.Text(label).Style(muted, s.FontSize(12))
						if i == len(labels)-1 {
							cell.Style(s.JustifySelf(s.End))
						}
					}
				})
			} else {
				rowStyle = s.Of(rowStyle, s.Columns(s.Repeat(2, s.Fr(1).Min(0))))
			}
			for index, record := range records {
				task := record[0]
				label, tone := a.historyResult(record)
				tag := shortReleaseTag(task.Tag)
				values := []string{task.CreatedAt, tag, fmt.Sprintf(a.t("%d 台", "%d hosts"), len(record)), label, releaseElapsed(record)}
				if showProject {
					values = slices.Insert(values, 1, task.Project)
				}
				row := ui.Box().Style(rowStyle, s.MinHeight(54))
				if wide || index > 0 {
					row.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
				}
				row.Children(func() {
					expanded := ui.NewSignal(false)
					if !wide {
						ui.Column().Style(s.MinWidth(0), s.Gap(4)).Children(func() {
							if showProject {
								ui.Text(task.Project).Style(s.FontWeight(s.Semibold), s.BreakAll(true))
							}
							ui.Text(tag).Style(s.Font("monospace"), s.FontSize(12), s.BreakAll(true)).Tooltip(task.Tag)
						})
						ui.Row().Style(s.Justify(s.End), s.MinWidth(0)).Children(func() { a.historyResultBadge(label, tone) })
					} else {
						for i, value := range values {
							ui.Column().Style(s.MinWidth(0)).Children(func() {
								if i == len(values)-2 {
									a.historyResultBadge(value, tone)
									return
								}
								text := ui.Text(value).Style(s.BreakAll(true))
								if showProject && i == 1 {
									text.Style(s.FontWeight(s.Semibold))
								}
								if i == len(values)-4 {
									text.Style(s.Font("monospace"), s.FontSize(12), s.SingleLine(true)).Tooltip(task.Tag)
								}
							})
						}
					}
					actions := ui.Row().Style(s.Gap(4), s.Wrap(true), s.Justify(s.End))
					if !wide {
						actions.Style(s.Justify(s.Start))
					}
					actions.Children(func() {
						a.toolIcon("info", "详情", "Details").OnClick(func() { a.release.rollbackMessage.Set(""); a.release.historyDetails.Set(task.ID) })
						if showProject {
							eligible := func() []localstate.ReleaseTask {
								var available []localstate.ReleaseTask
								for _, candidate := range record {
									if a.rollbackAvailable(candidate) {
										available = append(available, candidate)
									}
								}
								return available
							}
							a.toolIcon("undo", "回滚", "Rollback").Disabled(func() bool {
								return a.releaseWorkInProgress() || len(eligible()) == 0
							}).OnClick(func() {
								available := eligible()
								// 混合任务需先选择组件，避免误把整次发布的回滚理解为仅回滚 Compose。
								if slices.ContainsFunc(available, func(t localstate.ReleaseTask) bool { return len(t.Components) > 0 }) {
									a.release.rollbackMessage.Set("")
									a.release.historyDetails.Set(task.ID)
									return
								}
								switch len(available) {
								case 0:
									return
								case 1:
									a.requestRollback(available[0])
								default:
									targets.Set(&available)
								}
							})
						}
					})
					if !wide {
						a.iconAction(ui.ButtonBase().Style(ghostStyle), "more", func() string {
							if expanded.Get() {
								return a.t("收起发布信息", "Hide release information")
							}
							return a.t("更多发布信息", "More release information")
						}).Style(s.JustifySelf(s.End)).OnClick(func() { expanded.Set(!expanded.Get()) })
						ui.Show(expanded.Get, func() {
							ui.Column().Style(s.ColumnSpan(2), s.Gap(4)).Children(func() {
								for _, i := range []int{0, len(values) - 3, len(values) - 1} {
									ui.Text(labels[i] + " · " + values[i]).Style(muted)
								}
							})
						})
					}
				})
			}
		})
	})
}

func composeRollbackEligible(task localstate.ReleaseTask) bool {
	if task.RollbackOf != 0 {
		return false
	}
	if len(task.Components) == 0 {
		return task.Result == "healthy" || task.Result == "started"
	}
	return len(task.Images) > 0 && (task.Result == "healthy" ||
		(task.Result == "failed" || task.Result == "skipped") && slices.ContainsFunc(task.Components, func(v localstate.ComponentVersion) bool {
			return v.Kind == "compose" && v.State == "healthy"
		}))
}

func (a *App) rollbackAvailable(task localstate.ReleaseTask) bool {
	if task.RollbackOf == 0 && (task.Result == "healthy" || task.Result == "failed" || task.Result == "skipped") &&
		slices.ContainsFunc(task.Components, func(v localstate.ComponentVersion) bool { return v.Kind != "compose" && v.State == "healthy" }) &&
		a.applicationHostAvailable(task) {
		return true
	}
	if !task.HasMaterials || task.Cleanup != "" || !composeRollbackEligible(task) {
		return false
	}
	if !slices.ContainsFunc(a.hosts.entries.Get(), func(host localstate.Host) bool { return host.ID == task.HostID }) {
		return false
	}
	info, err := os.Stat(task.Archive)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func (a *App) historyResult(tasks []localstate.ReleaseTask) (string, string) {
	counts := make(map[string]int)
	for _, task := range tasks {
		counts[task.Result]++
	}
	started := counts["healthy"] + counts["started"]
	switch {
	case counts["unknown"] > 0:
		return a.t("待核实", "Needs verification"), "warning"
	case counts["running"]+counts["pending"] > 0:
		if counts["failed"] > 0 {
			return a.t("已暂停", "Paused"), "warning"
		}
		return a.t("进行中", "In progress"), ""
	case counts["healthy"] == len(tasks):
		return a.t("成功", "Success"), "success"
	case started == len(tasks):
		return a.t("已启动，未验证就绪", "Started, readiness unverified"), "warning"
	case started > 0:
		return a.t("部分成功", "Partial success"), "warning"
	case counts["failed"] > 0:
		return a.t("失败", "Failed"), "danger"
	case counts["skipped"] > 0:
		return a.t("已跳过", "Skipped"), ""
	case counts["canceled"] > 0:
		return a.t("已取消", "Canceled"), ""
	default:
		return a.buildResultLabel(tasks[0]), ""
	}
}

func (a *App) historyResultColor(tone string) s.Color {
	theme := a.theme.Get()
	switch tone {
	case "success":
		return theme.Success
	case "danger":
		return theme.Danger
	case "warning":
		return theme.Warning
	default:
		return theme.TextMuted
	}
}

func (a *App) historyResultBadge(label, tone string) {
	color := func() s.Color { return a.historyResultColor(tone) }
	ui.Row().Style(s.AlignSelf(s.Start), s.MaxWidth(s.Fill), s.Align(s.Center), s.Gap(5), s.Padding(3, 7), s.Radius(12),
		s.Background(func() s.Color { return color().Alpha(0.12) })).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(color))
		ui.Text(label).Style(s.FontSize(12), s.TextColor(color), s.MinWidth(0), s.Shrink(1))
	})
}
