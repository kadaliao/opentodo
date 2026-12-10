package ui

// The scroll bars of a Mac set to show them always (a mouse plugged in, or
// 显示滚动条：始终): as AppKit's, which the Swift app has, they show while
// the content overflows and take room beside it. Elsewhere, and on a Mac
// showing them while scrolling, MyGo's show over the content as the pointer
// moves there.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// legacyScrollers: the bars always show (systemLegacyScrollers); tests set
// it.
var legacyScrollers = systemLegacyScrollers()

// legacyBar is the room a legacy bar takes beside the content.
const legacyBar = 17

var legacyScrollbar = mui.ScrollbarStyle{
	TrackWidth: 11, ThumbWidth: 11, Radius: 5.5, Flush: true, MinLength: 32,
	Track: s.LightDark(s.RGBA(0, 0, 0, 0.05), s.RGBA(255, 255, 255, 0.06)),
	Thumb: s.LightDark(s.RGBA(0, 0, 0, 0.52), s.RGBA(255, 255, 255, 0.45)),
	Hover: s.LightDark(s.RGBA(0, 0, 0, 0.6), s.RGBA(255, 255, 255, 0.55)),
}

// scrollGutter is the room to keep at the right of a scroll view's content
// for its bar: legacyBar with legacy bars, and on a Mac, whose lists keep
// that room for the bar whichever kind shows (the Swift app's sidebar and
// task list end 17 points short of their right edge); else 0.
func scrollGutter() float32 {
	if legacyScrollers || macChrome {
		return legacyBar
	}
	return 0
}

// systemBars gives e, a scroll view, the system's kind of bars: with
// legacy ones, bars that stay, inset by right from its right edge.
func systemBars(e mui.Element, right float32) mui.Element {
	if !legacyScrollers {
		return e
	}
	return e.KeepScrollbars(true).ScrollbarStyle(legacyScrollbar).ScrollbarInsets(s.Pad(0, right, 0, 0))
}
