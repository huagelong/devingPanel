package desktop

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func (a *App) requestProjectDeletion(project projectSummary, name string) {
	if a.projectChangesBlocked() || a.store == nil {
		return
	}
	a.projects.operation.Set(a.t("正在处理项目删除请求", "Processing project deletion"))
	a.projects.busy.Set(true)
	a.projects.message.Set(projectNoMessage)
	store := a.store
	message := name + "\n" + project.Directory
	if project.ManifestFile() != projectconfig.Filename {
		message += " · " + project.ManifestFile()
	}
	options := mygo.MessageOptions{
		Parent: a.window, Title: a.t("删除项目？", "Delete project?"),
		Message:       message,
		Detail:        a.t("将移除本机项目记录、目标主机绑定和环境变量。项目文件、发布历史及远端服务会保留。", "This removes the local project entry, target bindings and environment variables. Project files, release history and remote services are kept."),
		Buttons:       []string{a.t("取消", "Cancel"), a.t("删除", "Delete")},
		DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
	}
	go func() {
		message := projectNoMessage
		defer func() {
			mygo.RunOnMain(func() {
				var next *projectSummary
				if message == projectDeleted || message == projectDeletePending {
					position := slices.IndexFunc(a.projects.entries.Get(), func(entry projectSummary) bool { return entry.ID == project.ID })
					a.projects.entries.Set(slices.DeleteFunc(slices.Clone(a.projects.entries.Get()), func(entry projectSummary) bool {
						return entry.ID == project.ID
					}))
					if editor := a.projects.editor.Get(); editor != nil && editor.record.ID == project.ID {
						a.projects.editor.Set(nil)
						a.resources.projectID = 0
						if entries := a.projects.entries.Get(); len(entries) > 0 && position >= 0 {
							next = &entries[min(position, len(entries)-1)]
						}
					}
					if a.release.project.Get().ID == project.ID && a.release.step.Get() < releaseResultStep {
						a.release.review.Set(nil)
						a.release.targets.Set(nil)
						a.release.project.Set(projectSummary{})
						a.release.message.Set("")
						a.release.step.Set(1)
					}
				}
				a.projects.message.Set(message)
				a.projects.operation.Set("")
				a.projects.busy.Set(false)
				if next != nil {
					a.openProject(next.Project)
				}
			})
		}()
		reply, err := a.confirmAction(options, "delete")
		if err != nil {
			message = projectDeleteFailed
			return
		}
		if reply.Button != 1 || a.ctx.Err() != nil {
			return
		}
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		if err := store.DeleteProject(ctx, project.ID); err != nil {
			message = projectDeleteFailed
			return
		}
		message = projectDeleted
		if !removeQueuedHostCredentials(ctx, store, removeHostCredential) {
			message = projectDeletePending
		}
	}()
}
