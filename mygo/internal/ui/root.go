// Package ui is the interface, drawn by MyGo's native UI.
package ui

import (
	"time"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"
)

// Root is the content of the main window: the shell, showing the demo's
// tasks until internal/data is wired in.
func Root() mygo.Content {
	return mui.View(func() {
		Shell(NewDemo(time.Now()).Model())
	})
}
