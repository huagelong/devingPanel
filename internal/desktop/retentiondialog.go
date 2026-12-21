package desktop

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) retentionConfirmation(versions []localstate.RetentionVersion, protected int) *confirmation {
	return &confirmation{render: func(body ui.Element, choose func(int)) {
		a.retention.message.Set("")
		a.renderDialog(body, dialogLayout{
			title: func() string { return a.t("清理历史版本", "Clean up previous versions") },
			close: func() { choose(0) }, list: true,
			summary: func() {
				ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(fmt.Sprintf(a.t("待清理 %d 个版本", "Versions to clean up: %d"), len(versions))).Style(s.FontWeight(s.Semibold))
					ui.Text(fmt.Sprintf(a.t("已保护或跳过 %d 个", "Protected or skipped: %d"), protected)).Style(muted, s.FontSize(13))
				})
			},
			content: func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 14)).Children(func() {
					for index, version := range versions {
						if index > 0 {
							ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
						}
						ui.Column().Style(s.Padding(14, 0), s.Gap(8)).Children(func() {
							ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(8), s.Justify(s.SpaceBetween)).Children(func() {
								ui.Text(version.Project).Style(s.FontWeight(s.Semibold), s.BreakAll(true), s.MaxWidth(s.Fill))
								ui.Row().Style(s.Align(s.Center), s.Gap(6), s.MaxWidth(s.Fill), s.MinWidth(0)).Children(func() {
									ui.Icon(shellIcons["server"]).Style(muted, s.Width(15), s.Height(15), s.NoShrink(true))
									ui.Text(version.Host).Style(muted, s.FontSize(13), s.MinWidth(0), s.BreakAll(true))
								})
							})
							if version.Component != nil {
								ui.Text(version.Component.Name+" · "+versionPath(*version.Component)).Style(muted, s.BreakAll(true))
							} else if len(version.Images) > 0 {
								ui.Text("Docker Compose").Style(muted)
							}
							ui.Text(version.Tag).Style(s.Font("monospace"), s.FontSize(13), s.BreakAll(true), s.Width(s.Fill))
						})
					}
				})
			},
			feedback: func() {
				dialogWarning(a.t("清理后无法回滚到这些版本。", "You won’t be able to roll back to these versions."),
					a.t("将删除远端镜像标签、部署目录和未被其他版本使用的本机归档。发布记录会保留。", "Cleanup removes remote image tags, deployment directories and unshared local archives. Release history is kept."))
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "delete", func() string { return a.t("确认清理", "Confirm cleanup") }).Style(destructiveAction).OnClick(func() { choose(1) })
			},
		})
	}}
}
