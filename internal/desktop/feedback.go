package desktop

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type operationNotice struct {
	text string
	tone string
}

func resultTone(success bool) string {
	if success {
		return "success"
	}
	return "danger"
}

func (a *App) notify(text string, success bool) {
	a.notifyResult(text, resultTone(success))
}

func (a *App) notifyResult(text, tone string) {
	if text == "" || a.screenLock.locked.Peek() {
		return
	}
	if a.page.Peek() == projects {
		a.projects.message.Set(projectNoMessage)
	}
	a.feedback.Set(&operationNotice{text: text, tone: tone})
}

func (a *App) operationFeedback() {
	a.watchProjectFeedback()
	clearNotice := func() { a.feedback.Set(nil) }
	ui.Watch(a.page.Get, func(_, previous page) {
		clearNotice()
		if previous == projects {
			a.projects.message.Set(projectNoMessage)
		}
	})
	ui.Watch(a.settingsSection.Get, func(_, _ int) { clearNotice() })
	ui.Watch(a.containerImages.Get, func(_, _ bool) { clearNotice() })
	showReleaseIssue := func(issue, _ string) {
		switch issue {
		case "", "canceling", "canceled-check", "bindings-changed", "host-changed":
			return
		}
		a.notify(a.releaseError(issue), false)
	}
	ui.Watch(a.release.message.Get, showReleaseIssue)
	ui.Watch(a.release.rollbackMessage.Get, showReleaseIssue)
	ui.Watch(a.projects.message.Get, func(next, _ projectMessage) {
		if next != projectNoMessage {
			clearNotice()
		}
	})
	ui.DynamicOn(a.feedback.Get, func(notice *operationNotice) {
		if notice == nil {
			return
		}
		dismiss := func() {
			if a.feedback.Peek() == notice {
				clearNotice()
			}
		}
		if notice.tone == "success" {
			ui.OnCleanup(ui.Current().After(4*time.Second, dismiss))
		}
		a.operationResult(func() string { return notice.text }, notice.tone, dismiss)
	})
}

func (a *App) operationResult(text func() string, tone string, dismiss func()) {
	icon := "alert"
	if tone == "success" {
		icon = "check"
	}
	color := func() s.Color { return a.historyResultColor(tone) }
	foreground := s.TextColor(func() s.Color { return a.theme.Get().Text })
	ui.Overlay(func() {
		ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(16), s.Right(16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Row().Style(toastMotion, s.MaxWidth(520), s.Align(s.Center), s.Gap(12), s.Padding(12, 12, 12, 20),
				s.Radius(8), s.BorderWidth(1), s.BorderColor(func() s.Color { return color().Alpha(0.55) }),
				s.Background(func() s.Color { return a.theme.Get().Background.Mix(color(), 0.1) }),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 24, Color: s.RGBA(0, 0, 0, 0.18)})).Role(ui.RoleStatus).Children(func() {
				ui.Icon(shellIcons[icon]).Style(s.Width(22), s.Height(22), s.NoShrink(true), s.TextColor(color))
				ui.Text(text).Style(foreground, s.MinWidth(0), s.Shrink(1), s.FontSize(16), s.FontWeight(s.Semibold), s.BreakAll(true))
				a.toolIcon("close", "关闭提示", "Dismiss message").Style(foreground, s.NoShrink(true)).OnClick(dismiss)
			})
		})
	})
}
