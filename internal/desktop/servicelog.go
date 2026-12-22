package desktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

const serviceLogTimeout = 12 * time.Second

type serviceLogTarget struct {
	host       localstate.Host
	unit, body string
	failed     bool
	denied     bool
}

var serviceLogError = regexp.MustCompile(`(?i)\b(error|fatal|panic|failed|exception|[a-z0-9_]+exception)\b`)

func filterServiceLog(body, query string) string {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return body
	}
	var matches strings.Builder
	for line := range strings.SplitAfterSeq(body, "\n") {
		if strings.Contains(strings.ToLower(line), query) {
			matches.WriteString(line)
		}
	}
	return matches.String()
}

func serviceLogSpans(text string) []ui.Span {
	var spans []ui.Span
	highlight := s.Of(s.TextColor(s.Palette.Danger), s.FontWeight(s.Semibold), s.Background(s.Palette.Danger.Alpha(0.09)))
	for line := range strings.SplitAfterSeq(text, "\n") {
		if line == "" {
			continue
		}
		// 每行只强调第一个错误标记，保留原文和换行，便于跨行选取。
		if loc := serviceLogError.FindStringIndex(line); loc != nil {
			if loc[0] > 0 {
				spans = append(spans, ui.Span{Text: line[:loc[0]]})
			}
			spans = append(spans, ui.Span{Text: line[loc[0]:loc[1]], Style: highlight})
			line = line[loc[1]:]
		}
		if line != "" {
			spans = append(spans, ui.Span{Text: line})
		}
	}
	return spans
}

func (a *App) serviceLogErrorMessage(unit string, err error) string {
	switch {
	case errors.Is(err, errServiceLogDenied):
		return unit + " · " + a.t("当前 SSH 账号无权读取系统日志，请使用 root 账号或加入 systemd-journal / adm 组。", "This SSH user cannot read system logs. Use root or add the user to the systemd-journal or adm group.")
	case errors.Is(err, errServiceSSH):
		return unit + " · " + a.t("SSH 连接失败，请检查主机连接。", "SSH connection failed. Check host connectivity.")
	default:
		return unit + " · " + a.t("无法读取日志，请检查 SSH 和服务状态。", "Could not read logs. Check SSH and service status.")
	}
}

func (a *App) notifyServiceLogFailure(unit string, err error) {
	a.notify(a.serviceLogErrorMessage(unit, err), false)
}

func (a *App) serviceLogPanel(target *serviceLogTarget) {
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	store := a.store
	expanded := ui.NewSignal(false)
	body := ui.NewSignal(target.body)
	failed := ui.NewSignal(target.failed)
	denied := ui.NewSignal(target.denied)
	busy := ui.NewSignal(false)
	follow := ui.NewSignal(!target.failed)
	query := ui.NewSignal("")
	filtered := ui.NewMemo(func() string { return filterServiceLog(body.Get(), query.Get()) })
	scroll := ui.NewScrollState()
	bottom := func() { scroll.ScrollTo(0, math.MaxFloat32) }
	ui.Watch(scroll.MaxY, func(_, _ float32) {
		if follow.Peek() {
			bottom()
		}
	})
	ui.Watch(scroll.Y, func(y, prev float32) {
		if y < prev && scroll.MaxY()-y > 4 {
			follow.Set(false)
		}
	})
	ui.Watch(query.Get, func(q, prev string) {
		if q != prev {
			follow.Set(false)
			scroll.ScrollTo(0, 0)
		}
	})
	refresh := func(auto bool) {
		if busy.Peek() || ctx.Err() != nil {
			return
		}
		busy.Set(true)
		go func() {
			request, done := context.WithTimeout(ctx, serviceLogTimeout)
			defer done()
			text, err := serviceCommand(request, store, target.host, target.unit, "logs")
			mygo.RunOnMain(func() {
				if ctx.Err() != nil || a.hosts.serviceLog.Peek() != target {
					return
				}
				busy.Set(false)
				// 翻看旧日志或开始搜索后，忽略仍在传输的自动刷新结果。
				if auto && !follow.Peek() {
					return
				}
				failed.Set(err != nil)
				denied.Set(errors.Is(err, errServiceLogDenied))
				if err != nil {
					follow.Set(false)
					if !auto {
						a.notifyServiceLogFailure(target.unit, err)
					}
					return
				}
				body.Set(text)
				if follow.Peek() {
					bottom()
				}
			})
		}()
	}
	// 上一次读取结束后再计时，慢连接不会积压请求。
	ui.Watch(func() bool { return follow.Get() && !busy.Get() && !failed.Get() }, func(ready, _ bool) {
		if ready {
			ui.OnCleanup(ui.Current().After(3*time.Second, func() { refresh(true) }))
		}
	})
	ui.Column().Style(dockMotion, s.Width(s.Fill), s.MinHeight(0), s.Shrink(0), s.Gap(8), s.Padding(10, 16),
		s.Background(s.Palette.Background), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
		s.Dynamic(func() s.Attr {
			if expanded.Get() {
				return s.Height(s.Fill)
			}
			if a.compact.Get() {
				return s.Height(s.Percent(56))
			}
			return s.Height(s.Percent(48))
		})).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Icon(actionIcon("logs")).Style(s.Width(18), s.Height(18))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(target.unit).Style(s.FontWeight(s.Semibold), s.FontSize(15), s.BreakAll(true))
				ui.Text(target.host.Name+" · "+target.host.NetworkAddress()).Style(muted, s.FontSize(12), s.BreakAll(true))
			})
			a.toggleIcon(ui.ButtonBase().Style(ghostStyle), "popout", "dock", expanded.Get, func() string {
				if expanded.Get() {
					return a.t("停靠到底部", "Dock at bottom")
				}
				return a.t("展开日志", "Expand logs")
			}).OnClick(func() {
				expanded.Set(!expanded.Peek())
				if follow.Peek() {
					bottom()
				}
			})
			a.toolIcon("close", "关闭日志", "Close logs").OnClick(func() { a.hosts.serviceLog.Set(nil) })
		})
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			search := func() string { return a.t("搜索日志", "Search logs") }
			ui.Row().Style(s.MinWidth(132), s.Grow(1), s.Basis(160), s.Align(s.Center)).Children(func() {
				ui.TextInput(query).Placeholder(search()).Label(search).Style(s.MinWidth(0), s.Grow(1))
				ui.Show(func() bool { return query.Get() != "" }, func() {
					a.toolIcon("close", "清除搜索", "Clear search").OnClick(func() { query.Set("") })
				})
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Checkbox(follow, a.t("自动跟随", "Follow")).Disabled(func() bool { return failed.Get() || query.Get() != "" }).OnChange(func() {
					if follow.Peek() {
						bottom()
						refresh(true)
					}
				})
				a.loadingButton(ui.ButtonBase().Style(ghostStyle), "refresh", func() string { return a.t("刷新日志", "Refresh logs") }, func() string { return a.t("正在读取日志", "Loading logs") }, busy.Get).Disabled(busy).OnClick(func() { refresh(false) })
				a.toolIcon("copy", "复制日志", "Copy logs").Disabled(func() bool { return filtered.Get() == "" }).OnClick(func() {
					if err := mygo.Clipboard.Write(transfer.TextData(filtered.Peek())); err != nil {
						a.notify(a.t("无法复制日志，请检查剪贴板。", "Could not copy logs. Check the clipboard."), false)
						return
					}
					a.notify(a.t("已复制当前显示的日志。", "Visible logs copied."), true)
				})
				a.toolIcon("bottom", "回到底部", "Back to bottom").OnClick(bottom)
			})
		})
		ui.ScrollView().TrackScroll(scroll).Style(s.Grow(1), s.MinHeight(0), s.Shrink(1), s.Padding(12), s.Background(s.Palette.Surface), s.Radius(6)).Children(func() {
			ui.Spans(func() []ui.Span { return serviceLogSpans(filtered.Get()) }).Selectable().Style(s.Width(s.Fill), s.Font("monospace"), s.FontSize(13), s.BreakAll(true))
			ui.Show(func() bool { return filtered.Get() == "" && (denied.Get() && body.Get() == "" || !failed.Get() || body.Get() != "") }, func() {
				ui.Text(func() string {
					if denied.Get() && body.Get() == "" {
						return a.t("当前 SSH 账号无权读取系统日志，请使用 root 账号登录，或将该账号加入 systemd-journal / adm 组后点击刷新。", "This SSH user cannot read system logs. Use root or add the user to the systemd-journal or adm group, then refresh.")
					}
					if body.Get() == "" {
						return a.t("该服务暂无日志。", "No logs for this service.")
					}
					return a.t("没有匹配的日志。", "No matching logs.")
				}).Style(muted, s.BreakAll(true))
			})
		})
		ui.Text(func() string {
			if denied.Get() {
				if body.Get() == "" {
					return a.t("无权读取系统日志", "Insufficient permission to read system logs")
				}
				return a.t("无权刷新日志，仍显示上次读取的内容。", "Permission denied on refresh. Showing the last successful read.")
			}
			if failed.Get() {
				if body.Get() == "" {
					return a.t("读取失败，请刷新重试。", "Could not read logs. Refresh to retry.")
				}
				return a.t("刷新失败，仍显示上次读取的日志。", "Refresh failed. Showing the last successful read.")
			}
			if query.Get() != "" {
				n := 0
				if text := filtered.Get(); text != "" {
					n = strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
				}
				return fmt.Sprintf(a.t("匹配 %d 行 · 已暂停跟随", "%d matching lines · Follow paused"), n)
			}
			if follow.Get() {
				return a.t("最近 100 条 · 每 3 秒刷新", "Latest 100 entries · Refresh every 3 seconds")
			}
			return a.t("最近 100 条 · 已暂停跟随", "Latest 100 entries · Follow paused")
		}).Style(muted, s.FontSize(12), s.Dynamic(func() s.Attr {
			if failed.Get() {
				return s.TextColor(s.Palette.Danger)
			}
			return s.Of()
		}))
	})
}
