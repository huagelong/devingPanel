package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) awaitBatchProgress(ctx context.Context, store *localstate.Store, batchID string, first, size, pending int,
	retries <-chan localstate.ReleaseTask, retry func(localstate.ReleaseTask) bool) bool {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	waitingForDecision, waitingForEvidence := false, false
	defer func() {
		if waitingForDecision || waitingForEvidence {
			mygo.RunOnMain(func() {
				a.release.batchWaiting.Set("")
				a.release.batchVerifying.Set("")
			})
		}
	}()
	for ctx.Err() == nil {
		state, err := store.BatchProgress(ctx, batchID)
		if err != nil {
			mygo.RunOnMain(func() { a.release.message.Set("database") })
			return false
		}
		if state.Stopped {
			return false
		}
		decisionRequired := state.Failed && !state.Unknown
		if decisionRequired != waitingForDecision || state.Unknown != waitingForEvidence {
			waitingForDecision, waitingForEvidence = decisionRequired, state.Unknown
			decisionBatch, unverifiedBatch := "", ""
			if decisionRequired {
				decisionBatch = batchID
			}
			if state.Unknown {
				unverifiedBatch = batchID
			}
			mygo.RunOnMain(func() {
				a.release.batchWaiting.Set(decisionBatch)
				a.release.batchVerifying.Set(unverifiedBatch)
			})
		}
		if !state.Failed && !state.Unknown {
			if size == 0 {
				if state.UndoUntilMS <= time.Now().UnixMilli() {
					return true
				}
			} else {
				claimed, err := store.ClaimBatchWave(ctx, batchID, first, size, pending)
				if err != nil {
					mygo.RunOnMain(func() { a.release.message.Set("database") })
					return false
				}
				if claimed {
					return true
				}
			}
		}
		select {
		case <-ctx.Done():
			return false
		case target := <-retries:
			proceed := !decisionRequired || retry(target)
			mygo.RunOnMain(func() { a.release.batchRetrying.Set(false) })
			if !proceed {
				return false
			}
		case <-ticker.C:
		}
	}
	return false
}

func (a *App) batchTargetActions(task localstate.ReleaseTask) {
	ui.Show(func() bool {
		return task.Result == "failed" && a.release.batchWaiting.Get() == task.BatchID
	}, func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			ui.Show(func() bool { return canRetryBatchTarget(task) }, func() {
				a.namedAction(ui.Button(""), "refresh", func() string { return a.t("重试该主机", "Retry this host") }).
					Disabled(func() bool { return a.release.batchRetrying.Get() || a.release.stoppingBatch.Get() }).
					OnClick(func() { a.requestBatchRetry(task) })
			})
			a.namedAction(ui.Button(""), "skip", func() string { return a.t("跳过此台继续", "Skip and continue") }).
				Disabled(func() bool { return a.release.batchRetrying.Get() || a.release.stoppingBatch.Get() }).
				OnClick(func() { a.changeBatchSkip(task, false) })
		})
		ui.Text(func() string {
			return a.t("跳过后其余任务继续，8 秒内可撤销。", "Skipping continues the rest. You can undo within 8 seconds.")
		}).Style(muted)
	})
	ui.Show(func() bool {
		return task.Result == "skipped" && task.SkipUntilMS > a.release.batchClock.Get() &&
			task.SkipUntilMS > time.Now().UnixMilli() && a.release.busy.Get()
	}, func() {
		a.namedAction(ui.Button(""), "undo", func() string { return a.t("撤销跳过", "Undo skip") }).
			Style(style.AlignSelf(style.Start)).Disabled(a.release.stoppingBatch).
			OnClick(func() { a.changeBatchSkip(task, true) })
	})
}

func (a *App) changeBatchSkip(task localstate.ReleaseTask, undo bool) {
	if !a.release.busy.Get() || a.release.stoppingBatch.Get() || task.BatchID == "" ||
		(!undo && a.release.batchWaiting.Get() != task.BatchID) {
		return
	}
	store := a.store
	now := time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		change := store.SkipBatchTarget
		if undo {
			change = store.UndoBatchSkip
		}
		if err := change(ctx, task.BatchID, task.ID, now); err != nil {
			if !errors.Is(err, localstate.ErrBatchSkipUnavailable) {
				mygo.RunOnMain(func() { a.release.message.Set("database") })
			}
			return
		}
		details, err := store.ReadReleaseDetails(ctx, task.ID)
		mygo.RunOnMain(func() {
			if err != nil {
				a.release.message.Set("database")
				return
			}
			for _, updated := range details {
				if updated.ID == task.ID {
					a.replaceReleaseTask(updated)
					break
				}
			}
		})
		if !undo {
			time.AfterFunc(time.Until(now.Add(localstate.BatchSkipUndoWindow)), func() {
				if a.ctx.Err() == nil {
					mygo.RunOnMain(func() { a.release.batchClock.Set(time.Now().UnixMilli()) })
				}
			})
		}
	}()
}
