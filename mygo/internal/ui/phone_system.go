package ui

import (
	"math"
	"runtime"

	mui "github.com/egoist/mygo/ui"
)

// What a phone's system asks of the window (Android; iOS has the Swift
// client).

// phoneOS: the app runs on a phone's system, whose bars and keyboard
// cover the window's edges.
const phoneOS = runtime.GOOS == "android" || runtime.GOOS == "ios"

// keyboardAtLeast tells the keyboard from the system's bars in the
// window's inset at the bottom, in DIPs, as MyGo's mobile.BottomBar does.
const keyboardAtLeast = 120

// keyboardUp reports whether the on-screen keyboard covers the bottom of
// the window, given its safe area (Context.SafeArea).
func keyboardUp(in mui.Insets) bool { return in.Bottom > keyboardAtLeast }

// followTextScale has a phone's content follow the system's font size
// (Android's 字体大小): the app gives its type sizes in DIPs, so the
// content zooms by the system's scale, as far as phoneZoom allows. Only on
// a phone: desktops keep their sizes.
func followTextScale() {
	if !phoneOS {
		return
	}
	c := mui.Current()
	size := c.Size()
	zoom := func() float32 {
		// The window's own width, in its DIPs: the same at any zoom.
		return phoneZoom(c.Preferences().TextScale, size.Get().Width*c.Zoom())
	}
	c.SetZoom(mui.Untrack(zoom))
	mui.Watch(zoom, func(z, _ float32) { c.SetZoom(z) })
}

// Bounds of the zoom for the font size, and the narrowest the content may
// get from it, in DIPs: a phone's single column wants about 340.
const (
	minTextZoom   = 0.85
	maxTextZoom   = 1.3
	minZoomedWide = 340
)

// phoneZoom is the zoom for the system's text scale on a window width DIPs
// wide: the scale, within minTextZoom and maxTextZoom, no larger than
// leaves the content minZoomedWide wide (but never below 1 for that), in
// steps of 0.05.
func phoneZoom(scale, width float32) float32 {
	if scale <= 0 {
		return 1
	}
	z := min(max(scale, minTextZoom), maxTextZoom)
	if z > 1 && width > 0 {
		z = max(1, min(z, width/minZoomedWide))
	}
	return float32(math.Round(float64(z)*20) / 20)
}

// drawPhoneMenus has a phone draw the menus of ContextMenu and Menu in the
// window. Android's own (PopupMenu) is one flat list: MyGo writes a
// submenu's items as “分组：时间 › 按时间”, and shows the emoji of
// “📥 收集箱” in the system's font. Drawn, the submenus open as submenus,
// as Swift's do on the iPhone.
func drawPhoneMenus() {
	if p, ok := menuPresentation(phoneOS); ok {
		mui.Current().SetMenuPresentation(p)
	}
}

// menuPresentation is how a window on a phone (or not) shows its menus;
// false to leave the system's default.
func menuPresentation(phone bool) (mui.MenuPresentation, bool) {
	if phone {
		return mui.PopoverMenus, true
	}
	return mui.SystemMenus, false
}
