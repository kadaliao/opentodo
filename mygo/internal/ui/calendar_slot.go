package ui

// A press on the empty hours of a day (PressDrag on the DayColumn of
// TimeGrid.swift): a click starts a task at that half hour; dragged up or
// down with a mouse, or with a finger that held still first, it takes a
// stretch of the day, and letting go starts a task as long as that. A
// finger that moves before it held scrolls the hours, or turns the page
// (calendar_swipe.go).
//
// A finger held gets its moves up and down with DragAxis, as a row of the
// task list does (drag_phone.go). That gives an element one direction
// alone: when the finger has gone further sideways than up or down, MyGo
// takes the press from the day's column and gives it to the first element
// around it that takes sideways moves, the box around the columns
// (dayColumns), which goes on with the drag; and back.

import (
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// calSlot is a stretch of a day, in minutes; the zero value is none.
type calSlot struct {
	Day        string
	Start, End int
}

// calHours is the press on the empty hours.
type calHours struct {
	day string
	col mui.Element
	// y is where it went down, in the column.
	y float32
	// hold stops the wait for a finger to have held still.
	hold func()
	// drags: moving drags a stretch — with a mouse from the press on, with
	// a finger once it held.
	drags bool
	// lifted: a finger held; passing: MyGo took it from one element, to
	// give it to another or to end it.
	lifted, passing bool
}

// draggedSlot is the stretch of the day a press at y dragged to `to` takes,
// in DIPs from midnight: the quarter of an hour pressed, and on to the one
// nearest the pointer, down or up; at least 15 minutes, within the day
// (CalendarLogic.draggedSlot).
func draggedSlot(y, to float32) (start, end int) {
	quarter := func(v float64) int { return int(v) * 15 }
	pressed := min(max(quarter(math.Floor(float64(y)/calHour*4)), 0), 24*60-15)
	near := min(max(quarter(math.Round(float64(to)/calHour*4)), 0), 24*60)
	return min(pressed, near), max(pressed+15, near)
}

// onHours follows a press on the empty hours of day, whose column is col;
// or, from the box around the columns, one that is passed to it.
func (cv *calView) onHours(day string, col mui.Element, ev mui.PointerEvent) {
	h := &cv.hours
	if ev.Kind == mui.PointerPress {
		if h.passing {
			h.passing = false // the same finger
			return
		}
		cv.endHours()
	}
	if !h.lifted {
		cv.swiped(ev)
	}
	switch ev.Kind {
	case mui.PointerPress:
		if ev.Button != 0 || day == "" {
			return
		}
		*h = calHours{day: day, col: col, y: ev.Y, drags: !cv.byFinger(ev)}
		if !h.drags {
			h.hold = cv.c.After(liftDelay, func() {
				h.hold = nil
				h.drags, h.lifted = true, true
				col.DragAxis(s.Vertical)
				mygo.Haptics.Medium()
			})
		}
	case mui.PointerMove:
		if h.drags {
			cv.dragSlot(ev)
		} else if cv.finger.moved {
			h.stopHold()
		}
	case mui.PointerRelease:
		v := cv.slot.Peek()
		cv.endHours()
		if v.Day != "" && cv.cal.AddTask != nil {
			cv.newTask.Set(calNew{Day: v.Day, Minute: v.Start, Length: v.End - v.Start})
		}
	case mui.PointerCancel:
		if !h.lifted {
			cv.endHours()
			return
		}
		h.passing = true
		cv.c.Post(func() {
			if h.passing {
				cv.endHours() // to nothing: the system took it
			}
		})
	}
}

// dragSlot takes the stretch up to where the pointer is.
func (cv *calView) dragSlot(ev mui.PointerEvent) {
	h := &cv.hours
	_, y, ok := h.col.WindowToLocal(ev.Window.X, ev.Window.Y)
	if !ok || cv.slot.Peek().Day == "" && math.Abs(float64(y-h.y)) < calInPlace {
		return
	}
	cv.finger.moved = true // letting go clicks nothing
	start, end := draggedSlot(h.y, y)
	cv.slot.Set(calSlot{Day: h.day, Start: start, End: end})
}

// endHours ends the press: up and down scrolls again.
func (cv *calView) endHours() {
	h := &cv.hours
	h.stopHold()
	if h.lifted {
		h.col.DragAxis(s.Horizontal)
	}
	*h = calHours{}
	cv.slot.Set(calSlot{})
}

func (h *calHours) stopHold() {
	if h.hold != nil {
		h.hold()
		h.hold = nil
	}
}

// slotShown is the stretch to show on day: the one being dragged, or the
// one a task is being started for.
func (cv *calView) slotShown() calSlot {
	if v := cv.slot.Get(); v.Day != "" {
		return v
	}
	if n := cv.newTask.Get(); n.Length > 0 {
		return calSlot{Day: n.Day, Start: n.Minute, End: n.Minute + n.Length}
	}
	return calSlot{}
}

// slotBox is that stretch on day's column, and from when to when it is.
func (cv *calView) slotBox(day string) {
	mui.Show(func() bool { return cv.slotShown().Day == day }, func() {
		mui.Box().Style(s.Position(s.Absolute), s.Left(1), s.Right(2),
			s.Top(func() float32 { return calY(cv.slotShown().Start) }),
			s.Height(func() float32 { v := cv.slotShown(); return calY(v.End - v.Start) }),
			s.Radius(4), s.Background(Accent.Alpha(0.2)), s.BorderWidth(1), s.BorderColor(Accent), s.Padding(0, 4)).
			IgnoreInput(true).Children(func() {
			mui.Text(func() string { v := cv.slotShown(); return calClock(v.Start) + "-" + calClock(v.End) }).
				Style(s.FontSize(10), s.LineHeight(1), s.FontFeatures("tnum"), s.FontWeight(s.Semibold), s.TextColor(Accent), s.NoWrap(true))
		})
	})
}
