package desktop

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"time"
)

func dashboardMetric(label, value, suffix, note string) {
	ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
		ui.Text(label).Style(s.FontSize(12))
		ui.Row().Style(s.Align(s.Baseline), s.Gap(4)).Children(func() {
			fontSize := float32(29)
			if note == "" {
				fontSize = 18
			}
			ui.Text(value).Style(s.FontWeight(s.Semibold), s.FontSize(fontSize))
			if suffix != "" {
				ui.Text(suffix).Style(muted, s.FontSize(15), s.FontWeight(s.Semibold))
			}
		})
		ui.Text(note).Style(muted, s.FontSize(12))
	})
}
func (a *App) watchHostSamples() *ui.Signal[*map[int64]localstate.HostSnapshot] {
	samples := ui.NewSignal(new(map[int64]localstate.HostSnapshot))
	ui.Effect(func() {
		entries := a.hosts.entries.Get()
		a.resourceScanGeneration.Get()
		if a.dataStatus.Get() != "ready" || a.store == nil {
			return
		}
		store := a.store
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for ctx.Err() == nil {
				snapshot := make(map[int64]localstate.HostSnapshot)
				for _, h := range entries {
					if ctx.Err() != nil {
						return
					}
					sample, err := store.HostSnapshot(ctx, h.ID, hostResourceSource(h))
					if err == nil {
						snapshot[h.ID] = sample
					}
				}
				mygo.RunOnMain(func() {
					if ctx.Err() == nil {
						samples.Set(&snapshot)
					}
				})
				select {
				case <-ticker.C:
				case <-ctx.Done():
					return
				}
			}
		}()
	})
	return samples
}

func (a *App) dashboardHosts() {
	samples := a.hostSnapshots
	ui.Dynamic(func() {
		entries := a.hosts.entries.Get()
		if a.dataStatus.Get() == "loading" {
			ui.Text(a.t("正在读取主机", "Loading hosts")).Style(muted)
			return
		}
		if a.dataStatus.Get() == "error" || a.hosts.loadFailed.Get() {
			ui.Text(a.t("无法读取主机列表", "Could not load hosts")).Style(muted)
			return
		}
		readings := *samples.Get()
		online := a.onlineHosts()
		ui.Row().Style(s.Padding(8, 0), s.Gap(16)).Children(func() {
			note := a.t("暂无主机", "No hosts yet")
			if len(entries) > 0 {
				note = a.t("检测结果", "Check result")
			}
			dashboardMetric(a.t("在线主机", "Online hosts"), fmt.Sprint(online), fmt.Sprintf("/ %d", len(entries)), note)
			ui.Box().Style(s.Width(1), s.AlignSelf(s.Stretch), s.Background(s.Palette.Border))
			count, covered := 0, 0
			for _, h := range entries {
				sample, ok := readings[h.ID]
				if ok && sample.RunningContainers != nil {
					count += *sample.RunningContainers
					covered++
				}
			}
			value, summary := a.t("尚未采样", "No sample"), ""
			if covered > 0 {
				value = fmt.Sprint(count)
				summary = fmt.Sprintf(a.t("采样 · %d/%d 台", "Sample · %d/%d hosts"), covered, len(entries))
			}
			dashboardMetric(a.t("运行容器", "Running containers"), value, "", summary)
		})
		if len(entries) == 0 {
			ui.Column().Style(s.Height(241), s.Justify(s.Center), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Icon(shellIcons["server"]).Style(muted, s.Width(36), s.Height(36), s.MarginBottom(12))
				ui.Text(a.t("添加你的第一台 VPS", "Add your first VPS")).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MarginBottom(20))
				ui.PrimaryButton(a.t("添加主机", "Add host")).Style(a.actionButtonStyle()).Disabled(a.releaseWorkInProgress).OnClick(func() { a.navigate(hosts); a.hosts.form.Set(newHostForm(localstate.Host{})) })
			})
		}
		for _, host := range entries {
			ui.ButtonBase().Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(6), s.Padding(10, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.Surface))).Label(host.Name).OnClick(func() { a.openHostDetail(host.ID) }).Children(func() {
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Text(host.Name).Style(s.Grow(1), s.FontWeight(s.Semibold))
					a.snapshotBadge(readings[host.ID])
				})
				sample := readings[host.ID]
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(host.NetworkAddress()).Style(muted, s.FontSize(12), s.Grow(1), s.MinWidth(0))
					count := "—"
					if sample.RunningContainers != nil {
						count = fmt.Sprintf(a.t("%d 容器", "%d containers"), *sample.RunningContainers)
					}
					ui.Text(count).Style(muted, s.FontSize(12), s.NoShrink(true))
				})
				label := "CPU —     " + a.t("内存", "Memory") + " —     " + a.t("磁盘", "Disk") + " —"
				if !sample.CollectedAt.IsZero() {
					label = fmt.Sprintf(a.t("CPU %.0f%%     内存 %.0f%%     磁盘 %.0f%%", "CPU %.0f%%     Memory %.0f%%     Disk %.0f%%"), sample.CPUPercent, sample.MemoryPercent, sample.RootDiskPercent)
					if time.Since(sample.CollectedAt) > max(time.Minute, 2*time.Duration(a.resourceInterval.Get())*time.Second) {
						label += " · " + a.t("采样", "Sample")
					}
				}
				ui.Text(label).Style(muted, s.FontSize(12))
			})
		}
	})
}
