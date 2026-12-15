package desktop

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) hostCollectionSettings() {
	ui.Dynamic(func() {
		if a.dataStatus.Get() == "loading" || a.store == nil {
			return
		}
		presets := []int{10, 30, 60, 300}
		options := []string{a.t("10 秒", "10 seconds"), a.t("30 秒", "30 seconds"),
			a.t("1 分钟", "1 minute"), a.t("5 分钟", "5 minutes"), a.t("自定义", "Custom")}
		configured := a.resourceInterval.Peek()
		choice := options[len(presets)]
		if i := slices.Index(presets, configured); i >= 0 {
			choice = options[i]
		}
		selected := ui.NewSignal(choice)
		custom := ui.NewSignal(strconv.Itoa(configured))
		busy := ui.NewSignal(false)
		message := ui.NewSignal("")
		save := func(seconds int) {
			if busy.Peek() {
				return
			}
			busy.Set(true)
			message.Set("")
			store := a.store
			go func() {
				ctx, done := context.WithTimeout(a.ctx, 5*time.Second)
				defer done()
				err := store.SetHostCollectionSeconds(ctx, seconds)
				mygo.RunOnMain(func() {
					busy.Set(false)
					if err != nil {
						a.notify(a.t("无法保存采集间隔，请重试。", "Could not save the collection interval. Try again."), false)
						previous := slices.Index(presets, a.resourceInterval.Peek())
						if selected.Peek() != options[len(presets)] {
							custom.Set(strconv.Itoa(a.resourceInterval.Peek()))
							if previous < 0 {
								previous = len(presets)
							}
							selected.Set(options[previous])
						}
						return
					}
					a.resourceInterval.Set(seconds)
					select {
					case <-a.resourceIntervalUpdates:
					default:
					}
					a.resourceIntervalUpdates <- seconds
					a.notify(a.t("主机数据采集间隔已更新。", "Host collection interval updated."), true)
				})
			}()
		}
		applyCustom := func() {
			seconds, err := strconv.Atoi(strings.TrimSpace(custom.Peek()))
			if err != nil || seconds < 10 || seconds > 3600 {
				message.Set(a.t("请输入 10–3600 秒的整数。", "Enter a whole number from 10 to 3600 seconds."))
				return
			}
			save(seconds)
		}
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.MinWidth(0), s.Gap(8), s.Padding(16, 0, 0),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			label := a.t("主机数据采集间隔", "Host collection interval")
			ui.Text(label)
			ui.Select(selected, options).Label(label).Style(s.Width(s.Fill), s.MaxWidth(340), s.Height(36)).Disabled(busy).OnChange(func() {
				message.Set("")
				if i := slices.Index(options, selected.Peek()); i >= 0 && i < len(presets) {
					custom.Set(strconv.Itoa(presets[i]))
					save(presets[i])
				}
			})
			ui.Text(a.t("按此间隔安排采集。主机较多或连接较慢时，实际采样间隔可能更长。",
				"Samples are scheduled at this interval. Large inventories and slow connections may delay readings.")).Style(muted, s.FontSize(12))
			ui.Show(func() bool { return selected.Get() == options[len(presets)] }, func() {
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.TextInput(custom).OnSubmit(applyCustom).Label(a.t("自定义间隔（秒）", "Custom interval (seconds)")).Disabled(busy)
					a.secondaryIcon("check", "应用", "Apply").Disabled(busy).OnClick(applyCustom)
				})
			})
			ui.Show(func() bool { return message.Get() != "" }, func() { ui.Text(message).Style(muted) })
		})
	})
}
