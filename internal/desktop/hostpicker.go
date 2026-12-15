package desktop

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

const hostPickerThreshold = 8

func hostDropdown(selected *ui.Signal[string], labels []string, hostCount int) ui.Element {
	if hostCount > hostPickerThreshold {
		return ui.Combobox(selected, labels).Element
	}
	return ui.Select(selected, labels)
}

func (a *App) hostPicker(rows []localstate.Host, selected func() []int64, update func([]int64), disabled func() bool) {
	query := ui.NewSignal("")
	large := len(rows) > hostPickerThreshold
	if large {
		a.inventorySearch(query, func() string { return a.t("筛选目标主机", "Filter target hosts") })
	}
	selection := ui.NewMemo(func() *map[int64]bool {
		ids := selected()
		set := make(map[int64]bool, len(ids))
		for _, id := range ids {
			set[id] = true
		}
		return &set
	})
	apply := func(matches []localstate.Host, include bool) {
		if disabled() {
			return
		}
		changes := make(map[int64]bool, len(matches))
		for _, host := range matches {
			changes[host.ID] = true
		}
		current := *selection.Get()
		ids := make([]int64, 0, len(rows))
		for _, host := range rows {
			chosen := current[host.ID]
			if changes[host.ID] {
				chosen = include
			}
			if chosen {
				ids = append(ids, host.ID)
			}
		}
		update(ids)
	}
	ui.Dynamic(func() {
		terms := strings.Fields(strings.ToLower(query.Get()))
		matches := make([]localstate.Host, 0, len(rows))
		for _, host := range rows {
			if a.matchesHost(host, terms) {
				matches = append(matches, host)
			}
		}
		if large {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Text(func() string {
					if len(terms) == 0 {
						return fmt.Sprintf(a.t("已选 %d/%d 台", "%d/%d selected"), len(*selection.Get()), len(rows))
					}
					return fmt.Sprintf(a.t("匹配 %d 台 · 共选 %d/%d 台", "%d matches · %d/%d selected"), len(matches), len(*selection.Get()), len(rows))
				}).Style(muted, s.Grow(1), s.NoShrink(true))
				if len(matches) > 0 {
					ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
						selectLabel, clearLabel := a.t("选中匹配项", "Select matches"), a.t("取消匹配项", "Deselect matches")
						if len(terms) == 0 {
							selectLabel, clearLabel = a.t("全选", "Select all"), a.t("取消全选", "Deselect all")
						}
						ghost(func() string { return selectLabel }).Disabled(disabled).OnClick(func() { apply(matches, true) })
						ghost(func() string { return clearLabel }).Disabled(disabled).OnClick(func() { apply(matches, false) })
					})
				}
			})
		}
		if len(matches) == 0 {
			ui.Text(a.t("没有匹配的主机", "No matching hosts")).Style(muted)
			return
		}
		list := func() {
			ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
				for _, host := range matches {
					checked := ui.NewSignal(false)
					ui.Watch(func() bool { return (*selection.Get())[host.ID] }, func(value, _ bool) { checked.Set(value) })
					label := host.Name + " · " + host.NetworkAddress()
					if large {
						label = environmentHostLabel(host) + " · " + a.hostGroupLabel(host.Group)
					}
					ui.Checkbox(checked, label).Disabled(disabled).OnChange(func() { apply([]localstate.Host{host}, checked.Get()) })
				}
			})
		}
		if large {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(256)).Children(list)
		} else {
			list()
		}
	})
}
