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

func (a *App) hostResourceReadings(host localstate.Host, detail bool) {
	store := a.store
	if store == nil {
		return
	}
	type snapshot struct {
		sample           localstate.HostResourceSample
		available, stale bool
		points           []localstate.HostCPUPoint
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
				var points []localstate.HostCPUPoint
				if detail {
					points, _ = store.HostCPUHistory(request, host.ID, source, until.Add(-10*time.Minute), until)
				}
				done()
				if err == nil {
					current := snapshot{sample: sample, available: found, stale: until.Sub(sample.CollectedAt) > max(time.Minute, 2*interval), points: points, until: until}
					mygo.RunOnMain(func() {
						if ctx.Err() == nil {
							readings.Set(&current)
						}
					})
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})
	if !detail {
		ui.DynamicOn(readings.Get, func(current *snapshot) {
			if current == nil || !current.available {
				return
			}
			sample := current.sample
			ui.Text(func() string {
				return fmt.Sprintf(a.t("CPU %.1f%% · 内存 %.1f%% · 根磁盘 %.0f%%", "CPU %.1f%% · Memory %.1f%% · Root disk %.0f%%"),
					sample.CPUPercent, sample.MemoryPercent, sample.RootDiskPercent)
			}).Style(muted)
			if current.stale {
				ui.Text(func() string {
					return a.t("有效采样", "Valid sample") + " · " + sample.CollectedAt.Local().Format(time.DateTime)
				}).Style(muted)
			}
		})
		return
	}
	ui.Show(func() bool { return readings.Get() != nil && readings.Get().available }, func() {
		a.hostMetricStrip(func() localstate.HostResourceSample { return readings.Get().sample })
	})
	ui.DynamicOn(readings.Get, func(current *snapshot) {
		if current == nil {
			ui.Text(func() string { return a.t("正在读取资源采样", "Reading resource samples") }).Style(muted)
			return
		}
		if current.available {
			if !current.stale {
				return
			}
			ui.Text(func() string {
				label := a.t("有效采样", "Valid sample")
				return label + " · " + current.sample.CollectedAt.Local().Format(time.DateTime)
			}).Style(muted)
		} else {
			ui.Text(func() string { return a.t("暂无资源采样", "No resource sample yet") }).Style(muted)
		}
	})
	inventory := a.watchContainerInventory(func() localstate.Host { return host })
	expanded := ui.NewSignal(false)
	trendTitle := func() string { return a.t("资源趋势", "Resource trends") }
	ui.Dynamic(func() {
		trend := func() {
			ui.Text(func() string {
				return a.t("近 10 分钟 · 仅客户端在线期间采样", "Last 10 minutes · Sampled while the app is running")
			}).Style(muted)
			ui.DynamicOn(readings.Get, func(current *snapshot) {
				if current != nil {
					a.hostCPUTrend(current.points, current.until)
				}
			})
		}
		containers := func() {
			ui.Text(func() string { return a.t("运行的容器", "Running containers") }).Style(section)
			ui.DynamicOn(inventory.Get, func(result *containerInventory) {
				a.renderContainerInventory(result, func() { a.containerInventoryRows(result, false, host, true) })
			})
		}
		if !a.monitorWide.Get() {
			containers()
			ui.ButtonBase().Label(trendTitle).Style(ghostStyle, s.AlignSelf(s.Start)).OnClick(func() { expanded.Set(!expanded.Get()) }).Children(func() {
				ui.Icon(projectDown).Style(controlMotion, s.Width(16), s.Height(16), s.Rotate(func() float32 {
					if expanded.Get() {
						return 180
					}
					return 0
				}))
				ui.Text(trendTitle).Style(section)
			})
			ui.Show(expanded.Get, trend)
			return
		}
		ui.Row().Style(s.Gap(32)).Children(func() {
			for _, render := range []func(){func() { ui.Text(trendTitle).Style(section); trend() }, containers} {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(8)).Children(render)
			}
		})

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
			{a.t("网络", "Network"), fmt.Sprintf("↑ %.1f KiB/s", sample.TransmitBytesPerSecond/1024), -1},
		}
		columns := 2
		if a.wide.Get() {
			columns = 4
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
							if metric.percent >= 0 {
								ui.ProgressBar(meters[start+index]).Style(s.Height(6))
							} else {
								ui.Text(fmt.Sprintf("↓ %.1f KiB/s", sample.ReceiveBytesPerSecond/1024)).Style(muted)
							}
						})
					}
				})
			}
		})
	})
}

func (a *App) hostCPUTrend(points []localstate.HostCPUPoint, until time.Time) {
	if len(points) == 0 {
		ui.Text(func() string {
			return a.t("近 10 分钟暂无 CPU 采样。", "No CPU samples in the last 10 minutes.")
		}).Style(muted)
		return
	}
	start := until.Add(-10 * time.Minute)
	peak := points[0].Percent
	for _, point := range points {
		peak = max(peak, point.Percent)
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Justify(s.SpaceBetween)).Children(func() {
			for _, tick := range []string{"100%", "50%", "0%"} {
				ui.Text(tick).Style(muted)
			}
		})
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(136)).Draw(func(p *ui.Painter, r ui.Rect) {
			x, y, width, height := r.X+3, r.Y+7, max(0, r.W-6), max(0, r.H-14)
			for _, f := range []float32{0, .5, 1} {
				p.Line(x, y+f*height, x+width, y+f*height, 1, s.Palette.Border)
			}
			var prevX, prevY float32
			path := new(ui.Path)
			for i, point := range points {
				atX := x + width*float32(float64(point.CollectedAt.Sub(start))/float64(10*time.Minute))
				atY := y + height*(1-float32(point.Percent/100))
				if i > 0 && point.Run == points[i-1].Run && point.Sequence == points[i-1].Sequence+1 {
					path.MoveTo(prevX, prevY).LineTo(atX, atY)
				}
				p.Line(atX-2, atY, atX+2, atY, 3, s.Palette.Text)
				prevX, prevY = atX, atY
			}
			p.StrokePath(path, 2, s.Palette.Text)
		})
	})
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
		ui.Text(func() string { return a.t("10 分钟前 → 现在", "10 minutes ago → Now") }).Style(muted)
		ui.Text(func() string {
			return fmt.Sprintf(a.t("当前 %.1f%% · 峰值 %.1f%%", "Current %.1f%% · Peak %.1f%%"), points[len(points)-1].Percent, peak)
		}).Style(muted)
	})
}
