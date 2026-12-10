package main

import (
	"runtime"

	"github.com/egoist/mygo"

	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// mainWindowOptions are the main window's options, before its content and
// the state of this launch (hidden at login): its size, its limits and
// the platform's chrome (ui.WindowChrome: on a Mac, the title bar hidden
// and the traffic lights in the sidebar, as the Swift app's window).
func mainWindowOptions() mygo.WindowOptions {
	o := mygo.WindowOptions{
		Title:     "OpenTodo",
		Width:     1100,
		Height:    720,
		MinWidth:  360,
		MinHeight: 480,
		StateKey:  "main",
	}
	ui.WindowChrome(runtime.GOOS, &o)
	return o
}
