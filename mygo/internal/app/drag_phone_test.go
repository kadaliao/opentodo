package app

import (
	"slices"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// openPhoneView shows a view on a phone: back to the views, then its row.
func (f *fixture) openPhoneView(name string) {
	f.t.Helper()
	if _, ok := f.tt.AccessByRole(mui.RoleButton, "返回"); ok {
		f.click("返回")
	}
	f.clickAt(mui.RoleButton, name)
}

// liftAndDrag holds a finger on from until the row lifts, then moves it
// to to in steps and lets go there; between the steps and before letting
// go, shot runs (nil: nothing).
func (f *fixture) liftAndDrag(from, to mui.Point, shot func()) {
	f.tt.FingerDown(from)
	f.tt.Advance(350 * time.Millisecond)
	f.tt.Frame()
	const steps = 8
	for i := 1; i <= steps; i++ {
		f.tt.FingerMove(mui.Point{X: from.X + (to.X-from.X)*float32(i)/steps, Y: from.Y + (to.Y-from.Y)*float32(i)/steps})
		f.tt.Frame()
	}
	if shot != nil {
		shot()
	}
	f.tt.FingerUp(to)
	f.settle()
}

// A finger held on a row lifts it, and then drags it: in order within its
// group, and into another group, which it takes on.
func TestPhoneLongPressDragsInTheList(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedLayouts)
	f.openPhoneView("工作")
	if got := f.section("section-none"); !slices.Equal(got, []string{"t02", "t04", "t05", "t07", "t20"}) {
		t.Fatalf("未分组 shows %v", got)
	}
	// 整理需求文档 to the top of 未分组.
	f.liftAndDrag(mid(f.at(mui.RoleListItem, "整理需求文档")), f.top("申报个税专项扣除"), func() {
		f.has("放在这里")
		golden.Match(t, f.tt, "testdata/drag-phone.png")
	})
	if got := f.section("section-none"); !slices.Equal(got, []string{"t20", "t02", "t04", "t05", "t07"}) {
		t.Errorf("after the drag: %v", got)
	}
	f.hasNot("放在这里")
	// Letting go of a drag opens nothing.
	if f.tt.HasText("任务详情") {
		t.Error("the drag opened the task")
	}
	// Into 进行中, before 评审设计稿的第二版: it takes the section on.
	f.liftAndDrag(mid(f.at(mui.RoleListItem, "报销十一月的差旅费")), f.top("评审设计稿的第二版"), nil)
	if got := f.task("t04"); got.SectionID != domain.Some("s-doing") {
		t.Errorf("t04 is in %v", got.SectionID)
	}
	if got := f.section("section-s-doing"); !slices.Equal(got, []string{"t04", "t03"}) {
		t.Errorf("进行中 shows %v", got)
	}
	f.clean()
}

// A finger that moves before the row lifts scrolls, and drags nothing; one
// held still past the long press opens the row's menu, as before.
func TestPhoneFingerScrollsOrOpensTheMenu(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedLayouts)
	f.openPhoneView("工作")
	was := f.section("section-none")
	row := mid(f.at(mui.RoleListItem, "整理需求文档"))
	f.tt.FingerDown(row)
	f.tt.Advance(50 * time.Millisecond)
	for i := 1; i <= 6; i++ {
		f.tt.FingerMove(mui.Point{X: row.X, Y: row.Y - float32(i)*30})
		f.tt.Frame()
	}
	f.tt.Advance(400 * time.Millisecond)
	f.tt.FingerUp(mui.Point{X: row.X, Y: row.Y - 180})
	f.tt.Advance(2 * time.Second)
	f.settle()
	f.hasNot("放在这里")
	if got := f.section("section-none"); !slices.Equal(got, was) {
		t.Errorf("a scroll moved tasks: %v", got)
	}
	if len(f.tt.Menu()) != 0 {
		t.Error("a scroll opened a menu")
	}

	// Held still: lifted, then the menu; nothing moves.
	row = mid(f.at(mui.RoleListItem, "部门周会"))
	f.tt.FingerDown(row)
	f.tt.Advance(700 * time.Millisecond)
	f.tt.Frame()
	if len(f.tt.Menu()) == 0 {
		t.Fatal("no menu for a long press")
	}
	f.tt.FingerUp(row)
	f.settle()
	f.hasNot("放在这里")
	f.tt.CloseMenu()
	f.settle()
	if got := f.section("section-none"); !slices.Equal(got, was) {
		t.Errorf("a long press moved tasks: %v", got)
	}
	f.clean()
}

// Near the list's foot the lifted row scrolls the list along.
func TestPhoneDragScrollsAtTheEdge(t *testing.T) {
	f := newFixture(t, 390, 600, false, seedLayouts)
	f.openPhoneView("工作")
	first := f.at(mui.RoleListItem, "申报个税专项扣除")
	from := mid(first)
	f.tt.FingerDown(from)
	f.tt.Advance(350 * time.Millisecond)
	f.tt.Frame()
	foot := mui.Point{X: from.X, Y: 600 - 110}
	for i := 1; i <= 8; i++ {
		f.tt.FingerMove(mui.Point{X: from.X, Y: from.Y + (foot.Y-from.Y)*float32(i)/8})
		f.tt.Frame()
	}
	before := f.at(mui.RoleListItem, "官网改版上线").Y
	f.tt.Advance(500 * time.Millisecond)
	f.tt.Frame()
	if after := f.at(mui.RoleListItem, "官网改版上线").Y; after >= before {
		t.Errorf("the list didn't scroll: 官网改版上线 from y %v to %v", before, after)
	}
	f.tt.FingerUp(foot)
	f.settle()
	f.clean()
}
