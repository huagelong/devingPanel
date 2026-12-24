package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestHostDialogScrollAndBusy(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.page.Set(hosts)
			app.theme.Set(desktopTheme(width == 390))
			app.dataStatus.Set("ready")
			app.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(app.View, float32(width), 560)
			defer tester.Close()
			form := newHostForm(localstate.Host{ID: 1, Name: "web-1"})
			app.hosts.form.Set(form)
			tester.Frame()
			tester.Advance(300 * time.Millisecond)
			captureDesktopLayout(t, tester, fmt.Sprintf("host-edit-%d.png", width))
			header, foundTitle := tester.Find("编辑主机")
			save, foundSave := tester.Find("保存")
			first, foundField := tester.Find("名称")
			if !foundTitle || !foundSave || !foundField || header.Y < 0 || save.Y+save.H > 560 || save.X+save.W > float32(width) {
				t.Fatalf("unexpected host dialog bounds: %v %v %v", header, first, save)
			}
			tester.Scroll(ui.Point{X: first.X + 5, Y: first.Y + 5}, 0, 2000)
			tester.Advance(300 * time.Millisecond)
			afterTitle, _ := tester.Find("编辑主机")
			afterSave, _ := tester.Find("保存")
			note, foundNote := tester.Find("备注")
			if header != afterTitle || save != afterSave || !foundNote || note.Y <= header.Y+header.H || note.Y+note.H >= save.Y {
				t.Fatalf("scrolled dialog: title %v, note %v, save %v", afterTitle, note, afterSave)
			}
			form.busy.Set(true)
			tester.Frame()
			for _, label := range []string{"取消", "关闭"} {
				if bounds, ok := tester.Find(label); ok {
					tester.ClickAt(ui.Point{X: bounds.X + 5, Y: bounds.Y + 5})
				} else {
					t.Fatalf("missing %s", label)
				}
				if app.hosts.form.Peek() != form {
					t.Fatalf("%s closed a busy host form", label)
				}
			}
			form.busy.Set(false)
			tester.Frame()
			if err := tester.Click("取消"); err != nil || app.hosts.form.Peek() != nil {
				t.Fatalf("cancel did not close idle form: %v", err)
			}
		})
	}
}

func TestGroupDialogFooterCloseIcon(t *testing.T) {
	for _, width := range []int{1200, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := New(t.Context())
			app.compact.Set(width < 768)
			form := &hostGroupDialog{name: ui.NewSignal(""), editing: ui.NewSignal(""), rename: ui.NewSignal(""), issue: ui.NewSignal(""), busy: ui.NewSignal(false)}
			app.hosts.groupDialog.Set(form)
			tester := ui.NewTester(app.renderHostGroupDialog, float32(width), 600)
			defer tester.Close()
			tester.Advance(300 * time.Millisecond)
			var buttons []ui.Rect
			for _, item := range tester.AccessAll() {
				if item.Role == ui.RoleButton && item.Name == "关闭" {
					buttons = append(buttons, item.Bounds)
				}
			}
			if len(buttons) != 2 || buttons[1].Y <= buttons[0].Y || buttons[1].W != buttons[1].H || buttons[1].W < 36 {
				t.Fatalf("expected a square close button in the footer: %v", buttons)
			}
			footer := buttons[1]
			point := ui.Point{X: footer.X + footer.W/2, Y: footer.Y + footer.H/2}
			form.busy.Set(true)
			tester.Frame()
			tester.ClickAt(point)
			if app.hosts.groupDialog.Get() != form {
				t.Fatal("footer closed a busy group dialog")
			}
			form.busy.Set(false)
			tester.Frame()
			tester.ClickAt(point)
			if app.hosts.groupDialog.Get() != nil {
				t.Fatal("footer did not close the group dialog")
			}
		})
	}
}

func TestDialogLongTargetAndThreeChoices(t *testing.T) {
	app := New(t.Context())
	app.english.Set(true)
	app.compact.Set(true)
	app.docker.Set(dockerStatus{version: "test"})
	tester := ui.NewTester(app.View, 390, 560)
	defer tester.Close()
	path := strings.Repeat("long-project-path/", 7)
	options := mygo.MessageOptions{
		Title: "Unsaved project changes", Message: "web-1\n" + path,
		Detail:  "Switching projects discards unsaved changes.",
		Buttons: []string{"Cancel", "Discard changes", "Save and switch"}, DestructiveButtons: []int{1},
	}
	for index, label := range options.Buttons {
		chosen := -1
		app.showConfirmation(options, []string{"undo", "save"}, func(button int) { chosen = button })
		tester.Frame()
		tester.Advance(300 * time.Millisecond)
		if index == 0 {
			captureDesktopLayout(t, tester, "project-unsaved-390.png")
		}
		for _, text := range []string{options.Title, path, options.Detail, label} {
			bounds, ok := tester.Find(text)
			if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > 390 || bounds.Y+bounds.H > 560 {
				t.Fatalf("clipped %q: %v", text, bounds)
			}
		}
		if err := tester.Click(label); err != nil || chosen != index || app.confirmation.Peek() != nil {
			t.Fatalf("%s chose %d: %v", label, chosen, err)
		}
	}
}

func TestImageCleanupKeepsWarningVisible(t *testing.T) {
	app := New(t.Context())
	app.compact.Set(true)
	tester := ui.NewTester(app.confirmationDialog, 390, 560)
	defer tester.Close()
	images := make([]dockerImage, 50)
	for index := range images {
		images[index].Repository = "worker"
		images[index].Tag = fmt.Sprintf("version-%02d", index)
	}
	app.requestTagCleanup(localstate.Host{Name: "web-1", Address: "192.0.2.1", Port: 22}, "test", images)
	tester.Frame()
	tester.Advance(300 * time.Millisecond)
	warning := "只删除所选标签。对应的发布记录会保留，但无法再回滚。没有其他引用时，Docker 会删除镜像。"
	before, found := tester.Find(warning)
	button, hasButton := tester.Find("确认删除")
	if !found || !hasButton || before.Y < 0 || before.Y+before.H > button.Y || button.Y+button.H > 560 {
		t.Fatalf("warning %v or button %v clipped", before, button)
	}
	tester.Scroll(ui.Point{X: 160, Y: 210}, 0, 2000)
	tester.Advance(300 * time.Millisecond)
	after, _ := tester.Find(warning)
	if after != before {
		t.Fatalf("warning moved on scroll: %v -> %v", before, after)
	}
	captureDesktopLayout(t, tester, "image-list-390.png")
	tester.Key(0, ui.KeyEscape)
	if app.confirmation.Peek() != nil || app.containerBusy.Peek() {
		t.Fatal("escape must cancel cleanup")
	}
}

func TestExitConfirmationUnifiedDialog(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width float32
		dark  bool
	}{
		{name: "desktop-light", width: 1200, dark: false},
		{name: "compact-dark", width: 390, dark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New(t.Context())
			app.theme.Set(desktopTheme(tc.dark))
			app.compact.Set(tc.width < 768)
			app.release.busy.Set(true)
			destroyed := 0
			app.windowBehavior.destroyWindowFn = func() { destroyed++ }

			ev := &mygo.CloseEvent{}
			app.handleClose(ev)
			first := app.confirmation.Peek()
			if !ev.DefaultPrevented() || first == nil {
				t.Fatalf("expected unified exit confirmation: prevented=%v pending=%v", ev.DefaultPrevented(), first)
			}

			// 重复关闭不能覆盖已有确认弹窗。
			ev2 := &mygo.CloseEvent{}
			app.handleClose(ev2)
			if !ev2.DefaultPrevented() || app.confirmation.Peek() != first {
				t.Fatal("repeated handleClose replaced or cleared pending exit confirmation")
			}

			tester := ui.NewTester(app.View, tc.width, 560)
			defer tester.Close()
			tester.Frame()
			tester.Advance(300 * time.Millisecond)

			for _, text := range []string{"退出客户端？", "操作尚未结束，退出可能中断任务。", "取消", "确认退出"} {
				bounds, ok := tester.Find(text)
				if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > tc.width || bounds.Y+bounds.H > 560 {
					t.Fatalf("clipped or missing %q: ok=%v bounds=%+v", text, ok, bounds)
				}
			}

			if err := tester.Click("取消"); err != nil || app.confirmation.Peek() != nil || destroyed != 0 {
				t.Fatalf("cancel failed: err=%v pending=%v destroyed=%d", err, app.confirmation.Peek(), destroyed)
			}

			ev3 := &mygo.CloseEvent{}
			app.handleClose(ev3)
			tester.Frame()
			tester.Advance(300 * time.Millisecond)
			tester.Key(0, ui.KeyEscape)
			if app.confirmation.Peek() != nil || destroyed != 0 {
				t.Fatalf("escape must cancel exit: pending=%v destroyed=%d", app.confirmation.Peek(), destroyed)
			}

			ev4 := &mygo.CloseEvent{}
			app.handleClose(ev4)
			tester.Frame()
			tester.Advance(300 * time.Millisecond)
			if err := tester.Click("确认退出"); err != nil || app.confirmation.Peek() != nil || destroyed != 1 {
				t.Fatalf("confirm exit failed: err=%v pending=%v destroyed=%d", err, app.confirmation.Peek(), destroyed)
			}
		})
	}

	t.Run("lock-cancels-normal-dialog-and-allows-redacted-exit-dialog", func(t *testing.T) {
		app := New(t.Context())
		app.screenLock.config.Set(localstate.ScreenLock{Minutes: 5})
		destroyed := 0
		app.windowBehavior.destroyWindowFn = func() { destroyed++ }

		normalChoice := -1
		app.showConfirmation(mygo.MessageOptions{
			Title:   "普通确认",
			Message: "secret-project",
			Buttons: []string{"取消", "继续"},
		}, []string{"check"}, func(button int) { normalChoice = button })
		if app.confirmation.Peek() == nil {
			t.Fatal("expected normal confirmation to be shown")
		}

		// 锁屏后普通业务确认框必须被立即取消，不能穿透到锁屏之上。
		app.lockScreen()
		if !app.screenLock.locked.Peek() || app.confirmation.Peek() != nil || normalChoice != 0 {
			t.Fatalf("lockScreen did not cancel normal confirmation: locked=%v pending=%v choice=%d",
				app.screenLock.locked.Peek(), app.confirmation.Peek(), normalChoice)
		}

		// 锁屏下存在未保存项目修改时，退出确认仍使用共用弹窗且不暴露项目名。
		editor := makeProjectEditor(localstate.Project{ID: 1, Directory: t.TempDir()}, projectconfig.Manifest{Name: "secret-project"}, nil, nil)
		editor.environment.name.Set("API_TOKEN")
		app.projects.editor.Set(editor)

		ev := &mygo.CloseEvent{}
		app.handleClose(ev)
		if !ev.DefaultPrevented() || app.confirmation.Peek() == nil {
			t.Fatalf("expected locked exit confirmation: prevented=%v pending=%v", ev.DefaultPrevented(), app.confirmation.Peek())
		}

		tester := ui.NewTester(app.View, 390, 560)
		defer tester.Close()
		tester.Frame()
		tester.Advance(300 * time.Millisecond)
		if tester.HasText("secret-project") {
			t.Fatal("locked exit dialog leaked unsaved project name")
		}
		if !tester.HasText("退出客户端？") || !tester.HasText("退出会丢失未保存的修改。") {
			t.Fatal("missing exit confirmation text on locked screen")
		}
		if err := tester.Click("确认退出"); err != nil || app.confirmation.Peek() != nil || destroyed != 1 {
			t.Fatalf("locked confirm exit failed: err=%v pending=%v destroyed=%d", err, app.confirmation.Peek(), destroyed)
		}
	})
}
