package desktop

import (
	"context"
	"fmt"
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
		ids := strings.Fields(string(output))
		if len(ids) != min(100, len(containers)-start) {
			return nil
		}
		for _, id := range ids {
			if !validImageID(id) {
				return nil
			}
			used[id] = true
		}
	}
	return used
}

func (image dockerImage) untagged() bool {
	return image.Repository == "<none>" && image.Tag == "<none>"
}

func (image dockerImage) reference() string {
	if image.untagged() {
		return shortImageID(image.ID)
	}
	return image.Repository + ":" + image.Tag
}

func (a *App) imageProtectionReason(image dockerImage, inventory *containerInventory) string {
	reason := ""
	switch {
	case inventory.imageProtection == nil || inventory.usedImages == nil:
		reason = a.t("无法确认镜像引用", "Image references could not be checked")
	case protectedImageID(inventory.imageProtection, image.ID) || inventory.imageProtection[image.reference()]:
		reason = a.t("发布记录引用", "Referenced by a release")
	case inventory.usedImages[image.ID]:
		reason = a.t("容器正在引用", "Referenced by a container")
	case image.untagged():
		reason = a.t("悬空镜像", "Dangling image")
	case image.Repository == "<none>" || image.Tag == "<none>" || image.Repository == "" || image.Tag == "":
		reason = a.t("此镜像没有标签", "Image has no tag")
	}
	return reason
}

func (a *App) imageRowActions(host localstate.Host, image dockerImage, inventory *containerInventory) {
	reason := a.imageProtectionReason(image, inventory)
	a.iconAction(ui.ButtonBase().Style(ghostStyle), "delete", func() string { return a.t("删除镜像", "Delete image") + " · " + image.reference() }).
		Disabled(func() bool {
			return inventory.updating() || reason != "" || a.containerBusy.Get() || a.releaseWorkInProgress()
		}).
		Style(s.AlignSelf(s.Start), s.TextColor(s.Palette.Danger)).OnClick(func() { a.requestImageDeletion(host, image) })
}

func (a *App) imageSelectionCell(ref string, checked *ui.Signal[bool], inventory *containerInventory) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		if checked != nil {
			ui.Checkbox(checked, "").Label(a.t("选择镜像", "Select image") + " · " + ref).
				Disabled(func() bool { return inventory.updating() || a.containerBusy.Get() || a.releaseWorkInProgress() })
		} else {
			ui.Box().Style(s.Width(16))
		}
		ui.Text(ref).Style(s.BreakAll(true), s.MinWidth(0), s.Shrink(1))
	})
}

func (a *App) imageSelectionBar(host localstate.Host, inventory *containerInventory, selection []*ui.Signal[bool]) {
	eligible := 0
	for _, checked := range selection {
		if checked != nil {
			eligible++
		}
	}
	if eligible == 0 {
		return
	}
	all := ui.NewSignal(ui.CheckOff)
	count := ui.NewSignal(0)
	ui.Effect(func() {
		n := 0
		for _, checked := range selection {
			if checked != nil && checked.Get() {
				n++
			}
		}
		count.Set(n)
		switch n {
		case 0:
			all.Set(ui.CheckOff)
		case eligible:
			all.Set(ui.CheckOn)
		default:
			all.Set(ui.CheckMixed)
		}
	})
	ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true), s.Padding(0, 14, 12)).Children(func() {
		ui.CheckboxState(all, a.t("全选未使用镜像", "Select all unused images")).
			Disabled(func() bool { return inventory.updating() || a.containerBusy.Get() || a.releaseWorkInProgress() }).OnChange(func() {
			selectAll := all.Get() == ui.CheckOn
			for _, checked := range selection {
				if checked != nil {
					checked.Set(selectAll)
				}
			}
		})
		a.iconAction(ui.Button(""), "delete", func() string { return fmt.Sprintf(a.t("批量删除（%d）", "Delete selected (%d)"), count.Get()) }).
			Style(s.TextColor(s.Palette.Danger)).
			Disabled(func() bool {
				return inventory.updating() || count.Get() == 0 || a.containerBusy.Get() || a.releaseWorkInProgress()
			}).OnClick(func() {
			var images []dockerImage
			for i, checked := range selection {
				if checked != nil && checked.Get() {
					images = append(images, inventory.images[i])
				}
			}
			a.requestTagCleanup(host, inventory.instance, images)
		})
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
		reply, err := a.confirmAction(options, "delete")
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
	client, closeClient, err := connectDiskCleanupHost(ctx, store, host)
	if err != nil {
		return "failed"
	}
	defer closeClient()
	return deleteImageTag(image, func() (map[string]bool, error) { return store.ProtectedImageReferences(ctx) },
		func(args ...string) ([]byte, error) { return remoteCommand(client, args...) })
}

func deleteImageTag(image dockerImage, references func() (map[string]bool, error), run func(...string) ([]byte, error)) string {
	if !validImageID(image.ID) || image.Repository == "" || image.Tag == "" || image.Repository == "<none>" || image.Tag == "<none>" {
		return "failed"
	}
	ref := image.reference()
	protected, err := references()
	if err != nil || protected == nil {
		return "failed"
	}
	if protectedImageID(protected, image.ID) || protected[ref] {
		return "protected"
	}
	containers, err := run("docker", "container", "ls", "--all", "--quiet", "--filter", "ancestor="+image.ID)
	if err != nil {
		return "failed"
	}
	if len(strings.TrimSpace(string(containers))) > 0 {
		return "protected"
	}
	actualID, err := run("docker", "image", "inspect", "--format", "{{.Id}}", "--", ref)
	if err != nil {
		return "failed"
	}
	if strings.TrimSpace(string(actualID)) != image.ID {
		return "changed"
	}
	if _, err := run("docker", "image", "rm", "--no-prune", "--", ref); err != nil {
		return "failed"
	}
	return "success"
}
