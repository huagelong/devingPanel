package desktop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) requestHostDeletion(host localstate.Host) {
	if editor := a.projects.editor.Get(); editor != nil && editor.environment.scope.Get() == host.ID && editor.environment.dirty() {
		a.notify(a.t("请先到项目的环境变量页保存或放弃这台主机的草稿。", "Save or discard this host’s variable draft in Projects first."), false)
		return
	}
	if a.store == nil || a.releaseWorkInProgress() || a.projects.busy.Get() || a.hosts.form.Get() != nil {
		return
	}
	a.maintenanceBusy.Set(true)
	a.hosts.message.Set("")
	store, window := a.store, a.window
	title := a.t("删除主机？", "Delete host?")
	detail := a.t("将删除本机配置和凭据，解除 %d 个项目的绑定并清除该主机的项目环境变量。VPS 与发布历史会保留。", "Removes local settings and credentials, unlinks %d projects, and removes project environment variables for this host. The VPS and release history are kept.")
	buttons := []string{a.t("取消", "Cancel"), a.t("删除", "Delete")}
	failure := a.t("无法删除主机。请检查发布是否已结束后重试。", "Could not delete the host. Check that its release has finished and try again.")
	success := a.t("主机配置已删除。", "Host configuration deleted.")
	pending := a.t("主机配置已删除。未清除的凭据将在下次启动时重试。", "Host configuration deleted. The app will retry credential removal at its next start.")
	go func() {
		deleted, message := false, failure
		var tasks []localstate.ReleaseTask
		defer func() {
			mygo.RunOnMain(func() {
				if deleted {
					a.removeDeletedHost(host)
					for _, task := range tasks {
						a.replaceReleaseTask(task)
					}
				}
				a.notify(message, deleted && message == success)
				a.maintenanceBusy.Set(false)
			})
		}()
		previewCtx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		count, err := store.HostProjectCount(previewCtx, host.ID)
		cancel()
		if err != nil {
			return
		}
		reply, err := a.confirmAction(mygo.MessageOptions{
			Parent: window, Title: title, Message: host.Name + "\n" + host.User + "@" + host.NetworkAddress(),
			Detail: fmt.Sprintf(detail, count), Buttons: buttons, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
		}, "delete")
		if err != nil || reply.Button != 1 || a.ctx.Err() != nil {
			message = ""
			return
		}
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		if err := store.DeleteHost(ctx, host.ID); err != nil {
			return
		}
		deleted, message = true, success
		if !removeQueuedHostCredentials(ctx, store, removeHostCredential) {
			message = pending
		}
		tasks, _ = store.ReadReleaseTasks(ctx)
	}()
}

func (a *App) removeDeletedHost(deleted localstate.Host) {
	id := deleted.ID
	if target := a.containerLog.Get(); target != nil && target.host.ID == id {
		a.containerLog.Set(nil)
	}
	matches := func(host localstate.Host) bool { return host.ID == id }
	entries := a.hosts.entries.Get()
	position := slices.IndexFunc(entries, matches)
	remaining := slices.DeleteFunc(slices.Clone(entries), matches)
	for _, selection := range []*ui.Signal[int64]{a.hosts.detailID, a.containerHost} {
		if position >= 0 && selectedHostRecord(entries, selection.Get()).ID == id {
			next := int64(0)
			if len(remaining) > 0 {
				next = remaining[min(position, len(remaining)-1)].ID
			}
			selection.Set(next)
		}
	}
	a.hosts.entries.Set(remaining)
	if editor := a.projects.editor.Get(); editor != nil {
		removeID := func(value int64) bool { return value == id }
		editor.targets.Set(slices.DeleteFunc(slices.Clone(editor.targets.Get()), removeID))
		editor.targetDraft.Set(slices.DeleteFunc(slices.Clone(editor.targetDraft.Get()), removeID))
		form := &editor.environment
		form.records.Set(slices.DeleteFunc(slices.Clone(form.records.Get()), func(variable localstate.EnvironmentVariable) bool {
			return variable.HostID == id
		}))
		if form.scope.Get() == id {
			form.resetDraft()
			form.scope.Set(0)
		}
	}
	previousTargets := a.release.targets.Get()
	targets := slices.DeleteFunc(slices.Clone(previousTargets), matches)
	a.release.targets.Set(targets)
	if a.release.step.Get() == releaseConfirmStep && len(targets) != len(previousTargets) {
		a.release.review.Set(nil)
		a.setReleaseBatchTargets(slices.DeleteFunc(slices.Clone(a.release.batchHosts.Get()), matches))
	}
}

func removeQueuedHostCredentials(ctx context.Context, store *localstate.Store, remove func(string) error) bool {
	refs, err := store.HostCredentialsToRemove(ctx)
	if err != nil {
		return false
	}
	complete := true
	for _, ref := range refs {
		if err := remove(ref); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
			complete = false
			continue
		}
		if err := store.FinishHostCredentialRemoval(ctx, ref); err != nil {
			complete = false
		}
	}
	return complete
}
