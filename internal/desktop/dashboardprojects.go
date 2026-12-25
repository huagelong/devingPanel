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
	entry       projectSummary
	targets     int
	valid       bool
	needsReview bool
}

func (a *App) projectIssue(row dashboardProject) string {
	editor := a.projects.editor.Get()
	switch {
	case row.needsReview:
		return a.t("恢复后待复核", "Review restored project")
	case editor != nil && editor.dirtyForProject(row.entry.ID):
		return a.t("请先保存项目修改", "Save project changes first")
	case row.entry.timedOut:
		return a.t("读取超时，请打开项目重试", "Read timed out. Open the project to retry.")
	case !row.valid:
		return a.t("请检查项目配置文件", "Check project configuration files")
	case row.targets == 0:
		return a.t("请绑定目标主机", "Bind a target host")
	}
	return ""
}

type projectListStatus struct {
	byID     map[int64]dashboardProject
	projects []dashboardProject
	err      error
}

func checkProjectFiles(ctx context.Context, entries []projectSummary, load func(projectSummary) (string, bool)) {
	jobs := make(chan int, len(entries))
	for index, entry := range entries {
		if time.Since(entry.checkedAt) >= time.Minute {
			jobs <- index
		}
	}
	close(jobs)
	if len(jobs) == 0 {
		return
	}
	completed := make(chan int, len(jobs))
	results := slices.Clone(entries)
	remaining := len(jobs)
	for range min(4, remaining) {
		go func() {
			for index := range jobs {
				if ctx.Err() != nil {
					return
				}
				row := &results[index]
				row.name, row.valid = load(*row)
				row.timedOut = false
				row.checkedAt = time.Now()
				completed <- index
			}
		}()
	}
	for range remaining {
		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				now := time.Now()
				for index, row := range entries {
					if now.Sub(row.checkedAt) >= time.Minute {
						entries[index].checkedAt = now
						entries[index].valid = false
						entries[index].timedOut = true
					}
				}
			}
			return
		case index := <-completed:
			entries[index] = results[index]
		}
	}
}

func (a *App) watchProjectListStatus() *ui.Signal[*projectListStatus] {
	status := ui.NewSignal[*projectListStatus](nil)
	ui.Effect(func() {
		a.page.Get()
		if !a.dataReady() || a.projects.loadFailed.Get() || a.store == nil {
			return
		}
		entries := slices.Clone(a.projects.entries.Get())
		a.hosts.entries.Get()
		if a.projects.busy.Get() {
			return
		}
		store := a.store
		active, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		go func() {
			ctx, done := context.WithTimeout(active, 5*time.Second)
			defer done()
			statuses, err := store.ProjectStatuses(ctx)
			if err == nil {
				checkProjectFiles(ctx, entries, func(entry projectSummary) (string, bool) {
					manifest, _, loadErr := projectconfig.LoadFile(entry.Directory, entry.ManifestFile())
					return manifest.Name, loadErr == nil
				})
			}
			rows := make([]dashboardProject, 0, len(entries))
			byID := make(map[int64]dashboardProject, len(entries))
			for _, entry := range entries {
				if err != nil || ctx.Err() == context.Canceled {
					break
				}
				current := statuses[entry.ID]
				row := dashboardProject{entry, current.Targets, entry.valid && time.Since(entry.checkedAt) < time.Minute, current.NeedsReview}
				rows = append(rows, row)
				byID[entry.ID] = row
			}
			mygo.RunOnMain(func() {
				if active.Err() == nil {
					status.Set(&projectListStatus{projects: rows, byID: byID, err: err})
					if err == nil {
						a.projects.entries.Set(entries)
					}
				}
			})
		}()
	})
	return status
}

func (a *App) dashboardProjectStatus(status *ui.Signal[*projectListStatus]) {
	ui.Column().Style(s.Gap(12)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return a.t("项目状态", "Project status") }).Style(section)
				ui.Dynamic(func() {
					loaded := status.Get()
					if a.projectListFailed() || loaded == nil || loaded.err != nil {
						return
					}
					ready := 0
					for _, row := range loaded.projects {
						if a.projectIssue(row) == "" {
							ready++
						}
					}
					ui.Text(func() string {
						return fmt.Sprintf(a.t("%d 个就绪 / %d", "%d ready / %d"), ready, len(loaded.projects))
					}).Style(muted)
				})
			})
			a.toolIcon("folder", "全部项目", "All projects").Style(muted).OnClick(func() { a.navigate(projects) })
		})
		ui.Column().Style(panel, s.Gap(0)).Children(func() {
			ui.Dynamic(func() {
				loaded := status.Get()
				switch {
				case a.projectListFailed():
					ui.Text(a.t("无法读取项目列表，请重新打开客户端。", "Could not load projects. Restart the app to retry.")).Style(muted)
				case loaded != nil && loaded.err != nil:
					ui.Text(func() string {
						return a.t("无法读取项目状态，重新打开总览后再试。", "Could not read project status. Reopen the overview to retry.")
					}).Style(muted)
				case loaded == nil:
					a.loadingRows("正在读取项目状态", "Loading project status", 2)
				case len(loaded.projects) == 0:
					ui.Text(func() string {
						return a.t("暂无项目，请前往项目页创建。", "No projects yet. Open Projects to create one.")
					}).Style(muted)
				default:
					preview := dashboardPreview(loaded.projects, func(row dashboardProject) bool { return a.projectIssue(row) != "" })
					for index, row := range preview {
						if index > 0 {
							ui.Box().Style(s.Height(1), s.Background(s.Palette.Border), s.Margin(12, 0))
						}
						a.dashboardProjectRow(row)
					}
				}
			})
		})
	})
}

func (a *App) dashboardProjectRow(row dashboardProject) {
	entry := row.entry
	name := entry.name
	if name == "" {
		name = filepath.Base(entry.Directory)
	}
	label := func() string {
		if reason := a.projectIssue(row); reason != "" {
			return reason
		}
		return a.t("就绪", "Ready")
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.ButtonBase().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(12), s.Justify(s.Start), s.Hover(s.TextColor(a.linkColor()))).
			Label(name).Disabled(a.projects.busy).OnClick(func() { a.chooseProject(entry.Project) }).Children(func() {
			ui.Icon(shellIcons["folder"]).Style(s.Width(20), s.Height(20), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(name).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
					ui.Dynamic(func() {
						tone := "warning"
						if a.projectIssue(row) == "" {
							tone = "success"
						}
						a.historyResultBadge(label(), tone)
					})
				})
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Text(func() string { return fmt.Sprintf(a.t("%d 台主机", "%d hosts"), row.targets) }).Style(muted, s.FontSize(12), s.NoShrink(true))
					pathText := entry.Directory
					if cfg := projectConfigDisplay(entry.Project, false); cfg != "" {
						pathText += " · " + cfg
					}
					ui.Text(pathText).Style(muted, s.FontSize(12), s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
				})
			})
		})
		a.namedAction(ui.Button(""), "rocket", func() string { return a.t("发布", "Release") }).Style(s.NoShrink(true)).
			Label(func() string { return a.t("发布", "Release") + " · " + name }).
			Disabled(func() bool {
				return a.projectIssue(row) != "" || a.projects.busy.Get() || a.releaseSelectionLocked()
			}).OnClick(func() {
			a.release.history.Set(false)
			a.release.step.Set(releaseProjectStep)
			a.navigate(deploy)
			a.selectReleaseProject(entry)
		})
	})
}
