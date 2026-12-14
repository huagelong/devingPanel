package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) darkAppearance() bool {
	switch a.themeMode.Get() {
	case "dark":
		return true
	case "light":
		return false
	default:
		return mygo.Theme.IsDark()
	}
}

func (a *App) updateTheme() {
	a.theme.Set(desktopTheme(a.darkAppearance()))
}

func (a *App) animatedTheme() func() *ui.Theme {
	light, dark := desktopTheme(false), desktopTheme(true)
	progress := ui.AnimateTo(func() float32 {
		if a.theme.Get().Dark {
			return 1
		}
		return 0
	}, easeOut(180))
	return func() *ui.Theme {
		amount := progress.Get()
		target := a.theme.Get()
		if progress.Settled() {
			return target
		}
		frame := *target
		frame.Background = light.Background.Mix(dark.Background, amount)
		frame.Surface = light.Surface.Mix(dark.Surface, amount)
		frame.SurfaceHover = light.SurfaceHover.Mix(dark.SurfaceHover, amount)
		frame.Border = light.Border.Mix(dark.Border, amount)
		frame.Text = light.Text.Mix(dark.Text, amount)
		frame.TextMuted = light.TextMuted.Mix(dark.TextMuted, amount)
		frame.Accent, frame.AccentText = frame.Text, frame.Background
		return &frame
	}
}

func (a *App) themeToggleLabel() string {
	if a.theme.Get().Background == desktopTheme(true).Background {
		return a.t("切换至浅色", "Switch to light")
	}
	return a.t("切换至深色", "Switch to dark")
}

func (a *App) toggleTheme() {
	if a.darkAppearance() {
		a.setThemeMode("light")
	} else {
		a.setThemeMode("dark")
	}
}

func (a *App) setThemeMode(mode string) {
	if a.settingsLocked() {
		return
	}
	a.saving.Set(true)
	store := a.store
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		err := store.SetThemeMode(ctx, mode)
		mygo.RunOnMain(func() {
			a.saving.Set(false)
			if err != nil {
				a.dataStatus.Set("save-error")
				return
			}
			a.themeMode.Set(mode)
			a.updateTheme()
			a.dataStatus.Set("ready")
		})
	}()
}

// 颜色与 Web 原型的 zinc 主题对应。系统主题切换时重新选用这组值。
func desktopTheme(dark bool) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
		t.Background = s.Hex("#09090b")
		t.AccentHover = s.Hex("#e4e4e7")
		t.AccentPressed = s.Hex("#d4d4d8")
		t.Focus = s.Hex("#d4d4d8")
		t.Selection = s.RGBA(250, 250, 250, 0.25)
	} else {
		t.TextMuted = s.Hex("#6b6b75")
		t.Border = s.Hex("#e4e4e7")
		t.AccentHover = s.Hex("#27272a")
		t.AccentPressed = s.Hex("#3f3f46")
		t.Focus = s.Hex("#52525b")
		t.Selection = s.RGBA(24, 24, 27, 0.18)
	}
	t.Accent = t.Text
	t.AccentText = t.Background
	t.InactiveAccent = s.Color{}
	t.FontSize = 14
	return t
}
