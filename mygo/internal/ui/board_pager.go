package ui

// A phone's board turns a column at a time. The strip snaps to the
// columns (ScrollSnap), but MyGo lets a fling glide on and only then rests
// at the nearest column: a quick swipe went past one or two (seen on the
// emulator, 2026-12-09), and MyGo has no “stop at every place” (CSS's
// scroll-snap-stop: always). So a finger on a column pans the strip itself
// (DragAxis: the strip never gets the finger, so nothing flings), and as
// it lifts the strip glides to the next column that way, or back to where
// it was for a short move. What a finger does on the strip's own margins
// still scrolls it, snapping.

import (
	"math"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// pageTurn is how far a finger moves for the board to turn a column.
const pageTurn = 32

// boardPager pans a phone's strip of columns.
type boardPager struct {
	scroll *mui.ScrollState
	// width is a column's width; gap the room between two.
	width func() float32
	gap   float32
	// rest is the stop the strip rests at between swipes.
	rest float32
	// The press: where the finger was, where the strip was (MyGo tells
	// of the press once the finger has moved a little, and the strip may
	// have moved with it).
	x0, scroll0 float32
	pressed     bool
}

// stops are where the strip rests: each column's start, and the end
// (添加分组), within what it scrolls.
func (p *boardPager) stops() []float32 {
	maxX := p.scroll.MaxX()
	step := p.width() + p.gap
	var out []float32
	for x := float32(0); x < maxX-0.5 && step > 0; x += step {
		out = append(out, x)
	}
	return append(out, maxX)
}

// nearest is the index of the stop nearest x.
func nearest(stops []float32, x float32) int {
	best := 0
	for i, st := range stops {
		if math.Abs(float64(st-x)) < math.Abs(float64(stops[best]-x)) {
			best = i
		}
	}
	return best
}

// target is where the strip goes once a finger moved it to x: one stop
// on from where it rested that way, or back for a short move.
func (p *boardPager) target(x float32) float32 {
	stops := p.stops()
	i := nearest(stops, p.rest)
	switch moved := x - p.rest; {
	case moved >= pageTurn && i < len(stops)-1:
		i++
	case moved <= -pageTurn && i > 0:
		i--
	}
	return stops[i]
}

// follow has a column pan the strip under a finger moving sideways.
func (p *boardPager) follow(el mui.Element) {
	// Scrolled some other way (a wheel, the strip's margins): it rests
	// where it snapped.
	mui.Watch(p.scroll.Scrolling, func(on, _ bool) {
		if !on && !p.pressed {
			stops := p.stops()
			p.rest = stops[nearest(stops, p.scroll.X())]
		}
	})
	el.OnPointer(func(ev mui.PointerEvent) {
		switch ev.Kind {
		case mui.PointerPress:
			p.x0, p.scroll0, p.pressed = ev.Window.X, p.scroll.X(), true
		case mui.PointerMove:
			if p.pressed {
				p.scroll.ScrollTo(p.at(ev.Window.X), 0)
			}
		case mui.PointerRelease, mui.PointerCancel:
			if p.pressed {
				p.pressed = false
				x := p.rest
				if ev.Kind == mui.PointerRelease {
					x = p.at(ev.Window.X)
				}
				p.rest = p.target(x)
				p.scroll.ScrollTo(p.rest, 0, mui.Smooth)
			}
		}
	}).DragAxis(s.Horizontal)
}

// at is where the strip is with the finger at x.
func (p *boardPager) at(x float32) float32 {
	return min(max(p.scroll0-(x-p.x0), 0), p.scroll.MaxX())
}
