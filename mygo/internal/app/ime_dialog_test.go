package app

import (
	"testing"

	mui "github.com/egoist/mygo/ui"
)

// A dialog's 保存 / 完成 / 确定 pressed while the keyboard still composes
// the last word: Android's keyboards compose each word until a space, and a
// press that took the focus dropped it, so "urgent stuff" was saved as
// "urgent" (seen on the emulator, 2026-12-09).
func TestDialogButtonsKeepWhatIsComposed(t *testing.T) {
	compose := composeIn(t)

	// The filter editor.
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.clickControl("添加过滤器")
	compose(f, "名称", "urgent ", "stuff")
	f.click("保存")
	found := false
	for _, x := range f.live.derived.Peek().data.Filters {
		found = found || x.Name == "urgent stuff"
	}
	if !found {
		t.Error(`the filter isn't named "urgent stuff"`)
	}

	// A prompt (添加分组 on a list's board).
	g := newFixture(t, 1280, 800, false, seedScreens)
	g.live.lay.setLayout("list:work", "board")
	g.live.current.Set("list:work")
	g.settle()
	g.click("添加分组")
	compose(g, "分组名称，比如“进行中”", "in ", "review")
	g.click("确定")
	g.has("in review")

	// One word, nothing typed but what is composed: the button takes it
	// too, not disabled as if the field were empty.
	g.click("添加分组")
	compose(g, "分组名称，比如“进行中”", "", "backlog")
	g.click("确定")
	g.has("backlog")
}

// composeIn returns what clicks a field, types done and composes last.
func composeIn(t *testing.T) func(f *fixture, field, done, last string) {
	return func(f *fixture, field, done, last string) {
		t.Helper()
		it, ok := f.tt.AccessByRole(mui.RoleTextField, field)
		if !ok {
			t.Fatalf("no field %s", field)
		}
		f.tt.ClickAt(it.Bounds.Center())
		f.tt.Type(done)
		f.tt.Compose(last, len(last))
		f.settle()
	}
}

// 发送 in the assistant takes the word being composed, and shows while
// that word is all there is.
func TestAssistantSendKeepsWhatIsComposed(t *testing.T) {
	compose := composeIn(t)
	model := newFakeModel(fakeSay("好的。"), fakeSay("好的。"))
	f, _ := aiFixture(t, 1280, 800, false, model, seedScreens, nil)
	f.press(mui.Cmd, mui.KeyK)
	compose(f, "给 AI 助手的话", "今天 ", "安排")
	f.click("发送")
	f.settleAI()
	f.has("今天 安排")
	compose(f, "给 AI 助手的话", "", "继续")
	f.click("发送")
	f.settleAI()
	f.has("继续")
	if model.requests() != 2 {
		t.Errorf("%d requests", model.requests())
	}
}

// The task's title saves as it loses the focus; 返回 pressed while the
// last word is composed lost it ("alpha beta gamma" stayed "alpha beta").
func TestPhoneDetailBackKeepsWhatIsComposed(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.openOnPhone(844, "写第四季度工作总结")
	f.has("添加子任务")
	it, ok := f.tt.AccessByRole(mui.RoleTextField, "标题")
	if !ok {
		t.Fatal("no title")
	}
	f.tt.ClickAt(it.Bounds.Center())
	f.tt.Key(0, mui.KeyEnd)
	f.tt.Type("，")
	f.tt.Compose("初稿", 2)
	f.settle()
	f.clickAt(mui.RoleButton, "返回")
	f.settle()
	f.has("写第四季度工作总结，初稿")
}
