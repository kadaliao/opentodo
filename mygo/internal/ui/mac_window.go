package ui

// The Mac window's chrome, as the Swift app's (Shell/MacShell.swift, a
// NavigationSplitView on macOS 26): no title bar of its own, the traffic
// lights inside the sidebar's panel, which runs to the top of the window,
// with the button that hides the sidebar beside them; the bars at the top
// of the list and the detail drag the window. Windows and Linux keep the
// system's title bar: there mui.Current().TitleBar() is zero and nothing
// here shows.

import (
	"runtime"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// WindowChrome sets the main window's chrome for the system goos
// (runtime.GOOS): on a Mac the title bar is hidden and the traffic lights
// sit in the sidebar; elsewhere it leaves o as it is.
func WindowChrome(goos string, o *mygo.WindowOptions) {
	if goos != "darwin" {
		return
	}
	o.TitleBarStyle = mygo.TitleBarHidden
	// The red light's centre 26 points from the window's left and top
	// edges, as the Swift app's.
	o.TrafficLightPosition = &mygo.Point{X: 19, Y: 20}
	// The material the sidebar shows (mac_glass.go).
	o.Vibrancy = macMaterial
}

// macTopBar is the height of the sidebar's row of the traffic lights.
const macTopBar = 35

// chrome is a window's: the room its controls take and whether the
// sidebar is hidden (显示 › 隐藏边栏, ⌃⌘S).
type chrome struct {
	bar    mui.Reader[mui.TitleBar]
	hidden *mui.Signal[bool]
	// glassOn: the sidebar's card shows the window's material
	// (mac_glass.go); nil until glass.
	glassOn func() bool
	// searching: the search panel is open (mac_search.go).
	searching *mui.Signal[bool]
}

// chromes holds each window's chrome by its TitleBar signal, the one a
// window's views all get: the list's bar finds the sidebar's state there
// without it being handed down.
var chromes sync.Map

// macChrome: the main window's title bar is hidden (WindowChrome); tests
// set it.
var macChrome = runtime.GOOS == "darwin"

// SetMacLook has the windows made from now on look as on a Mac (on) or as
// on Windows and Linux, and returns what it was: the tests of each look
// use it, whatever system they run on.
func SetMacLook(on bool) (was bool) {
	was, macChrome = macChrome, on
	return was
}

// newChrome makes the chrome of the window being built and keeps the
// sidebar-hiding key (⌃⌘S, as the system's); nil but on a Mac.
func newChrome() *chrome {
	if !macChrome {
		return nil
	}
	ch := &chrome{bar: mui.Current().TitleBar(), hidden: mui.NewSignal(false), searching: mui.NewSignal(false)}
	chromes.Store(ch.bar, ch)
	mui.OnCleanup(func() { chromes.Delete(ch.bar) })
	mui.Shortcut(mui.Cmd|mui.Ctrl, mui.KeyS, ch.toggle)
	return ch
}

// windowChrome is the chrome of the window being built, nil outside a
// Shell.
func windowChrome() *chrome {
	if v, ok := chromes.Load(mui.Current().TitleBar()); ok {
		return v.(*chrome)
	}
	return nil
}

// on reports whether the window draws its own title bar (a Mac's, not in
// full screen).
func (ch *chrome) on() bool { return ch != nil && ch.bar.Get().Height > 0 }

func (ch *chrome) toggle() { ch.hidden.Set(!ch.hidden.Peek()) }

// sidebarShown reports whether the sidebar shows: not when hidden.
func (ch *chrome) sidebarShown() bool { return ch == nil || !ch.hidden.Get() }

// toggleButton is the button showing or hiding the sidebar
// (sidebar.left).
func (ch *chrome) toggleButton() {
	PlainButton("显示或隐藏边栏", ch.toggle, func() { Icon("panel-left", 19, TextPrimary).Style(s.Opacity(0.72)) }).
		Tooltip("显示或隐藏边栏").
		Style(s.Width(29), s.Height(28), s.Radius(8), s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
			s.Hover(s.Background(SidebarHover)))
}

// sidebarTop is the sidebar's top row under a hidden title bar: the room
// of the traffic lights, dragging the window, and the button hiding the
// sidebar at its end.
func (ch *chrome) sidebarTop() {
	if ch == nil {
		return
	}
	mui.Show(ch.on, func() {
		mui.Row().DragWindow().Style(s.Height(macTopBar), s.NoShrink(true), s.Align(s.Center), s.Justify(s.End),
			s.Padding(0, 9, 0, 0)).Children(ch.toggleButton)
	})
}

// headerLead goes first in the bar at the top of the list (or a module):
// while the sidebar is hidden under a hidden title bar, the room of the
// traffic lights and the button showing the sidebar again.
func headerLead() {
	ch := windowChrome()
	if ch == nil {
		return
	}
	mui.Show(func() bool { return ch.on() && ch.hidden.Get() }, func() {
		mui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(4), s.Margin(0, 4, 0, 0)).Children(func() {
			mui.Box().Style(s.Dynamic(func() s.Attr { return s.Width(max(ch.bar.Get().Left-12, 0)) }))
			ch.toggleButton()
		})
	})
}

// dragsWindow makes e, a bar at the top of the window, drag it where the
// window has no title bar of its own (a Mac's); elsewhere it is e.
func dragsWindow(e mui.Element) mui.Element {
	if windowChrome() == nil {
		return e
	}
	return e.DragWindow()
}

// macBlank is a field's placeholder text, blank in a Mac window, where the
// Swift app's fields in a form show none (their label is hidden, and with
// it the prompt).
func macBlank(text string) string {
	if windowChrome() != nil {
		return ""
	}
	return text
}
