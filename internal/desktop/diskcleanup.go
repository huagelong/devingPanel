package desktop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type dockerDiskUsage struct {
	Type, Reclaimable string
}

type cleanupReview struct {
	host       localstate.Host
	instance   string
	rows       []dockerDiskUsage
	confirming bool
}

func (a *App) requestDiskCleanup(page context.Context, host localstate.Host, review *ui.Signal[*cleanupReview]) {
	if a.store == nil || a.containerBusy.Get() || a.releaseWorkInProgress() {
		return
	}
	a.containerBusy.Set(true)
	a.containerFeedback.Set("")
	store := a.store
	go func() {
		ctx, cancel := context.WithTimeout(page, 20*time.Second)
		defer cancel()
		instance, rows, err := diskCleanupPreview(ctx, store, host)
		mygo.RunOnMain(func() {
			a.containerBusy.Set(false)
			if page.Err() != nil {
				return
			}
			if err != nil {
				a.containerFeedback.Set(a.t("无法读取清理预览，请检查所选主机的 SSH 和 Docker 服务。", "Could not read the cleanup preview. Check SSH and Docker on the selected host."))
				return
			}
			review.Set(&cleanupReview{host: host, instance: instance, rows: rows})
		})
	}()
}

func (a *App) executeDiskCleanup(item *cleanupReview) {
	if !item.confirming || a.store == nil || a.ctx.Err() != nil || a.containerBusy.Get() || a.releaseWorkInProgress() {
		return
	}
	a.containerBusy.Set(true)
	host, instance, store := item.host, item.instance, a.store
	target := host.Name + " · " + host.NetworkAddress()
	go func() {
		status, reclaimed := "", ""
		defer func() {
			mygo.RunOnMain(func() {
				if status == "done" || status == "uncertain" {
					a.containerUpdate.Set(a.containerUpdate.Get() + 1)
				}
				a.containerBusy.Set(false)
				switch status {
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
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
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
