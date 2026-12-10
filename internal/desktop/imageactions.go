package desktop

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func readUsedImages(client *ssh.Client, containers []dockerContainer) map[string]bool {
	used := make(map[string]bool)
	for start := 0; start < len(containers); start += 100 {
		args := []string{"docker", "container", "inspect", "--format", "{{.Image}}", "--"}
		for _, container := range containers[start:min(start+100, len(containers))] {
			args = append(args, container.ID)
		}
		output, err := remoteCommand(client, args...)
		if err != nil {
			return nil
		}
		for _, id := range strings.Fields(string(output)) {
			used[id] = true
		}
	}
	return used
}

func (image dockerImage) reference() string { return image.Repository + ":" + image.Tag }

func (a *App) imageRowActions(host localstate.Host, image dockerImage, inventory *containerInventory) {
	reason := ""
	switch {
	case image.Repository == "<none>" || image.Tag == "<none>" || image.Repository == "" || image.Tag == "":
		reason = a.t("此镜像没有标签", "Image has no tag")
	case inventory.imageProtection == nil || inventory.usedImages == nil:
		reason = a.t("无法确认镜像引用", "Image references could not be checked")
	case inventory.imageProtection[image.ID] || inventory.imageProtection[image.reference()]:
		reason = a.t("发布记录引用", "Referenced by a release")
	case inventory.usedImages[image.ID]:
		reason = a.t("容器正在引用", "Referenced by a container")
	}
	ui.Column().Style(s.Width(156), s.Gap(4)).Children(func() {
		ui.Button(func() string { return a.t("删除", "Delete") }).
			Label(func() string { return a.t("删除镜像", "Delete image") + " · " + image.reference() }).
			Disabled(func() bool { return reason != "" || a.containerBusy.Get() || a.releaseWorkInProgress() }).
			Style(s.AlignSelf(s.Start)).OnClick(func() { a.requestImageDeletion(host, image) })
		if reason != "" {
			ui.Text(reason).Style(muted)
		}
	})
}

func (a *App) requestImageDeletion(host localstate.Host, image dockerImage) {
	if a.containerBusy.Get() || a.releaseWorkInProgress() || a.store == nil || host.Fingerprint == "" ||
		image.Repository == "" || image.Tag == "" || image.Repository == "<none>" || image.Tag == "<none>" {
		return
	}
	a.containerBusy.Set(true)
	a.containerFeedback.Set("")
	ref := image.reference()
	options := mygo.MessageOptions{
		Parent: a.window, Title: a.t("删除镜像？", "Delete image?"),
		Message: host.Name + " · " + host.NetworkAddress() + "\n" + ref,
		Detail:  a.t("将移除这个镜像标签。镜像没有其他引用时，Docker 会移除镜像。", "This removes this image tag. Docker removes the image when it has no other references."),
		Buttons: []string{a.t("取消", "Cancel"), a.t("删除", "Delete")}, DefaultButton: 0, CancelButton: 0,
		DestructiveButtons: []int{1},
	}
	store := a.store
	go func() {
		reply, err := mygo.Dialog.Message(options)
		result := ""
		if err == nil && reply.Button == 1 && a.ctx.Err() == nil {
			ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
			result = deleteRemoteImage(ctx, store, host, image)
			cancel()
		}
		mygo.RunOnMain(func() {
			a.containerBusy.Set(false)
			if result == "" {
				return
			}
			a.containerUpdate.Set(a.containerUpdate.Get() + 1)
			switch result {
			case "success":
				a.containerFeedback.Set(a.t("已删除镜像标签", "Image tag deleted") + " · " + ref)
			case "protected":
				a.containerFeedback.Set(a.t("镜像仍被容器或发布记录引用。", "The image is still referenced by a container or release."))
			case "changed":
				a.containerFeedback.Set(a.t("镜像标签已变化，请刷新后重新确认。", "The image tag changed. Refresh and confirm it again."))
			default:
				a.containerFeedback.Set(a.t("未能确认镜像删除结果，请检查主机和镜像列表。", "Could not confirm image deletion. Check the host and image list."))
			}
		})
	}()
}

func deleteRemoteImage(ctx context.Context, store *localstate.Store, host localstate.Host, image dockerImage) string {
	hosts, err := store.Hosts(ctx)
	if err != nil || !slices.Contains(hosts, host) {
		return "failed"
	}
	auth, err := hostAuth(host, "", hostKey{})
	if err != nil {
		return "failed"
	}
	client, closeClient, _, err := connectSSHHost(ctx, store, host, host.Fingerprint, auth)
	if err != nil || client == nil {
		return "failed"
	}
	defer closeClient()
	ref := image.reference()
	protected, err := store.ProtectedImageReferences(ctx)
	if err != nil {
		return "failed"
	}
	containers, err := remoteCommand(client, "docker", "container", "ls", "--all", "--quiet", "--filter", "ancestor="+image.ID)
	if err != nil {
		return "failed"
	}
	if protected[image.ID] || protected[ref] || len(strings.TrimSpace(string(containers))) > 0 {
		return "protected"
	}
	actualID, err := remoteCommand(client, "docker", "image", "inspect", "--format", "{{.Id}}", "--", ref)
	if err != nil || strings.TrimSpace(string(actualID)) != image.ID {
		return "changed"
	}
	if _, err := remoteCommand(client, "docker", "image", "rm", "--no-prune", "--", ref); err != nil {
		return "failed"
	}
	return "success"
}
