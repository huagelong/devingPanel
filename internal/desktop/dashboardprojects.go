package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/projectconfig"
)

type dashboardProject struct {
	entry   projectSummary
	targets int
	valid   bool
}

type projectListStatus struct {
	projects []dashboardProject
	err      error
}

func (a *App) watchProjectListStatus() *ui.Signal[*projectListStatus] {
	status := ui.NewSignal[*projectListStatus](nil)
	ui.Effect(func() {
		if a.dataStatus.Get() == "loading" || a.store == nil {
			return
		}
		entries := slices.Clone(a.projects.entries.Get())
		a.hosts.entries.Get()
		if a.projects.busy.Get() {
			return
		}
		store := a.store
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		ui.OnCleanup(cancel)
		go func() {
			counts, err := store.ProjectTargetCounts(ctx)
			rows := make([]dashboardProject, 0, len(entries))
			for _, entry := range entries {
				if err != nil || ctx.Err() != nil {
					break
				}
				manifest, _, loadErr := projectconfig.Load(entry.Directory)
				if loadErr == nil {
					entry.name = manifest.Name
				}
				rows = append(rows, dashboardProject{entry, counts[entry.ID], loadErr == nil})
			}
			if err == nil {
				err = ctx.Err()
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != context.Canceled {
					status.Set(&projectListStatus{rows, err})
				}
			})
		}()
	})
	return status
}

func (a *App) dashboardProjectStatus(wide bool) {
	status := a.watchProjectListStatus()
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text(func() string { return a.t("项目状态", "Project status") }).Style(section, s.FontSize(16))
				ui.Dynamic(func() {
					loaded := status.Get()
					if loaded == nil || loaded.err != nil {
						return
					}
					ready := 0
					for _, row := range loaded.projects {
						if row.valid && row.targets > 0 && !a.releaseProjectDirty(row.entry.ID) {
							ready++
						}
					}
					ui.Text(func() string {
						return fmt.Sprintf(a.t("%d 个就绪 / %d", "%d ready / %d"), ready, len(loaded.projects))
					}).Style(muted)
				})
			})
			ghost(func() string { return a.t("全部项目", "All projects") }).OnClick(func() { a.navigate(projects) })
		})
		ui.Column().Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8)).Children(func() {
			ui.Dynamic(func() {
				loaded := status.Get()
				switch {
				case a.dataStatus.Get() == "error" || loaded != nil && loaded.err != nil:
					ui.Text(func() string {
						return a.t("无法读取项目状态，重新打开总览后再试。", "Could not read project status. Reopen the overview to retry.")
					}).Style(muted)
				case loaded == nil:
					ui.Text(func() string { return a.t("正在读取项目状态", "Loading project status") }).Style(muted)
				case len(loaded.projects) == 0:
					ui.Text(func() string {
						return a.t("暂无项目，请前往项目页创建。", "No projects yet. Open Projects to create one.")
					}).Style(muted, s.Padding(20), s.MinHeight(60))
				default:
					if wide {
						ui.Row().Style(s.Padding(8), s.Gap(6), s.Align(s.Center), s.Background(s.Palette.Surface)).Children(func() {
							for i, n := range [][2]string{{"项目", "Project"}, {"本地路径", "Local path"}, {"目标", "Targets"}, {"状态", "Status"}, {"操作", "Action"}} {
								ui.Text(a.t(n[0], n[1])).Style(muted, projectCell(i, true), s.FontSize(12))
							}
						})
					}
					for _, row := range loaded.projects[:min(5, len(loaded.projects))] {
						a.dashboardProjectRow(row, wide)
					}
				}
			})
		})
	})
}

func (a *App) dashboardProjectRow(row dashboardProject, wide bool) {
	entry := row.entry
	name := entry.name
	if name == "" {
		name = filepath.Base(entry.Directory)
	}
	label := func() string {
		switch {
		case a.releaseProjectDirty(entry.ID):
			return a.t("请先保存项目修改", "Save project changes first")
		case !row.valid:
			return a.t("请检查项目配置文件", "Check project configuration files")
		case row.targets == 0:
			return a.t("请绑定目标主机", "Bind a target host")
		default:
			return a.t("就绪", "Ready")
		}
	}
	contents := func() {
		ui.Column().Style(projectCell(0, wide)).Children(func() {
			ghost(func() string { return name }).Style(s.AlignSelf(s.Start)).Disabled(func() bool {
				editor := a.projects.editor.Get()
				return a.projects.busy.Get() || editor != nil && editor.record.ID != entry.ID && editor.dirty()
			}).OnClick(func() {
				a.navigate(projects)
				if editor := a.projects.editor.Get(); editor == nil || editor.record.ID != entry.ID {
					a.openProject(entry.Project)
				}
			})
		})
		ui.Text(entry.Directory).Style(muted, projectCell(1, wide))
		ui.Text(func() string { return fmt.Sprintf(a.t("%d 台", "%d hosts"), row.targets) }).Style(projectCell(2, wide))
		ui.Column().Style(projectCell(3, wide)).Children(func() {
			ui.Dynamic(func() {
				tone := "warning"
				if row.valid && row.targets > 0 && !a.releaseProjectDirty(entry.ID) {
					tone = "success"
				}
				a.historyResultBadge(label(), tone)
			})
		})
		ghost(func() string { return a.t("发布", "Release") }).Style(projectCell(4, wide), s.AlignSelf(s.Start)).
			Label(func() string { return a.t("发布", "Release") + " · " + name }).
			Disabled(func() bool {
				return !row.valid || row.targets == 0 || a.releaseProjectDirty(entry.ID) || a.releaseWorkInProgress() ||
					a.release.batchWaiting.Get() != "" || a.release.batchVerifying.Get() != ""
			}).OnClick(func() {
			a.release.history.Set(false)
			a.release.step.Set(1)
			a.navigate(deploy)
			a.selectReleaseProject(entry)
		})
	}
	divider := s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(8), s.Gap(6))
	if wide {
		ui.Row().Style(divider, s.Align(s.Start)).Children(contents)
	} else {
		ui.Column().Style(divider).Children(contents)
	}
}

func projectCell(index int, wide bool) s.Attr {
	if !wide {
		return s.MinWidth(0)
	}
	switch index {
	case 2:
		return s.Width(44)
	case 4:
		return s.Width(56)
	case 1:
		return s.Of(s.Basis(0), s.Grow(1.7), s.MinWidth(0))
	default:
		return s.Of(s.Basis(0), s.Grow(1), s.MinWidth(0))
	}
}
