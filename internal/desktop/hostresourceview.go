package desktop

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) hostResourceReadings(host localstate.Host) {
	store := a.store
	if store == nil {
		return
	}
	type snapshot struct {
		sample           localstate.HostResourceSample
		available, stale bool
		points           []localstate.HostResourcePoint
		failed           bool
		until            time.Time
	}
	readings := ui.NewSignal[*snapshot](nil)
	ui.Effect(func() {
		a.resourceScanGeneration.Get()
		interval := time.Duration(a.resourceInterval.Get()) * time.Second
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			source := hostResourceSource(host)
			for ctx.Err() == nil {
				request, done := context.WithTimeout(ctx, 5*time.Second)
				sample, found, err := store.HostResourceSample(request, host.ID, source)
				until := time.Now()
				points, historyErr := store.HostResourceHistory(request, host.ID, source, until.Add(-trendDuration), until)
				done()
				current := snapshot{sample: sample, available: found, stale: until.Sub(sample.CollectedAt) > max(time.Minute, 2*interval), points: points, until: until, failed: err != nil || historyErr != nil}
				mygo.RunOnMain(func() {
					if ctx.Err() == nil {
						readings.Set(&current)
					}
				})
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})
	ui.Show(func() bool {
		if a.hostSnapshots != nil {
			current := (*a.hostSnapshots.Get())[host.ID]
			if current.Status != "" && (!snapshotOnline(current) || current.Status == "sample-failed") {
				return false
			}
		}
		return readings.Get() != nil && readings.Get().available
	}, func() {
		a.hostMetricStrip(func() localstate.HostResourceSample { return readings.Get().sample })
	})
	ui.DynamicOn(readings.Get, func(current *snapshot) {
		if current == nil {
			a.loadingRows("正在读取资源采样", "Reading resource samples", 5)
			return
		}
		if current.failed {
			a.notice("无法读取监控记录，请刷新。", "Could not load monitoring history. Refresh to retry.")
			return
		}
		if current.available && current.stale {
			ui.Text(func() string {
				label := a.t("有效采样", "Valid sample")
				return label + " · " + current.sample.CollectedAt.Local().Format(time.DateTime)
			}).Style(muted)
		}
		a.hostTrends(current.points, current.until)
	})
	refresh := ui.NewSignal(0)
	inventory := a.watchContainerInventory(func() localstate.Host { refresh.Get(); return host }, nil)
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return a.t("运行的容器", "Running containers") }).Style(section, s.Grow(1))
		a.refreshControl(func() string { return a.t("刷新容器", "Refresh containers") }, func() { refresh.Set(refresh.Get() + 1) }, func() bool { return inventory.Get() == nil || inventory.Get().updating() })
	})
	ui.DynamicOn(inventory.Get, func(result *containerInventory) {
		a.renderContainerInventory(result, func() { a.containerInventoryRows(result, false, host, true) })
	})
}

func (a *App) hostMetricStrip(read func() localstate.HostResourceSample) {
	meters := []func() float64{
		progressRatio(func() float32 { return min(100, float32(read().CPUPercent)) }),
		progressRatio(func() float32 { return min(100, float32(read().MemoryPercent)) }),
		progressRatio(func() float32 { return min(100, float32(read().RootDiskPercent)) }),
	}
	ui.Dynamic(func() {
		sample := read()
		type metric struct {
			label, value string
			percent      float64
		}
		memory := fmt.Sprintf("%.1f%%", sample.MemoryPercent)
		if sample.MemoryTotalKiB > 0 {
			memory = fmt.Sprintf("%.1f / %.1f GiB", sample.MemoryUsedKiB/(1024*1024), sample.MemoryTotalKiB/(1024*1024))
		}
		metrics := []metric{
			{"CPU", fmt.Sprintf("%.1f%%", sample.CPUPercent), sample.CPUPercent},
			{a.t("内存", "Memory"), memory, sample.MemoryPercent},
			{a.t("磁盘", "Disk"), fmt.Sprintf("%.0f%%", sample.RootDiskPercent), sample.RootDiskPercent},
		}
		columns := 3
		if a.compact.Get() {
			columns = 1
		}
		ui.Column().Style(s.Padding(20, 0), s.Gap(16), s.BorderWidth(1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			for start := 0; start < len(metrics); start += columns {
				ui.Row().Style(s.Gap(16)).Children(func() {
					for index, metric := range metrics[start : start+columns] {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6)).Children(func() {
							ui.Text(metric.label).Style(muted)
							color := s.Palette.Text
							if metric.percent > 90 {
								color = s.Palette.Danger
							} else if metric.percent > 80 {
								color = s.Palette.Warning
							}
							ui.Text(metric.value).Style(title, s.TextColor(color))
							meter := ui.Box().Style(s.Height(12), s.Width(s.Fill))
							ui.Effect(func() { meters[start+index](); meter.Repaint() })
							meter.Draw(func(painter *ui.Painter, bounds ui.Rect) {
								step := bounds.W / 40
								for tick := range 40 {
									tone := s.Palette.Border
									if float64(tick) < meters[start+index]()*40 {
										tone = color
									}
									painter.Fill(ui.Rect{X: bounds.X + step*float32(tick), Y: bounds.Y, W: max(1, step-2), H: bounds.H}, tone, 0)
								}
							})
						})
					}
				})
			}
		})
	})
}
