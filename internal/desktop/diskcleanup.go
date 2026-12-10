package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type dockerDiskUsage struct {
	Type, Reclaimable string
}

func (a *App) requestDiskCleanup(host localstate.Host) {
	if a.store == nil || a.containerBusy.Get() || a.releaseWorkInProgress() {
		return
	}
	a.containerBusy.Set(true)
	a.containerFeedback.Set("")
	store := a.store
	target := host.Name + " · " + host.NetworkAddress()
	cancelLabel := a.t("取消", "Cancel")
	preview := mygo.MessageOptions{
		Parent: a.window, Title: a.t("清理所选主机磁盘", "Clean up selected host"), Message: target,
		Buttons: []string{cancelLabel, a.t("继续确认", "Continue")}, DefaultButton: 0, CancelButton: 0,
	}
	confirm := mygo.MessageOptions{
		Parent: a.window, Title: a.t("确认清理所选主机的 Docker", "Confirm Docker cleanup"), Message: target,
		Detail: a.t("将清理此 Docker 实例的停止容器、未使用网络、悬空镜像和未使用的构建缓存。其他项目和用于回滚的无标签镜像可能受影响。卷会保留。",
			"This removes stopped containers, unused networks, dangling images and unused build cache on this Docker engine. Other projects and untagged rollback images may be affected. Volumes are kept."),
		Buttons: []string{cancelLabel, a.t("确认清理", "Confirm cleanup")}, DefaultButton: 0, CancelButton: 0,
		DestructiveButtons: []int{1},
	}
	labels := map[string]string{
		"Images":      a.t("镜像估值（包含未使用的带标签镜像）", "Image estimate (includes unused tagged images)"),
		"Containers":  a.t("停止容器", "Stopped containers"),
		"Build Cache": a.t("构建缓存", "Build cache"),
	}
	network := a.t("未使用网络 · 无空间估值", "Unused networks · no size estimate")
	estimateNote := a.t("实际释放空间以清理结果为准。卷会保留。", "Docker reports actual reclaimed space after cleanup. Volumes are kept.")
	go func() {
		status, reclaimed := "", ""
		defer func() {
			mygo.RunOnMain(func() {
				if status == "done" || status == "uncertain" {
					a.containerUpdate.Set(a.containerUpdate.Get() + 1)
				}
				a.containerBusy.Set(false)
				switch status {
				case "preview":
					a.containerFeedback.Set(a.t("无法读取清理预览，请检查所选主机的 SSH 和 Docker 服务。", "Could not read the cleanup preview. Check SSH and Docker on the selected host."))
				case "changed":
					a.containerFeedback.Set(a.t("无法确认原 Docker 实例，请重新打开清理预览。", "Could not confirm the original Docker engine. Open a new cleanup preview."))
				case "uncertain":
					a.containerFeedback.Set(a.t("未能确认清理结果，请核对所选主机的 Docker 空间。", "Could not confirm cleanup. Check Docker disk usage on the selected host."))
				case "done":
					message := a.t("清理完成", "Cleanup completed")
					if reclaimed != "" {
						message += " · " + a.t("实际释放", "Reclaimed") + " " + reclaimed
					}
					a.containerFeedback.Set(target + " · " + message)
				}
			})
		}()
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		instance, rows, err := diskCleanupPreview(ctx, store, host)
		cancel()
		if err != nil {
			status = "preview"
			return
		}
		var lines []string
		for _, row := range rows {
			if label := labels[row.Type]; label != "" {
				lines = append(lines, label+" · "+row.Reclaimable)
			}
		}
		preview.Detail = strings.Join(append(lines, network, "", estimateNote), "\n")
		next, err := mygo.Dialog.Message(preview)
		if err != nil || next.Button != 1 || a.ctx.Err() != nil {
			return
		}
		answer, err := mygo.Dialog.Message(confirm)
		if err != nil || answer.Button != 1 || a.ctx.Err() != nil {
			return
		}
		ctx, cancel = context.WithTimeout(a.ctx, 5*time.Minute)
		defer cancel()
		status = "changed"
		client, closeClient, err := connectDiskCleanupHost(ctx, store, host)
		if err != nil {
			return
		}
		defer closeClient()
		if current, err := dockerCleanupInstance(client); err != nil || current != instance {
			return
		}
		status = "uncertain"
		output, err := remoteCommand(client, "docker", "system", "prune", "--force")
		if err == nil {
			status = "done"
			reclaimed = dockerReclaimedSpace(string(output))
		}
	}()
}

func diskCleanupPreview(ctx context.Context, store *localstate.Store, host localstate.Host) (string, []dockerDiskUsage, error) {
	client, closeClient, err := connectDiskCleanupHost(ctx, store, host)
	if err != nil {
		return "", nil, err
	}
	defer closeClient()
	instance, err := dockerCleanupInstance(client)
	if err != nil {
		return "", nil, err
	}
	data, err := remoteCommand(client, "docker", "system", "df", "--format", "{{json .}}")
	var rows []dockerDiskUsage
	if err != nil || !decodeDockerRows(data, &rows) || len(rows) == 0 {
		return "", nil, errors.New("Docker disk usage unavailable")
	}
	return instance, rows, nil
}

func connectDiskCleanupHost(ctx context.Context, store *localstate.Store, host localstate.Host) (*ssh.Client, func(), error) {
	hosts, err := store.Hosts(ctx)
	if err != nil || host.Fingerprint == "" || !slices.Contains(hosts, host) {
		return nil, nil, errors.New("Docker host configuration unavailable")
	}
	auth, err := hostAuth(host, "", hostKey{})
	if err != nil {
		return nil, nil, err
	}
	client, closeClient, _, err := connectSSHHost(ctx, store, host, host.Fingerprint, auth)
	if err != nil || client == nil {
		return nil, nil, errors.New("could not connect to the Docker host")
	}
	return client, closeClient, nil
}

func dockerCleanupInstance(client *ssh.Client) (string, error) {
	output, err := remoteCommand(client, "docker", "info", "--format", "{{.ID}}")
	identity := strings.TrimSpace(string(output))
	if err != nil || identity == "" {
		return "", errors.New("Docker engine identity unavailable")
	}
	return identity, nil
}

func dockerReclaimedSpace(output string) string {
	for line := range strings.Lines(output) {
		if amount, found := strings.CutPrefix(strings.TrimSpace(line), "Total reclaimed space:"); found {
			return strings.TrimSpace(amount)
		}
	}
	return ""
}
