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

func dashboardMetric(icon, label, value, suffix string) {
	ui.Column().Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(7), s.TextColor(s.Hex("#d4d8e2"))).Children(func() {
			ui.Icon(shellIcons[icon]).Style(s.Width(16), s.Height(16), s.NoShrink(true))
			ui.Text(label).Style(s.FontSize(13), s.MinWidth(0))
		})
		ui.Row().Style(s.Align(s.Baseline), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Text(value).Style(s.TextColor(s.Hex("#fafbff")), s.FontWeight(s.Semibold), s.FontSize(30))
			if suffix != "" {
				ui.Text(suffix).Style(s.TextColor(s.Hex("#c1c6d0")), s.FontSize(13))
			}
		})
	})
}

func (a *App) watchHostSamples() *ui.Signal[*map[int64]localstate.HostSnapshot] {
	samples := ui.NewSignal(new(map[int64]localstate.HostSnapshot))
	ui.Effect(func() {
		entries := a.hosts.entries.Get()
		a.resourceScanGeneration.Get()
		if !a.dataReady() || a.store == nil {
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
			a.loadingRows("正在读取主机", "Loading hosts", 3)
			return
		}
		if a.dataStatus.Get() == "error" || a.hosts.loadFailed.Get() {
			ui.Text(a.t("无法读取主机列表", "Could not load hosts")).Style(muted)
			return
		}
		readings := *samples.Get()
		ui.Row().Style(s.Padding(18, 20), s.Gap(18), s.Background(s.Hex("#202229")), s.Radius(8)).Children(func() {
			dashboardMetric("server", a.t("在线主机", "Online hosts"), fmt.Sprint(a.onlineHosts()), fmt.Sprintf("/ %d", len(entries)))
			ui.Box().Style(s.Width(1), s.AlignSelf(s.Stretch), s.Background(s.Hex("#444751")))
			count, covered := 0, 0
			for _, h := range entries {
				sample, ok := readings[h.ID]
				if ok && snapshotOnline(sample) && sample.RunningContainers != nil {
					count += *sample.RunningContainers
					covered++
				}
			}
			value, summary := "—", a.t("尚未采样", "No sample")
			if covered > 0 {
				value = fmt.Sprint(count)
				summary = fmt.Sprintf(a.t("已采样 %d/%d 台", "%d/%d sampled"), covered, len(entries))
			}
			dashboardMetric("box", a.t("运行容器", "Running containers"), value, summary)
		})
		if len(entries) == 0 {
			ui.Column().Style(s.Height(241), s.Justify(s.Center), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Icon(shellIcons["server"]).Style(muted, s.Width(36), s.Height(36), s.MarginBottom(12))
				ui.Text(a.t("添加你的第一台 VPS", "Add your first VPS")).Style(s.FontSize(18), s.FontWeight(s.Semibold), s.MarginBottom(20))
				a.primaryIcon("plus", "添加主机", "Add host").Disabled(a.releaseWorkInProgress).OnClick(func() { a.navigate(hosts); a.hosts.form.Set(newHostForm(localstate.Host{})) })
			})
		}
		for _, host := range entries {
			a.dashboardHostRow(host, readings[host.ID])
		}
	})
}

func (a *App) dashboardHostRow(host localstate.Host, sample localstate.HostSnapshot) {
	ui.ButtonBase().Style(panel, s.Direction(s.Vertical), s.Align(s.Stretch), s.Hover(s.Background(s.Palette.Surface))).
		Label(host.Name).OnClick(func() { a.openHostDetail(host.ID) }).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(host.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(s.Semibold), s.FontSize(16)).TooltipTruncated()
			a.snapshotBadge(sample)
		})
		ui.Row().Style(s.Gap(8), s.MarginTop(-7), s.Align(s.Center)).Children(func() {
			ui.Text(host.NetworkAddress()).Style(muted, s.FontSize(12), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			count := "—"
			if snapshotOnline(sample) && sample.RunningContainers != nil {
				count = fmt.Sprintf(a.t("%d 容器", "%d containers"), *sample.RunningContainers)
			}
			ui.Text(count).Style(muted, s.FontSize(12), s.NoShrink(true))
		})
		available := snapshotOnline(sample) && sample.Status != "sample-failed" && !sample.CollectedAt.IsZero()
		blue, violet, _, orange := a.hostMetricColors()
		ui.Row().Style(s.Gap(16), s.Align(s.End)).Children(func() {
			dashboardUsage("CPU", sample.CPUPercent, available, blue)
			dashboardUsage(a.t("内存", "Memory"), sample.MemoryPercent, available, violet)
			dashboardUsage(a.t("磁盘", "Disk"), sample.RootDiskPercent, available, orange)
		})
		if !sample.CollectedAt.IsZero() && (!available || time.Since(sample.CollectedAt) > max(time.Minute, 2*time.Duration(a.resourceInterval.Get())*time.Second)) {
			ui.Text(a.t("采样于 ", "Sampled ")+sample.CollectedAt.Local().Format("01-02 15:04")).Style(muted, s.FontSize(12))
		}
	})
}

func dashboardUsage(name string, percent float64, available bool, color s.Color) {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(7)).Children(func() {
		value := "—"
		if available {
			value = fmt.Sprintf("%.0f%%", percent)
		}
		ui.Text(name+" "+value).Style(s.FontSize(13), s.FontWeight(s.Medium))
		ui.Box().Style(s.Height(5), s.Radius(3), s.Background(s.Palette.Border)).Children(func() {
			if available && percent > 0 {
				ui.Box().Style(s.Height(5), s.Radius(3), s.Width(s.Percent(min(100, float32(percent)))), s.Background(color))
			}
		})
	})
}
