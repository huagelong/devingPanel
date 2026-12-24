package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var actionIcons = map[string]*ui.SVG{
	"dock":         svg(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 15h18M12 6v6m-3-3 3 3 3-3"/>`),
	"eyeOff":       svg(`<path d="m3 3 18 18M9 5q7-2 13 7l-3 4M5 7l-3 5q6 9 15 6m-8-8a3 3 0 0 0 4 4"/>`),
	"saveAll":      svg(`<path d="M3 8v11a2 2 0 0 0 2 2h11M8 3h9l4 4v10H7V3ZM11 3v5h6V3m-6 14v-5h6v5"/>`),
	"save":         svg(`<path d="M5 3h11l5 5v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2ZM8 3v6h8V3M7 21v-8h10v8"/>`),
	"terminal":     svg(`<rect x="2" y="4" width="20" height="16" rx="2"/><path d="m6 9 3 3-3 3m6 0h5"/>`),
	"test":         svg(`<path d="M2 12h5l3-8 4 16 3-8h5"/>`),
	"folderImport": svg(`<path d="M3 7V5a2 2 0 0 1 2-2h5l2 3h7a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7ZM12 10v7m-3-3 3 3 3-3"/>`),
	"import":       svg(`<path d="M6 2h8l6 6v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2ZM14 2v6h6M12 11v7m-3-3 3 3 3-3"/>`),
	"export":       svg(`<path d="M6 2h8l6 6v12a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2ZM14 2v6h6M12 18v-7m-3 3 3-3 3 3"/>`),
	"download":     svg(`<path d="M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5"/>`),
	"backup":       svg(`<path d="M6 18a5 5 0 0 1-1-9 7 7 0 0 1 13-1 5 5 0 0 1 0 10M12 21V10m-4 4 4-4 4 4"/>`),
	"copy":         svg(`<rect x="8" y="8" width="13" height="13" rx="2"/><path d="M15 5V3H3v12h2"/>`),
	"key":          svg(`<circle cx="16" cy="8" r="5"/><path d="M12 11 3 20v1h5v-3h3v-3l3-3M17 7h.1"/>`),
	"unlock":       svg(`<rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8-1m-4 8v3"/>`),
	"verify":       svg(`<path d="M12 2 3 6v6q0 6 9 10 9-4 9-10V6ZM8 12l3 3 5-6"/>`),
	"history":      svg(`<path d="M3 4v6h6M3 10a9 9 0 1 1 2 8M12 7v5l3 2"/>`),
	"undo":         svg(`<path d="m9 4-6 6 6 6M3 10h11a7 7 0 0 1 7 7v3"/>`),
	"next":         svg(`<path d="M4 12h16M13 5l7 7-7 7"/>`),
	"back":         svg(`<path d="M20 12H4m7-7-7 7 7 7"/>`),
	"skip":         svg(`<path d="M5 4v16l12-8ZM20 4v16"/>`),
	"start":        svg(`<path d="M6 4v16l14-8Z"/>`),
	"stop":         svg(`<rect x="5" y="5" width="14" height="14" rx="2"/>`),
	"bottom":       svg(`<path d="M12 3v13m-5-5 5 5 5-5M5 21h14"/>`),
	"popout":       svg(`<path d="M13 3h8v8m0-8L10 14M9 5H4v15h15v-5"/>`),
	"logs":         svg(`<path d="M5 3h10l4 4v14H5ZM9 8h2m-2 4h6m-6 4h6"/>`),
	"info":         svg(`<circle cx="12" cy="12" r="9"/><path d="M12 11v6m0-10v.5"/>`),
	"layers":       svg(`<path d="m12 3 10 5-10 5L2 8ZM2 12l10 5 10-5M2 16l10 5 10-5"/>`),
	"clean":        svg(`<path d="M20 3 10 13m-3-2 6 6-3 4H2l1-5ZM5 21l3-4m7 4h6"/>`),
	"filterOff":    svg(`<path d="M3 4h18l-8 9v6l-3 2v-8ZM17 16l5 5m0-5-5 5"/>`),
	"all":          svg(`<rect x="3" y="3" width="18" height="18" rx="3"/><path d="m7 12 3 3 7-7"/>`),
	"adjust":       svg(`<path d="M3 7h4m6 0h8M3 17h8m6 0h4"/><circle cx="10" cy="7" r="3"/><circle cx="14" cy="17" r="3"/>`),
	"delete":       projectRemove,
}

func actionIcon(name string) *ui.SVG {
	if icon := actionIcons[name]; icon != nil {
		return icon
	}
	return shellIcons[name]
}

func (a *App) iconFrame(button ui.Element, label func() string) ui.Element {
	return button.Label(label).Tooltip(label).Style(pressMotion, s.Padding(0), s.MinWidth(0), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
		size := float32(36)
		if a.compact.Get() {
			size = 44
		}
		return s.Of(s.Width(size), s.Height(size))
	}))
}

func (a *App) iconAction(button ui.Element, icon string, label func() string) ui.Element {
	return a.iconFrame(button, label).Children(func() {
		ui.Icon(actionIcon(icon)).Style(s.Width(18), s.Height(18))
	})
}

func (a *App) namedAction(button ui.Element, icon string, label func() string) ui.Element {
	return button.Label(label).Style(pressMotion, s.Padding(6, 10), s.Gap(6), s.MaxWidth(s.Fill), s.Dynamic(func() s.Attr {
		if a.compact.Get() {
			return s.MinHeight(44)
		}
		return s.MinHeight(36)
	})).Children(func() {
		ui.Icon(actionIcon(icon)).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		ui.Text(label).Style(s.MinWidth(0))
	})
}

func (a *App) toggleIcon(button ui.Element, initial, alternate string, active func() bool, label func() string) ui.Element {
	return a.iconFrame(button, label).Children(func() {
		ui.Icon(func() *ui.SVG {
			if active() {
				return actionIcon(alternate)
			}
			return actionIcon(initial)
		}).Style(s.Width(18), s.Height(18))
	})
}

func (a *App) primaryIcon(icon, zh, en string) ui.Element {
	return a.iconAction(ui.PrimaryButton(""), icon, func() string { return a.t(zh, en) })
}

func (a *App) secondaryIcon(icon, zh, en string) ui.Element {
	return a.iconAction(ui.Button(""), icon, func() string { return a.t(zh, en) })
}

func (a *App) toolIcon(icon, zh, en string) ui.Element {
	return a.iconAction(ui.ButtonBase().Style(ghostStyle), icon, func() string { return a.t(zh, en) })
}
