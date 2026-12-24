package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"golang.org/x/crypto/ssh"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type containerImageRef struct {
	Image string `json:"Image"`
	Ref   string `json:"Ref"`
}

func containerImageTagRef(imageID, ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.Contains(ref, "@") || strings.HasPrefix(ref, "sha256:") {
		return "", false
	}
	if strings.LastIndexByte(ref, ':') <= strings.LastIndexByte(ref, '/') {
		if len(ref) >= 12 && strings.HasPrefix(strings.TrimPrefix(imageID, "sha256:"), strings.ToLower(ref)) {
			return "", false
		}
		ref += ":latest"
	}
	return canonicalArchiveTag(ref), true
}

func readUsedImages(client *ssh.Client, containers []dockerContainer) (map[string]bool, map[string]map[string]bool) {
	used := make(map[string]bool)
	refs := make(map[string]map[string]bool)
	for start := 0; start < len(containers); start += 100 {
		batch := containers[start:min(start+100, len(containers))]
		args := []string{"docker", "container", "inspect", "--format", `{"Image":{{json .Image}},"Ref":{{json .Config.Image}}}`, "--"}
		for _, container := range batch {
			args = append(args, container.ID)
		}
		output, err := remoteCommand(client, args...)
		if err != nil {
			return nil, nil
		}
		var rows []containerImageRef
		if !decodeDockerRows(output, &rows) || len(rows) != len(batch) {
			return nil, nil
		}
		for _, row := range rows {
			if !validImageID(row.Image) {
				return nil, nil
			}
			used[row.Image] = true
			if tag, ok := containerImageTagRef(row.Image, row.Ref); ok {
				if refs[row.Image] == nil {
					refs[row.Image] = make(map[string]bool)
				}
				refs[row.Image][tag] = true
			}
		}
	}
	return used, refs
}

func (inventory *containerInventory) containerUses(image dockerImage) bool {
	if !inventory.usedImages[image.ID] {
		return false
	}
	if image.untagged() {
		return true
	}
	if protectedImageTag(inventory.usedImageRefs[image.ID], image.reference()) {
		return true
	}
	// 同镜像 ID 下至少还有一个标签正被容器直接引用时，其余标签可安全摘除。
	return !inventory.usedTagIDs[image.ID]
}

func containerBlocksTagRemoval(id, ref string, run func(...string) ([]byte, error)) (bool, error) {
	output, err := run("docker", "container", "ls", "--all", "--quiet", "--filter", "ancestor="+id)
	if err != nil {
		return true, err
	}
	ids := strings.Fields(string(output))
	if len(ids) == 0 {
		return false, nil
	}
	usedRefs := make(map[string]bool)
	for start := 0; start < len(ids); start += 100 {
		batch := ids[start:min(start+100, len(ids))]
		args := []string{"docker", "container", "inspect", "--format", `{"Image":{{json .Image}},"Ref":{{json .Config.Image}}}`, "--"}
		args = append(args, batch...)
		data, err := run(args...)
		if err != nil {
			return true, err
		}
		var rows []containerImageRef
		if !decodeDockerRows(data, &rows) || len(rows) != len(batch) {
			return true, errors.New("container inspect failed")
		}
		for _, row := range rows {
			if row.Image != id {
				continue
			}
			if tag, ok := containerImageTagRef(row.Image, row.Ref); ok {
				usedRefs[tag] = true
			}
		}
	}
	if protectedImageTag(usedRefs, ref) {
		return true, nil
	}
	data, err := run("docker", "image", "inspect", "--format", "{{json .RepoTags}}", "--", id)
	if err != nil {
		return true, err
	}
	var tags []string
	if err := json.Unmarshal(data, &tags); err != nil {
		return true, err
	}
	target := canonicalArchiveTag(ref)
	for _, other := range tags {
		if canonicalArchiveTag(other) != target && protectedImageTag(usedRefs, other) {
			return false, nil
		}
	}
	return true, nil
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

func imageTagAliases(ref string) []string {
	canonical := canonicalArchiveTag(ref)
	name, ok := strings.CutPrefix(canonical, "docker.io/")
	if !ok {
		return []string{ref}
	}
	aliases := []string{canonical, "index.docker.io/" + name}
	if canonicalArchiveTag(name) == canonical {
		aliases = append(aliases, name)
	}
	if short, ok := strings.CutPrefix(name, "library/"); ok && !strings.Contains(short, "/") {
		aliases = append(aliases, short, "docker.io/"+short, "index.docker.io/"+short)
	}
	return aliases
}

func protectedImageTag(protected map[string]bool, ref string) bool {
	for _, alias := range imageTagAliases(ref) {
		if protected[alias] {
			return true
		}
	}
	return false
}

func (inventory *containerInventory) releaseProtects(image dockerImage) bool {
	return protectedImageTag(inventory.imageProtection, image.reference()) ||
		protectedImageID(inventory.imageProtection, image.ID) && (image.untagged() || !inventory.retainedTagIDs[image.ID])
}

func canRemoveImageTag(protected map[string]bool, id, ref string, run func(...string) ([]byte, error)) (bool, error) {
	if protected == nil || protectedImageTag(protected, ref) {
		return false, nil
	}
	if !protectedImageID(protected, id) {
		return true, nil
	}
	data, err := run("docker", "image", "inspect", "--format", "{{json .RepoTags}}", "--", id)
	if err != nil {
		return false, err
	}
	var tags []string
	if err := json.Unmarshal(data, &tags); err != nil {
		return false, err
	}
	for _, tag := range tags {
		if protectedImageTag(protected, tag) {
			return true, nil
		}
	}
	return false, nil
}

func (a *App) imageProtectionReason(image dockerImage, inventory *containerInventory) string {
	reason := ""
	switch {
	case inventory.imageProtection == nil || inventory.usedImages == nil:
		reason = a.t("无法确认镜像引用", "Image references could not be checked")
	case inventory.containerUses(image):
		reason = a.t("容器正在引用", "Referenced by a container")
	case inventory.releaseProtects(image):
		reason = a.t("发布保护中", "Protected by a release")
	case image.untagged():
		reason = a.t("悬空镜像", "Dangling image")
	case image.Repository == "<none>" || image.Tag == "<none>" || image.Repository == "" || image.Tag == "":
		reason = a.t("此镜像没有标签", "Image has no tag")
	}
	return reason
}

func (a *App) imageRowActions(host localstate.Host, image dockerImage, inventory *containerInventory) {
	reason := a.imageProtectionReason(image, inventory)
	disabled := func() bool {
		return inventory.updating() || reason != "" || a.containerBusy.Get() || a.releaseWorkInProgress()
	}
	a.iconAction(ui.ButtonBase().Style(ghostStyle), "delete", func() string { return a.t("删除镜像", "Delete image") + " · " + image.reference() }).
		Disabled(disabled).
		Style(s.AlignSelf(s.Start), s.Dynamic(func() s.Attr {
			if disabled() {
				return s.TextColor(s.Palette.TextMuted)
			}
			return s.TextColor(s.Palette.Danger)
		})).OnClick(func() { a.requestImageDeletion(host, inventory.instance, image) })
}

func (a *App) imageSelectionCell(ref string, checked *ui.Signal[bool], inventory *containerInventory) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		if checked != nil {
			ui.Checkbox(checked, "").Label(a.t("选择镜像", "Select image") + " · " + ref).
				Disabled(func() bool { return inventory.updating() || a.containerBusy.Get() || a.releaseWorkInProgress() })
		} else {
			ui.Box().Style(s.Width(16))
		}
		ui.Text(ref).Style(s.Font("monospace"), s.FontSize(12), s.BreakAll(true), s.MinWidth(0), s.Shrink(1))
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
	ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true), s.Padding(10, 14), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.CheckboxState(all, a.t("全选未使用镜像", "Select all unused images")).
			Disabled(func() bool { return inventory.updating() || a.containerBusy.Get() || a.releaseWorkInProgress() }).OnChange(func() {
			selectAll := all.Get() == ui.CheckOn
			for _, checked := range selection {
				if checked != nil {
					checked.Set(selectAll)
				}
			}
		})
		disabled := func() bool {
			return inventory.updating() || count.Get() == 0 || a.containerBusy.Get() || a.releaseWorkInProgress()
		}
		a.namedAction(ui.Button(""), "delete", func() string { return fmt.Sprintf(a.t("批量删除（%d）", "Delete selected (%d)"), count.Get()) }).
			Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
				if disabled() {
					return s.TextColor(s.Palette.TextMuted)
				}
				return s.TextColor(s.Palette.Danger)
			})).
			Disabled(disabled).OnClick(func() {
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

func (a *App) requestImageDeletion(host localstate.Host, instance string, image dockerImage) {
	if a.containerBusy.Get() || a.releaseWorkInProgress() || a.store == nil || host.Fingerprint == "" ||
		image.Repository == "" || image.Tag == "" || image.Repository == "<none>" || image.Tag == "<none>" {
		return
	}
	if instance == "" {
		a.notify(a.t("无法核对 Docker 实例，请刷新后重试。", "Could not verify the Docker engine. Refresh and try again."), false)
		return
	}
	a.feedback.Set(nil)
	ref := image.reference()
	options := mygo.MessageOptions{
		Parent: a.window, Title: a.t("删除镜像？", "Delete image?"),
		Message: environmentHostLabel(host) + "\n" + ref,
		Detail:  a.imageDeletionWarning(),
		Buttons: []string{a.t("取消", "Cancel"), a.t("删除", "Delete")}, DefaultButton: 0, CancelButton: 0,
		DestructiveButtons: []int{1},
	}
	a.confirmImageCleanup(host, imageCleanupPlan{instance: instance, tags: []dockerImage{image}}, options)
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
	allowed, err := canRemoveImageTag(protected, image.ID, ref, run)
	if err != nil {
		return "failed"
	}
	if !allowed {
		return "protected"
	}
	blocked, err := containerBlocksTagRemoval(image.ID, ref, run)
	if err != nil {
		return "failed"
	}
	if blocked {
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
