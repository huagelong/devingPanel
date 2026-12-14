package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) diskCleanupDialog(review *ui.Signal[*cleanupReview], execute func(*cleanupReview)) {
	ui.DialogFor(review, func(item *cleanupReview, dialog ui.Element) {
		closeDialog := func() { review.Set(nil) }
		heading := a.t("清理所选主机磁盘", "Clean up selected host")
		action := a.t("继续确认", "Review cleanup")
		if item.confirming {
			heading = a.t("确认清理所选主机的 Docker", "Confirm Docker cleanup")
			action = a.t("确认清理", "Confirm cleanup")
		}
		dialog.Style(dialogMotion, s.Width(s.Fill), s.MaxWidth(512), s.MaxHeight(s.Percent(94)), s.Padding(24), s.Gap(20)).Children(func() {
			a.dialogHeader(func() string { return heading }, closeDialog)
			ui.ScrollView().Style(s.MinHeight(0), s.Shrink(1)).Children(func() {
				ui.Column().Style(s.Gap(16)).Children(func() {
					ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text(a.t("清理对象", "Target")).Style(s.FontWeight(s.Semibold))
						ui.Text(item.host.Name).Style(s.MaxWidth(s.Fill), s.BreakAll(true))
						ui.Text(item.host.NetworkAddress()).Style(muted, s.Font("monospace"), s.MaxWidth(s.Fill), s.BreakAll(true))
					})
					if item.confirming {
						ui.Text(a.t("此操作可能影响其他项目，也可能删除未被容器引用但仍用于回滚的无标签镜像。发布历史镜像清理请使用设置中的独立入口。", "Cleanup can affect other projects and remove untagged rollback images that no container references. Use Settings to clean up release history images."))
					} else {
						a.diskCleanupEstimates(item.rows)
					}
				})
			})
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End)).Children(func() {
				ui.Button(a.t("取消", "Cancel")).OnClick(closeDialog)
				ui.PrimaryButton(action).Style(destructiveAction).Disabled(a.releaseWorkInProgress).OnClick(func() {
					if review.Peek() != item {
						return
					}
					if !item.confirming {
						next := *item
						next.confirming = true
						review.Set(&next)
						return
					}
					closeDialog()
					execute(item)
				})
			})
		})
	})
}

func (a *App) diskCleanupEstimates(rows []dockerDiskUsage) {
	ui.Text(a.t("清理范围是此主机的 Docker 实例，可能影响该主机上的其他项目。不清理卷。", "Cleanup affects this Docker engine and may affect other projects on this host. Volumes are kept.")).Style(s.Padding(12, 16), s.Radius(6), s.Background(s.Palette.Warning.Alpha(0.1)))
	ui.Text("docker system df").Style(muted)
	amounts := make(map[string]string)
	for _, row := range rows {
		amounts[row.Type] = row.Reclaimable
	}
	resources := [][2]string{
		{a.t("资源", "Resource"), a.t("预估可回收", "Est. reclaimable")},
		{a.t("悬空镜像", "Dangling images"), amounts["Images"]},
		{a.t("停止容器", "Stopped containers"), amounts["Containers"]},
		{a.t("未使用网络", "Unused networks"), "—"},
		{a.t("构建缓存", "Build cache"), amounts["Build Cache"]},
	}
	window := ui.Current().Size()
	ui.DynamicOn(func() bool { return window.Get().Width < 600 }, func(compact bool) {
		ui.Column().Style(s.Gap(0)).Children(func() {
			for i, row := range resources {
				if i == 0 && compact {
					continue
				}
				line := ui.Row().Style(s.Gap(12), s.Padding(10, 8), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
				if i == 0 {
					line.Style(s.Background(s.Palette.Surface))
				}
				line.Children(func() {
					for index, cell := range row {
						if cell == "" {
							cell = "—"
						}
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Basis(0), s.Gap(4)).Children(func() {
							if compact {
								ui.Text(resources[0][index]).Style(muted, s.FontSize(12))
							}
							text := ui.Text(cell)
							if i == 0 {
								text.Style(muted)
							}
						})
					}
				})
			}
		})
	})
	ui.Text(a.t("镜像估值包含未使用的带标签镜像。实际释放空间以清理结果为准。", "The image estimate includes unused tagged images. Actual space reclaimed may differ.")).Style(muted)
}
