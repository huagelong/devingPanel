package desktop

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func easeOut(milliseconds int) ui.Animation {
	return ui.Animation{Duration: time.Duration(milliseconds) * time.Millisecond, Ease: ui.EaseOut}
}

func reveal(milliseconds int, offset s.Attr) s.Attr {
	return s.Of(ui.Animate(&ui.Transition{
		Animation: easeOut(milliseconds), Pose: true, Opacity: true,
		ExitDuration: 120 * time.Millisecond,
	}), s.Enter(s.Opacity(0), offset), s.Exit(s.Opacity(0), offset))
}

var (
	controlMotion = ui.Animate(&ui.Transition{Animation: easeOut(120), Colors: true, Pose: true})
	pressMotion   = s.Of(controlMotion, s.Pressed(s.Scale(0.98)))
	pageMotion    = s.Of(ui.Animate(&ui.Transition{Animation: easeOut(180), Pose: true, Opacity: true}), s.Enter(s.Opacity(0), s.Y(6)))
	dialogMotion  = reveal(180, s.Scale(0.98))
	sheetMotion   = reveal(220, s.X(32))
	dockMotion    = reveal(200, s.Y(20))
	toastMotion   = reveal(150, s.Y(6))
	sidebarMotion = ui.Animate(&ui.Transition{Animation: easeOut(220), Width: true, Colors: true})
	rowMotion     = s.Of(ui.Animate(&ui.Transition{Animation: easeOut(150), Opacity: true, Position: true, ExitDuration: 100 * time.Millisecond}),
		s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
)

type tabMarker struct{}

func tabIndicator(active func() bool) {
	ui.Show(active, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(2), s.Background(s.Palette.Text),
			ui.Animate(&ui.Transition{Match: tabMarker{}, Animation: easeOut(150), Position: true, Width: true}))
	})
}

func refreshControl(label func() string, refresh func(), busy func() bool) {
	ui.ButtonBase().Style(ghostStyle, s.Width(32)).Label(label).OnClick(refresh).Disabled(busy).Children(func() {
		ui.Show(busy, func() {
			ui.Spinner().Style(s.Width(16), s.Height(16))
		}, func() {
			ui.Icon(shellIcons["refresh"]).Style(s.Width(16), s.Height(16))
		})
	})
}

func progressRatio(value func() float32) func() float64 {
	animated := ui.AnimateTo(value, easeOut(150))
	return func() float64 { return float64(animated.Get()) / 100 }
}
