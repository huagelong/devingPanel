package desktop

import (
	"context"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type containerAction string

const (
	containerStart   containerAction = "start"
	containerStop    containerAction = "stop"
	containerRestart containerAction = "restart"
	containerDelete  containerAction = "rm"
)

func containerActionAllowed(state string, action containerAction) bool {
	switch action {
	case containerStart:
		return state == "exited" || state == "created"
	case containerStop, containerRestart:
		return state == "running"
	case containerDelete:
		return canDeleteContainer(state)
	}
	return false
}

func canDeleteContainer(state string) bool {
	return state == "exited" || state == "created" || state == "dead"
}

func (a *App) containerActionLabel(action containerAction) string {
	switch action {
	case containerStart:
		return a.t("启动", "Start")
	case containerStop:
		return a.t("停止", "Stop")
	case containerDelete:
		return a.t("删除", "Delete")
	default:
		return a.t("重启", "Restart")
	}
}

func (a *App) containerOperationFeedback() {
	ui.Show(func() bool { return !a.containerBusy.Get() && a.releaseWorkInProgress() }, func() {
		ui.Text(func() string {
			return a.t("发布或维护操作尚未结束，暂时不能更改容器和镜像。", "Container and image changes are disabled during releases and maintenance.")
		}).Style(muted)
	})
	ui.Show(delayedBusy(a.containerBusy.Get), func() {
		a.loadingLine(func() string {
			if a.containerOperation.Get() != "" {
				return a.containerOperation.Get()
			}
			return a.t("正在处理容器或镜像操作", "Processing container or image operation")
		})
	})
}

func (a *App) containerActionResult(action containerAction, name string) string {
	switch action {
	case containerStart:
		return a.t("已启动容器 ", "Container started · ") + name
	case containerStop:
		return a.t("已停止容器 ", "Container stopped · ") + name
	case containerDelete:
		return a.t("已删除容器 ", "Container deleted · ") + name
	default:
		return a.t("已重启容器 ", "Container restarted · ") + name
	}
}

func (a *App) requestContainerAction(target containerLogTarget, action containerAction) {
	if !containerActionAllowed(target.container.State, action) {
		return
	}
	id := target.container.ID
	if _, err := hex.DecodeString(id); err != nil || len(id) != 64 || target.host.Fingerprint == "" {
		return
	}
	if a.containerBusy.Get() || a.releaseWorkInProgress() || a.store == nil {
		return
	}
	a.containerBusy.Set(true)
	a.feedback.Set(nil)
	verb := a.containerActionLabel(action)
	detail := a.t("启动后，容器配置的服务将开始运行。", "The configured services will begin running.")
	if action != containerStart {
		detail = a.t("此操作会中断该容器提供的服务。", "This operation interrupts services provided by this container.")
	}
	options := mygo.MessageOptions{
		Parent:  a.window,
		Title:   a.t("确认操作", "Confirm operation"),
		Message: verb + " · " + target.container.Names + "\n" + environmentHostLabel(target.host),
		Detail:  detail,
		Buttons: []string{a.t("取消", "Cancel"), verb}, DefaultButton: 0, CancelButton: 0,
	}
	if action == containerDelete {
		options.Detail = a.t("将删除已停止的容器及其可写层。镜像和卷会保留。", "Deletes the stopped container and its writable layer. The image and volumes are kept.")
		options.DestructiveButtons = []int{1}
	}
	store := a.store
	go func() {
		result := ""
		attempted := false
		defer func() {
			mygo.RunOnMain(func() {
				if attempted {
					a.containerUpdate.Set(a.containerUpdate.Get() + 1)
				}
				a.containerBusy.Set(false)
				a.containerOperation.Set("")
				if selectedHostRecord(a.hosts.entries.Get(), a.containerHost.Get()).ID != target.host.ID && (a.containerLog.Get() == nil || a.containerLog.Get().host.ID != target.host.ID) {
					return
				}
				switch result {
				case "success":
					if active := a.containerLog.Get(); active != nil &&
						active.host.ID == target.host.ID && active.container.ID == id {
						if action == containerDelete {
							a.containerLog.Set(nil)
						} else {
							updated := *active
							updated.container.State = "running"
							if action == containerStop {
								updated.container.State = "exited"
							}
							a.containerLog.Set(&updated)
						}
					}
					a.notify(a.containerActionResult(action, target.container.Names), true)
				case "active":
					a.notify(a.t("请先停止容器，再执行删除。", "Stop the container before deleting it."), false)
				case "unavailable":
					a.notify(a.t("无法确认原主机连接配置，请刷新列表后重试。", "Could not confirm the original host connection. Refresh the list and try again."), false)
				case "uncertain":
					a.notify(a.t("未收到操作成功确认，请刷新并核对容器状态。", "The operation did not return a success confirmation. Refresh and check the container state."), false)
				}
			})
		}()
		icon := map[containerAction]string{containerStart: "start", containerStop: "stop", containerRestart: "refresh", containerDelete: "delete"}[action]
		reply, err := a.confirmAction(options, icon)
		if err != nil || reply.Button != 1 || a.ctx.Err() != nil {
			return
		}
		mygo.RunOnMain(func() {
			a.containerOperation.Set(verb + " · " + target.host.Name + " / " + target.container.Names + "…")
		})
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		result = "unavailable"
		hosts, err := store.Hosts(ctx)
		if err != nil || !slices.Contains(hosts, target.host) {
			return
		}
		auth, err := hostAuth(target.host, "", hostKey{})
		if err != nil {
			return
		}
		client, closeClient, _, err := connectSSHHost(ctx, store, target.host, target.host.Fingerprint, auth)
		if err != nil || client == nil {
			return
		}
		defer closeClient()
		attempted = true
		result = "uncertain"
		if action == containerDelete {
			state, err := remoteCommand(client, "docker", "container", "inspect", "--format", "{{.State.Status}}", "--", id)
			if err != nil {
				return
			}
			if !canDeleteContainer(strings.TrimSpace(string(state))) {
				result = "active"
				return
			}
		}
		if _, err := remoteCommand(client, "docker", "container", string(action), "--", id); err == nil {
			result = "success"
		}
	}()
}
