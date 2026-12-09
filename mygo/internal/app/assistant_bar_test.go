package app

import (
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
)

// A phone's way into the assistant is the bar over the tabs, as Swift's
// (no ✦ in the list's header): a tap opens the assistant; it goes while
// the keyboard is up, while tasks are picked and while the assistant is
// off; the screens keep clear of it.
func TestPhoneAssistantBar(t *testing.T) {
	const w, h = 390, 844
	f, _ := aiFixture(t, w, h, false, newFakeModel(), seedScreens, nil)
	bar := f.at(mui.RoleButton, "AI 助手")
	f.has("问点什么…")
	tabs := f.at(mui.RoleTabList, "标签栏")
	if bar.Y+bar.H > tabs.Y || bar.X < 0 || bar.X+bar.W > w {
		t.Errorf("the bar %v isn't over the tab bar %v", bar, tabs)
	}
	// One entry only: nothing else is named AI 助手.
	n := 0
	for _, a := range f.tt.AccessAll() {
		if a.Name == "AI 助手" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d entries named AI 助手", n)
	}
	f.tt.ClickAt(bar.Center())
	f.settle()
	if !f.live.ai.shown.Peek() {
		t.Fatal("the bar didn't open the assistant")
	}
	f.has("给 AI 助手的话")
	if !f.tt.Focused("给 AI 助手的话") {
		t.Error("the assistant opened without its input taking the typing")
	}
	f.click("关闭")
	f.has("问点什么…")

	// The keyboard up: gone.
	f.tt.SetInsets(0, 0, 300, 0)
	f.settle()
	f.hasNot("问点什么…")
	f.tt.SetInsets(0, 0, 0, 0)
	f.settle()
	f.has("问点什么…")

	// 多选: gone.
	f.scrollPhoneList(200)
	f.rightClick("部门周会")
	f.choose("多选")
	f.hasNot("问点什么…")
	f.click("完成")
	f.has("问点什么…")

	// The assistant off: gone.
	f.live.ai.setConfig(func(c *assistant.AIConfig) { c.Enabled = false })
	f.settle()
	f.hasNot("问点什么…")
}
