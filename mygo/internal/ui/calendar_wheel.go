package ui

// The wheel over the month: a notch turns a month, down to the next one,
// up to the one before (this version's own; the Swift app has none). A
// touchpad sends many small scrolls instead, and on Windows goes on
// sending them after the fingers left it, with nothing to tell those by:
// a swipe turns one month, however far it goes.

import (
	"math"
	"time"

	mui "github.com/egoist/mygo/ui"
)

const (
	// calSwipe is how far a touchpad scrolls before the month turns, in
	// DIPs. A wheel that sends its notches in parts scrolls like one: a
	// whole notch is 50 on Linux, about 100 on Windows.
	calSwipe = 50
	// calSwipePause without a scroll ends a swipe: the next one turns
	// another month.
	calSwipePause = 200 * time.Millisecond
)

// pageWheel makes pages of the wheel's and a touchpad's scrolls. The zero
// value is ready to use.
type pageWheel struct {
	last   time.Time // the swipe's last scroll
	sum    float32   // how far it went the way it is going
	turned int       // the way it turned a page: 1, -1, or 0 not yet
}

// pages is how many pages a scroll by dy at now turns: 1 on, -1 back or 0.
// precise is a touchpad's scroll (mui.ScrollEvent), else a wheel's notch.
func (w *pageWheel) pages(dy float32, precise bool, now time.Time) int {
	if dy == 0 {
		return 0
	}
	way := 1
	if dy < 0 {
		way = -1
	}
	if !precise {
		*w = pageWheel{}
		return way
	}
	if now.Sub(w.last) > calSwipePause {
		*w = pageWheel{}
	}
	w.last = now
	if (w.sum < 0) != (dy < 0) {
		// The other way counts from here. What the swipe turned stays, so
		// that fingers slipping back as they lift don't turn it again.
		w.sum = 0
	}
	w.sum += dy
	if w.sum*float32(way) < calSwipe || w.turned == way {
		return 0
	}
	w.turned = way
	return way
}

// boardWheel turns the month with the wheel going up or down over body.
// Sideways, with a key held (Ctrl and Shift mean other things with the
// wheel), and while a task is dragged over the days, it does nothing.
func (cv *calView) boardWheel(body mui.Element) {
	var wheel pageWheel
	body.OnScroll(func(ev mui.ScrollEvent) bool {
		dx, dy := ev.Distance()
		if ev.Mods != 0 || cv.hoverDay.Peek() != "" || math.Abs(float64(dx)) > math.Abs(float64(dy)) {
			return false
		}
		if n := wheel.pages(dy, ev.Precise, mui.Current().Now()); n != 0 {
			cv.cal.Page(n)
		}
		return true
	})
}
