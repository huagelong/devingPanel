package desktop

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo"
)

func TestThemeSourceForMode(t *testing.T) {
	cases := []struct {
		mode string
		want mygo.ThemeSource
	}{
		{mode: "light", want: mygo.ThemeLight},
		{mode: "dark", want: mygo.ThemeDark},
		{mode: "system", want: mygo.ThemeSystem},
		{mode: "", want: mygo.ThemeSystem},
		{mode: "unexpected", want: mygo.ThemeSystem},
	}
	for _, tc := range cases {
		if got := themeSourceForMode(tc.mode); got != tc.want {
			t.Errorf("themeSourceForMode(%q) = %q, want %q", tc.mode, got, tc.want)
		}
	}
}

func newMockThemeApp(osDark *bool, source *mygo.ThemeSource, calls *[]string) *App {
	app := New(context.Background())
	app.themeRuntime = themeRuntime{
		source: func() mygo.ThemeSource {
			return *source
		},
		setSource: func(next mygo.ThemeSource) {
			*source = next
			*calls = append(*calls, "set:"+string(next))
		},
		isDark: func() bool {
			*calls = append(*calls, "isDark")
			switch *source {
			case mygo.ThemeDark:
				return true
			case mygo.ThemeLight:
				return false
			default:
				return *osDark
			}
		},
	}
	return app
}

func TestUpdateThemeSyncsNativeSourceAndOrder(t *testing.T) {
	lightBg := desktopTheme(false).Background
	darkBg := desktopTheme(true).Background

	t.Run("system light to dark and back to system", func(t *testing.T) {
		osDark := false
		source := mygo.ThemeSystem
		var calls []string
		app := newMockThemeApp(&osDark, &source, &calls)

		app.themeMode.Set("dark")
		app.updateTheme()
		if source != mygo.ThemeDark {
			t.Fatalf("native source = %q, want %q", source, mygo.ThemeDark)
		}
		if got := app.theme.Get().Background; got != darkBg {
			t.Fatalf("theme background = %v, want dark %v", got, darkBg)
		}
		if !slices.Equal(calls, []string{"set:dark"}) {
			t.Fatalf("calls = %v, want [set:dark]", calls)
		}

		// 切回跟随系统时必须先恢复 ThemeSystem，再读取 isDark。
		calls = nil
		app.themeMode.Set("system")
		app.updateTheme()
		if source != mygo.ThemeSystem {
			t.Fatalf("native source = %q, want %q", source, mygo.ThemeSystem)
		}
		if got := app.theme.Get().Background; got != lightBg {
			t.Fatalf("theme background = %v, want light %v", got, lightBg)
		}
		if !slices.Equal(calls, []string{"set:system", "isDark"}) {
			t.Fatalf("calls = %v, want [set:system isDark]", calls)
		}
	})

	t.Run("system dark to light and back to system", func(t *testing.T) {
		osDark := true
		source := mygo.ThemeSystem
		var calls []string
		app := newMockThemeApp(&osDark, &source, &calls)

		app.themeMode.Set("light")
		app.updateTheme()
		if source != mygo.ThemeLight {
			t.Fatalf("native source = %q, want %q", source, mygo.ThemeLight)
		}
		if got := app.theme.Get().Background; got != lightBg {
			t.Fatalf("theme background = %v, want light %v", got, lightBg)
		}
		if !slices.Equal(calls, []string{"set:light"}) {
			t.Fatalf("calls = %v, want [set:light]", calls)
		}

		calls = nil
		app.themeMode.Set("system")
		app.updateTheme()
		if source != mygo.ThemeSystem {
			t.Fatalf("native source = %q, want %q", source, mygo.ThemeSystem)
		}
		if got := app.theme.Get().Background; got != darkBg {
			t.Fatalf("theme background = %v, want dark %v", got, darkBg)
		}
		if !slices.Equal(calls, []string{"set:system", "isDark"}) {
			t.Fatalf("calls = %v, want [set:system isDark]", calls)
		}
	})

	t.Run("repeated update skips redundant setSource", func(t *testing.T) {
		osDark := false
		source := mygo.ThemeDark
		var calls []string
		app := newMockThemeApp(&osDark, &source, &calls)

		app.themeMode.Set("dark")
		app.updateTheme()
		if len(calls) != 0 {
			t.Fatalf("calls = %v, want none when source already matches", calls)
		}
	})

	t.Run("system theme flip updates only in system mode", func(t *testing.T) {
		osDark := false
		source := mygo.ThemeSystem
		var calls []string
		app := newMockThemeApp(&osDark, &source, &calls)

		app.themeMode.Set("system")
		app.updateTheme()
		if got := app.theme.Get().Background; got != lightBg {
			t.Fatalf("initial background = %v, want light %v", got, lightBg)
		}

		calls = nil
		osDark = true
		app.updateTheme()
		if got := app.theme.Get().Background; got != darkBg {
			t.Fatalf("flipped background = %v, want dark %v", got, darkBg)
		}
		if !slices.Equal(calls, []string{"isDark"}) {
			t.Fatalf("calls = %v, want [isDark] without redundant setSource", calls)
		}

		app.themeMode.Set("dark")
		app.updateTheme()
		calls = nil
		osDark = false
		app.updateTheme()
		if got := app.theme.Get().Background; got != darkBg {
			t.Fatalf("fixed dark background = %v, want dark %v", got, darkBg)
		}
		if len(calls) != 0 {
			t.Fatalf("calls = %v, want none in fixed dark mode", calls)
		}
	})
}

func TestUpdateThemeWithoutWindowSkipsNativeSetSource(t *testing.T) {
	lightBg := desktopTheme(false).Background
	darkBg := desktopTheme(true).Background

	app := New(context.Background())
	app.themeMode.Set("dark")
	app.updateTheme()
	if got := app.theme.Get().Background; got != darkBg {
		t.Fatalf("theme background = %v, want dark %v", got, darkBg)
	}

	app.themeMode.Set("light")
	app.updateTheme()
	if got := app.theme.Get().Background; got != lightBg {
		t.Fatalf("theme background = %v, want light %v", got, lightBg)
	}
}
