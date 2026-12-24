package desktop

import (
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type confirmation struct {
	options         mygo.MessageOptions
	icons           []string
	render          func(ui.Element, func(int))
	onResult        func(int)
	choice          int
	allowWhenLocked bool
	finish          sync.Once
}

func (item *confirmation) resolve(button int) {
	item.finish.Do(func() { item.onResult(button) })
}

// 后台操作核对目标后调用，界面线程只负责显示和返回选择。
func (a *App) confirmAction(options mygo.MessageOptions, icon string) (mygo.MessageResult, error) {
	return a.waitForConfirmation(&confirmation{options: options, icons: []string{icon}})
}

func (a *App) waitForConfirmation(item *confirmation) (mygo.MessageResult, error) {
	result := make(chan int, 1)
	item.onResult = func(button int) { result <- button }
	mygo.RunOnMain(func() {
		a.presentConfirmation(item)
	})
	select {
	case button := <-result:
		return mygo.MessageResult{Button: button}, a.ctx.Err()
	case <-a.ctx.Done():
		return mygo.MessageResult{}, a.ctx.Err()
	}
}

func (a *App) showConfirmation(options mygo.MessageOptions, icons []string, onResult func(int)) {
	a.presentConfirmation(&confirmation{options: options, icons: icons, onResult: onResult})
}

func (a *App) presentConfirmation(item *confirmation) {
	if a.ctx.Err() != nil || a.confirmation.Peek() != nil || a.screenLock.checking.Peek() || a.screenLock.unavailable.Peek() || a.backupRestoring.Peek() {
		item.resolve(0)
		return
	}
	if a.screenLock.locked.Peek() && !item.allowWhenLocked {
		item.resolve(0)
		return
	}
	a.confirmation.Set(item)
}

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
		choose := func(choice int) {
			if pending.Peek() == item {
				item.choice = choice
				pending.Set(nil)
			}
		}
		ui.OnCleanup(func() {
			item.resolve(item.choice)
		})
		if item.render != nil {
			item.render(body, choose)
			return
		}
		detail := opts.Detail
		var feedback func()
		if len(opts.DestructiveButtons) != 0 && detail != "" {
			list, warning, found := strings.Cut(detail, "\n\n")
			if !found {
				list, warning = "", detail
			}
			detail = list
			feedback = func() { dialogWarning(warning, "") }
		}
		a.renderDialog(body, dialogLayout{
			title: func() string { return opts.Title }, close: func() { choose(0) },
			cancelLabel: func() string { return opts.Buttons[0] },
			content: func() {
				lines := strings.Split(opts.Message, "\n")
				dialogTarget(lines[0], lines[1:]...)
				if detail != "" {
					text := ui.Text(detail).Style(s.BreakAll(true))
					if feedback != nil {
						text.Style(s.Font("monospace"), s.FontSize(13))
					}
				}
			},
			feedback: feedback,
			actions: func() {
				for index := 1; index < len(opts.Buttons); index++ {
					choice := index
					icon := "check"
					if choice <= len(item.icons) {
						icon = item.icons[choice-1]
					}
					action := a.namedAction(ui.PrimaryButton(""), icon, func() string { return opts.Buttons[choice] })
					if slices.Contains(opts.DestructiveButtons, choice) {
						action.Style(destructiveAction)
					}
					action.OnClick(func() { choose(choice) })
				}
			},
		})
	})
}
