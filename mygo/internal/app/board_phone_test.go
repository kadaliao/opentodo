package app

import (
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
)

// A phone's board pages a column at a time (mandatory snapping), and its
// end, 添加分组, is a stop of its own: with only the column for the tasks
// without a section, the board always sprang back to it and 添加分组
// stayed cut off at the screen's edge (seen on the emulator, 2026-12-09).
func TestPhoneBoardReachesAddSection(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.live.lay.setLayout("list:work", "board")
	f.live.current.Set("list:work")
	f.settle()
	add := func() mui.Rect {
		t.Helper()
		it, ok := f.tt.AccessByRole(mui.RoleButton, "添加分组")
		if !ok {
			t.Fatal("no 添加分组")
		}
		return it.Bounds
	}
	// Cut off at the edge until the strip moves to it, and back.
	whole := float32(90)
	if b := add(); b.W >= whole {
		t.Fatalf("添加分组 %v shows whole before scrolling", b)
	}
	f.tt.Scroll(mui.Point{X: 200, Y: 400}, 300, 0)
	f.tt.Advance(time.Second)
	if b := add(); b.W < whole || b.X+b.W > 390 {
		t.Fatalf("添加分组 %v isn't whole on screen once scrolled to", b)
	}
	f.click("添加分组")
	f.has("确定") // the dialog
	f.tt.Key(0, mui.KeyEscape)
	f.settle()
	f.tt.Scroll(mui.Point{X: 200, Y: 400}, -300, 0)
	f.tt.Advance(time.Second)
	if b := add(); b.W >= whole {
		t.Fatalf("添加分组 %v still whole after scrolling back", b)
	}
}
