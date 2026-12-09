package app

import (
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// section is the ids of the page's section id, as shown.
func (f *fixture) section(id string) []string {
	for _, s := range mui.Untrack(f.live.page).Sections {
		if s.ID == id {
			var ids []string
			for _, t := range s.Tasks {
				ids = append(ids, t.ID)
			}
			return ids
		}
	}
	return nil
}

// handle is where a row's ≡ is: at its right end.
func (f *fixture) handle(title string) mui.Point {
	f.t.Helper()
	r := f.at(mui.RoleListItem, title)
	return mui.Point{X: r.X + r.W - 10, Y: r.Y + r.H/2}
}

// top and bottom are a point in a row's top and bottom halves.
func (f *fixture) top(title string) mui.Point {
	r := f.at(mui.RoleListItem, title)
	return mui.Point{X: r.X + r.W/2, Y: r.Y + 4}
}

func (f *fixture) bottom(title string) mui.Point {
	r := f.at(mui.RoleListItem, title)
	return mui.Point{X: r.X + r.W/2, Y: r.Y + r.H - 4}
}

func TestListReorderByHandle(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	if got := f.section("section-none"); !slices.Equal(got, []string{"t02", "t04", "t05", "t07", "t20"}) {
		t.Fatalf("未分组 shows %v", got)
	}
	if _, ok := f.tt.AccessNamed("拖动排序"); !ok {
		t.Fatal("no ≡")
	}
	// 整理需求文档 by its ≡ onto the top half of the first row: first.
	f.tt.Drag(f.handle("整理需求文档"), f.top("申报个税专项扣除"))
	f.settle()
	if got := f.section("section-none"); !slices.Equal(got, []string{"t20", "t02", "t04", "t05", "t07"}) {
		t.Errorf("after the first drag: %v", got)
	}
	// Elsewhere and back, then again, several times.
	for i, step := range []struct {
		from, onto string
		below      bool
		want       []string
	}{
		{"申报个税专项扣除", "部门周会", true, []string{"t20", "t04", "t05", "t07", "t02"}},
		{"官网改版上线", "报销十一月的差旅费", false, []string{"t20", "t05", "t04", "t07", "t02"}},
		{"整理需求文档", "部门周会", false, []string{"t05", "t04", "t20", "t07", "t02"}},
	} {
		f.openView("今天")
		f.openView("工作")
		to := f.top(step.onto)
		if step.below {
			to = f.bottom(step.onto)
		}
		f.tt.Drag(f.handle(step.from), to)
		f.settle()
		if got := f.section("section-none"); !slices.Equal(got, step.want) {
			t.Errorf("drag %d after switching views: %v, want %v", i+1, got, step.want)
		}
	}
	// By its ≡ a task stays in its group.
	f.tt.Drag(f.handle("报销十一月的差旅费"), f.top("评审设计稿的第二版"))
	f.settle()
	if got := f.task("t04"); got.SectionID.OK {
		t.Errorf("by its ≡ t04 went to %v", got.SectionID)
	}
	// Escape cancels.
	f.tt.Press(f.handle("部门周会"), 0)
	f.tt.MoveTo(f.top("官网改版上线"))
	f.tt.Key(0, mui.KeyEscape)
	f.tt.Release(f.top("官网改版上线"))
	f.settle()
	if got := f.section("section-none"); !slices.Equal(got, []string{"t05", "t04", "t20", "t07", "t02"}) {
		t.Errorf("after Escape: %v", got)
	}
	f.clean()
}

func TestListDragIntoGroups(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	// The row (not its ≡) into another section, before its row.
	f.tt.Drag(mid(f.at(mui.RoleListItem, "报销十一月的差旅费")), f.top("评审设计稿的第二版"))
	f.settle()
	if got := f.task("t04"); got.SectionID != domain.Some("s-doing") {
		t.Errorf("t04 is in %v", got.SectionID)
	}
	if got := f.section("section-s-doing"); !slices.Equal(got, []string{"t04", "t03"}) {
		t.Errorf("进行中 shows %v", got)
	}
	// 最近7天 by day: onto 今天's group, the day changes, the time stays.
	f.openView("最近7天")
	f.tt.Drag(mid(f.at(mui.RoleListItem, "跑步 5 公里")), mid(f.at(mui.RoleListItem, "给阳台的花浇水")))
	f.settle()
	if got := f.task("t13"); got.DueDate != domain.Some(today) || got.DueTime != domain.Some(7*60) {
		t.Errorf("t13 is on %v at %v", got.DueDate, got.DueTime)
	}
	// Into its own group, out of 自定义 order: nothing.
	before := f.task("t11")
	f.tt.Drag(mid(f.at(mui.RoleListItem, "读完《置身事内》")), mui.Point{X: 600, Y: mid(f.at(mui.RoleListItem, "读完《置身事内》")).Y + 2})
	f.settle()
	if got := f.task("t11"); got.DueDate != before.DueDate || got.SortOrder != before.SortOrder {
		t.Error("a drop in its own group changed it")
	}
	f.clean()
}

func TestListHandlePutsTheViewInOrder(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	// 今天 is by time: its ≡ puts it in 自定义 order, keeping the order shown.
	day := "day-" + today.Key()
	was := f.section(day)
	if len(was) < 3 {
		t.Fatalf("今天 shows %v", was)
	}
	f.tt.Drag(f.handle("超市：牛奶、鸡蛋、面包"), f.top("官网改版上线"))
	f.settle()
	if got := f.settings.ViewPrefs(domain.SmartView(domain.SmartKindToday)).Sort; got != domain.Some(domain.TaskSortManual) {
		t.Errorf("今天 is sorted %v", got)
	}
	want := slices.Clone(was)
	want = slices.DeleteFunc(want, func(id string) bool { return id == "t09" })
	at := slices.Index(want, "t05")
	want = slices.Insert(want, at, "t09")
	if got := f.section(day); !slices.Equal(got, want) {
		t.Errorf("今天 shows %v, want %v (was %v)", got, want, was)
	}
	f.clean()
}

func TestSidebarDrop(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	drop := func(title, item string) {
		t.Helper()
		f.tt.Drag(mid(f.at(mui.RoleListItem, title)), mid(f.at(mui.RoleTreeItem, item)))
		f.settle()
	}
	drop("给阳台的花浇水", "购物")
	if got := f.task("t06"); got.ListID != "shop" {
		t.Errorf("t06 is in %q", got.ListID)
	}
	f.has("已移到“购物”")
	drop("部门周会", "明天")
	if got := f.task("t07"); got.DueDate != domain.Some(today.AddDays(1)) || got.DueTime != domain.Some(10*60) {
		t.Errorf("t07 is on %v at %v", got.DueDate, got.DueTime)
	}
	f.has("已改到明天")
	drop("整理家里的旧衣服", "家")
	if got := f.task("t01"); !slices.Contains(got.Tags, "家") {
		t.Errorf("t01's tags %v", got.Tags)
	}
	drop("申报个税专项扣除", "已完成")
	if got := f.task("t02"); got.Status != domain.TaskStatusDone {
		t.Errorf("t02 is %v", got.Status)
	}
	f.has("已完成 1 个任务")
	drop("超市：牛奶、鸡蛋、面包", "垃圾桶")
	if got := f.task("t09"); !got.TrashedAt.OK {
		t.Error("t09 isn't in the trash")
	}
	f.has("已把 1 个任务移到垃圾桶")
	// 最近7天 takes nothing.
	before := f.task("t03")
	drop("评审设计稿的第二版", "最近7天")
	if got := f.task("t03"); got.DueDate != before.DueDate || got.ListID != before.ListID {
		t.Error("a drop on 最近7天 changed it")
	}
	// From the board too.
	f.live.lay.setLayout("list:work", string(data.ListLayoutBoard))
	f.openView("工作")
	drop("整理需求文档", "生活")
	if got := f.task("t20"); got.ListID != "life" {
		t.Errorf("from the board t20 is in %q", got.ListID)
	}
	f.clean()
}
