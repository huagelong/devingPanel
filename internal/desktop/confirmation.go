package desktop

import (
	"slices"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type confirmation struct {
	options  mygo.MessageOptions
	onResult func(int)
	choice   int
	finish   sync.Once
}

func (item *confirmation) resolve(button int) {
	item.finish.Do(func() { item.onResult(button) })
}

// 后台操作核对目标后调用，界面线程只负责显示和返回选择。
func (a *App) confirmAction(options mygo.MessageOptions) (mygo.MessageResult, error) {
	result := make(chan int, 1)
	mygo.RunOnMain(func() {
		a.showConfirmation(options, func(button int) { result <- button })
	})
	select {
	case button := <-result:
		return mygo.MessageResult{Button: button}, a.ctx.Err()
	case <-a.ctx.Done():
		return mygo.MessageResult{}, a.ctx.Err()
	}
}

func (a *App) showConfirmation(options mygo.MessageOptions, onResult func(int)) {
	if a.ctx.Err() != nil || a.confirmation.Peek() != nil || a.screenLock.locked.Peek() || a.screenLock.checking.Peek() || a.screenLock.unavailable.Peek() || a.backupRestoring.Peek() {
		onResult(0)
		return
	}
	a.confirmation.Set(&confirmation{options: options, onResult: onResult})
}

func (a *App) dialogHeader(title func() string, closeDialog func()) {
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(title).Style(section, s.Grow(1), s.MinWidth(0))
		iconControl(func() *ui.SVG { return shellIcons["close"] }, func() string { return a.t("关闭", "Close") }, closeDialog)
	})
}

var destructiveAction = s.Of(s.Background(s.Palette.Danger), s.TextColor(s.RGBA(255, 255, 255, 1)), s.Hover(s.Background(s.Palette.Danger.Alpha(0.9))))

func (a *App) confirmationDialog() {
	pending := a.confirmation
	ui.OnCleanup(func() {
		if item := pending.Peek(); item != nil {
			pending.Set(nil)
			item.resolve(0)
		}
	})
	ui.DialogFor(pending, func(item *confirmation, body ui.Element) {
		opts := item.options
		closeDialog := func() {
			if pending.Peek() == item {
				pending.Set(nil)
			}
		}
		ui.OnCleanup(func() {
			item.resolve(item.choice)
		})
		body.Style(dialogMotion, s.Width(s.Fill), s.MaxWidth(512), s.MaxHeight(s.Percent(90)), s.Padding(24), s.Gap(20)).Children(func() {
			a.dialogHeader(func() string { return opts.Title }, closeDialog)
			ui.ScrollView().Style(s.MinHeight(0), s.Shrink(1)).Children(func() {
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text(opts.Message).Style(s.FontWeight(s.Semibold), s.BreakAll(true))
					if opts.Detail != "" {
						ui.Text(opts.Detail).Style(s.BreakAll(true))
					}
				})
			})
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End)).Children(func() {
				ui.Button(opts.Buttons[0]).OnClick(closeDialog)
				for index := 1; index < len(opts.Buttons); index++ {
					choice := index
					action := ui.PrimaryButton(opts.Buttons[choice])
					if slices.Contains(opts.DestructiveButtons, choice) {
						action.Style(destructiveAction)
					}
					action.OnClick(func() {
						if pending.Peek() == item {
							item.choice = choice
							closeDialog()
						}
					})
				}
			})
		})
	})
}
