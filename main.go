package main

import (
	"context"
	_ "embed"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/desktop"
)

//go:embed resources/icon.png
var appIcon []byte

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	app := desktop.New(ctx)
	defer app.Close()
	defer cancel()
	var window *mygo.Window
	mygo.App.OnSecondInstance(func([]string, string) {
		if window == nil {
			return
		}
		if window.IsMinimized() {
			window.Restore()
		}
		window.Show()
		window.Focus()
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			app.ShowWindow()
		}
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if e.SessionEnding {
			app.BeginForceQuit()
		} else {
			app.RequestQuit()
		}
	})
	mygo.App.OnWindowAllClosed(mygo.App.Quit)
	mygo.App.WhenReady(func() {
		window = mygo.NewWindow(mygo.WindowOptions{
			Title:         "devingPanel",
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 44,
			Width: 1200, Height: 800,
			MinWidth: 390, MinHeight: 460,
			StateKey: "main",
			Content:  ui.View(app.View),
		})
		if err := window.SetIcon(appIcon); err != nil {
			log.Printf("set window icon: %v", err)
		}
		window.OnClosed(func() { window = nil; mygo.App.Quit() })
		app.SetIcon(appIcon)
		app.Start(window)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
