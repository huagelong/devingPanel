package desktop

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (a *App) projectTargetForm(editor *projectEditor) {
	ui.Column().Style(s.Gap(16), s.MinWidth(0)).Children(func() {
		ui.Text(func() string { return a.t("目标主机", "Target hosts") }).Style(section)
		ui.Text(func() string { return a.t("按本机绑定顺序发布。", "Release in the local binding order.") }).Style(muted)
		ui.Dynamic(func() {
			draft := editor.targetDraft.Get()
			hosts := a.hosts.entries.Get()
			for position, id := range draft {
				index := slices.IndexFunc(hosts, func(h localstate.Host) bool { return h.ID == id })
				if index < 0 {
					continue
				}
				host := hosts[index]
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Text(strconv.Itoa(position+1) + ".")
					ui.Column().Style(s.Grow(1), s.MinWidth(90)).Children(func() {
						ui.Text(func() string { return a.t("主机组", "Host group") }).Style(muted)
						ui.Text(a.hostGroupLabel(host.Group))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(90)).Children(func() {
						ui.Text(func() string { return a.t("主机别名", "Host alias") }).Style(muted)
						ui.Text(host.Name)
					})
					projectRowButton(projectUp, func() string { return a.t("上移", "Move up") }).
						Disabled(func() bool { return position == 0 || a.projectChangesBlocked() }).
						OnClick(func() {
							next := slices.Clone(draft)
							next[position-1], next[position] = next[position], next[position-1]
							editor.targetDraft.Set(next)
						})
					projectRowButton(projectDown, func() string { return a.t("下移", "Move down") }).Disabled(func() bool { return position == len(draft)-1 || a.projectChangesBlocked() }).OnClick(func() {
						next := slices.Clone(draft)
						next[position], next[position+1] = next[position+1], next[position]
						editor.targetDraft.Set(next)
					})
					projectRowButton(projectRemove, func() string { return a.t("移除", "Remove") }).Disabled(a.projectChangesBlocked).
						OnClick(func() { editor.targetDraft.Set(slices.Delete(slices.Clone(draft), position, position+1)) })
				})
			}
			available := slices.DeleteFunc(slices.Clone(hosts), func(host localstate.Host) bool { return slices.Contains(draft, host.ID) })
			ui.Button(func() string { return a.t("添加目标", "Add target") }).Style(s.AlignSelf(s.Start)).Disabled(func() bool { return a.projectChangesBlocked() || len(available) == 0 }).PopoverMenuButton(func(menu *ui.Menu) {
				for _, host := range available {
					menu.Item(a.hostGroupLabel(host.Group) + " · " + host.Name + " · " + host.NetworkAddress()).OnClick(func() { editor.targetDraft.Set(append(slices.Clone(draft), host.ID)) })
				}
			})
			if len(hosts) == 0 {
				a.notice("请先添加主机。", "Add a host first.")
			}
		})
		ui.Text(func() string { return a.t("目标绑定保存在本机。", "Target bindings are saved locally.") }).Style(muted)
	})
}

func (a *App) projectTargetActionsBar(editor *projectEditor) {
	ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
		locked := func() bool {
			return a.projectChangesBlocked() || slices.Equal(editor.targets.Get(), editor.targetDraft.Get())
		}
		ui.PrimaryButton(func() string { return a.t("保存本机绑定", "Save local targets") }).
			Disabled(func() bool { return a.projectChangesBlocked() || editor.record.Directory == "" }).
			OnClick(func() {
				if editor.record.ID == 0 {
					a.saveAllProject(editor)
					return
				}
				a.saveProjectSettings(editor, nil, true)
			})
		ui.Show(func() bool { return !slices.Equal(editor.targets.Get(), editor.targetDraft.Get()) }, func() {
			ui.Button(func() string { return a.t("放弃修改", "Discard changes") }).
				Disabled(locked).OnClick(func() { editor.targetDraft.Set(slices.Clone(editor.targets.Get())) })
		})
	})
}

func (a *App) saveAllProject(editor *projectEditor) {
	a.saveProjectDraft(editor, true)
}

func (a *App) saveProjectDraft(editor *projectEditor, bindTargets bool) {
	builds, unique := editor.buildConfiguration()
	if !unique {
		editor.tab.Set("build")
		a.projects.message.Set(projectDuplicateBuildArg)
		return
	}
	manifest := editor.manifest
	manifest.Name, manifest.Tag, manifest.Builds = editor.name.Get(), editor.tag.Get(), builds
	manifest.Deploy.Compose.Files = editor.composeFiles()
	a.saveProjectSettings(editor, &manifest, bindTargets)
}

func (a *App) saveProjectSettings(editor *projectEditor, manifest *projectconfig.Manifest, bindTargets bool) {
	if a.projectChangesBlocked() || editor.record.Directory == "" || (editor.record.ID == 0 && manifest == nil) {
		return
	}
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	ids := slices.Clone(editor.targetDraft.Get())
	targetsChanged := bindTargets && !slices.Equal(editor.targets.Get(), ids)
	var confirmation mygo.MessageOptions
	if targetsChanged {
		confirmation = a.projectTargetsConfirmation(editor.targets.Get(), ids)
	}
	store := a.store
	go func() {
		if targetsChanged {
			reply, err := mygo.Dialog.Message(confirmation)
			if err != nil {
				a.finishProject(nil, projectTargetConfirmError, "")
				return
			}
			if reply.Button != 1 {
				a.finishProject(nil, projectNoMessage, "")
				return
			}
		}
		var source []byte
		if manifest != nil {
			var err error
			source, err = projectconfig.Save(editor.record.Directory, editor.baseline, *manifest)
			if err != nil {
				a.finishProjectError(err)
				return
			}
		}
		message := projectSaved
		record := editor.record
		var initialTargets []int64
		var variables []localstate.EnvironmentVariable
		if record.ID == 0 {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			var err error
			record, err = store.ImportProject(ctx, record.Directory)
			if err == nil {
				initialTargets, err = store.ProjectTargets(ctx, record.ID)
			}
			if err == nil {
				variables, err = store.ProjectEnvironment(ctx, record.ID)
			}
			cancel()
			if err != nil {
				message = projectIndexAfterYAML
				record = editor.record
			}
		}
		if targetsChanged && message == projectSaved {
			ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
			err := store.SaveProjectTargets(ctx, record.ID, ids)
			cancel()
			if err != nil {
				message = projectDatabaseError
				if manifest != nil {
					message = projectTargetSaveAfterYAML
				}
			}
		}
		mygo.RunOnMain(func() {
			if editor.record.ID == 0 && record.ID != 0 {
				editor.targets.Set(initialTargets)
				if bindTargets && !targetsChanged {
					editor.targetDraft.Set(slices.Clone(initialTargets))
				}
			}
			if targetsChanged && message == projectSaved {
				editor.targets.Set(ids)
			}
			var saved *projectEditor
			if manifest != nil {
				updated := *editor
				updated.manifest, updated.baseline = *manifest, source
				updated.record = record
				if editor.record.ID == 0 && record.ID != 0 {
					updated.environment.records.Set(variables)
				}
				saved = &updated
			}
			a.finishProject(saved, message, "")
		})
	}()
}

func (a *App) projectTargetsConfirmation(previous, next []int64) mygo.MessageOptions {
	hosts := a.hosts.entries.Get()
	hostList := func(ids []int64) string {
		names := make([]string, 0, len(ids))
		for _, id := range ids {
			for _, host := range hosts {
				if host.ID == id {
					names = append(names, host.Name+" · "+host.NetworkAddress())
					break
				}
			}
		}
		if len(names) == 0 {
			return a.t("无", "None")
		}
		return strings.Join(names, "\n")
	}
	removed := slices.DeleteFunc(slices.Clone(previous), func(id int64) bool { return slices.Contains(next, id) })
	detail := a.t("保存后的发布顺序", "Release order after saving") + "\n" + hostList(next)
	if len(removed) > 0 {
		detail += "\n\n" + a.t("将取消绑定", "Hosts to unbind") + "\n" + hostList(removed)
	}
	return mygo.MessageOptions{
		Parent: a.window, Title: a.t("确认目标主机绑定", "Confirm target hosts"),
		Message: a.t("保存这次目标主机变更？", "Save these changes to the target hosts?"),
		Detail:  detail, Buttons: []string{a.t("取消", "Cancel"), a.t("确认保存", "Confirm save")},
		DefaultButton: 0, CancelButton: 0,
	}
}
