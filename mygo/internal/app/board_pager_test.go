package app

import (
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
)

// A phone's board turns one column per swipe, however fast: a fling used
// to glide past the next column (seen on the emulator, 2026-12-09); a
// short move springs back; a swipe the other way goes back one.
func TestPhoneBoardTurnsAColumnPerSwipe(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedLayouts)
	f.live.lay.setLayout("list:work", "board")
	f.live.current.Set("list:work")
	f.settle()
	first := func() string {
		t.Helper()
		for _, n := range []string{"未分组", "进行中", "等反馈"} {
			if r, ok := f.tt.Find(n); ok && r.X > 0 && r.X < 40 {
				return n
			}
		}
		return ""
	}
	// swipe moves a finger by dx over steps of step, quickly.
	swipe := func(dx float32, steps int) {
		x := float32(200)
		f.tt.FingerDown(mui.Point{X: x, Y: 300})
		for i := 1; i <= steps; i++ {
			f.tt.Advance(4 * time.Millisecond)
			f.tt.FingerMove(mui.Point{X: x + dx*float32(i)/float32(steps), Y: 300})
		}
		f.tt.FingerUp(mui.Point{X: x + dx, Y: 300})
		for range 60 {
			f.tt.Advance(20 * time.Millisecond)
		}
	}
	if got := first(); got != "未分组" {
		t.Fatalf("starts at %q", got)
	}
	swipe(-250, 5) // a fling to the left: the next column, not past it
	if got := first(); got != "进行中" {
		t.Fatalf("a fling showed %q", got)
	}
	swipe(-20, 2) // too short: stays
	if got := first(); got != "进行中" {
		t.Fatalf("a short move showed %q", got)
	}
	swipe(-250, 5)
	if got := first(); got != "等反馈" {
		t.Fatalf("the second fling showed %q", got)
	}
	swipe(250, 5) // back one
	if got := first(); got != "进行中" {
		t.Fatalf("a fling back showed %q", got)
	}
	// A tap on a card still opens it.
	f.click("评审设计稿的第二版")
	f.has("子任务")
}
