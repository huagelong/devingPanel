package desktop

import (
	"context"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

func (a *App) releaseResultLog(id int64, targets func() []localstate.ReleaseTask) {
	expanded := func() bool { return a.release.openReleaseLog.Get() == id }
	ui.Column().Style(panel, s.Padding(12), s.Gap(8)).Children(func() {
		a.namedAction(ui.ButtonBase().Style(ghostStyle), "logs", func() string { return a.t("构建日志", "Build log") }).Style(s.AlignSelf(s.Start)).OnClick(func() {
			if expanded() {
				a.release.openReleaseLog.Set(0)
			} else {
				a.release.openReleaseLog.Set(id)
			}
		})
		ui.Show(expanded, func() { a.liveReleaseLog(id, targets, false) })
	})
}

func (a *App) liveReleaseLog(id int64, targets func() []localstate.ReleaseTask, showHeading bool) {
	body, feedback := ui.NewSignal(""), ui.NewSignal("")
	failed, loaded, saving := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	scroll := ui.NewScrollState()
	store := a.store
	ui.Effect(func() {
		tasks := targets()
		running := a.release.busy.Get()
		if store == nil {
			failed.Set(true)
			return
		}
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for ctx.Err() == nil {
				read, done := context.WithTimeout(ctx, 5*time.Second)
				lines, err := readReleaseLogLines(read, store, tasks)
				done()
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					failed.Set(err != nil)
					if err != nil {
						return
					}
					if next := a.releaseLogText(lines); body.Peek() != next {
						follow := scroll.MaxY()-scroll.Y() <= 4
						body.Set(next)
						if follow {
							scroll.ScrollTo(0, math.MaxFloat32)
						}
					}
					loaded.Set(true)
				})
				if !running {
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})

	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		if showHeading {
			ui.Text(a.t("构建日志", "Build log")).Style(section, s.Grow(1))
		}
		a.toolIcon("copy", "复制日志", "Copy log").
			Disabled(func() bool { return body.Get() == "" }).OnClick(func() {
			if err := mygo.Clipboard.Write(transfer.TextData(body.Get())); err != nil {
				feedback.Set(a.t("无法使用剪贴板。可以保存日志文件。", "Clipboard unavailable. You can save the log to a file."))
				return
			}
			feedback.Set(a.t("日志已复制。", "Log copied."))
		})
		a.toolIcon("save", "保存日志", "Save log").
			Disabled(func() bool { return saving.Get() || body.Get() == "" }).
			OnClick(func() { a.saveReleaseLog(id, body.Get(), saving, feedback) })
	})
	ui.Show(func() bool { return failed.Get() }, func() {
		ui.Text(func() string {
			return a.t("无法读取发布日志，请收起后重试。", "Could not read the release log. Close and reopen it.")
		}).Style(muted)
	})
	ui.Show(func() bool { return feedback.Get() != "" }, func() { ui.Text(feedback).Style(muted, toastMotion) })
	ui.Show(delayedBusy(func() bool { return !loaded.Get() && !failed.Get() && body.Get() == "" }), func() {
		a.loadingLine(func() string { return a.t("正在读取发布日志", "Loading release log") })
	})
	ui.ScrollView().TrackScroll(scroll).Style(panel, s.BorderWidth(0), s.Background(s.Palette.Surface), s.Height(260), s.MinHeight(200)).Children(func() {
		ui.Text(func() string {
			if body.Get() != "" || failed.Get() {
				return body.Get()
			}
			if loaded.Get() {
				return a.t("暂无发布日志。", "No release logs yet.")
			}
			return ""
		}).Style(s.Width(s.Fill), s.Font("monospace"), s.FontSize(12), s.BreakAll(true)).Selectable()
	})
}

func (a *App) releaseLogText(lines []releaseLogLine) string {
	var output strings.Builder
	for _, line := range lines {
		prefix := line.RecordedAt + " · " + line.host + " · "
		for text := range strings.SplitSeq(a.releaseEventLabel(line.ReleaseEvent), "\n") {
			if output.Len() > 0 {
				output.WriteByte('\n')
			}
			output.WriteString(prefix)
			output.WriteString(text)
		}
	}
	return output.String()
}

func (a *App) releaseEventLabel(event localstate.ReleaseEvent) string {
	if event.Phase == localstate.ComposeFailureEvent {
		return a.composeFailureText(event.Result)
	}
	if event.Phase == localstate.DockerBuildEvent {
		return event.Result
	}
	return a.buildResultLabel(localstate.ReleaseTask{Phase: event.Phase, Result: event.Result})
}

type releaseLogLine struct {
	localstate.ReleaseEvent
	host string
}

func readReleaseLogLines(ctx context.Context, store *localstate.Store, tasks []localstate.ReleaseTask) ([]releaseLogLine, error) {
	var lines []releaseLogLine
	for _, task := range tasks {
		events, err := store.ReadReleaseEvents(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			lines = append(lines, releaseLogLine{ReleaseEvent: event, host: task.Host})
		}
	}
	slices.SortStableFunc(lines, func(a, b releaseLogLine) int { return strings.Compare(a.RecordedAt, b.RecordedAt) })
	return lines, nil
}

func (a *App) saveReleaseLog(taskID int64, body string, saving *ui.Signal[bool], status *ui.Signal[string]) {
	saving.Set(true)
	options := mygo.SaveDialogOptions{
		Parent: a.window, Title: a.t("保存发布日志", "Save release log"),
		DefaultPath: "devingpanel-release-" + strconv.FormatInt(taskID, 10) + ".txt",
		Filters:     []mygo.FileFilter{{Name: a.t("文本文件", "Text files"), Extensions: []string{"txt"}}},
	}
	go func() {
		filename, err := mygo.Dialog.Save(options)
		if err == nil && filename != "" {
			err = os.WriteFile(filename, []byte(body+"\n"), 0600)
		}
		mygo.RunOnMain(func() {
			saving.Set(false)
			if err != nil {
				status.Set(a.t("无法保存发布日志。", "Could not save the release log."))
			} else if filename != "" {
				status.Set(a.t("发布日志已保存。", "Release log saved."))
			}
		})
	}()
}
