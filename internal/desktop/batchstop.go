package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo"
)

func (a *App) confirmStopBatch(batchID string, recovered bool) {
	if a.release.stoppingBatch.Get() || (recovered && a.releaseWorkInProgress()) ||
		(!recovered && !a.release.busy.Get()) {
		return
	}
	a.release.stoppingBatch.Set(true)
	if recovered {
		a.release.busy.Set(true)
	}
	store := a.store
	options := mygo.MessageOptions{
		Parent: a.window, Title: a.t("终止批次", "Stop batch"),
		Message:       a.t("取消尚未开始的目标？", "Cancel targets that have not started?"),
		Detail:        a.t("已经开始部署的主机会继续执行。", "Deployments already in progress will continue."),
		Buttons:       []string{a.t("返回", "Back"), a.t("终止批次", "Stop batch")},
		DefaultButton: 0, CancelButton: 0,
	}
	go func() {
		if recovered {
			defer a.finishBatch(store, batchID, false)
		}
		reply, err := a.confirmAction(options, "stop")
		if err == nil && reply.Button == 1 {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			err = store.StopBatch(ctx, batchID)
			cancel()
		}
		mygo.RunOnMain(func() {
			a.release.stoppingBatch.Set(false)
			if err != nil {
				if recovered {
					a.release.rollbackMessage.Set("database")
				} else {
					a.release.message.Set("database")
				}
			}
		})
	}()
}
