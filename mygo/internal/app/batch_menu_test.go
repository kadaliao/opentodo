package app

// The menu of a picked task while several are picked (AppModelTests'
// aPickedTasksMenuIsForAllThePickedOnes, aNewTagFromThePickedTasksMenuGoesOnAll,
// theDayPickedFromAMenuIsForAllThePickedOnes), the keys on the picked
// tasks, and the menu on a phone (a long press).

import (
	"slices"
	"strings"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// menuHas checks the open menu shows each of items (or, with not, none).
func (f *fixture) menuHas(not bool, items ...string) {
	f.t.Helper()
	menu := f.tt.Menu()
	for _, it := range items {
		if slices.Contains(menu, it) == not {
			f.t.Errorf("menu %v: %q there = %v", menu, it, !not)
		}
	}
}

// A task's own 复制, from its row and from the detail's 更多: the title, and
// the notes when it has any; nothing is added or opened.
func TestCopyFromATasksMenu(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("工作")
	before := len(f.tasks())
	f.rightClick("部门周会")
	menu := f.tt.Menu()
	if i := slices.Index(menu, "多选"); i < 0 || !slices.Equal(menu[i:], []string{"多选", "复制", "创建副本", "删除"}) {
		t.Errorf("menu %v", menu)
	}
	f.choose("复制")
	if got := f.tt.Clipboard(); got != "部门周会" {
		t.Errorf("copied %q", got)
	}
	f.has("已复制任务文字")
	f.rightClick("写第四季度工作总结")
	f.choose("复制")
	if got := f.tt.Clipboard(); got != "写第四季度工作总结\n重点写两个上线的项目和明年的计划，周五前发给主管。" {
		t.Errorf("copied %q", got)
	}
	if n := len(f.tasks()); n != before || f.live.selected.Peek() != "" {
		t.Errorf("%d tasks, were %d; open %q", n, before, f.live.selected.Peek())
	}
	// The detail's 更多.
	f.click("评审设计稿的第二版")
	f.click("更多")
	f.choose("复制")
	if got := f.tt.Clipboard(); got != "评审设计稿的第二版" {
		t.Errorf("copied %q", got)
	}
	// In the trash there is only 恢复 and 永久删除.
	f.click("垃圾桶")
	f.rightClick("旧的会议纪要")
	f.menuHas(true, "复制")
	f.tt.CloseMenu()
	f.clean()
}

func TestPickedTasksMenuIsForAllThePickedOnes(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("工作")
	okr := f.task("t03")
	// Nothing picked: its own menu.
	f.rightClick("部门周会")
	f.menuHas(false, "创建副本", "多选")
	f.tt.CloseMenu()
	// Only it.
	f.clickWith(mui.Cmd, "部门周会")
	f.rightClick("部门周会")
	f.menuHas(false, "创建副本")
	f.tt.CloseMenu()
	// Two picked: a task outside them has its own menu.
	f.clickWith(mui.Cmd, "写第四季度工作总结")
	f.rightClick("评审设计稿的第二版")
	f.menuHas(false, "创建副本")
	f.menuHas(true, "已选择 2 项")
	f.tt.CloseMenu()
	// One of them: the picked tasks' menu, without one task's business.
	f.rightClick("写第四季度工作总结")
	f.menuHas(false, "已选择 2 项", "完成", "今天", "明天", "下周一", "选择日期…", "清除日期", "优先级", "移到清单", "标签",
		"置顶", "取消选择", "复制标题", "删除")
	f.menuHas(true, "复制", "创建副本", "多选", "跳过此次", "开始专注")
	// 复制标题: both titles, one a line; they stay picked.
	f.choose("复制标题")
	if got := f.tt.Clipboard(); got != "部门周会\n写第四季度工作总结" {
		t.Errorf("copied %q", got)
	}
	f.has("已复制 2 个任务的标题", "已选择 2 项")
	// 明天: both, each keeping its time; the one not picked stays.
	f.rightClick("写第四季度工作总结")
	f.choose("明天")
	for id, at := range map[string]int{"t07": 600, "t08": 900} {
		got := f.task(id)
		if got.DueDate != domain.Some(today.AddDays(1)) || got.DueTime != domain.Some(at) {
			t.Errorf("%s: %v %v", id, got.DueDate, got.DueTime)
		}
	}
	if f.task("t03").DueDate != okr.DueDate {
		t.Error("the one not picked moved")
	}
	// 清除日期, then there is nothing to clear.
	f.rightClick("部门周会")
	f.choose("清除日期")
	if f.task("t07").DueDate.OK || f.task("t08").DueDate.OK {
		t.Error("dates not cleared")
	}
	f.rightClick("部门周会")
	f.menuHas(true, "清除日期")
	// 优先级, 置顶, 移到清单 on both.
	f.choose("优先级", "低优先级")
	f.rightClick("部门周会")
	f.choose("置顶")
	for _, id := range []string{"t07", "t08"} {
		if got := f.task(id); got.Priority != domain.PriorityLow || !got.PinnedAt.OK {
			t.Errorf("%s: %v pinned %v", id, got.Priority, got.PinnedAt.OK)
		}
	}
	f.rightClick("部门周会")
	f.menuHas(false, "取消置顶")
	f.choose("移到清单", "🛒 购物")
	if f.task("t07").ListID != "shop" || f.task("t08").ListID != "shop" {
		t.Error("not moved")
	}
	f.clean()
}

func TestNewTagFromThePickedTasksMenuGoesOnAll(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("工作")
	// 评审设计稿的第二版 #工作, 报销十一月的差旅费 #财务, 官网改版上线 #工作.
	f.clickWith(mui.Cmd, "评审设计稿的第二版")
	f.clickWith(mui.Cmd, "报销十一月的差旅费")
	f.clickWith(mui.Cmd, "官网改版上线")
	// A tag some have shows a dash; a click puts it on all, again takes it
	// off all.
	f.rightClick("官网改版上线")
	f.choose("标签", "工作")
	for _, id := range []string{"t03", "t04", "t05"} {
		if !slices.Contains(f.task(id).Tags, "工作") {
			t.Errorf("%s: %v", id, f.task(id).Tags)
		}
	}
	f.rightClick("官网改版上线")
	f.choose("标签", "工作")
	for _, id := range []string{"t03", "t04", "t05"} {
		if slices.Contains(f.task(id).Tags, "工作") {
			t.Errorf("%s: %v", id, f.task(id).Tags)
		}
	}
	// 新标签…: 财务 isn't on all of them yet, so it's offered. Several tags
	// separated by spaces go on all at once.
	f.rightClick("官网改版上线")
	f.choose("标签", "新标签…")
	f.has("添加标签", "财务")
	if err := f.tt.Focus("标签名称，多个用空格隔开"); err != nil {
		t.Fatal(err)
	}
	f.tt.Type("#财务 紧急")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	for _, id := range []string{"t03", "t04", "t05"} {
		if n := strings.Count(strings.Join(f.task(id).Tags, ","), "财务"); n != 1 {
			t.Errorf("%s: %v", id, f.task(id).Tags)
		}
		if !slices.Contains(f.task(id).Tags, "紧急") {
			t.Errorf("%s missing 紧急: %v", id, f.task(id).Tags)
		}
	}
	f.clean()
}

func TestTheDayPickedFromAMenuIsForAllThePickedOnes(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("工作")
	f.clickWith(mui.Cmd, "部门周会")
	f.clickWith(mui.Cmd, "写第四季度工作总结")
	f.rightClick("部门周会")
	f.choose("选择日期…")
	f.has("选择日期", "2026年12月")
	f.clickDay("12月16日")
	f.click("确定")
	for id, at := range map[string]int{"t07": 600, "t08": 900} {
		got := f.task(id)
		if got.DueDate != domain.Some(today.AddDays(9)) || got.DueTime != domain.Some(at) {
			t.Errorf("%s: %v %v", id, got.DueDate, got.DueTime)
		}
	}
	f.clean()
}

// clickDay clicks the month's day whose name starts with prefix
// (12月16日 周三，农历…).
func (f *fixture) clickDay(prefix string) {
	f.t.Helper()
	for _, a := range f.tt.AccessAll() {
		if a.Role == mui.RoleButton && strings.HasPrefix(a.Name, prefix) {
			f.tt.ClickAt(mui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
			f.settle()
			return
		}
	}
	f.t.Fatalf("no day %q", prefix)
}

func TestDateAndPinKeysActOnThePicked(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("工作")
	f.clickWith(mui.Cmd, "部门周会")
	f.clickWith(mui.Cmd, "写第四季度工作总结")
	f.tt.Key(mui.Cmd|mui.Alt, mui.KeyM)
	f.settle()
	f.tt.Key(mui.Cmd|mui.Shift, mui.KeyP)
	f.settle()
	for id, at := range map[string]int{"t07": 600, "t08": 900} {
		got := f.task(id)
		if got.DueDate != domain.Some(today.AddDays(1)) || got.DueTime != domain.Some(at) || !got.PinnedAt.OK {
			t.Errorf("%s: %v %v pinned %v", id, got.DueDate, got.DueTime, got.PinnedAt.OK)
		}
	}
	f.tt.Key(mui.Cmd, mui.KeyD)
	f.settle()
	f.has("选择日期", "下个月")
	f.clean()
}

func TestPhonePickedTasksMenu(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.scrollPhoneList(200) // 部门周会 from under the assistant's bar
	f.rightClick("部门周会")
	f.choose("多选")
	f.click("官网改版上线")
	// A long press on one of them: the picked tasks' menu; 选择日期… is a
	// sheet from the bottom.
	f.rightClick("官网改版上线")
	f.menuHas(false, "已选择 2 项", "明天")
	f.choose("选择日期…")
	f.has("选择日期", "下个月")
	golden.Match(t, f.tt, "testdata/picked-day-phone.png")
	f.click("取消")
	f.rightClick("官网改版上线")
	f.choose("明天")
	if f.task("t05").DueDate != domain.Some(today.AddDays(1)) || f.task("t07").DueDate != domain.Some(today.AddDays(1)) {
		t.Errorf("%v %v", f.task("t05").DueDate, f.task("t07").DueDate)
	}
}

// scrollPhoneList scrolls a phone's list down by dy.
func (f *fixture) scrollPhoneList(dy float32) {
	f.tt.Wheel(mui.Point{X: 195, Y: 420}, 0, dy, true, 0)
	f.settle()
}
