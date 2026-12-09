package app

import (
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
)

// boardKeys are the board's columns, in order.
func (f *fixture) boardKeys() []string {
	var keys []string
	for _, c := range f.boardData().Columns {
		keys = append(keys, c.Key)
	}
	return keys
}

// A section's column dragged by its top goes before or after the column
// it is let go over; 未分组 stays first, and its own top drags nothing.
func TestBoardColumnsDragByTheirTops(t *testing.T) {
	f := newFixture(t, 1700, 800, false, seedLayouts)
	f.openView("工作")
	f.setLayout("看板")
	if got := f.boardKeys(); !slices.Equal(got, []string{"none", "s-doing", "s-wait"}) {
		t.Fatalf("columns %v", got)
	}
	top := func(name string) mui.Point {
		r := f.at(mui.RoleHeading, name)
		return mui.Point{X: r.X + 4, Y: r.Y + r.H/2}
	}
	// The right half of a column, by its heading (columns are 272 wide).
	right := func(name string) mui.Point {
		r := f.at(mui.RoleHeading, name)
		return mui.Point{X: r.X + 200, Y: r.Y + 200}
	}
	// 进行中 onto the right half of 等反馈: after it, a line showing where.
	f.tt.Press(top("进行中"), 0)
	f.tt.MoveTo(mui.Point{X: top("进行中").X + 40, Y: top("进行中").Y + 10})
	f.tt.MoveTo(right("等反馈"))
	f.tt.Frame()
	f.has("放在这里")
	golden.Match(t, f.tt, "testdata/board-column-drag-1700-light.png")
	f.tt.Release(right("等反馈"))
	f.settle()
	if got := f.boardKeys(); !slices.Equal(got, []string{"none", "s-wait", "s-doing"}) {
		t.Errorf("after the drag: %v", got)
	}
	f.hasNot("放在这里")
	// Back, onto 未分组: first of the sections.
	f.tt.Drag(top("进行中"), right("未分组"))
	f.settle()
	if got := f.boardKeys(); !slices.Equal(got, []string{"none", "s-doing", "s-wait"}) {
		t.Errorf("back: %v", got)
	}
	// 未分组's top drags nothing.
	f.tt.Drag(top("未分组"), right("进行中"))
	f.settle()
	if got := f.boardKeys(); !slices.Equal(got, []string{"none", "s-doing", "s-wait"}) {
		t.Errorf("未分组 moved: %v", got)
	}
	f.clean()
}
