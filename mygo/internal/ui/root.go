// Package ui is the interface, drawn by MyGo's native UI.
package ui

import (
	"time"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"
)

// Root is a window's content showing the demo's tasks: for trying the
// screens without a database. The app shows the database's (internal/app).
func Root() mygo.Content {
	return mui.View(func() {
		Shell(NewDemo(time.Now()).Model())
	})
}
