package ui

// A finger moving sideways on the calendar turns its page, one page for a
// swipe however long or quick: on the hours (the day, 3-day and week
// views), their headings and all-day row, and on the phone's small month
// (PhoneMonth's drag in CalendarMonths.swift, compactSwipe in
// TimeGrid.swift). Moving up or down still scrolls the hours, and a swipe
// clicks nothing: neither the task nor the empty hour it began on.
//
// MyGo gives a finger moving sideways to the innermost element that takes
// it (DragAxis), ending the press of what is inside that: a task's, a
// day's. An element that takes the press itself keeps its own click,
// though, so the hours look at moved before starting a task.

import (
	"math"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// calTurn is how far a finger moves sideways for the calendar to turn a
// page.
const calTurn = 50

// calFinger is a finger on the calendar, from its press to its lift.
type calFinger struct {
	from mui.Point
	// on: a finger is down (a mouse swipes nothing).
	on bool
	// moved: it went further than a tap does.
	moved bool
}

// swipeTurn is the page a finger that moved by dx, dy turns to: 1 the next
// (to the left), -1 the one before, 0 none (too short, or more up or down
// than sideways).
func swipeTurn(dx, dy float32) int {
	w, h := math.Abs(float64(dx)), math.Abs(float64(dy))
	switch {
	case w < calTurn || w <= h:
		return 0
	case dx < 0:
		return 1
	}
	return -1
}

// byFinger reports whether a press is a finger's: all are on a phone, on a
// computer those of its touch screen.
func (cv *calView) byFinger(ev mui.PointerEvent) bool {
	return cv.phone || ev.Pointer == mui.PointerTouch
}

// swiped follows a finger, and turns the page as it lifts.
func (cv *calView) swiped(ev mui.PointerEvent) {
	fg := &cv.finger
	switch ev.Kind {
	case mui.PointerPress:
		*fg = calFinger{from: ev.Window, on: cv.byFinger(ev)}
	case mui.PointerMove:
		if fg.on && apart(ev.Window, fg.from) >= calInPlace {
			fg.moved = true
		}
	case mui.PointerRelease:
		if !fg.on {
			return
		}
		fg.on = false
		if by := swipeTurn(ev.Window.X-fg.from.X, ev.Window.Y-fg.from.Y); by != 0 && cv.cal.Page != nil {
			fg.moved = true
			cv.cal.Page(by)
		}
	case mui.PointerCancel:
		fg.on = false
	}
}

// apart is how far two points are from each other.
func apart(a, b mui.Point) float64 {
	return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))
}

// swipes has a finger moving sideways on el, or on what is in it, turn the
// calendar's page, on a phone. (On a computer the tasks in it drag, and its
// touch screen's fingers swipe on the hours alone.)
func (cv *calView) swipes(el mui.Element) {
	if cv.phone {
		el.OnPointer(cv.swiped).DragAxis(s.Horizontal)
	}
}
