package app

// Multi-select and the batch actions: Ctrl / Shift clicks, Ctrl+A, Esc,
// the panel's and the bar's actions with 撤销; goldens.

import (
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// clickWith clicks a task row holding mods.
func (f *fixture) clickWith(mods mui.Modifiers, title string) {
	f.t.Helper()
	f.tt.HoldModifiers(mods)
	f.click(title)
	f.tt.HoldModifiers(0)
	f.settle()
}

func (f *fixture) pickedIDs() []string { return mui.Untrack(f.live.batchState).IDs }

// pickThree picks 官网改版上线, 给阳台的花浇水 and 部门周会 of 今天: a click,
// then Shift-click.
func (f *fixture) pickThree() {
	f.t.Helper()
	f.clickWith(mui.Cmd, "官网改版上线")
	f.clickWith(mui.Shift, "部门周会")
	if got := f.pickedIDs(); !slices.Equal(got, []string{"t05", "t06", "t07"}) {
		f.t.Fatalf("picked %v", got)
	}
}

func TestShiftClickRangeThenBatchActions(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.pickThree()
	f.has("已选择 3 项", "多个日期", "多种优先级", "工作", "完成", "置顶", "复制标题", "删除")

	// Ctrl-click takes one out.
	f.clickWith(mui.Cmd, "给阳台的花浇水")
	f.has("已选择 2 项")
	f.clickWith(mui.Cmd, "给阳台的花浇水")

	// 完成: the two plain ones are done, the repeating one moves on; the
	// selection clears; 撤销 puts them all back.
	before := f.task("t06").DueDate
	f.clickControl("完成")
	f.has("已完成 3 个任务")
	if len(f.pickedIDs()) != 0 {
		t.Error("still picked")
	}
	if f.task("t05").Status != domain.TaskStatusDone || f.task("t06").DueDate == before {
		t.Errorf("not completed: %v %v", f.task("t05").Status, f.task("t06").DueDate)
	}
	f.click("撤销")
	if f.task("t05").Status != domain.TaskStatusOpen || f.task("t06").DueDate != before {
		t.Errorf("not undone: %v %v", f.task("t05").Status, f.task("t06").DueDate)
	}

	// 移动到 a list, from the panel's 清单; Ctrl+Z puts them back.
	f.pickThree()
	f.clickControl("清单")
	f.choose("🛒 购物")
	for _, id := range []string{"t05", "t06", "t07"} {
		if f.task(id).ListID != "shop" {
			t.Errorf("%s in %s", id, f.task(id).ListID)
		}
	}
	f.has("已把 3 个任务移到“购物”")
	f.tt.Key(mui.Cmd, mui.KeyZ)
	f.settle()
	if f.task("t05").ListID != "work" || f.task("t06").ListID != "life" {
		t.Errorf("not moved back: %s %s", f.task("t05").ListID, f.task("t06").ListID)
	}

	// 优先级 and 日期.
	f.clickControl("优先级")
	f.choose("高优先级")
	f.clickControl("日期")
	f.choose("明天")
	for _, id := range []string{"t05", "t06", "t07"} {
		got := f.task(id)
		if got.Priority != domain.PriorityHigh || got.DueDate != domain.Some(today.AddDays(1)) {
			t.Errorf("%s: %v %v", id, got.Priority, got.DueDate)
		}
	}
	if f.task("t07").DueTime != domain.Some(600) {
		t.Error("lost its time")
	}

	// 删除: to the trash, 撤销 brings them back.
	f.click("明天")
	f.clickWith(mui.Cmd, "官网改版上线")
	f.clickWith(mui.Cmd, "部门周会")
	f.clickControl("删除")
	f.has("已把 2 个任务移到垃圾桶")
	if !f.task("t05").TrashedAt.OK || !f.task("t07").TrashedAt.OK {
		t.Error("not trashed")
	}
	f.click("撤销")
	if f.task("t05").TrashedAt.OK || f.task("t07").TrashedAt.OK {
		t.Error("not restored")
	}
	f.clean()
}

func TestSelectAllEscAndCopy(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("明天")
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.settle()
	if got := f.pickedIDs(); len(got) != 3 {
		t.Fatalf("Ctrl+A picked %v", got)
	}
	f.clickControl("复制标题")
	if got := f.tt.Clipboard(); got == "" {
		t.Error("nothing copied")
	}
	f.has("已复制 3 个任务的标题")
	f.tt.Key(0, mui.KeyEscape)
	f.settle()
	if len(f.pickedIDs()) != 0 {
		t.Error("Esc didn't clear")
	}
	// A plain click opens and picks nothing; another view clears.
	f.clickWith(mui.Cmd, "订周末去杭州的高铁票")
	f.click("今天")
	if len(f.pickedIDs()) != 0 {
		t.Error("changing view didn't clear")
	}
	// Nothing is picked in the trash.
	f.click("垃圾桶")
	f.clickWith(mui.Cmd, "旧的会议纪要")
	if len(f.pickedIDs()) != 0 {
		t.Error("picked in the trash")
	}
	f.clean()
}

func TestBatchTagsAndPin(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.pickThree()
	f.clickControl("标签")
	f.has("3 个任务的标签", "新标签")
	f.click("出行")
	if err := f.tt.Focus("新标签"); err != nil {
		t.Fatal(err)
	}
	f.tt.Type("#季度 紧急")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	// 工作 is on one: a dash; ticking puts it on all, again takes it off all.
	f.click("工作")
	f.click("工作")
	f.click("确定")
	for _, id := range []string{"t05", "t06", "t07"} {
		if got := f.task(id).Tags; !slices.Equal(got, []string{"出行", "季度", "紧急"}) {
			t.Errorf("%s: %v", id, got)
		}
	}
	f.clickControl("置顶")
	for _, id := range []string{"t05", "t06", "t07"} {
		if !f.task(id).PinnedAt.OK {
			t.Errorf("%s not pinned", id)
		}
	}
	f.has("取消置顶")
	f.clean()
}

func TestPhonePicking(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.scrollPhoneList(200) // 部门周会 from under the assistant's bar
	f.rightClick("部门周会")
	f.choose("多选")
	f.click("官网改版上线")
	if got := f.pickedIDs(); !slices.Equal(got, []string{"t05", "t07"}) {
		t.Fatalf("picked %v", got)
	}
	f.has("2 项")
	golden.Match(t, f.tt, "testdata/batch-phone.png")
	f.click("完成")
	if len(f.pickedIDs()) != 0 {
		t.Error("完成 didn't stop picking")
	}
}

func TestBatchGoldens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		f := newFixture(t, 1280, 800, dark, seedScreens)
		f.pickThree()
		f.clean()
		name := "testdata/batch-1280-light.png"
		if dark {
			name = "testdata/batch-1280-dark.png"
		}
		golden.Match(t, f.tt, name)
	}
	f := newFixture(t, 900, 700, false, seedScreens)
	f.pickThree()
	golden.Match(t, f.tt, "testdata/batch-bar-900.png")
}
