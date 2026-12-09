package app

import (
	"strings"
	"testing"

	mui "github.com/egoist/mygo/ui"
)

// On a phone a finger moving sideways scrolls the timeline's days, also
// on the space below the last lane: with titled lanes (a list with
// sections) that is most of the screen, painted as days, and a swipe there
// did nothing (seen on the emulator, 2026-12-09).
func TestPhoneTimelineSwipesBelowTheLanes(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedLayouts)
	f.timelineOn("list:work", "week")
	month := func() string {
		for _, it := range f.tt.AccessAll() {
			if strings.HasPrefix(it.Name, "202") && strings.HasSuffix(it.Name, "月") {
				return it.Name
			}
		}
		return ""
	}
	start := month()
	if start == "" {
		t.Fatal("no month in the header")
	}
	c := f.canvas()
	below := mui.Point{X: c.X + c.W*0.8, Y: c.Y + c.H - 40}
	for range 12 {
		f.tt.Drag(below, mui.Point{X: below.X - 250, Y: below.Y})
	}
	f.settle()
	if got := month(); got == start {
		t.Fatalf("still %s after swiping below the lanes", got)
	}
}
