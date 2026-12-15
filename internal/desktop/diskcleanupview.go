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
		a.renderDialog(dialog, dialogLayout{
			title: func() string { return heading }, close: closeDialog,
			content: func() {
				dialogTarget(item.host.Name, item.host.NetworkAddress())
				if item.confirming {
					dialogWarning(a.t("清理可能影响其他项目，也可能删除用于回滚的无标签镜像。", "Cleanup may affect other projects and remove untagged rollback images."),
						a.t("未被容器引用的无标签镜像会被清理。如需清理发布历史镜像，请前往设置。", "Untagged images that no container references will be removed. Use Settings to clean up release history images."))
				} else {
					a.diskCleanupEstimates(item.rows)
				}
			},
			actions: func() {
				icon := "next"
				if item.confirming {
					icon = "clean"
				}
				button := a.namedAction(ui.PrimaryButton(""), icon, func() string { return action })
				if item.confirming {
					button.Style(destructiveAction)
				}
				button.Disabled(a.releaseWorkInProgress).OnClick(func() {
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
			},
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
		{a.t("未使用镜像（估算）", "Unused images (estimate)"), amounts["Images"]},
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
