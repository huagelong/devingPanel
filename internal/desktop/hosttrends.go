package desktop

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

const trendDuration = 10 * time.Minute

func connectTrendPoints(previous, current localstate.HostResourcePoint, interval time.Duration) bool {
	gap := current.CollectedAt.Sub(previous.CollectedAt)
	return gap > 0 && gap <= interval+interval/2
}

type hostTrend struct {
	name   string
	labels []string
	colors []s.Color
	read   func(localstate.HostResourcePoint) ([2]float64, bool)
}

func (a *App) hostMetricColors() (s.Color, s.Color, s.Color, s.Color) {
	blue, violet, teal, orange := a.linkColor(), s.Hex("#7940c5"), s.Hex("#007f80"), s.Hex("#bc5b0d")
	if a.theme.Get().Background == desktopTheme(true).Background {
		violet, teal, orange = s.Hex("#bc9afa"), s.Hex("#57d9c7"), s.Hex("#ffb165")
	}
	return blue, violet, teal, orange
}

func (a *App) hostTrends(points []localstate.HostResourcePoint, until time.Time) {
	blue, violet, teal, orange := a.hostMetricColors()
	charts := []hostTrend{
		{a.t("CPU 使用率", "CPU usage"), []string{""}, []s.Color{blue}, func(point localstate.HostResourcePoint) ([2]float64, bool) { return [2]float64{point.Percent}, true }},
		{a.t("内存使用率", "Memory usage"), []string{""}, []s.Color{violet}, func(point localstate.HostResourcePoint) ([2]float64, bool) {
			if point.Sample == nil {
				return [2]float64{}, false
			}
			return [2]float64{point.Sample.MemoryPercent}, true
		}},
		{a.t("网络", "Network"), []string{a.t("接收 ", "RX "), a.t("发送 ", "TX ")}, []s.Color{blue, teal}, func(point localstate.HostResourcePoint) ([2]float64, bool) {
			if point.Sample == nil {
				return [2]float64{}, false
			}
			return [2]float64{point.Sample.ReceiveBytesPerSecond, point.Sample.TransmitBytesPerSecond}, true
		}},
		{a.t("磁盘", "Disk"), []string{a.t("读取 ", "Read "), a.t("写入 ", "Write ")}, []s.Color{violet, orange}, func(point localstate.HostResourcePoint) ([2]float64, bool) {
			if point.Sample == nil || point.Sample.Disk == nil {
				return [2]float64{}, false
			}
			return [2]float64{point.Sample.Disk.Read, point.Sample.Disk.Write}, true
		}},
	}
	selected := ui.NewSignal(-1)
	ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		ui.Text(func() string { return a.t("近 10 分钟", "Last 10 minutes") }).Style(section, s.Grow(1))
		ui.Text(func() string {
			index := selected.Get()
			if index < 0 {
				index = len(points) - 1
			}
			if index < 0 {
				return a.t("暂无采样", "No samples")
			}
			return points[index].CollectedAt.Format("15:04:05")
		}).Style(muted)
	})
	grid := ui.Column().Style(s.Width(s.Fill), s.Gap(20))
	size := grid.Size()
	grid.Children(func() {
		ui.DynamicOn(func() bool { return size.Get().Width >= 580 }, func(wide bool) {
			columns := 1
			if wide {
				columns = 2
			}
			for start := 0; start < len(charts); start += columns {
				ui.Row().Style(s.Gap(24), s.Align(s.Stretch)).Children(func() {
					for _, chart := range charts[start : start+columns] {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6)).Children(func() { a.drawTrend(chart, points, until, selected) })
					}
				})
			}
		})
	})
}

func (a *App) drawTrend(chart hostTrend, points []localstate.HostResourcePoint, until time.Time, selected *ui.Signal[int]) {
	start := until.Add(-trendDuration)
	peak := float64(0)
	available := false
	for _, point := range points {
		if values, ok := chart.read(point); ok {
			available = true
			peak = max(peak, values[0], values[1])
		}
	}
	unit, scale, limit := "%", 1.0, 100.0
	if len(chart.labels) == 2 {
		unit, scale = "MB/s", 1e6
		if peak < 1e6 {
			unit, scale = "KB/s", 1000
		}
		if peak < 1000 {
			unit, scale = "B/s", 1
		}
		limit = math.Max(2, math.Ceil(peak/scale/2)*2) * scale
	}
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		name := chart.name
		if unit != "%" {
			name += " · " + unit
		}
		ui.Text(name).Style(s.Grow(1), s.FontWeight(s.Semibold), s.FontSize(13))
		for channel, label := range chart.labels {
			ui.Text(func() string {
				index := selected.Get()
				if index < 0 {
					index = len(points) - 1
				}
				if index >= 0 {
					if values, ok := chart.read(points[index]); ok {
						value := fmt.Sprintf("%.1f", values[channel]/scale)
						if unit == "%" {
							value += "%"
						}
						return label + value
					}
				}
				return label + "—"
			}).Style(s.FontSize(12), s.TextColor(chart.colors[channel]))
		}
	})
	if !available {
		ui.Column().Style(s.Height(110), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Text(a.t("暂无采样", "No samples")).Style(muted) })
		return
	}
	ui.Row().Style(s.Gap(6), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Width(36), s.Justify(s.SpaceBetween), s.Align(s.End)).Children(func() {
			for _, tick := range []float64{limit, limit / 2, 0} {
				ui.Text(fmt.Sprintf("%.0f", tick/scale)).Style(muted, s.FontSize(11))
			}
		})
		plot := ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(92))
		ui.Effect(func() {
			selected.Get()
			a.resourceInterval.Get()
			plot.Repaint()
		})
		plot.OnPointerMove(func(position, _ float32) {
			ratio := max(0, min(1, (position-3)/max(1, plot.Bounds().W-6)))
			at := start.Add(time.Duration(float64(ratio) * float64(trendDuration)))
			nearest := 0
			for index, point := range points {
				if point.CollectedAt.Sub(at).Abs() < points[nearest].CollectedAt.Sub(at).Abs() {
					nearest = index
				}
			}
			selected.Set(nearest)
		}).OnHover(func(inside bool) {
			if !inside {
				selected.Set(-1)
			}
		}).Draw(func(painter *ui.Painter, bounds ui.Rect) {
			interval := time.Duration(a.resourceInterval.Peek()) * time.Second
			left, top, width, height := bounds.X+3, bounds.Y+7, max(0, bounds.W-6), bounds.H-14
			for _, level := range []float32{0, .5, 1} {
				painter.Line(left, top+height*level, left+width, top+height*level, 1, s.Palette.Border)
			}
			var previous [2]float32
			var paths [2]ui.Path
			var previousX float32
			connected := false
			for index, point := range points {
				position := left + width*float32(float64(point.CollectedAt.Sub(start))/float64(trendDuration))
				if selected.Get() == index {
					painter.Line(position, top, position, top+height, 1, s.Palette.TextMuted)
				}
				values, ok := chart.read(point)
				if !ok {
					connected = false
					continue
				}
				join := connected && connectTrendPoints(points[index-1], point, interval)
				for channel, color := range chart.colors {
					level := top + height*(1-float32(values[channel]/limit))
					if join {
						paths[channel].MoveTo(previousX, previous[channel]).LineTo(position, level)
					}
					radius := float32(1.4)
					if selected.Get() == index {
						radius = 3
					}
					painter.Fill(ui.Rect{X: position - radius, Y: level - radius, W: 2 * radius, H: 2 * radius}, color, radius)
					previous[channel] = level
				}
				previousX, connected = position, true
			}
			for channel, color := range chart.colors {
				painter.StrokePath(&paths[channel], 1.7, color)
			}
		})
	})
	ui.Row().Style(s.Justify(s.SpaceBetween), s.Padding(0, 0, 0, 30)).Children(func() {
		for _, at := range []time.Time{start, start.Add(trendDuration / 2), until} {
			ui.Text(at.Format("15:04")).Style(muted, s.FontSize(11))
		}
	})
}
