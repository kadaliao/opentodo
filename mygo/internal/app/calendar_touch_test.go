package app

import (
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// finger moves a finger from one point to another in steps, and lifts it.
func (f *fixture) finger(from, to mui.Point) {
	f.t.Helper()
	f.tt.FingerDown(from)
	const steps = 6
	for i := 1; i <= steps; i++ {
		f.tt.Advance(16 * time.Millisecond)
		f.tt.FingerMove(mui.Point{X: from.X + (to.X-from.X)*float32(i)/steps, Y: from.Y + (to.Y-from.Y)*float32(i)/steps})
		f.tt.Frame()
	}
	f.tt.FingerUp(to)
	f.tt.Advance(2 * time.Second) // a fling
	f.settle()
}

func off(p mui.Point, dx, dy float32) mui.Point { return mui.Point{X: p.X + dx, Y: p.Y + dy} }

// hours is the hour grid: a point of it at a minute of today's column. It
// opens at 7:00, 10 DIPs above it.
func (f *fixture) hours(x float32, minute int) mui.Point {
	f.t.Helper()
	it, ok := f.tt.AccessNamed("时间")
	if !ok {
		f.t.Fatal("no hour grid")
	}
	return mui.Point{X: x, Y: it.Bounds.Y + 10 + float32(minute-7*60)/60*48}
}

// newTaskField is a button of the new task's panel, and of nothing else
// here (the field's placeholder is no text to look for).
const newTaskField = "取消"

// A finger moving sideways turns a page of the phone's calendar, and
// nothing else: one page however far, no task started or opened, no day
// picked.
func TestCalendarPhoneSwipes(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.openCalendar()
	shows := func(what string, from domain.Day, days int) {
		t.Helper()
		if r := f.calRange(); r.Start != from || r.Length() != days {
			t.Errorf("%s: %s and %d days show, want %s and %d", what, r.Start.Key(), r.Length(), from.Key(), days)
		}
		f.hasNot(newTaskField, "子任务")
	}

	// The small month: from a day, which isn't picked.
	thu := mid(f.at(mui.RoleButton, "12月10日"))
	f.finger(thu, off(thu, -120, 10))
	f.has("2027年1月")
	f.finger(thu, off(thu, 120, -10))
	f.has("2026年12月")
	f.finger(thu, off(thu, 40, 0)) // too short
	f.finger(thu, off(thu, 60, 70))
	f.has("2026年12月", "今天, 周一", "部门周会")

	for _, c := range []struct {
		mode string
		days int
	}{{"日", 1}, {"3天", 3}} {
		f.setMode(c.mode)
		start := f.calRange().Start
		shows(c.mode, start, c.days)
		at := f.hours(220, 13*60)
		f.finger(at, off(at, -150, 20))
		shows(c.mode+" to the left", start.AddDays(c.days), c.days)
		f.finger(at, off(at, 330, 0))
		shows(c.mode+" back, however far", start, c.days)
		f.finger(at, off(at, 40, 0))
		shows(c.mode+" too short", start, c.days)
		// The headings and the all-day row, from a cell that a tap would
		// start a task on.
		cell := mid(f.at(mui.RoleButton, "12月7日 周一 全天"))
		f.finger(cell, off(cell, 100, 5))
		shows(c.mode+" on the all-day row", start.AddDays(-c.days), c.days)
		f.finger(cell, off(cell, -100, 5))
		shows(c.mode+" and back", start, c.days)
	}

	// From a task: it doesn't open.
	const meeting = "部门周会，上午10:00"
	f.setMode("日")
	week := mid(f.at(mui.RoleButton, meeting))
	f.finger(week, off(week, -100, 0))
	shows("from a task", day(1), 1)
	f.finger(week, off(week, 100, 0))
	shows("back", day(0), 1)

	// Up and down scrolls the hours, and turns no page.
	at := f.hours(220, 13*60)
	was := f.at(mui.RoleButton, meeting).Y
	f.finger(at, off(at, 30, -120))
	shows("scrolled", day(0), 1)
	if now := f.at(mui.RoleButton, meeting).Y; now >= was {
		t.Errorf("the hours didn't scroll: 部门周会 from y %v to %v", was, now)
	}
	f.clean()
}

// A tap on an empty hour still starts a task at its half hour.
func TestCalendarPhoneTapToAdd(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.openCalendar()
	f.setMode("日")
	at := f.hours(220, 14*60+10)
	f.finger(at, off(at, -100, 0))
	f.finger(at, off(at, 100, 0))
	f.tt.FingerDown(at)
	f.tt.Advance(60 * time.Millisecond)
	f.tt.FingerUp(at)
	f.settle()
	f.has("今天, 周一 下午2:00", newTaskField)
	f.clean()
}
