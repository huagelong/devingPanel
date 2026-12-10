package desktop

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func releaseHistoryRecords(tasks []localstate.ReleaseTask) [][]localstate.ReleaseTask {
	var records [][]localstate.ReleaseTask
	batches := make(map[string]int)
	for _, task := range tasks {
		if index, found := batches[task.BatchID]; found {
			records[index] = append(records[index], task)
			continue
		}
		if task.BatchID != "" {
			batches[task.BatchID] = len(records)
		}
		records = append(records, []localstate.ReleaseTask{task})
	}
	return records
}

func (a *App) openReleaseDetails(id int64) {
	a.release.historyDetails.Set(id)
	a.release.history.Set(true)
	a.navigate(deploy)
}

func (a *App) openReleaseHistory() {
	a.openReleaseDetails(0)
}

func (a *App) emptyProjectHistory() {
	ui.Column().Style(panel, s.Gap(12)).Children(func() {
		ui.Text(func() string { return a.t("暂无发布记录", "No releases yet") }).Style(s.AlignSelf(s.Center), s.Padding(16), muted)
		a.projectHistoryFoot(0, 0, 0, nil)
	})
}

func (a *App) projectHistoryFoot(total, current, last int, change func(int)) {
	ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.Padding(8, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text(func() string {
			return fmt.Sprintf(a.t("每页 20 条 · 共 %d 条 · 第 %d / %d 页", "20 per page · %d total · Page %d / %d"), total, current+1, last+1)
		}).Style(muted, s.Grow(1))
		ui.Button(func() string { return a.t("上一页", "Previous") }).Disabled(current == 0).OnClick(func() {
			if change != nil {
				change(current - 1)
			}
		})
		ui.Button(func() string { return a.t("下一页", "Next") }).Disabled(current == last).OnClick(func() {
			if change != nil {
				change(current + 1)
			}
		})
	})
}

func (a *App) projectReleaseHistory(projectID int64) {
	const pageSize = 20
	page := ui.NewSignal(0)
	type pageResult struct {
		tasks []localstate.ReleaseTask
		total int
		err   error
	}
	result := ui.NewSignal[*pageResult](nil)
	store := a.store
	ui.Effect(func() {
		requested := page.Get()
		// Task updates also refresh the persisted results on this page.
		a.release.tasks.Get()
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		ui.OnCleanup(cancel)
		go func() {
			tasks, total, err := store.ReadProjectReleasePage(ctx, projectID, requested, pageSize)
			mygo.RunOnMain(func() {
				if ctx.Err() != context.Canceled {
					result.Set(&pageResult{tasks: tasks, total: total, err: err})
				}
			})
		}()
	})
	ui.Dynamic(func() {
		history := result.Get()
		if history == nil {
			a.notice("正在读取发布历史", "Loading release history")
			return
		}
		if history.err != nil {
			a.notice("无法读取发布历史，请重新打开此页。", "Could not read the release history. Reopen this tab.")
			return
		}
		records := releaseHistoryRecords(history.tasks)
		if len(records) == 0 {
			a.emptyProjectHistory()
			return
		}
		lastPage := (history.total - 1) / pageSize
		current := min(page.Get(), lastPage)
		a.releaseHistoryTable(records, false)
		a.projectHistoryFoot(history.total, current, lastPage, func(n int) { result.Set(nil); page.Set(n) })
	})
}

func (a *App) projectBatchResult(record []localstate.ReleaseTask) string {
	finished := 0
	for _, task := range record {
		if task.Result == "healthy" || task.Result == "started" {
			finished++
		}
	}
	return strconv.Itoa(finished) + " / " + strconv.Itoa(len(record)) + a.t(" 台已启动", " started")
}
