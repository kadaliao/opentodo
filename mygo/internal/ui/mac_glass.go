package ui

// The Mac's sidebar over the system's material, as the Swift app's
// (MacShell.swift: the sidebar of a NavigationSplitView, Liquid Glass on
// macOS 26). The window has the material behind it (WindowChrome); it
// shows wherever nothing is drawn. Only the sidebar's card lets it
// through: the card draws no background, and around it a shadow as wide
// as the window, opaque and unblurred, paints the window's colour. A
// shadow shows only outside its box, so the card is a hole in it with the
// card's own corners, and the list and the detail draw over it.
// Elsewhere (Windows, Linux, phones; a Mac's window without its sidebar)
// the window is opaque, as before.

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// macMaterial is the main window's material on a Mac (WindowChrome): the
// sidebar's, as the Swift app's sidebar shows. The debug launch may
// choose another (-OTMaterial), to compare them.
var macMaterial = mygo.VibrancySidebar

// glassReach is how far the window's colour reaches around the card: past
// any window's edge.
const glassReach = 8000

var (
	// glassShadows are the card's: the window's colour all around it,
	// under the card's own soft shadow (sidebarPanel's).
	glassShadows = []s.BoxShadow{
		{Spread: glassReach, Color: WindowBackground},
		{Y: 1, Blur: 10, Color: s.LightDark(s.RGBA(0, 0, 0, 0.07), s.RGBA(0, 0, 0, 0.3))},
	}
	// glassCard is the card over the material: its tint (SidebarGlass),
	// and the window's colour around it.
	glassCard = s.Of(s.Background(SidebarGlass), s.Shadow(glassShadows))
	clearFill = s.Background(s.Transparent)
)

// glass starts showing the material behind the window's sidebar, while
// the window has it (Context.Vibrancy: a Mac's window, not one made
// without) and the sidebar shows as a card (cards: the layout has one).
func (ch *chrome) glass(cards func() bool) {
	if ch == nil {
		return
	}
	vibrant := mui.Current().Vibrancy()
	ch.glassOn = func() bool { return vibrant.Get() && !ch.hidden.Get() && cards() }
	// The theme paints the root: nothing, where the material shows.
	mui.Current().Root().Style(s.Dynamic(func() s.Attr {
		if ch.glassOn() {
			return clearFill
		}
		return s.Attr{}
	}))
}

// windowFill is the shell's background: the window's colour, or none
// where the sidebar's card paints it around itself (glass).
func (ch *chrome) windowFill() s.Attr {
	if ch == nil || ch.glassOn == nil {
		return s.Background(WindowBackground)
	}
	return s.Dynamic(func() s.Attr {
		if ch.glassOn() {
			return clearFill
		}
		return s.Background(WindowBackground)
	})
}

// sidebarCard is the style of the sidebar's card over the window's
// material, while it shows (glass); none otherwise.
func (ch *chrome) sidebarCard() s.Attr {
	if ch == nil || ch.glassOn == nil {
		return s.Of()
	}
	return s.Dynamic(func() s.Attr {
		if ch.glassOn() {
			return glassCard
		}
		return s.Attr{}
	})
}

// materialAppearance has the window's material follow 外观 (the app's
// appearance, not only its theme): the system draws it light or dark as
// the app is. Only in a window with one (a Mac's).
func materialAppearance(c *mui.Context, appearance string) {
	if !mui.Untrack(c.Vibrancy().Get) {
		return
	}
	switch appearance {
	case AppearanceLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case AppearanceDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
