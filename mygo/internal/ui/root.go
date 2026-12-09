// Package ui is the interface, drawn by MyGo's native UI.
package ui

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// Root is the content of the main window.
func Root() mygo.Content {
	return mui.View(func() {
		mui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			mui.Text("OpenTodo").Style(s.FontSize(26), s.FontWeight(s.Bold))
		})
	})
}
