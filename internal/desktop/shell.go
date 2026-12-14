package desktop

import (
	"fmt"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"path/filepath"
	"strconv"
)

func svg(paths string) *ui.SVG {
	icon, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="black" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
	if err != nil {
		panic(err)
	}
	return icon
}

var shellIcons = map[string]*ui.SVG{
	"check":     svg(`<path d="M5 12l4 4L19 6"/>`),
	"monitor":   svg(`<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M12 17v4M8 21h8"/>`),
	"close":     svg(`<path d="M6 6l12 12M18 6L6 18"/>`),
	"plus":      svg(`<path d="M12 5v14M5 12h14"/>`),
	"edit":      svg(`<path d="M15 5l4 4M4 20l5-1L21 7l-4-4L5 15Z"/>`),
	"eye":       svg(`<path d="M2 12q10-16 20 0q-10 16-20 0Z"/><circle cx="12" cy="12" r="3"/>`),
	"brand":     svg(`<rect x="2" y="4" width="8" height="16" rx="1.5"/><path d="M4 8h4M4 11h4M4 14h3M12 12h3"/><rect x="17" y="3" width="5" height="18" rx="1.5"/><path d="M18 7h3"/>`),
	"grid":      svg(`<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/>`),
	"server":    svg(`<rect x="3" y="3" width="18" height="7" rx="2"/><rect x="3" y="14" width="18" height="7" rx="2"/><path d="M7 6.5h.01M7 17.5h.01M11 6.5h6M11 17.5h6"/>`),
	"folder":    svg(`<path d="M3 7V5a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z"/>`),
	"rocket":    svg(`<path d="M12 16 8 12c2-6 7-9 13-9 0 6-3 11-9 13ZM8 12H3l4-6h5M12 16v5l6-4v-5M5 16l-2 5 5-2"/><circle cx="16" cy="8" r="1.5"/>`),
	"box":       svg(`<path d="m12 3 9 5v9l-9 5-9-5V8l9-5ZM3 8l9 5 9-5M12 13v9M7.5 5.5l9 5"/>`),
	"settings":  svg(`<path d="m9 3-1 3-3 1-2 3 2 2-1 3 2 3 3-1 2 3h3l1-3 3-1 2-3-2-2 1-3-2-3-3 1-2-3H9Z"/><circle cx="11.5" cy="11.5" r="3"/>`),
	"panelLeft": svg(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/>`),
	"search":    svg(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`),
	"sun":       svg(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1 1M18 18l1 1M5 19l1-1M18 6l1-1"/>`),
	"moon":      svg(`<path d="M20.9 13A9 9 0 0 1 11 3.1 9 9 0 1 0 20.9 13Z"/>`),
	"menu":      svg(`<path d="M4 6h16M4 12h16M4 18h16"/>`),
	"more":      svg(`<circle cx="4" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="20" cy="12" r="1"/>`), "refresh": svg(`<path d="M20 11a8 8 0 0 0-14-5L3 9M3 3v6h6M4 13a8 8 0 0 0 14 5l3-3M15 15h6v6"/>`),
	"alert": svg(`<path d="m12 3 10 18H2L12 3ZM12 9v5M12 17h.01"/>`),
	"lock":  svg(`<rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 1 1 8 0v3M12 14v3"/>`),
}
var pageIcons = [...]string{"grid", "server", "folder", "rocket", "box", "settings"}
var ghostStyle = s.Of(pressMotion, s.Height(32), s.Padding(0, 8), s.Gap(8), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover)), s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus)))

func (a *App) linkColor() s.Color {
	if a.theme.Get().Background == s.Hex("#09090b") {
		return s.Hex("#93c5fd")
	}
	return s.Hex("#1d4ed8")
}

func ghost(label func() string) ui.Element {
	return ui.ButtonBase().Style(ghostStyle).Label(label).Children(func() { ui.Text(label) })
}

func sheetBackdrop(backdrop ui.Element) {
	bar := ui.Current().TitleBar()
	backdrop.Style(s.Align(s.End), s.Justify(s.Start), s.Background(s.RGBA(0, 0, 0, 0.35)),
		s.Dynamic(func() s.Attr { return s.Padding(bar.Get().Height, 0, 0, 0) }))
}

func (a *App) actionButtonStyle() s.Attr {
	return s.Of(pressMotion, s.Height(func() float32 {
		if a.compact.Get() {
			return 44
		}
		return 36
	}))
}

func segmentedChoice(selected func() string, busy *ui.Signal[bool], choices [][2]string, pick func(string)) {
	ui.Row().Style(s.Padding(4), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
		for _, option := range choices {
			active := func() bool { return selected() == option[0] }
			ghost(func() string { return option[1] }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(0, 3), s.Dynamic(func() s.Attr {
				if active() {
					return s.Background(s.Palette.Background)
				}
				return s.Background(s.Palette.Surface)
			})).Disabled(busy).OnClick(func() {
				if !active() {
					pick(option[0])
				}
			})
		}
	})
}

func underlineTab(label func() string, active func() bool, click func()) {
	ui.ButtonBase().Label(label).Style(ghostStyle, s.Height(36), s.Radius(0)).OnClick(click).Children(func() {
		ui.Text(label)
		tabIndicator(active)
	})
}
func iconControl(icon func() *ui.SVG, label func() string, click func()) ui.Element {
	return ui.ButtonBase().Style(ghostStyle, s.Width(32)).Label(label).OnClick(click).Children(func() { ui.Icon(icon).Style(s.Width(16), s.Height(16)) })
}
func (a *App) shellToolbar() func() {
	pal := command.NewState()
	open := func() {
		if a.dockerReady() {
			a.menuOpen.Set(false)
			pal.Open.Set(true)
		}
	}
	ui.Shortcut(ui.Cmd, ui.KeyK, open)
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		insets := bar.Get()
		return s.Of(s.Height(max(44, insets.Height)), s.Padding(0, 12+insets.Right, 0, 16+insets.Left))
	}), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		iconControl(func() *ui.SVG {
			if a.compact.Get() {
				return shellIcons["menu"]
			}
			return shellIcons["panelLeft"]
		}, func() string { return a.t("切换侧栏", "Toggle sidebar") }, func() {
			if a.compact.Get() {
				a.menuOpen.Set(!a.menuOpen.Get())
			} else {
				a.collapsed.Set(!a.collapsed.Get())
			}
		})
		ui.Row().Style(s.Width(26), s.Height(26), s.Radius(6), s.Background(s.Palette.Text), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			ui.Icon(shellIcons["brand"]).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.Background))
		})
		ui.Show(func() bool { return !a.compact.Get() || bar.Get().Right == 0 }, func() { ui.Text("devingPanel").Style(s.FontWeight(s.Bold)) })
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return !a.compact.Get() }, func() {
			ui.ButtonBase().Style(ghostStyle).Label(func() string { return a.t("快速跳转", "Quick jump") }).Disabled(a.dockerNavigationDisabled).OnClick(open).Children(func() {
				ui.Icon(shellIcons["search"])
				ui.Text(func() string { return a.t("快速跳转…", "Quick jump…") }).Style(muted)
				ui.Text(ui.ShortcutText(ui.Cmd, ui.KeyK)).Style(s.Background(s.Palette.Surface), s.FontSize(11), s.Padding(2, 4))
			})
		})
		ui.ButtonBase().Style(ghostStyle).Label(a.dockerLabel).OnClick(func() { a.navigate(settings); a.settingsSection.Set(settingsEnvironment) }).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(func() s.Color {
				if a.docker.Get().checking {
					return s.Palette.Warning
				}
				if a.dockerReady() {
					return s.Palette.Success
				}
				return s.Palette.Danger
			}))
			ui.Show(func() bool { return !a.compact.Get() }, func() { ui.Text(func() string { return a.t("本地 ", "Local ") + a.dockerLabel() }) })
		})
		ui.Show(func() bool { return a.screenLock.config.Get().Minutes > 0 }, func() {
			iconControl(func() *ui.SVG { return shellIcons["lock"] }, func() string { return a.t("立即锁屏", "Lock now") }, a.lockScreen)
		})
		iconControl(func() *ui.SVG {
			if a.theme.Get().Background == desktopTheme(true).Background {
				return shellIcons["sun"]
			}
			return shellIcons["moon"]
		}, a.themeToggleLabel, a.toggleTheme).Disabled(a.settingsLocked)
		ui.Show(a.releaseRunning, func() {
			ui.Box().Role(ui.RoleProgress).Label(a.releaseRunningLabel).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(2)).Draw(func(painter *ui.Painter, bounds ui.Rect) {
				phase := float32(0.5)
				if !painter.ReduceMotion() {
					phase = float32(painter.Now().UnixMilli()%1600) / 1600
					painter.AnimationFrame()
				}
				segment := bounds
				segment.W = bounds.W / 5
				segment.X += (bounds.W+segment.W)*phase - segment.W
				painter.Clip(bounds, 0, func() { painter.Fill(segment, a.linkColor(), 0) })
			})
		})
	})
	ui.DynamicOn(a.english.Get, func(_ bool) {
		pal.Placeholder = a.t("搜索页面、主机或项目…", "Search pages, hosts or projects…")
		pal.Label = a.t("快速跳转", "Quick jump")
		pal.EmptyText = a.t("没有匹配项", "No matches")
		command.Palette(pal, func() []command.Item {
			var items []command.Item
			for i, n := range pageNames {
				items = append(items, command.Item{ID: pageIcons[i], Title: a.t(n[0], n[1]), Keywords: n[0] + " " + n[1], Disabled: a.dockerNavigationDisabled()})
			}
			for _, host := range a.hosts.entries.Get() {
				items = append(items, command.Item{ID: "host/" + strconv.FormatInt(host.ID, 10), Title: host.Name, Detail: host.NetworkAddress(), Keywords: host.Group})
			}
			for _, project := range a.projects.entries.Get() {
				name := project.name
				if name == "" {
					name = filepath.Base(project.Directory)
				}
				editor := a.projects.editor.Get()
				items = append(items, command.Item{ID: "project/" + strconv.FormatInt(project.ID, 10), Title: name, Detail: project.Directory, Disabled: a.projects.busy.Get() || editor != nil && editor.record.ID != project.ID && editor.dirty()})
			}

			return items
		}, func(id string) {
			for _, h := range a.hosts.entries.Get() {
				if id == "host/"+strconv.FormatInt(h.ID, 10) {
					a.openHostDetail(h.ID)
					return
				}
			}
			for _, p := range a.projects.entries.Get() {
				if id == "project/"+strconv.FormatInt(p.ID, 10) {
					a.navigate(projects)
					if editor := a.projects.editor.Get(); editor == nil || editor.record.ID != p.ID {
						a.openProject(p.Project)
					}
					return
				}
			}
			for i, key := range pageIcons {
				if key == id {
					a.navigate(page(i))
					return
				}
			}
		})
	})
	return open
}
func (a *App) navigation(compact bool, openQuickJump func()) {
	narrow := func() bool { return !compact && a.collapsed.Get() }
	width := s.Width(func() float32 {
		if narrow() {
			return 60
		}
		return 224
	})
	if compact {
		width = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	}
	ui.Column().Style(width, sidebarMotion, s.Overflow(s.Clip), s.Background(a.shellSurface), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border), s.Padding(20, 12), s.Gap(4)).Children(func() {
		for i, n := range pageNames {
			dest := page(i)
			label := func() string { return a.t(n[0], n[1]) }
			if dest == settings {
				if compact {
					label := func() string { return a.t("快速跳转", "Quick jump") }
					ui.ButtonBase().Label(label).Style(ghostStyle, s.Justify(s.Start), s.Padding(0, 9), s.Height(44)).
						Disabled(a.dockerNavigationDisabled).OnClick(openQuickJump).Children(func() {
						ui.Icon(shellIcons["search"]).Style(s.Width(16), s.Height(16))
						ui.Text(label)
					})
				}
				ui.Box().Style(s.Grow(1))
			}
			ui.ButtonBase().Label(label).Disabled(a.dockerNavigationDisabled).Style(ghostStyle, s.Height(36), s.Justify(s.Start), s.Padding(0, 9), s.Overflow(s.Clip), s.Background(func() s.Color {
				if a.page.Get() == dest {
					return s.Palette.SurfaceHover
				}
				return s.Color{}
			})).OnClick(func() { a.navigate(dest) }).Children(func() {
				ui.Icon(shellIcons[pageIcons[i]]).Style(s.Width(16), s.Height(16), s.NoShrink(true))
				ui.Show(func() bool { return !narrow() }, func() { ui.Text(label).Style(s.SingleLine(true), reveal(150, s.X(-4))) })
			})
		}
	})
}
func (a *App) onlineHosts() int {
	online := 0
	snapshots := *a.hostSnapshots.Get()
	for _, host := range a.hosts.entries.Get() {
		if snapshotOnline(snapshots[host.ID]) {
			online++
		}
	}
	return online
}
func (a *App) releaseRunningLabel() string {
	return a.t("发布进行中", "Release in progress")
}

func (a *App) shellFooter() {
	ui.Row().Style(s.Height(44), s.Padding(0, 16), s.Gap(12), s.Align(s.Center), s.Background(a.shellSurface), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text(func() string {
			return fmt.Sprintf(a.t("在线主机 %d/%d", "Online hosts %d/%d"), a.onlineHosts(), len(a.hosts.entries.Get()))
		}).Style(muted, s.FontSize(12))
		ui.Show(a.releaseRunning, func() { ui.Text(a.releaseRunningLabel).Style(muted) })
		ui.Box().Style(s.Grow(1))
		if version := mygo.App.Version(); version != "" {
			ui.Text("v"+version).Style(muted, s.FontSize(12))
		}
	})
}

func (a *App) shellSurface() s.Color {
	theme := a.theme.Get()
	return theme.Background.Mix(theme.Text, 0.022)
}
