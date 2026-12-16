package desktop

import (
	"context"
	"encoding/hex"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type containerLogTarget struct {
	host      localstate.Host
	container dockerContainer
}

const containerLogMaxBytes = 256 * 1024

// Keep the newest bytes of the merged log stream.
type containerLogTail struct {
	data []byte
}

func (tail *containerLogTail) Write(chunk []byte) (int, error) {
	if len(chunk) >= containerLogMaxBytes {
		tail.data = append(tail.data[:0], chunk[len(chunk)-containerLogMaxBytes:]...)
		return len(chunk), nil
	}
	if excess := len(tail.data) + len(chunk) - containerLogMaxBytes; excess > 0 {
		copy(tail.data, tail.data[excess:])
		tail.data = tail.data[:len(tail.data)-excess]
	}
	tail.data = append(tail.data, chunk...)
	return len(chunk), nil
}

func readContainerLog(ctx context.Context, store *localstate.Store, target containerLogTarget) (string, bool) {
	id := target.container.ID
	if _, err := hex.DecodeString(id); err != nil || len(id) != 64 || target.host.Fingerprint == "" {
		return "", false
	}
	auth, err := hostAuth(target.host, "", hostKey{})
	if err != nil {
		return "", false
	}
	client, closeClient, _, err := connectSSHHost(ctx, store, target.host, target.host.Fingerprint, auth)
	if err != nil || client == nil {
		return "", false
	}
	defer closeClient()
	session, err := client.NewSession()
	if err != nil {
		return "", false
	}
	defer session.Close()
	var tail containerLogTail
	session.Stdout = &tail
	// Merge streams on the remote side so the SSH client reads them in order.
	if err := session.Run("docker logs --tail 1000 -- " + id + " 2>&1"); err != nil {
		return "", false
	}
	return strings.ToValidUTF8(string(tail.data), "�"), true
}

func (a *App) containerLogPanel(target containerLogTarget) {
	body := ui.NewSignal("")
	loaded := ui.NewSignal(false)
	failed := ui.NewSignal(false)
	follow := ui.NewSignal(true)
	refresh := ui.NewSignal(0)
	atBottom := ui.NewScrollState()
	drawer := ui.NewSignal(true)
	docked := ui.NewSignal(false)
	store := a.store
	ui.Effect(func() {
		isDrawer, isDocked := drawer.Get(), docked.Get()
		if !isDrawer && !isDocked {
			a.containerLog.Set(nil)
		}
	})
	ui.Effect(func() {
		refresh.Get()
		following := follow.Get()
		if loaded.Peek() && !following {
			return
		}
		ctx, cancel := context.WithCancel(a.ctx)
		ui.OnCleanup(cancel)
		go func() {
			ticker := time.NewTicker(3 * time.Second)
			defer ticker.Stop()
			for first := true; ; first = false {
				request, done := context.WithTimeout(ctx, 12*time.Second)
				log, ok := readContainerLog(request, store, target)
				done()
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					if !first && atBottom.MaxY()-atBottom.Y() > 4 {
						follow.Set(false)
						return
					}
					failed.Set(!ok)
					if ok {
						loaded.Set(true)
						body.Set(log)
						atBottom.ScrollTo(0, math.MaxFloat32)
					}
				})
				if !ok || !following {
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
	content := func() {
		a.dialogHeader(func() string { return target.container.Names }, func() { a.containerLog.Set(nil) })
		ui.Row().Style(s.Gap(16), s.Padding(12), s.Background(s.Palette.Surface), s.Radius(6), s.Wrap(true)).Children(func() {
			for _, field := range [][2]string{{a.t("主机", "Host"), target.host.Name + " · " + target.host.NetworkAddress()}, {a.t("镜像", "Image"), target.container.Image}} {
				ui.Column().Style(s.Grow(1), s.MinWidth(120), s.Gap(4)).Children(func() { ui.Text(field[0]).Style(muted); ui.Text(field[1]).Style(s.Font("monospace"), s.BreakAll(true)) })
			}
		})
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Checkbox(follow, a.t("跟随", "Follow")).OnChange(func() {
				if follow.Get() {
					atBottom.ScrollTo(0, math.MaxFloat32)
				}
			})
			ui.Box().Style(s.Grow(1))
			a.toggleIcon(ui.ButtonBase().Style(ghostStyle), "dock", "popout", docked.Get, func() string {
				if docked.Get() {
					return a.t("弹出日志", "Pop out logs")
				}
				return a.t("停靠到底部", "Dock at bottom")
			}).OnClick(func() {
				if docked.Get() {
					drawer.Set(true)
					docked.Set(false)
				} else {
					docked.Set(true)
					drawer.Set(false)
				}
			})

			for _, action := range []containerAction{containerStart, containerStop, containerRestart} {
				if !containerActionAllowed(target.container.State, action) {
					continue
				}
				icon := "stop"
				if action == containerStart {
					icon = "start"
				}
				if action == containerRestart {
					icon = "refresh"
				}
				a.actionButton(ui.Button(""), icon, func() string { return a.containerActionLabel(action) }, func() string { return a.containerActionLabel(action) + "…" }, a.containerBusy, func() { a.requestContainerAction(target, action) }).Disabled(a.releaseWorkInProgress)
			}
		})
		a.containerOperationFeedback()
		ui.Show(failed, func() {
			ui.Text(func() string {
				return a.t("无法读取容器日志，请检查容器是否存在以及 Docker 日志驱动。", "Could not read container logs. Check whether the container exists and verify its Docker logging driver.")
			}).Style(s.TextColor(s.Palette.Danger))
			a.secondaryIcon("refresh", "重试", "Retry").Style(s.AlignSelf(s.Start)).OnClick(func() {
				failed.Set(false)
				atBottom.ScrollTo(0, math.MaxFloat32)
				follow.Set(true)
				refresh.Set(refresh.Get() + 1)
			})
		})
		ui.Show(delayedBusy(func() bool { return !loaded.Get() && !failed.Get() && body.Get() == "" }), func() {
			a.loadingLine(func() string { return a.t("正在读取容器日志", "Loading container logs") })
		})
		ui.ScrollView().TrackScroll(atBottom).Style(s.Grow(1), s.MinHeight(0), s.Shrink(1), s.Padding(12), s.Background(s.Palette.Surface), s.Radius(6)).Children(func() {
			ui.Text(func() string {
				if body.Get() != "" {
					return body.Get()
				}
				if loaded.Get() {
					return a.t("容器暂无日志。", "The container has no logs yet.")
				}
				return ""
			}).Style(s.Width(s.Fill), s.Font("monospace"), s.FontSize(12), s.BreakAll(true)).Selectable()
		})
		if follow.Peek() {
			atBottom.ScrollTo(0, math.MaxFloat32)
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				return a.t("最多显示最近 1000 行或 256 KiB。", "Shows up to the latest 1,000 lines or 256 KiB.")
			}).Style(muted, s.Grow(1), s.MinWidth(0))
			a.toolIcon("bottom", "回到底部", "Back to bottom").OnClick(func() {
				atBottom.ScrollTo(0, math.MaxFloat32)
				follow.Set(true)
			})
		})
	}
	ui.DialogBase(drawer, func(backdrop, panel ui.Element) {
		sheetBackdrop(backdrop)
		panel.Style(sheetMotion, s.Width(s.Fill), s.MaxWidth(672), s.Height(s.Fill), s.MinWidth(0),
			s.Background(s.Palette.Background), s.Padding(16), s.Gap(10),
			s.BorderWidth(0, 0, 0, 1), s.BorderColor(s.Palette.Border)).Children(content)
	})
	ui.Show(docked, func() {
		ui.Column().Style(dockMotion, s.Width(s.Fill), s.Height(s.Percent(48)), s.MinHeight(0), s.Padding(10, 16), s.Gap(6),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(content)
	})
}
