package desktop

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func validImageID(id string) bool {
	digest, ok := strings.CutPrefix(id, "sha256:")
	if !ok || len(digest) != 64 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func shortImageID(id string) string {
	digest := strings.TrimPrefix(id, "sha256:")
	return digest[:min(len(digest), 12)]
}

func protectedImageID(protected map[string]bool, id string) bool {
	return protected[id] || protected[strings.TrimPrefix(id, "sha256:")]
}

// 部分 Docker 版本的默认列表会隐藏悬空镜像，以专门查询的结果为准。
func (inventory *containerInventory) addDanglingImages(run func(...string) ([]byte, error)) bool {
	output, err := run("docker", "image", "ls", "--filter", "dangling=true", "--no-trunc", "--format", "{{json .}}")
	var rows []dockerImage
	if err != nil || !decodeDockerRows(output, &rows) {
		return false
	}
	seen := make(map[string]bool)
	images := inventory.images[:0]
	for _, image := range inventory.images {
		if !image.untagged() {
			seen[image.ID] = true
			images = append(images, image)
		}
	}
	for _, image := range rows {
		if image.untagged() && !seen[image.ID] {
			images = append(images, image)
			seen[image.ID] = true
		}
	}
	inventory.images = images
	return true
}

func (inventory *containerInventory) danglingImageIDs() ([]string, bool) {
	if inventory.cleanupUnavailable || inventory.imageProtection == nil || inventory.usedImages == nil {
		return nil, false
	}
	var ids []string
	for _, image := range inventory.images {
		id := image.ID
		if !image.untagged() || inventory.usedImages[id] || protectedImageID(inventory.imageProtection, id) {
			continue
		}
		if !validImageID(id) || inventory.instance == "" {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

func (a *App) requestImageCleanup(host localstate.Host, inventory *containerInventory) {
	if a.containerBusy.Get() || a.releaseWorkInProgress() {
		return
	}
	ids, ok := inventory.danglingImageIDs()
	if !ok {
		a.notify(a.t("无法核对 Docker 实例或镜像引用，请刷新后重试。", "Could not verify the Docker engine or image references. Refresh and try again."), false)
		return
	}
	if len(ids) == 0 {
		a.notify(a.t("当前主机没有可清理的悬空镜像。如需删除未使用的镜像，请勾选后点击「批量删除」。", "No dangling images to remove on this host. To remove unused images, select them and click Delete selected."), false)
		return
	}
	a.feedback.Set(nil)
	target := environmentHostLabel(host)
	labels := make([]string, len(ids))
	for i, id := range ids {
		labels[i] = shortImageID(id)
	}
	options := mygo.MessageOptions{
		Title:   a.t("清理悬空镜像？", "Prune dangling images?"),
		Message: target + "\n" + fmt.Sprintf(a.t("待清理镜像 · %d 个", "Images to remove · %d"), len(ids)),
		Detail:  strings.Join(labels, "\n") + "\n\n" + a.t("清理前会再次检查，跳过已添加标签或被容器、发布记录引用的镜像。", "Images that have gained tags, container references or release references will be skipped after a final check."),
		Buttons: []string{a.t("取消", "Cancel"), a.t("确认清理", "Confirm cleanup")}, DestructiveButtons: []int{1},
	}
	a.confirmImageCleanup(host, imageCleanupPlan{instance: inventory.instance, dangling: ids}, options)
}

func (a *App) imageDeletionWarning() string {
	return a.t("只删除所选标签。对应的发布记录会保留，但无法再回滚。没有其他引用时，Docker 会删除镜像。", "Only selected tags will be removed. Affected releases stay in history but cannot be rolled back. Docker removes the image if no other references remain.")
}

func (a *App) requestTagCleanup(host localstate.Host, instance string, images []dockerImage) {
	if len(images) == 0 || a.containerBusy.Get() || a.releaseWorkInProgress() {
		return
	}
	if instance == "" {
		a.notify(a.t("无法核对 Docker 实例，请刷新后重试。", "Could not verify the Docker engine. Refresh and try again."), false)
		return
	}
	a.feedback.Set(nil)
	refs := make([]string, len(images))
	for i, image := range images {
		refs[i] = image.reference()
	}
	options := mygo.MessageOptions{
		Title:   a.t("批量删除未使用的镜像？", "Delete selected unused images?"),
		Message: environmentHostLabel(host) + "\n" + fmt.Sprintf(a.t("待删除标签 · %d 个", "Tags to delete · %d"), len(images)),
		Detail:  strings.Join(refs, "\n") + "\n\n" + a.imageDeletionWarning(),
		Buttons: []string{a.t("取消", "Cancel"), a.t("确认删除", "Confirm deletion")}, DestructiveButtons: []int{1},
	}
	a.confirmImageCleanup(host, imageCleanupPlan{instance: instance, tags: images}, options)
}

type imageCleanupPlan struct {
	instance string
	tags     []dockerImage
	dangling []string
}

func (a *App) confirmImageCleanup(host localstate.Host, plan imageCleanupPlan, options mygo.MessageOptions) {
	icon := "delete"
	if len(plan.dangling) > 0 {
		icon = "clean"
	}
	a.showConfirmation(options, []string{icon}, func(button int) {
		if button != 1 || a.ctx.Err() != nil || a.containerBusy.Get() || a.releaseWorkInProgress() || a.store == nil {
			return
		}
		a.containerBusy.Set(true)
		store := a.store
		go func() {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
			defer cancel()
			result := cleanHostImages(ctx, store, host, plan)
			mygo.RunOnMain(func() {
				a.containerBusy.Set(false)
				a.containerUpdate.Set(a.containerUpdate.Get() + 1)
				format := a.t("已清理 %d 个悬空镜像，跳过 %d 个。", "Dangling images removed: %d. Skipped: %d.")
				if len(plan.tags) > 0 {
					format = a.t("已删除 %d 个镜像标签，跳过 %d 个。", "Image tags deleted: %d. Skipped: %d.")
				}
				message := fmt.Sprintf(format, result.removed, result.skipped)
				unknown := len(plan.tags) + len(plan.dangling) - result.removed - result.skipped
				if unknown > 0 {
					message += fmt.Sprintf(a.t("另有 %d 个未能确认清理结果，请检查主机和镜像列表。", " Unconfirmed: %d. Check the host and image list."), unknown)
				}
				a.notify(host.Name+" · "+host.NetworkAddress()+" · "+message, unknown == 0 && result.skipped == 0)
			})
		}()
	})
}

type imageCleanupResult struct{ removed, skipped int }

func cleanHostImages(ctx context.Context, store *localstate.Store, host localstate.Host, plan imageCleanupPlan) imageCleanupResult {
	client, closeClient, err := connectDiskCleanupHost(ctx, store, host)
	if err != nil {
		return imageCleanupResult{}
	}
	defer closeClient()
	current, err := dockerCleanupInstance(client)
	if err != nil || current != plan.instance {
		return imageCleanupResult{}
	}
	references := func() (map[string]bool, error) { return store.ProtectedImageReferences(ctx, current, 0) }
	run := func(args ...string) ([]byte, error) { return remoteCommand(client, args...) }
	if len(plan.tags) > 0 {
		return removeImageTags(plan.tags, references, run, func(ref string) error {
			return store.RecordRemovedImageTag(ctx, current, imageTagAliases(ref))
		})
	}
	return removeDanglingImages(plan.dangling, references, run)
}

func removeImageTags(images []dockerImage, references func() (map[string]bool, error), run func(...string) ([]byte, error), record func(string) error) imageCleanupResult {
	var result imageCleanupResult
	for _, image := range images {
		switch deleteImageTag(image, references, run) {
		case "success":
			if err := record(image.reference()); err != nil {
				return result
			}
			result.removed++
		case "changed", "protected":
			result.skipped++
		default:
			return result
		}
	}
	return result
}

// 只处理确认框中的完整 ID。逐个复核，避免清理新出现的镜像或连带删除父镜像。
func removeDanglingImages(ids []string, references func() (map[string]bool, error), run func(...string) ([]byte, error)) imageCleanupResult {
	var result imageCleanupResult
	output, err := run("docker", "image", "ls", "--filter", "dangling=true", "--quiet", "--no-trunc")
	if err != nil {
		return result
	}
	dangling := make(map[string]bool)
	for _, id := range strings.Fields(string(output)) {
		if !validImageID(id) {
			return result
		}
		dangling[id] = true
	}
	for _, id := range ids {
		if !dangling[id] {
			result.skipped++
			continue
		}
		containers, err := run("docker", "container", "ls", "--all", "--quiet", "--filter", "ancestor="+id)
		if err != nil {
			return result
		}
		if len(strings.Fields(string(containers))) != 0 {
			result.skipped++
			continue
		}
		protected, err := references()
		if err != nil || protected == nil {
			return result
		}
		if protectedImageID(protected, id) {
			result.skipped++
			continue
		}
		metadata, err := run("docker", "image", "inspect", "--format", "{{.Id}} {{len .RepoTags}} {{len .RepoDigests}}", "--", id)
		if err != nil {
			return result
		}
		if strings.TrimSpace(string(metadata)) != id+" 0 0" {
			result.skipped++
			continue
		}
		if _, err := run("docker", "image", "rm", "--no-prune", "--", id); err != nil {
			return result
		}
		result.removed++
	}
	return result
}
