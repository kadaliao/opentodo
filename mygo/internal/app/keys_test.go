package app

// The keyboard (ui/keys.go): Ctrl where the Mac has ⌘.

import (
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func (f *fixture) press(mods mui.Modifiers, k mui.Key) {
	f.t.Helper()
	f.tt.Key(mods, k)
	f.settle()
}

func TestKeyboardViews(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	for _, c := range []struct {
		key  mui.Key
		view string
	}{{mui.Key2, "smart:tomorrow"}, {mui.Key3, "smart:next7"}, {mui.Key4, "smart:inbox"}, {mui.Key1, "smart:today"}} {
		f.press(mui.Cmd|mui.Shift, c.key)
		if got := f.live.current.Peek(); got != c.view {
			t.Errorf("Shift+Ctrl+%v: %q, want %q", c.key, got, c.view)
		}
	}
	// 显示已完成 off and on again.
	f.has("交物业费")
	f.press(mui.Cmd|mui.Shift, mui.KeyH)
	f.hasNot("交物业费")
	f.press(mui.Cmd|mui.Shift, mui.KeyH)
	f.has("交物业费")

	// 新建任务 puts the cursor in quick add.
	f.press(mui.Cmd, mui.KeyN)
	f.tt.Type("打电话给房东")
	f.press(0, mui.KeyEnter)
	if _, ok := f.titled("打电话给房东"); !ok {
		t.Error("Ctrl+N didn't reach quick add")
	}
	// 新建清单…
	f.tt.Key(0, mui.KeyEscape)
	f.press(mui.Cmd|mui.Shift, mui.KeyN)
	f.has("清单名称", "颜色")
}

func TestKeyboardTask(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("申报个税专项扣除")
	f.press(mui.Cmd|mui.Alt, mui.Key1)
	if f.task("t02").Priority != domain.PriorityHigh {
		t.Error("Ctrl+Alt+1: not high")
	}
	f.press(mui.Cmd|mui.Alt, mui.Key0)
	if f.task("t02").Priority != domain.PriorityNone {
		t.Error("Ctrl+Alt+0: not none")
	}
	f.press(mui.Cmd|mui.Alt, mui.KeyM)
	if d, _ := f.task("t02").DueDate.Get(); d != f.live.today().AddDays(1) {
		t.Errorf("Ctrl+Alt+M: %v", d)
	}
	f.press(mui.Cmd|mui.Alt, mui.KeyT)
	if d, _ := f.task("t02").DueDate.Get(); d != f.live.today() {
		t.Errorf("Ctrl+Alt+T: %v", d)
	}
	f.press(mui.Cmd|mui.Shift, mui.KeyP)
	if !f.task("t02").PinnedAt.OK {
		t.Error("Shift+Ctrl+P: not pinned")
	}
	f.press(mui.Cmd|mui.Shift, mui.KeyP)
	if f.task("t02").PinnedAt.OK {
		t.Error("Shift+Ctrl+P again: still pinned")
	}
	// 选择日期… opens the date editor.
	f.press(mui.Cmd, mui.KeyD)
	f.has("清除", "确定")
	f.press(0, mui.KeyEscape)

	f.press(mui.Cmd, mui.KeyEnter)
	if f.task("t02").Status != domain.TaskStatusDone {
		t.Error("Ctrl+Enter: not done")
	}
	f.press(mui.Cmd, mui.KeyEnter)
	if f.task("t02").Status != domain.TaskStatusOpen {
		t.Error("Ctrl+Enter again: not open")
	}

	// 删除, then Ctrl+Z puts it back.
	f.press(mui.Cmd, mui.KeyBackspace)
	if !f.task("t02").TrashedAt.OK {
		t.Fatal("Ctrl+Backspace: not trashed")
	}
	f.has("已删除")
	f.press(mui.Cmd, mui.KeyZ)
	if f.task("t02").TrashedAt.OK {
		t.Error("Ctrl+Z: still trashed")
	}
	f.hasNot("已删除")
	// Once: another Ctrl+Z does nothing.
	f.press(mui.Cmd, mui.KeyZ)

	// While typing, Ctrl+Backspace is the field's.
	f.click("评审设计稿的第二版")
	if err := f.tt.Focus("添加任务"); err != nil {
		t.Fatal(err)
	}
	f.press(mui.Cmd, mui.KeyBackspace)
	if f.task("t03").TrashedAt.OK {
		t.Error("Ctrl+Backspace in a field trashed the task")
	}
	f.clean()
}

func TestKeyboardPicked(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.pickThree()
	f.press(mui.Cmd|mui.Alt, mui.Key3)
	for _, id := range []string{"t05", "t06", "t07"} {
		if f.task(id).Priority != domain.PriorityLow {
			t.Errorf("%s: %v", id, f.task(id).Priority)
		}
	}
	f.press(mui.Cmd, mui.KeyEnter)
	f.has("已完成 3 个任务")
	f.press(mui.Cmd, mui.KeyZ)
	for _, id := range []string{"t05", "t07"} {
		if f.task(id).Status != domain.TaskStatusOpen {
			t.Errorf("undo: %s still done", id)
		}
	}
	f.pickThree()
	f.press(mui.Cmd, mui.KeyBackspace)
	f.has("已把 3 个任务移到垃圾桶")
	f.clean()
}
