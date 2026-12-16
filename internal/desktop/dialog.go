package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type dialogLayout struct {
	title, cancelLabel func() string
	cancelIconOnly     bool
	close              func()
	busy               *ui.Signal[bool]
	summary, content   func()
	feedback, actions  func()
	list, terminal     bool
}

func (a *App) renderDialog(element ui.Element, layout dialogLayout) {
	size := s.Of(s.MaxWidth(580), s.MaxHeight(s.Percent(90)))
	if layout.terminal {
		size = s.Of(s.MaxWidth(960), s.Height(s.Percent(86)))
	}
	element.Style(dialogMotion, s.Width(s.Fill), size, s.Padding(20), s.Gap(16)).Children(func() {
		closeButton := a.dialogHeader(layout.title, layout.close)
		if layout.busy != nil {
			closeButton.Disabled(layout.busy)
		}
		if layout.summary != nil {
			layout.summary()
		}
		if layout.terminal {
			ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(layout.content)
		} else {
			scroll := ui.ScrollView().Style(s.Shrink(1), s.MinHeight(0))
			if layout.list {
				scroll.Style(dialogSurface, s.MaxHeight(320))
			}
			scroll.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(layout.content)
			})
		}
		if layout.feedback != nil {
			layout.feedback()
		}
		ui.Row().Style(s.Shrink(0), s.Gap(8), s.Wrap(true), s.Justify(s.End), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(14, 0, 0, 0)).Children(func() {
			label := layout.cancelLabel
			if label == nil {
				label = func() string { return a.t("取消", "Cancel") }
			}
			cancelAction := a.namedAction
			if layout.cancelIconOnly {
				cancelAction = a.iconAction
			}
			cancel := cancelAction(ui.Button(""), "close", label).OnClick(layout.close)
			if layout.busy != nil {
				cancel.Disabled(layout.busy)
			}
			if layout.actions != nil {
				layout.actions()
			}
		})
	})
}

func (a *App) dialogHeader(title func() string, closeDialog func()) ui.Element {
	var closeButton ui.Element
	ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Shrink(0)).Children(func() {
		ui.Text(title).Style(section, s.Grow(1), s.MinWidth(0), s.BreakAll(true))
		closeButton = iconControl(func() *ui.SVG { return shellIcons["close"] }, func() string { return a.t("关闭", "Close") }, closeDialog).Style(s.NoShrink(true))
	})
	return closeButton
}

var dialogSurface = s.Of(s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8), s.Background(s.Palette.Surface))
var destructiveAction = s.Of(s.Background(s.Palette.Danger), s.TextColor(s.RGBA(255, 255, 255, 1)), s.Hover(s.Background(s.Palette.Danger.Alpha(0.9))))

func dialogTarget(name string, details ...string) {
	ui.Column().Style(dialogSurface, s.Padding(12, 14), s.Gap(6)).Children(func() {
		ui.Text(name).Style(s.FontWeight(s.Semibold), s.BreakAll(true))
		for _, line := range details {
			if line != "" {
				ui.Text(line).Style(muted, s.Font("monospace"), s.FontSize(13), s.BreakAll(true))
			}
		}
	})
}

func dialogWarning(message, detail string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
		ui.Icon(shellIcons["alert"]).Style(s.TextColor(s.Palette.Danger), s.Width(18), s.Height(18), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(message).Style(s.FontWeight(s.Semibold))
			if detail != "" {
				ui.Text(detail).Style(muted, s.FontSize(13))
			}
		})
	})
}
