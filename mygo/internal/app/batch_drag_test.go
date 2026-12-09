package app

// Dragging picked tasks together (batch_drag.go): in the list (into
// another group, by ≡ within one), onto the sidebar, on the board and the
// timeline; the board's and timeline's picking and batch bar.

import (
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// pickAt Ctrl-clicks (or with mods) the item at r.
func (f *fixture) pickAt(mods mui.Modifiers, r mui.Rect) {
	f.t.Helper()
	f.tt.HoldModifiers(mods)
	f.tt.ClickAt(mid(r))
	f.tt.HoldModifiers(0)
	f.settle()
}

// pickBar Ctrl-clicks a timeline bar on its title: after a narrow bar
// (whose middle is its checkbox), near the start of a wide one.
func (f *fixture) pickBar(title string) {
	f.t.Helper()
	r := f.at(mui.RoleListItem, title)
	p := mui.Point{X: r.X + r.W + 24, Y: r.Y + r.H/2}
	if r.W > 100 {
		p.X = r.X + 60
	}
	f.tt.HoldModifiers(mui.Cmd)
	f.tt.ClickAt(p)
	f.tt.HoldModifiers(0)
	f.settle()
}

func TestPickedDragInList(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	f.clickWith(mui.Cmd, "报销十一月的差旅费")
	f.clickWith(mui.Cmd, "部门周会")
	if got := f.pickedIDs(); !slices.Equal(got, []string{"t04", "t07"}) {
		t.Fatalf("picked %v", got)
	}
	// One of them (the second) onto 进行中's row: both go, in the order
	// shown, before it.
	f.tt.Drag(mid(f.at(mui.RoleListItem, "部门周会")), f.top("评审设计稿的第二版"))
	f.settle()
	if got := f.section("section-s-doing"); !slices.Equal(got, []string{"t04", "t07", "t03"}) {
		t.Errorf("进行中 shows %v", got)
	}
	if got := f.section("section-none"); !slices.Equal(got, []string{"t02", "t05", "t20"}) {
		t.Errorf("未分组 shows %v", got)
	}
	// Still picked: by its ≡, within 进行中, to the end.
	f.tt.Drag(f.handle("报销十一月的差旅费"), f.bottom("评审设计稿的第二版"))
	f.settle()
	if got := f.section("section-s-doing"); !slices.Equal(got, []string{"t03", "t04", "t07"}) {
		t.Errorf("by ≡, 进行中 shows %v", got)
	}
	// A task not picked drags alone.
	f.tt.Drag(mid(f.at(mui.RoleListItem, "整理需求文档")), f.top("评审设计稿的第二版"))
	f.settle()
	if got := f.section("section-s-doing"); !slices.Equal(got, []string{"t20", "t03", "t04", "t07"}) {
		t.Errorf("alone, 进行中 shows %v", got)
	}
	// Onto the sidebar: both to 生活.
	f.tt.Drag(mid(f.at(mui.RoleListItem, "报销十一月的差旅费")), mid(f.at(mui.RoleTreeItem, "生活")))
	f.settle()
	for _, id := range []string{"t04", "t07"} {
		if got := f.task(id); got.ListID != "life" {
			t.Errorf("%s is in %q", id, got.ListID)
		}
	}
	if got := f.task("t03"); got.ListID != "work" {
		t.Errorf("t03 moved to %q", got.ListID)
	}
	f.has("已把 2 个任务移到“生活”")
	f.clean()
}

func TestPickedDragOnBoard(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	f.setLayout("看板")
	// Ctrl picks a card, Shift picks the cards between in the board's order.
	f.pickAt(mui.Cmd, f.at(mui.RoleListItem, "申报个税专项扣除"))
	f.pickAt(mui.Shift, f.at(mui.RoleListItem, "官网改版上线"))
	if got := f.pickedIDs(); !slices.Equal(got, []string{"t02", "t04", "t05"}) {
		t.Fatalf("picked %v", got)
	}
	if got := f.live.selected.Peek(); got != "" {
		t.Errorf("a pick opened %q", got)
	}
	f.has("已选择 3 项")
	// One of them into 等反馈: all three, in the board's order.
	wait := f.at(mui.RoleGroup, "等反馈")
	f.tt.Drag(mid(f.at(mui.RoleListItem, "报销十一月的差旅费")), mui.Point{X: wait.X + wait.W/2, Y: wait.Y + wait.H - 30})
	f.settle()
	if got := f.cards("s-wait"); !slices.Equal(got, []string{"t08", "t02", "t04", "t05"}) {
		t.Errorf("等反馈 has %v", got)
	}
	// Ctrl+A picks every card; a plain click opens one and stops picking.
	f.press(mui.Cmd, mui.KeyA)
	if got := len(f.pickedIDs()); got != 7 {
		t.Errorf("Ctrl+A picked %d", got)
	}
	f.tt.ClickAt(mid(f.at(mui.RoleListItem, "部门周会")))
	f.settle()
	if got := f.live.selected.Peek(); got != "t07" || len(f.pickedIDs()) != 0 {
		t.Errorf("a click: open %q, picked %v", got, f.pickedIDs())
	}
	f.clean()
}

func TestPickedDragOnTimeline(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	f.setLayout("时间线")
	f.click("周")
	f.pickBar("官网改版上线")
	f.pickBar("写第四季度工作总结")
	if got := f.pickedIDs(); !slices.Equal(got, []string{"t05", "t08"}) {
		t.Fatalf("picked %v", got)
	}
	f.has("已选择 2 项")
	t08 := f.task("t08")
	// 官网改版上线 two days on, in its own lane (未分组): both move two days
	// keeping their time and span, and both take on the lane, as Swift's
	// one placeOnTimeline with the lead's lane does.
	p := mid(f.at(mui.RoleListItem, "官网改版上线"))
	f.tt.Drag(p, mui.Point{X: p.X + 2*36, Y: p.Y})
	f.settle()
	if got := f.task("t05"); got.DueDate != domain.Some(today) || got.Duration != domain.Some(5*1440) || got.SectionID.OK {
		t.Errorf("t05: %v for %v in %v", got.DueDate, got.Duration, got.SectionID)
	}
	if got := f.task("t08"); got.DueDate != domain.Some(today.AddDays(2)) || got.DueTime != t08.DueTime || got.SectionID.OK {
		t.Errorf("t08: %v at %v in %v", got.DueDate, got.DueTime, got.SectionID)
	}
	// Both onto 无日期.
	tray, _ := f.tt.AccessNamed("无日期")
	f.tt.Drag(mid(f.at(mui.RoleListItem, "写第四季度工作总结")), mid(tray.Bounds))
	f.settle()
	for _, id := range []string{"t05", "t08"} {
		if got := f.task(id); got.DueDate.OK {
			t.Errorf("%s is still due %v", id, got.DueDate)
		}
	}
	f.clean()
}

func TestPickedLayoutGoldens(t *testing.T) {
	for _, c := range []struct {
		name   string
		w, h   float32
		layout string
	}{
		{"batch-board-900", 900, 700, "看板"},
		{"batch-timeline-1280", 1280, 800, "时间线"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, c.w, c.h, false, seedLayouts)
			f.openView("工作")
			f.setLayout(c.layout)
			if c.layout == "时间线" {
				f.click("周")
			}
			if c.layout == "时间线" {
				f.pickBar("官网改版上线")
				f.pickBar("部门周会")
			} else {
				f.pickAt(mui.Cmd, f.at(mui.RoleListItem, "官网改版上线"))
				f.pickAt(mui.Cmd, f.at(mui.RoleListItem, "部门周会"))
			}
			if c.w < 1000 {
				f.has("2 项")
			} else {
				f.has("已选择 2 项")
			}
			f.tt.MoveTo(mui.Point{X: 2, Y: c.h - 2})
			f.settle()
			golden.Match(t, f.tt, "testdata/"+c.name+".png")
		})
	}
}
