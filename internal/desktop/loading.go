package desktop

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func delayedBusy(busy func() bool) func() bool {
	visible := ui.NewSignal(false)
	active := ui.NewMemo(busy)
	ui.Effect(func() {
		visible.Set(false)
		if active.Get() {
			ui.OnCleanup(ui.Current().After(150*time.Millisecond, func() { visible.Set(true) }))
		}
	})
	return visible.Get
}

func loadingIndicator(label func() string, color s.Color) {
	ui.Box().Role(ui.RoleProgress).Label(label).Style(s.Width(16), s.Height(16), s.NoShrink(true)).Draw(func(painter *ui.Painter, bounds ui.Rect) {
		angle := 0.0
		if !painter.ReduceMotion() {
			angle = float64(painter.Now().UnixMilli()%960) / 960 * 2 * math.Pi
			painter.AnimationFrame()
		}
		for index := range 10 {
			sine, cosine := math.Sincos(angle + float64(index)*math.Pi/5)
			painter.Fill(ui.Rect{X: bounds.X + 6.7 + 6*float32(cosine), Y: bounds.Y + 6.7 + 6*float32(sine), W: 2.6, H: 2.6}, color.Alpha(.18+.09*float32(index)), 1.3)
		}
	})
}

func (a *App) loadingLine(label func() string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
		loadingIndicator(label, a.linkColor())
		ui.Text(label).Style(muted, s.MinWidth(0))
	})
}

func (a *App) readFailure(zh, en string, retry func()) {
	ui.Row().Style(s.Gap(12), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return a.t(zh, en) }).Style(s.TextColor(s.Palette.Danger))
		a.secondaryIcon("refresh", "重试", "Retry").OnClick(retry)
	})
}

func (a *App) loadingButton(button ui.Element, icon string, label, working func() string, busy func() bool) ui.Element {
	visible := delayedBusy(busy)
	tip := func() string {
		if visible() {
			return working()
		}
		return label()
	}
	return a.iconFrame(button, tip).Style(s.Dynamic(func() s.Attr {
		if visible() {
			return s.Disabled(s.Opacity(1), s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border))
		}
		return s.Of()
	})).Children(func() {
		ui.Show(visible, func() {
			ui.Dynamic(func() { loadingIndicator(working, a.theme.Get().Text) })
		}, func() {
			ui.Icon(actionIcon(icon)).Style(s.Width(18), s.Height(18))
		})
	})
}

func (a *App) actionButton(button ui.Element, icon string, label, working func() string, busy *ui.Signal[bool], action func()) ui.Element {
	started := ui.NewSignal(false)
	ui.Effect(func() {
		if !busy.Get() {
			started.Set(false)
		}
	})
	if icon == "save" || icon == "saveAll" {
		visible := delayedBusy(started.Get)
		button = button.Label(func() string {
			if visible() {
				return working()
			}
			return label()
		}).Style(pressMotion, s.MinHeight(36), s.Padding(6, 10), s.Gap(6)).Children(func() {
			ui.Show(visible, func() { loadingIndicator(working, a.theme.Get().Text) }, func() { ui.Icon(actionIcon(icon)).Style(s.Width(16), s.Height(16)) })
			ui.Text(label)
		})
	} else {
		button = a.loadingButton(button, icon, label, working, started.Get)
	}
	return button.OnClick(func() {
		if !busy.Peek() {
			action()
			started.Set(busy.Peek())
		}
	})
}

func (a *App) loadingRows(zh, en string, rows int) {
	ui.Show(delayedBusy(func() bool { return true }), func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text(func() string { return a.t(zh, en) }).Style(muted, s.FontSize(13)).Role(ui.RoleStatus)
			for index := range rows {
				ui.Row().Style(s.Gap(12), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
					for _, weight := range []float32{3, 2, 1} {
						ui.Box().Style(s.Basis(0), s.Grow(weight), s.MinWidth(0), s.Height(12)).Draw(func(painter *ui.Painter, bounds ui.Rect) {
							opacity := float32(.12)
							if !painter.ReduceMotion() {
								opacity += .04 * float32(math.Sin(float64(painter.Now().UnixMilli()%1600)*math.Pi/800-float64(index)*.5))
								painter.AnimationFrame()
							}
							painter.Fill(bounds, a.theme.Peek().Text.Alpha(opacity), 4)
						})
					}
				})
			}
		})
	})
}
