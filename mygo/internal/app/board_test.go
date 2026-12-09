package app

import (
	"context"
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// seedLayouts is the screenshots' data with two sections in 工作, a task in
// each, and a task of 工作 without a date.
func seedLayouts(t *testing.T, r *data.TaskRepo) {
	seedScreens(t, r)
	ctx := context.Background()
	id := must[string](t)
	id(r.AddSection(ctx, "work", "进行中", domain.Some("s-doing")))
	id(r.AddSection(ctx, "work", "等反馈", domain.Some("s-wait")))
	if err := r.PlaceTask(ctx, "t03", domain.Some("s-doing"), nil); err != nil {
		t.Fatal(err)
	}
	if err := r.PlaceTask(ctx, "t08", domain.Some("s-wait"), nil); err != nil {
		t.Fatal(err)
	}
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("t20"), Title: "整理需求文档", ListID: "work"}))
}

// openView clicks the sidebar's item named name.
func (f *fixture) openView(name string) {
	f.t.Helper()
	f.clickAt(mui.RoleTreeItem, name)
}

// setLayout picks a layout in 显示选项.
func (f *fixture) setLayout(name string) {
	f.t.Helper()
	f.click("显示选项")
	f.choose(name)
}

// within is the element of role labelled label inside r.
func (f *fixture) within(r mui.Rect, role mui.AccessRole, label string) mui.Rect {
	f.t.Helper()
	for _, it := range f.tt.AccessAll() {
		if it.Role == role && it.Name == label && it.Bounds.X >= r.X && it.Bounds.X+it.Bounds.W <= r.X+r.W+0.5 &&
			it.Bounds.Y >= r.Y && it.Bounds.Y+it.Bounds.H <= r.Y+r.H+0.5 {
			return it.Bounds
		}
	}
	for _, it := range f.tt.AccessAll() {
		if it.Name == label {
			f.t.Logf("%q: %v %v", label, it.Role, it.Bounds)
		}
	}
	f.t.Fatalf("no %q in %v", label, r)
	return mui.Rect{}
}

func (f *fixture) boardData() ui.BoardData { return mui.Untrack(f.live.lay.board) }

// cards are a column's cards' ids.
func (f *fixture) cards(key string) []string {
	for _, c := range f.boardData().Columns {
		if c.Key == key {
			var ids []string
			for _, r := range c.Cards {
				ids = append(ids, r.ID)
			}
			return ids
		}
	}
	return nil
}

func TestLayoutChoicePersists(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	// 今天 offers a list or a timeline.
	f.click("显示选项")
	menu := f.tt.Menu()
	if !slices.Contains(menu, "时间线") || slices.Contains(menu, "看板") {
		t.Errorf("今天's 显示选项: %v", menu)
	}
	f.tt.CloseMenu()
	// 工作 offers all three.
	f.openView("工作")
	f.setLayout("看板")
	if got := f.settings.ViewPrefs(domain.ListView("work")).Layout; got != data.ListLayoutBoard {
		t.Errorf("stored %q", got)
	}
	if _, ok := f.tt.AccessNamed("看板"); !ok {
		t.Error("no board")
	}
	// The board has no grouping and no 显示已完成.
	f.click("显示选项")
	if menu := f.tt.Menu(); slices.Contains(menu, "显示已完成") || slices.ContainsFunc(menu, func(s string) bool { return len(s) > 9 && s[:9] == "分组：" }) {
		t.Errorf("the board's 显示选项: %v", menu)
	}
	f.tt.CloseMenu()
	// Elsewhere and back: still a board; the next launch too.
	f.openView("今天")
	f.openView("工作")
	if _, ok := f.tt.AccessNamed("看板"); !ok {
		t.Error("the board went")
	}
	g := f.reopen(1280, 800)
	g.openView("工作")
	if _, ok := g.tt.AccessNamed("看板"); !ok {
		t.Error("not a board after reopening")
	}
	g.setLayout("列表")
	if _, ok := g.tt.AccessNamed("看板"); ok {
		t.Error("still a board")
	}
	f.clean()
}

func TestBoardColumns(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	f.setLayout("看板")
	var keys []string
	for _, c := range f.boardData().Columns {
		keys = append(keys, c.Key)
	}
	if !slices.Equal(keys, []string{"none", "s-doing", "s-wait"}) {
		t.Fatalf("columns %v", keys)
	}
	if got := f.cards("s-doing"); !slices.Equal(got, []string{"t03"}) {
		t.Errorf("进行中 has %v", got)
	}
	if got := f.cards("none"); !slices.Equal(got, []string{"t02", "t04", "t05", "t07", "t20"}) {
		t.Errorf("未分组 has %v", got)
	}
	f.has("未分组", "进行中", "等反馈", "添加分组", "子任务 2/5")
	// A card dragged onto the top half of another column's card: in that
	// section, before it.
	doing := f.at(mui.RoleGroup, "进行中")
	from := mid(f.at(mui.RoleListItem, "申报个税专项扣除"))
	card := f.within(doing, mui.RoleListItem, "评审设计稿的第二版")
	f.tt.Drag(from, mui.Point{X: card.X + card.W/2, Y: card.Y + 4})
	f.settle()
	if got := f.task("t02"); got.SectionID != domain.Some("s-doing") {
		t.Errorf("t02 is in %v", got.SectionID)
	}
	if got := f.cards("s-doing"); !slices.Equal(got, []string{"t02", "t03"}) {
		t.Errorf("进行中 has %v", got)
	}
	if a, b := f.task("t02"), f.task("t03"); a.SortOrder >= b.SortOrder {
		t.Errorf("orders %v, %v", a.SortOrder, b.SortOrder)
	}
	// Within the column: to the end.
	doing = f.at(mui.RoleGroup, "进行中")
	from = mid(f.within(doing, mui.RoleListItem, "申报个税专项扣除"))
	f.tt.Drag(from, mui.Point{X: doing.X + doing.W/2, Y: doing.Y + doing.H - 20})
	f.settle()
	if got := f.cards("s-doing"); !slices.Equal(got, []string{"t03", "t02"}) {
		t.Errorf("reordered, 进行中 has %v", got)
	}
	// Into an empty part of 等反馈: at its end.
	wait := f.at(mui.RoleGroup, "等反馈")
	f.tt.Drag(mid(f.at(mui.RoleListItem, "部门周会")), mui.Point{X: wait.X + wait.W/2, Y: wait.Y + wait.H - 30})
	f.settle()
	if got := f.cards("s-wait"); !slices.Equal(got, []string{"t08", "t07"}) {
		t.Errorf("等反馈 has %v", got)
	}
	// Escape cancels a drag.
	from = mid(f.at(mui.RoleListItem, "报销十一月的差旅费"))
	f.tt.Press(from, 0)
	f.tt.MoveTo(mui.Point{X: from.X + 40, Y: from.Y + 10})
	f.tt.MoveTo(mid(f.at(mui.RoleGroup, "等反馈")))
	f.tt.Key(0, mui.KeyEscape)
	f.tt.Release(mid(f.at(mui.RoleGroup, "等反馈")))
	f.settle()
	if got := f.task("t04"); got.SectionID.OK {
		t.Errorf("after Escape t04 is in %v", got.SectionID)
	}
	f.clean()
}

func TestBoardAddRenameDeleteColumns(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedLayouts)
	f.openView("工作")
	f.setLayout("看板")
	// A card added in 进行中.
	f.click("在“进行中”里添加任务")
	f.typeIn("添加任务", "画原型 #设计")
	got, ok := f.titled("画原型")
	if !ok || got.SectionID != domain.Some("s-doing") || got.ListID != "work" || !slices.Contains(got.Tags, "设计") {
		t.Errorf("added %+v", got)
	}
	// The field stays for the next; Escape closes it.
	if !f.tt.Focused("添加任务") {
		t.Error("the field went")
	}
	f.tt.Key(0, mui.KeyEscape)
	f.settle()
	if _, ok := f.tt.AccessNamed("添加任务"); ok {
		t.Error("the field is still there")
	}
	// 重命名.
	menu := f.within(f.at(mui.RoleGroup, "进行中"), mui.RoleMenuButton, "分组操作")
	f.tt.ClickAt(mid(menu))
	f.tt.Frame()
	if m := f.tt.Menu(); !slices.Equal(m, []string{"重命名", "右移", "-", "删除分组"}) {
		t.Errorf("the first section's menu: %v", m)
	}
	f.choose("重命名")
	f.has("重命名分组")
	for range 3 {
		f.tt.Key(0, mui.KeyBackspace)
	}
	f.tt.Type("开发中")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	sections := f.live.derived.Peek().sectionsByList["work"]
	if i := slices.IndexFunc(sections, func(s domain.ListSection) bool { return s.ID == "s-doing" }); i < 0 || sections[i].Name != "开发中" {
		t.Errorf("sections %+v", sections)
	}
	// 右移: after 等反馈.
	f.tt.ClickAt(mid(f.within(f.at(mui.RoleGroup, "开发中"), mui.RoleMenuButton, "分组操作")))
	f.tt.Frame()
	f.choose("右移")
	var keys []string
	for _, c := range f.boardData().Columns {
		keys = append(keys, c.Key)
	}
	if !slices.Equal(keys, []string{"none", "s-wait", "s-doing"}) {
		t.Errorf("after 右移: %v", keys)
	}
	// 删除分组: its tasks stay in the list, without a section.
	f.tt.ClickAt(mid(f.within(f.at(mui.RoleGroup, "等反馈"), mui.RoleMenuButton, "分组操作")))
	f.tt.Frame()
	f.choose("删除分组")
	f.has("删除分组“等反馈”？", "分组里的任务会留在清单里，归到“未分组”。")
	f.click("删除")
	if got := f.task("t08"); got.SectionID.OK || got.ListID != "work" || got.TrashedAt.OK {
		t.Errorf("t08 after deleting its section: %+v", got)
	}
	if f.tt.HasText("等反馈") {
		t.Error("等反馈 still shows")
	}
	f.clean()
}

func TestBoardGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
	}{
		{"board-1280-light", 1280, 800, false},
		{"board-1280-dark", 1280, 800, true},
		{"board-390-light", 390, 844, false},
	} {
		f := newFixture(t, c.w, c.h, c.dark, seedLayouts)
		f.live.lay.setLayout("list:work", "board")
		f.live.current.Set("list:work")
		f.settle()
		if c.w >= 1000 {
			f.clickAt(mui.RoleListItem, "官网改版上线")
		}
		f.tt.MoveTo(mui.Point{X: 1, Y: c.h - 1})
		f.settle()
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}
