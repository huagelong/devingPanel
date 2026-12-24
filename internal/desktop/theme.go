package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type themeRuntime struct {
	source    func() mygo.ThemeSource
	setSource func(mygo.ThemeSource)
	isDark    func() bool
}

func themeSourceForMode(mode string) mygo.ThemeSource {
	switch mode {
	case "dark":
		return mygo.ThemeDark
	case "light":
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

func (a *App) nativeThemeSource() mygo.ThemeSource {
	if a.themeRuntime.source != nil {
		return a.themeRuntime.source()
	}
	return mygo.Theme.Source()
}

func (a *App) syncNativeTheme() {
	target := themeSourceForMode(a.themeMode.Get())
	if a.themeRuntime.setSource != nil {
		if a.nativeThemeSource() != target {
			a.themeRuntime.setSource(target)
		}
		return
	}
	if a.window == nil || a.nativeThemeSource() == target {
		return
	}
	mygo.Theme.SetSource(target)
}

func (a *App) darkAppearance() bool {
	switch a.themeMode.Get() {
	case "dark":
		return true
	case "light":
		return false
	default:
		if a.themeRuntime.isDark != nil {
			return a.themeRuntime.isDark()
		}
		return mygo.Theme.IsDark()
	}
}

func (a *App) updateTheme() {
	// 先同步原生窗口主题来源，再计算界面明暗，避免从深/浅色切回跟随系统时读到旧覆盖值。
	a.syncNativeTheme()
	a.theme.Set(desktopTheme(a.darkAppearance()))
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
				a.notify(a.t("无法保存外观设置，请重试。", "Could not save appearance settings. Try again."), false)
				return
			}
			a.themeMode.Set(mode)
			a.updateTheme()
			a.dataStatus.Set("ready")
		})
	}()
}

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
