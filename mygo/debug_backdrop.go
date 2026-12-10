//go:build otdebug

package main

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// backdropColors are the backdrop's stripes, left to right, each 120
// points wide: what a material over them lets through is known.
var backdropColors = []string{"#E53935", "#FDD835", "#1E88E5", "#43A047", "#000000", "#FFFFFF", "#8E24AA", "#FB8C00"}

// backdropWindow is a frameless window of coloured stripes at the screen's
// top left, under the shot window (-OTBackdrop): it takes no focus and
// stays in the background, as the shot window does.
func backdropWindow() *mygo.Window {
	const stripe = 120
	n := len(backdropColors)
	return mygo.NewWindow(mygo.WindowOptions{
		Title: "Backdrop", Frameless: true, DisableFocus: true, SkipTaskbar: true,
		X: 0, Y: 0, Width: stripe * n * 2, Height: 1600,
		Content: mui.View(func() {
			mui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				for i := range n * 2 {
					mui.Box().Style(s.Width(stripe), s.Height(s.Fill), s.NoShrink(true), s.Background(s.Hex(backdropColors[i%n])))
				}
			})
		}),
	})
}
