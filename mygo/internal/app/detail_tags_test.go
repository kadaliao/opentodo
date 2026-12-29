package app

import (
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
)

// Tags typed in the task's detail itself (issue #28): it took a dialog.

const tagField = "标签名称，多个用空格隔开"

// tagging reports whether the detail's field for tags shows.
func (f *fixture) tagging() bool {
	_, ok := f.tt.AccessByRole(mui.RoleTextField, tagField)
	return ok
}

// offers reports whether the detail offers tag to pick (the sidebar has it
// too, as a tree item).
func (f *fixture) offers(tag string) bool {
	_, ok := f.tt.AccessByRole(mui.RoleButton, tag)
	return ok
}

func (f *fixture) wantTags(when, id string, tags ...string) {
	f.t.Helper()
	if got := f.task(id).Tags; !slices.Equal(got, tags) {
		f.t.Errorf("%s: the tags are %q, not %q", when, got, tags)
	}
}

// openDrawer has t10, tagged 出行, open in the calendar's drawer.
func openDrawer(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, 1086, 713, false, seedScreens)
	f.openCalendar()
	f.clickAt(mui.RoleButton, "订周末去杭州的高铁票")
	return f
}

func TestTagsAreTypedInTheDetail(t *testing.T) {
	f := openDrawer(t)
	f.clickAt(mui.RoleButton, "添加")
	f.hasNot("添加标签") // the dialog's title
	if !f.tt.Focused(tagField) {
		t.Fatal("the field hasn't the focus")
	}
	// The tags in use the task hasn't.
	if !f.offers("工作") || !f.offers("财务") || f.offers("出行") {
		t.Error("not the tags in use the task hasn't")
	}
	// One after another, faster than the snapshot follows.
	for _, typed := range []string{"周末", "#火车 #杭州", "周末"} {
		f.tt.Type(typed)
		f.tt.Key(0, mui.KeyEnter)
	}
	f.settle()
	f.wantTags("typed", "t10", "出行", "周末", "火车", "杭州")
	if !f.tt.Focused(tagField) {
		t.Error("Return didn't leave the field for more")
	}
	// Typing narrows them; a click picks one, in place of what was typed.
	f.tt.Type("gz")
	f.settle()
	if !f.offers("工作") || f.offers("财务") {
		t.Error("gz isn't 工作 alone")
	}
	f.clickAt(mui.RoleButton, "工作")
	f.wantTags("picked", "t10", "出行", "周末", "火车", "杭州", "工作")
	if f.offers("工作") || !f.offers("财务") {
		t.Error("the tags to pick don't follow the task's")
	}
	if !f.tt.Focused(tagField) {
		t.Error("picking took the focus")
	}
	f.tt.Type("新的")
	f.settle()
	f.has("按回车添加“新的”")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	f.wantTags("a new one", "t10", "出行", "周末", "火车", "杭州", "工作", "新的")
	// Return with nothing typed is the end of it.
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	if f.tagging() {
		t.Error("Return in the empty field left it")
	}
	f.clean()
}

// Leaving the field puts it away; what is typed is added, but by Escape.
func TestLeavingTheTagField(t *testing.T) {
	f := openDrawer(t)
	open := func(typed string) {
		t.Helper()
		f.clickAt(mui.RoleButton, "添加")
		f.tt.Type(typed)
		f.settle()
	}
	// Escape is the field's first, the drawer's then.
	open("不要")
	f.key(mui.KeyEscape)
	f.wantTags("Esc", "t10", "出行")
	if f.tagging() || f.live.selected.Peek() != "t10" {
		t.Fatalf("Esc: the field shows: %v, %q is open", f.tagging(), f.live.selected.Peek())
	}
	// A click under it: the form moves up as the field goes, and the click
	// is still on what was pressed.
	open("周末")
	f.clickAt(mui.RoleSwitch, "置顶")
	f.wantTags("a click", "t10", "出行", "周末")
	if f.tagging() || !f.task("t10").PinnedAt.OK {
		t.Errorf("a click on 置顶: the field shows: %v, pinned: %v", f.tagging(), f.task("t10").PinnedAt.OK)
	}
	// Tab goes on to the notes.
	open("火车")
	f.key(mui.KeyTab)
	f.wantTags("Tab", "t10", "出行", "周末", "火车")
	if f.tagging() || !f.tt.Focused("描述") {
		t.Errorf("Tab: the field shows: %v, the notes have the focus: %v", f.tagging(), f.tt.Focused("描述"))
	}
	// Another window taking the keyboard isn't leaving it.
	f.clickAt(mui.RoleButton, "添加")
	f.clickAt(mui.RoleButton, "家")
	f.tt.Type("半")
	f.tt.SetFocused(false)
	f.settle()
	f.tt.SetFocused(true)
	f.settle()
	f.wantTags("another window", "t10", "出行", "周末", "火车", "家")
	f.tt.Type("价")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	f.wantTags("back", "t10", "出行", "周末", "火车", "家", "半价")
	f.key(mui.KeyEscape)
	f.key(mui.KeyEscape)
	if id := f.live.selected.Peek(); id != "" {
		t.Errorf("Esc after the field's left %q open", id)
	}
	f.clean()
}

// Closing the detail keeps a tag typed but not entered, once, with what an
// input method still composes; so does opening another task.
func TestClosingTheDetailKeepsTheTagTyped(t *testing.T) {
	compose := composeIn(t)
	for name, shut := range map[string]func(f *fixture){
		"the scrim": func(f *fixture) { f.tt.ClickAt(mui.Point{X: 300, Y: 600}) },
		"关闭":        func(f *fixture) { f.tt.ClickAt(mid(f.at(mui.RoleButton, "关闭"))) },
	} {
		f := openDrawer(t)
		f.clickAt(mui.RoleButton, "添加")
		f.tt.Type("周末")
		shut(f)
		f.settle()
		f.wantTags(name, "t10", "出行", "周末")
		if id := f.live.selected.Peek(); id != "" {
			t.Errorf("%s left %q open", name, id)
		}
		f.clickAt(mui.RoleButton, "订周末去杭州的高铁票")
		f.clickAt(mui.RoleButton, "添加")
		compose(f, tagField, "火", "车")
		shut(f)
		f.settle()
		f.wantTags(name+", composing", "t10", "出行", "周末", "火车")
		f.clean()
	}
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("收集箱")
	f.click("预约体检")
	f.click("添加标签")
	f.tt.Type("健康")
	f.live.selected.Set("t10")
	f.settle()
	f.wantTags("another task", "t12", "健康")
	f.wantTags("another task", "t10", "出行")
	f.clean()
}

// On a phone, the field and the tags to pick are clear of the keyboard, and
// a finger elsewhere or 返回 keeps what is typed.
func TestTagsAreTypedInThePhonesDetail(t *testing.T) {
	const h, keyboard = 844, 336
	f := newFixture(t, 390, h, false, seedScreens)
	f.openOnPhone(h, "写第四季度工作总结")
	was := f.live.selected.Peek()
	tags := f.task(was).Tags
	f.clickAt(mui.RoleButton, "添加")
	f.tt.SetInsets(0, 0, keyboard, 0)
	f.settle()
	for role, name := range map[mui.AccessRole]string{mui.RoleTextField: tagField, mui.RoleButton: "财务"} {
		if b := f.at(role, name); b.H <= 0 || b.Y+b.H > h-keyboard {
			t.Errorf("%s is at %v, under the keyboard", name, b)
		}
	}
	tap := func(p mui.Point) {
		f.tt.FingerDown(p)
		f.tt.FingerUp(p)
		f.settle()
	}
	f.tt.Type("年终")
	f.settle()
	tap(mid(f.at(mui.RoleTextField, "描述")))
	tags = append(tags, "年终")
	f.wantTags("a finger on the notes", was, tags...)
	if f.tagging() {
		t.Error("a finger on the notes left the field")
	}
	tap(mid(f.at(mui.RoleButton, "添加")))
	f.tt.Type("总")
	f.tt.Compose("结", 1)
	f.settle()
	tap(mid(f.at(mui.RoleButton, "返回")))
	f.wantTags("返回", was, append(tags, "总结")...)
	f.clean()
}

// A tag put on or taken off before the snapshot has the last change keeps
// that change.
func TestTagsChangedOneAfterAnother(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.live.addTag("t10", "周末")
	f.live.addTag("t10", "火车 周末")
	f.live.removeTag("t10", "出行")
	f.live.removeTag("t10", "周末")
	f.live.addTag("t10", "周末")
	f.settle()
	f.wantTags("one after another", "t10", "火车", "周末")
}
