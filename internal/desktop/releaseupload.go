package desktop

import (
	"io"
	"maps"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type archiveUploadProgress struct {
	destination   io.Writer
	size, written int64
	percent       int
	lastReport    time.Time
	report        func(int)
}

func (p *archiveUploadProgress) Write(data []byte) (int, error) {
	written, err := p.destination.Write(data)
	p.written += int64(written)
	percent := min(99, int(float64(p.written)*100/float64(p.size)))
	if err == nil && percent > p.percent && time.Since(p.lastReport) >= 250*time.Millisecond {
		p.percent, p.lastReport = percent, time.Now()
		p.report(percent)
	}
	return written, err
}

func (a *App) setUploadProgress(taskID int64, percent int) {
	mygo.RunOnMain(func() {
		progress := maps.Clone(a.release.uploadProgress.Get())
		progress[taskID] = percent
		a.release.uploadProgress.Set(progress)
	})
}

func (a *App) clearUploadProgress(taskID int64) {
	mygo.RunOnMain(func() {
		progress := maps.Clone(a.release.uploadProgress.Get())
		delete(progress, taskID)
		a.release.uploadProgress.Set(progress)
	})
}

func (a *App) releaseUploadProgress(taskID int64) {
	label := func() string { return a.t("镜像归档上传进度", "Image archive upload progress") }
	percent := func() int { return a.release.uploadProgress.Get()[taskID] }
	ui.Show(func() bool {
		_, present := a.release.uploadProgress.Get()[taskID]
		return present
	}, func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.ProgressBar(progressRatio(func() float32 { return float32(percent()) })).Label(label).Style(s.Width(s.Fill), s.TextColor(a.linkColor))
			ui.Text(func() string { return strconv.Itoa(percent()) + "%" }).Style(muted)
		})
	})
}
