package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) componentLabel(v localstate.ComponentVersion) string {
	switch v.State {
	case "queued":
		return a.t("未部署", "Not deployed")
	case "staged":
		return a.t("上传完成，尚未切换", "Staged")
	case "activating":
		return a.t("切换中", "Activating")
	case "healthy":
		return a.t("检查通过", "Verified")
	case "failed":
		return a.t("启动或检查失败", "Activation failed")
	case "build-failed":
		return a.t("构建失败", "Build failed")
	case "conflict":
		return a.t("无法核对原版本", "Previous version mismatch")
	case "upload-failed":
		return a.t("上传或校验失败", "Transfer failed")
	case "restored":
		return a.t("已恢复旧版本", "Restored")
	case "restore-failed":
		return a.t("恢复结果待核实", "Verify recovery")
	case "no-previous":
		return a.t("缺少可恢复的旧版本", "No verified previous version")
	case "removed":
		return a.t("已清理", "Cleaned up")
	default:
		return a.t("待核实", "Needs verification")
	}
}

func (a *App) applicationHostAvailable(task localstate.ReleaseTask) bool {
	return slices.ContainsFunc(a.hosts.entries.Get(), func(h localstate.Host) bool {
		return h.ID == task.HostID && h.Fingerprint != "" && h.Fingerprint == task.ComponentHostKey
	})
}

func (a *App) componentRows(task localstate.ReleaseTask, history bool) {
	for _, v := range task.Components {
		ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(v.Name+" · "+a.componentLabel(v)).Style(s.Grow(1), s.MinWidth(0), s.BreakAll(true))
			if history && v.Kind != "compose" && v.State == "healthy" && task.RollbackOf == 0 && task.Result != "unknown" {
				a.secondaryIcon("undo", "回滚此组件", "Roll back component").Disabled(func() bool {
					return a.releaseWorkInProgress() || !a.applicationHostAvailable(task)
				}).OnClick(func() { a.rollbackComponent(task, v) })
			}
			if (task.Result == "failed" || task.Result == "skipped") && slices.Contains([]string{"failed", "build-failed", "upload-failed", "no-previous", "restored", "conflict"}, v.State) {
				a.secondaryIcon("refresh", "重新发布此组件", "Release component again").Disabled(func() bool {
					return a.releaseSelectionLocked() || !a.applicationHostAvailable(task)
				}).OnClick(func() { a.retryComponent(task, v.Name) })
			}
		})
	}
}

func (a *App) retryComponent(task localstate.ReleaseTask, name string) {
	if a.releaseSelectionLocked() {
		return
	}
	for _, entry := range a.projects.entries.Get() {
		if entry.ID == task.ProjectID {
			a.release.historyDetails.Set(0)
			a.release.history.Set(false)
			a.navigate(deploy)
			a.selectForRelease(entry, name, task.HostID)
			return
		}
	}
	a.notify(a.t("原项目已删除。", "The original project was removed."), false)
}

func (a *App) rollbackComponent(source localstate.ReleaseTask, v localstate.ComponentVersion) {
	if a.releaseWorkInProgress() || a.store == nil {
		return
	}
	hosts := a.hosts.entries.Get()
	i := slices.IndexFunc(hosts, func(h localstate.Host) bool {
		return h.ID == source.HostID && h.Fingerprint != "" && h.Fingerprint == source.ComponentHostKey
	})
	if i < 0 {
		a.notify(a.t("无法确认原主机身份。", "The original host could not be verified."), false)
		return
	}
	h := hosts[i]
	store := a.store
	opts := mygo.MessageOptions{Title: a.t("回滚此组件", "Roll back component"), Message: source.Project + " · " + v.Name + " · " + source.Tag, Detail: environmentHostLabel(h) + "\n" + v.Directory, Buttons: []string{a.t("取消", "Cancel"), a.t("确认回滚", "Roll back")}, DestructiveButtons: []int{1}}
	a.release.busy.Set(true)
	go func() {
		reply, err := a.confirmAction(opts, "undo")
		if err != nil || reply.Button != 1 {
			a.finishRollbackRequest("")
			return
		}
		a.executeComponentRollback(store, source, v, h, "")
	}()
}

func (a *App) executeComponentRollback(store *localstate.Store, source localstate.ReleaseTask, v localstate.ComponentVersion, h localstate.Host, requestID string) {
	ctx, cancel := context.WithTimeout(a.ctx, 12*time.Minute)
	defer cancel()
	abort := func() {
		mygo.RunOnMain(func() {
			a.release.busy.Set(false)
			a.notify(a.t("无法回滚，请核对主机、当前任务和版本目录。", "Check the host, pending tasks and release files before rollback."), false)
		})
	}
	if pending, err := store.PendingDeployment(ctx, source.ProjectID, h.ID); err != nil || pending {
		abort()
		return
	}
	auth, err := hostAuth(h, "", hostKey{})
	if err != nil {
		abort()
		return
	}
	client, disconnect, _, err := connectSSHHost(ctx, store, h, h.Fingerprint, auth)
	if err != nil || client == nil {
		abort()
		return
	}
	defer disconnect()
	old, err := previousApplication(ctx, client, store, localstate.ReleaseTask{ProjectID: source.ProjectID, HostID: h.ID, ComponentHostKey: h.Fingerprint}, v)
	if err != nil || old.Version == "" || old.Version == v.Version || !componentIntact(client, v) || linuxPlatform(client) != source.Platform {
		abort()
		return
	}
	v.State = "activating"
	t, err := store.CreateRollbackTask(ctx, localstate.ReleaseTask{
		MCPRequestID: requestID,
		ProjectID:    source.ProjectID, Project: source.Project, RollbackOf: source.ID,
		Host: source.Host, Tag: source.Tag, Platform: source.Platform,
		Phase: "rollback", Result: "running", CreatedAt: time.Now().Format(time.DateTime),
		Components: []localstate.ComponentVersion{v},
	}, localstate.ReleaseEvidence{HostID: h.ID, Fingerprint: h.Fingerprint, Directory: versionPath(v)})
	if err != nil {
		abort()
		return
	}
	_ = store.AppendDockerBuildEvent(ctx, t.ID, v.Name+" · activating")
	a.showBuild(t)
	err = switchComponent(client, v, old.Version)
	if err == nil {
		err = waitForApplication(ctx, client, v)
	}
	result := "healthy"
	if err != nil {
		result = remoteOutcome(ctx, err)
	}
	if !componentState(ctx, store, &t, 0, result) {
		result = "unknown"
	}
	a.finishRemoteTask(store, t, "rollback", result)
}

// 中断后必须核对每个组件。仅 Docker 正常或仅链接存在都不能证明整台主机已更新。
func verifyApplications(ctx context.Context, store *localstate.Store, t *localstate.ReleaseTask, hosts []localstate.Host) string {
	i := slices.IndexFunc(hosts, func(h localstate.Host) bool {
		return h.ID == t.HostID && h.Fingerprint != "" && h.Fingerprint == t.ComponentHostKey
	})
	if i < 0 {
		return "connection"
	}
	h := hosts[i]
	auth, err := hostAuth(h, "", hostKey{})
	if err != nil {
		return "connection"
	}
	client, disconnect, _, err := connectSSHHost(ctx, store, h, h.Fingerprint, auth)
	if err != nil || client == nil {
		return "connection"
	}
	defer disconnect()
	if linuxPlatform(client) != t.Platform {
		return "connection"
	}
	return verifyConnectedApplications(ctx, client, store, t)
}

func verifyConnectedApplications(ctx context.Context, client *ssh.Client, store *localstate.Store, t *localstate.ReleaseTask) string {
	if t.Phase == "uploading" || t.Phase == "loading" {
		if store.ResolveInterruptedTransfer(ctx, t) != nil {
			return "database"
		}
		return "failed"
	}
	observed := slices.Clone(t.Components)
	result, phase := "healthy", "verified"
	for n, v := range observed {
		if v.State == "staged" || v.State == "queued" || v.State == "restored" {
			result, phase = "failed", "health-check"
			continue
		}
		if v.Kind == "compose" {
			evidence, err := store.ReleaseEvidence(ctx, t.ID)
			if err != nil || evidence.HostID != t.HostID || evidence.Fingerprint != t.ComponentHostKey {
				return "unknown"
			}
			switch checkDeploymentEvidence(client, evidence) {
			case "healthy":
				observed[n].State = "healthy"
			case "unhealthy", "started":
				observed[n].State = "failed"
				result, phase = "failed", "health-check"
			case "unknown":
				// SSH 可能在旧容器已恢复、结果尚未写回时断开。只接受同一实例、项目和旧目录的完整证据。
				old, err := store.PreviousCompose(ctx, t.ProjectID, t.HostID, t.ID)
				if err != nil {
					return "unknown"
				}
				previous, err := store.ReleaseEvidence(ctx, old.ID)
				if err != nil || previous.HostID != evidence.HostID || previous.Fingerprint != evidence.Fingerprint ||
					previous.DockerID != evidence.DockerID || previous.ProjectKey != evidence.ProjectKey ||
					previous.Directory == "" || previous.Directory == evidence.Directory ||
					checkDeploymentEvidence(client, previous) != "healthy" {
					return "unknown"
				}
				observed[n].State = "restored"
				result, phase = "failed", "health-check"
			default:
				return "unknown"
			}
			continue
		}
		current, err := currentVersion(client, v.Directory)
		if err != nil {
			return "unknown"
		}
		if current == "" {
			observed[n].State = "failed"
			result, phase = "failed", "health-check"
			continue
		}
		if current != v.Version {
			old, err := previousApplication(ctx, client, store, *t, v)
			if err != nil || old.Version == "" {
				return "unknown"
			}
			err = checkApplication(client, old)
			if err == nil {
				observed[n].State = "restored"
				result, phase = "failed", "health-check"
				continue
			}
			var exit *ssh.ExitError
			if !errors.As(err, &exit) {
				return "unknown"
			}
			if old.Unit != "" {
				out, stateErr := remoteCommand(client, "systemctl", "show", "-p", "ActiveState", "--value", old.Unit+".service")
				if stateErr != nil || slices.Contains([]string{"activating", "deactivating", "reloading"}, strings.TrimSpace(string(out))) {
					return "unknown"
				}
			}
			observed[n].State = "failed"
			result, phase = "failed", "health-check"
			continue
		}
		if !componentIntact(client, v) {
			return "unknown"
		}
		err = checkApplication(client, v)
		if err != nil {
			var exit *ssh.ExitError
			if !errors.As(err, &exit) {
				return "unknown"
			}
			observed[n].State = "failed"
			result, phase = "failed", "health-check"
		} else {
			observed[n].State = "healthy"
		}
	}
	t.Components = observed
	if store.SaveComponents(ctx, *t) != nil || store.ResolveReleaseTask(ctx, t, phase, result) != nil {
		return "database"
	}
	return result
}
