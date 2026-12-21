package desktop

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) updateReleaseTask(task localstate.ReleaseTask) {
	a.replaceReleaseTask(task)
	active := a.release.active.Get()
	if active != nil && (active.ID == task.ID || task.BatchID != "" && active.BatchID == task.BatchID) {
		return
	}
	a.release.openReleaseLog.Set(task.ID)
	a.release.active.Set(&task)
}

func (a *App) replaceReleaseTask(task localstate.ReleaseTask) {
	tasks := slices.Clone(a.release.tasks.Get())
	index := slices.IndexFunc(tasks, func(existing localstate.ReleaseTask) bool { return existing.ID == task.ID })
	if index < 0 {
		tasks = append([]localstate.ReleaseTask{task}, tasks...)
		slices.SortFunc(tasks, func(left, right localstate.ReleaseTask) int { return cmp.Compare(right.ID, left.ID) })
	} else {
		tasks[index] = task
	}
	a.release.tasks.Set(tasks)
	if active := a.release.active.Get(); active != nil && active.ID == task.ID {
		a.release.active.Set(&task)
	}
}

func (a *App) releaseHistory() {
	ui.Show(func() bool { return a.release.historyDetails.Get() == 0 && a.release.rollbackMessage.Get() != "" }, func() {
		ui.Text(func() string { return a.releaseError(a.release.rollbackMessage.Get()) }).Style(s.TextColor(s.Palette.Danger))
	})
	a.releaseHistoryList()
	a.releaseHistorySheet(a.releaseHistoryDetails)
}

func (a *App) releaseHistorySheet(content func(int64)) {
	ui.DynamicOn(a.release.historyDetails.Get, func(selected int64) {
		if selected == 0 {
			return
		}
		open := ui.NewSignal(true)
		ui.Effect(func() {
			if !open.Get() {
				a.release.historyDetails.Set(0)
			}
		})
		ui.DialogBase(open, func(backdrop, dialog ui.Element) {
			sheetBackdrop(backdrop)
			dialog.Label(func() string { return a.t("发布详情", "Release details") }).
				Style(panel, sheetMotion, s.Width(s.Fill), s.Height(s.Fill), s.MaxWidth(672), s.Radius(0), s.Gap(12), s.Background(s.Palette.Background),
					s.BorderWidth(0, 0, 0, 1)).Children(func() {
				a.dialogHeader(func() string { return a.t("发布详情", "Release details") }, func() { open.Set(false) })
				ui.Show(func() bool { return a.release.rollbackMessage.Get() != "" }, func() {
					ui.Text(func() string { return a.releaseError(a.release.rollbackMessage.Get()) }).Style(s.TextColor(s.Palette.Danger))
				})
				ui.ScrollView().Style(s.MinHeight(0), s.Grow(1), s.Shrink(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() { content(selected) })
				})
			})
		})
	})
}

func (a *App) releaseHistoryList() {
	if a.store == nil {
		a.notice("无法读取发布历史，请重新打开应用。", "Could not read release history. Reopen the app.")
		return
	}
	type historyResult struct {
		tasks []localstate.ReleaseTask
		total int
		err   error
	}
	page := ui.NewSignal(0)
	query := ui.NewSignal("")
	labels := []string{a.t("全部结果", "All results"), a.t("待核实", "Unknown"), a.t("失败", "Failed"), a.t("运行中", "Running"), a.t("等待中", "Pending"), a.t("健康", "Healthy"), a.t("已启动", "Started"), a.t("已取消", "Canceled"), a.t("已跳过", "Skipped")}
	values := []string{"", "unknown", "failed", "running", "pending", "healthy", "started", "canceled", "skipped"}
	filter := ui.NewSignal(labels[0])
	ui.Box().Style(s.Gap(12), s.Dynamic(func() s.Attr {
		if a.compact.Get() {
			return s.Columns(s.Repeat(1, s.Fr(1).Min(0)))
		}
		return s.Columns(s.Tracks(s.Fr(1).Min(0), s.Fixed(192)))
	})).Children(func() {
		a.inventorySearch(query, func() string {
			return a.t("搜索项目、主机、版本或日期", "Search projects, hosts, tags or dates")
		})
		ui.Select(filter, labels).Label(a.t("按主机结果筛选", "Filter by host result")).Style(s.Width(s.Fill))
	})
	result := ui.NewSignal[*historyResult](nil)
	ui.Watch(query.Get, func(_, _ string) { page.Set(0); result.Set(nil) })
	ui.Watch(filter.Get, func(_, _ string) { page.Set(0); result.Set(nil) })
	retry := ui.NewSignal(0)
	store := a.store
	ui.Effect(func() {
		retry.Get()
		a.release.tasks.Get()
		term, selected, requested := query.Get(), values[slices.Index(labels, filter.Get())], page.Get()
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		ui.OnCleanup(cancel)
		go func() {
			tasks, total, err := store.ReadHistoryPage(ctx, term, selected, requested, 20)
			mygo.RunOnMain(func() {
				if ctx.Err() != context.Canceled {
					result.Set(&historyResult{tasks, total, err})
				}
			})
		}()
	})
	ui.Dynamic(func() {
		history := result.Get()
		switch {
		case history == nil:
			a.loadingRows("正在读取发布历史", "Loading release history", 5)
		case history.err != nil:
			a.readFailure("无法读取发布历史", "Could not load release history", func() { result.Set(nil); retry.Set(retry.Get() + 1) })
		case len(history.tasks) == 0:
			if query.Get() != "" || filter.Get() != labels[0] {
				a.notice("没有匹配的发布记录", "No matching releases")
				return
			}
			a.notice("暂无发布记录", "No releases yet")
		default:
			a.releaseHistoryTable(releaseHistoryRecords(history.tasks), true)
			last := (history.total - 1) / 20
			a.projectHistoryFoot(history.total, min(page.Get(), last), last, func(next int) { result.Set(nil); page.Set(next) })
		}
	})
}

func (a *App) releaseHistoryDetails(selected int64) {
	type detailResult struct {
		tasks []localstate.ReleaseTask
		err   error
	}
	result := ui.NewSignal[*detailResult](nil)
	retry := ui.NewSignal(0)
	showTargets := ui.NewSignal[*bool](nil)
	store := a.store
	ui.Effect(func() {
		retry.Get()
		a.release.tasks.Get()
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		ui.OnCleanup(cancel)
		go func() {
			tasks, err := store.ReadReleaseDetails(ctx, selected)
			mygo.RunOnMain(func() {
				if ctx.Err() != context.Canceled {
					result.Set(&detailResult{tasks, err})
				}
			})
		}()
	})
	ui.Dynamic(func() {
		detail := result.Get()
		switch {
		case detail == nil:
			a.loadingRows("正在读取发布详情", "Loading release details", 5)
		case detail.err != nil:
			a.readFailure("无法读取发布详情", "Could not load release details", func() { result.Set(nil); retry.Set(retry.Get() + 1) })
		case len(detail.tasks) == 0:
			a.notice("找不到这条发布记录。", "This release record is unavailable.")
		default:
			a.releaseHistoryContent(selected, detail.tasks, showTargets)
		}
	})
}

func (a *App) releaseHealthCount(tasks []localstate.ReleaseTask) string {
	healthy := 0
	for _, task := range tasks {
		if task.Result == "healthy" {
			healthy++
		}
	}
	return fmt.Sprintf(a.t("%d/%d 台通过健康检查", "%d/%d hosts passed health checks"), healthy, len(tasks))
}

func (a *App) releaseHistoryContent(id int64, tasks []localstate.ReleaseTask, showTargets *ui.Signal[*bool]) {
	first := tasks[0]
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(first.Project).Style(section, s.FontSize(20), s.Grow(1), s.MinWidth(0), s.BreakAll(true))
			a.releaseOutcome(tasks, false)
		})
		ui.Text(first.Tag).Style(muted, s.Font("monospace"), s.BreakAll(true))
		ui.Text(func() string { return a.releaseHealthCount(tasks) })
		ui.Text(func() string {
			return fmt.Sprintf(a.t("发布于 %s · 耗时 %s", "Released at %s · Elapsed %s"), first.CreatedAt, releaseElapsed(tasks))
		}).Style(muted, s.FontSize(12))
	})
	a.releaseScopeNotice(len(tasks), first.OmittedHosts)
	expanded := func() bool {
		if value := showTargets.Get(); value != nil {
			return *value
		}
		return len(tasks) <= 4
	}
	ui.Column().Style(s.Gap(4), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(8, 0, 0, 0)).Children(func() {
		a.namedAction(ui.ButtonBase().Style(ghostStyle), "server", func() string {
			return fmt.Sprintf(a.t("目标主机（%d 台）", "Target hosts (%d)"), len(tasks))
		}).Style(s.AlignSelf(s.Start)).OnClick(func() {
			next := !expanded()
			showTargets.Set(&next)
		})
		ui.Show(expanded, func() {
			hosts := func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
					for _, task := range tasks {
						a.releaseHistoryHost(task)
					}
				})
			}
			if len(tasks) > 4 {
				ui.ScrollView().Style(s.MaxHeight(240), s.Width(s.Fill)).Children(hosts)
			} else {
				hosts()
			}
		})
	})
	ui.Column().Style(s.Gap(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(16, 0, 0, 0)).Children(func() {
		a.liveReleaseLog(id, func() []localstate.ReleaseTask { return tasks }, true)
	})
}

func (a *App) releaseHistoryHost(task localstate.ReleaseTask) {
	hostRemoved := func() bool {
		return task.HostID != 0 && !slices.ContainsFunc(a.hosts.entries.Get(), func(host localstate.Host) bool {
			return host.ID == task.HostID
		})
	}
	ui.Column().Style(s.Gap(6), s.Padding(10, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true)).Children(func() {
			ui.Text(task.Host).Style(s.FontWeight(s.Semibold), s.BreakAll(true))
			label, tone := a.historyResult([]localstate.ReleaseTask{task})
			a.historyResultBadge(label, tone)
		})
		ui.Show(hostRemoved, func() { a.notice("原主机已删除。", "The original host was deleted.") })
		if task.RollbackOf != 0 {
			ui.Text(func() string { return a.t("回滚记录", "Rollback") }).Style(muted)
		}
		switch task.Cleanup {
		case "untagged":
			ui.Text(func() string {
				return a.t("镜像标签已删除，无法回滚。", "The image tag was deleted. Rollback is unavailable.")
			}).Style(muted)
		case "cleaned":
			ui.Text(func() string { return a.t("版本材料已清理", "Version files cleaned up") }).Style(muted)
		case "unknown":
			ui.Text(func() string { return a.t("清理结果待核对", "Cleanup result needs verification") }).Style(muted)
		}
		if task.Result != "healthy" {
			ui.Text(func() string { return a.buildResultLabel(task) })
			a.releaseFailureSummary(task)
		}
		a.componentRows(task, true)
		if task.CanResumeBatch {
			ui.Show(func() bool { return !a.release.busy.Get() }, func() {
				a.secondaryIcon("start", "继续批次", "Resume batch").
					Style(s.AlignSelf(s.Start)).
					Disabled(func() bool { return hostRemoved() || a.releaseWorkInProgress() }).
					OnClick(func() { a.resumeBatch(task) })
				a.secondaryIcon("stop", "终止批次", "Stop batch").
					Style(s.AlignSelf(s.Start)).Disabled(a.releaseWorkInProgress).
					OnClick(func() { a.confirmStopBatch(task.BatchID, true) })
			})
		}
		if task.BatchID != "" {
			a.batchTargetActions(task)
		}
		if task.Phase == "uploading" && task.Result == "running" {
			a.releaseUploadProgress(task.ID)
		}
		expanded := ui.NewSignal(false)
		a.namedAction(ui.ButtonBase().Style(ghostStyle), "info", func() string { return a.t("技术信息", "Technical details") }).Style(s.AlignSelf(s.Start)).
			OnClick(func() { expanded.Set(!expanded.Get()) })
		ui.Show(expanded.Get, func() {
			ui.Text(task.Platform).Style(muted)
			for _, image := range task.Images {
				ui.Text(image).Style(muted, s.Font("monospace"), s.BreakAll(true))
			}
			ui.Text(a.t("耗时", "Elapsed") + " · " + releaseElapsed([]localstate.ReleaseTask{task})).Style(muted)
		})
		if composeRollbackEligible(task) {
			archiveAvailable := false
			if task.HasMaterials {
				info, err := os.Stat(task.Archive)
				archiveAvailable = err == nil && info.Mode().IsRegular() && info.Size() > 0
			}
			a.namedAction(ui.Button(""), "undo", func() string {
				if len(task.Components) > 0 {
					return a.t("回滚 Docker Compose", "Roll back Docker Compose")
				}
				return a.t("回滚到此版本", "Roll back to this version")
			}).
				Style(s.AlignSelf(s.Start)).
				Disabled(func() bool {
					return hostRemoved() || task.Cleanup != "" || !archiveAvailable || a.releaseWorkInProgress()
				}).
				OnClick(func() { a.requestRollback(task) })
			if task.Cleanup == "" && !task.HasMaterials {
				ui.Text(func() string {
					return a.t("此记录缺少可校验的版本材料。", "This record has no verifiable rollback files.")
				}).Style(muted)
			} else if task.Cleanup == "" && !archiveAvailable {
				ui.Text(func() string {
					return a.t("本机镜像归档不可用，无法回滚。", "Rollback is unavailable because the local image archive is missing or unreadable.")
				}).Style(muted)
			}
		}
		if task.Result == "unknown" && (task.Phase == "registry-push" || task.Phase == "registry-pull") {
			a.registryReviewAction(task)
		}
		if task.Cleanup == "unknown" || (task.Result == "unknown" && slices.Contains([]string{"uploading", "loading", "deploying", "verifying", "rollback"}, task.Phase)) {
			a.namedAction(ui.Button(""), "verify", func() string {
				if a.release.verifying.Get() == task.ID {
					return a.t("正在核实", "Verifying")
				}
				if task.Cleanup == "unknown" {
					return a.t("核对清理结果", "Verify cleanup")
				}
				return a.t("核实远端结果", "Verify remote result")
			}).Disabled(func() bool { return hostRemoved() || !a.releaseVerificationAvailable(task) }).
				Style(s.AlignSelf(s.Start)).OnClick(func() { a.verifyReleaseTask(task, false) })
			if task.Cleanup == "unknown" {
				ui.Show(func() bool {
					return a.release.verifiedTask.Get() == task.ID && a.release.verifyFeedback.Get() == "cleanup-incomplete"
				}, func() {
					a.secondaryIcon("clean", "继续清理版本材料", "Continue version cleanup").
						Style(s.AlignSelf(s.Start)).Disabled(func() bool { return hostRemoved() || a.releaseWorkInProgress() }).
						OnClick(func() { a.verifyReleaseTask(task, true) })
				})
			}
			ui.Show(func() bool { return a.release.verifiedTask.Get() == task.ID }, func() {
				ui.Text(a.verifyFeedbackLabel).Style(muted)
			})
		}
	})
}

func releaseElapsed(tasks []localstate.ReleaseTask) string {
	var start, finish int64
	for _, task := range tasks {
		if task.StartedMS == 0 || task.FinishedMS < task.StartedMS {
			return "—"
		}
		if start == 0 || task.StartedMS < start {
			start = task.StartedMS
		}
		finish = max(finish, task.FinishedMS)
	}
	if start == 0 {
		return "—"
	}
	return (time.Duration(finish-start) * time.Millisecond).Round(time.Second).String()
}

func (a *App) verifyFeedbackLabel() string {
	switch a.release.verifyFeedback.Get() {
	case "missing":
		return a.t("发布记录缺少远端证据，或目标主机已删除。", "The record has no saved deployment evidence, or the host was removed.")
	case "connection":
		return a.t("无法连接原主机，请检查凭据和指纹。", "Could not connect to the original host. Check its credentials and fingerprint.")
	case "database":
		return a.t("无法保存核实结果，请重试。", "Could not save the verification result. Try again.")
	case "cleanup-incomplete":
		return a.t("仍有版本材料，清理结果待核对。", "Version files or image tags remain. Cleanup still needs verification.")
	case "cleanup-protected":
		return a.t("版本仍受保护，或剩余材料与发布记录不符。", "The version is protected, or the remaining materials differ from the release record.")
	case "cleanup-unknown":
		return a.t("无法确认版本材料已清理，清理结果待核对。", "Could not confirm removal of the version files and image tags.")
	default:
		return a.t("现有远端状态无法确认本次发布，仍待核实。", "Remote state does not confirm this release. Verification is still required.")
	}
}

func (a *App) buildResultLabel(task localstate.ReleaseTask) string {
	if len(task.Components) > 0 {
		if task.Result == "healthy" {
			return a.t("组件检查通过。", "Components verified.")
		}
		if task.Result == "failed" {
			switch task.Phase {
			case "batch-health":
				return a.t("混合发布要求 Docker 镜像包含健康检查。", "Mixed releases require health checks in the Docker images.")
			case "component-tools", "component-runtime", "component-local", "component-conflict", "environment-changed", "manifest-changed", "git-head-changed", "local-image-changed", "platform", "environment", "fingerprint":
				return a.releaseError(task.Phase)
			case "building":
				return a.t("组件构建失败，请查看日志。", "Component build failed. Check the log.")
			case "deploying", "verifying", "health-check", "rollback":
				return a.t("组件切换或健康检查失败，请核对各组件状态。", "Check component activation and health results.")
			case "verified-upload", "verified-load":
				return a.t("传输中断，未切换版本。", "Transfer interrupted before activation.")
			}
		}
		if task.Result == "running" {
			switch task.Phase {
			case "building":
				return a.t("正在本机构建组件", "Building locally")
			case "deploying", "verifying", "rollback":
				return a.t("正在切换版本并检查组件", "Activating and verifying components")
			}
		}
	}
	switch task.Phase {
	case "registry-push", "registry-pull":
		if task.Result != "running" {
			return a.releaseError(task.Phase)
		}
		if task.Phase == "registry-push" {
			return a.t("正在推送镜像", "Pushing images to the registry")
		}
		return a.t("正在目标主机拉取镜像", "Pulling images on the target host")
	case "registry-reviewed":
		return a.t("已核对仓库，发布未完成。", "Registry checked. Release did not complete.")
	case "registry-tag", "registry-settings":
		return a.releaseError(task.Phase)
	}
	if task.Phase == "cleanup" {
		if task.Result == "cleaned" {
			return a.t("版本材料已清理。", "Version files cleaned up.")
		}
		return a.t("版本材料开始清理，结果待核对。", "Version cleanup started. The result needs verification.")
	}
	switch task.Result {
	case "pending":
		return a.t("等待前序主机", "Waiting for earlier hosts")
	case "canceled":
		return a.t("已取消，未开始部署", "Canceled before deployment")
	case "skipped":
		return a.t("已跳过", "Skipped")
	case "unknown":
		return a.t("任务中断，结果待核实。", "The task was interrupted. Its result needs verification.")
	case "archive-ready":
		return a.t("本机镜像归档已生成，等待传输。", "Local image archive is ready for transfer.")
	case "healthy":
		return a.t("容器已启动，健康检查通过。", "Containers started and passed health checks.")
	case "started":
		return a.t("已启动，未验证就绪。", "Started. Readiness was not verified.")
	}
	switch task.Phase {
	case "docker-changed":
		return a.t("目标 Docker 实例或架构已变化，请重新预检。", "The target Docker instance or architecture changed. Run preflight again.")
	case "batch-health":
		return a.t("双主机发布要求构建镜像包含健康检查。", "Batch releases require health checks in the built images.")
	case "rollback":
		if task.Result == "failed" {
			return a.t("远端回滚失败。", "Remote rollback failed.")
		}
		return a.t("正在回滚并检查容器", "Rolling back and checking containers")
	case "connecting", "connection", "credentials":
		if task.Result == "failed" {
			return a.t("无法建立受信任的 SSH 连接。", "Could not establish a trusted SSH connection.")
		}
		return a.t("正在连接目标主机", "Connecting to the target host")
	case "remote-image", "remote-tag-check", "host-changed", "batch-inputs-changed", "archive-changed":
		return a.releaseError(task.Phase)
	case "remote-compose":
		return a.t("远端 Compose 配置校验失败。", "Remote Compose configuration validation failed.")
	case "network-cleanup":
		return a.t("旧项目网络清理未完成，本次未启动容器。请检查目标主机的 Docker 后重试。",
			"Old project network cleanup did not complete. This release did not start any containers. Check Docker on the target host and retry.")
	case "network-pool":
		return a.t("远端 Docker 默认 IPv4 地址池无法分配新网络。", "Docker could not allocate a network from the remote IPv4 address pool.")
	case "health-check":
		return a.t("容器已启动，但健康检查未通过。", "A container started but did not pass its health check.")
	case "evidence":
		return a.t("无法确认远端 Docker 实例或镜像 ID。", "Could not confirm the remote Docker instance or image IDs.")
	case "verified-upload":
		return a.t("上传中断。已核实该版本未启动容器。", "Upload interrupted. Verification confirmed this version did not start any containers.")
	case "verified-load":
		return a.t("镜像加载中断。已核实该版本未启动容器。", "Image load interrupted. Verification confirmed this version did not start any containers.")
	case "uploading":
		if task.Result == "failed" {
			return a.t("文件上传失败。", "File upload failed.")
		}
		return a.t("正在通过 SSH 上传文件", "Uploading files over SSH")
	case "loading":
		if task.Result == "failed" {
			return a.t("远端镜像加载失败。", "Remote image load failed.")
		}
		return a.t("正在加载远端镜像", "Loading images on the host")
	case "deploying", "verifying":
		if task.Result == "failed" {
			if task.Phase == "verifying" {
				return a.t("启动后的容器状态检查未通过。", "Post-start container verification failed.")
			}
			return a.t("远端 docker compose up 未能启动全部服务并等到就绪。", "Remote docker compose up could not start all services and wait for readiness.")
		}
		if task.Phase == "verifying" {
			return a.t("正在核对容器状态和镜像版本", "Checking container states and image versions")
		}
		return a.t("正在启动并检查容器", "Starting and checking containers")
	}
	if task.Phase == "exporting" {
		if task.Result == "failed" {
			return a.t("镜像导出失败。", "Image export failed.")
		}
		return a.t("正在导出镜像", "Exporting images")
	}
	if task.Result == "failed" {
		return a.t("镜像构建失败。", "Image build failed.")
	}
	return a.t("正在本机构建镜像", "Building images locally")
}
