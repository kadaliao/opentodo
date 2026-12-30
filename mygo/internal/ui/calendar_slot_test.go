package ui

import "testing"

// The stretch of a day a press takes as it is dragged, as the Swift
// version's (CalendarInteractionTests): the quarter pressed and on to the
// nearest one, up or down, within the day.
func TestDraggedSlot(t *testing.T) {
	y := func(h, m int) float32 { return calY(h*60 + m) }
	for _, c := range []struct {
		what       string
		from, to   float32
		start, end int
	}{
		{"down", y(14, 0) + 1, y(15, 30), 14 * 60, 15*60 + 30},
		{"down, to the nearest quarter", y(14, 5), y(15, 20), 14 * 60, 15*60 + 15},
		{"up", y(14, 5), y(13, 0), 13 * 60, 14*60 + 15},
		{"up, to the nearest quarter", y(14, 20), y(13, 10), 13*60 + 15, 14*60 + 30},
		{"not away from the quarter pressed", y(14, 20), y(14, 25), 14*60 + 15, 14*60 + 30},
		{"nowhere", y(9, 0), y(9, 0), 9 * 60, 9*60 + 15},
		{"past midnight", y(22, 0) + 1, y(24, 0) + 300, 22 * 60, 24 * 60},
		{"past the day's start", y(1, 0) + 1, -80, 0, 75},
		{"at the day's foot", y(24, 0), y(24, 0), 23*60 + 45, 24 * 60},
	} {
		if start, end := draggedSlot(c.from, c.to); start != c.start || end != c.end {
			t.Errorf("%s: %s-%s, want %s-%s", c.what, calClock(start), calClock(end), calClock(c.start), calClock(c.end))
		}
	}
}

func TestSwipeTurn(t *testing.T) {
	for _, c := range []struct {
		dx, dy float32
		want   int
	}{
		{-60, 20, 1}, {60, -20, -1}, {-900, 0, 1}, {40, 0, 0}, {60, 70, 0}, {0, 200, 0},
	} {
		if got := swipeTurn(c.dx, c.dy); got != c.want {
			t.Errorf("by %v, %v: %d, want %d", c.dx, c.dy, got, c.want)
		}
	}
}
