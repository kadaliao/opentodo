package app

import (
	"testing"

	mui "github.com/egoist/mygo/ui"
)

// The assistant's page on a phone is drawn above the view, so it keeps
// out from under the status bar and the gesture bar itself: its ✕ was
// under the clock and its input on the gesture bar (seen on the emulator,
// 2026-12-10).
func TestPhoneAssistantKeepsOutOfTheBars(t *testing.T) {
	const w, h, top, bottom = 390, 844, 47, 34
	f, _ := aiFixture(t, w, h, false, newFakeModel(), seedScreens, nil)
	f.tt.SetInsets(top, 0, bottom, 0)
	f.settle()
	f.clickAt(mui.RoleButton, "AI 助手")
	f.settle()
	if r := f.at(mui.RoleButton, "关闭"); r.Y < top {
		t.Errorf("关闭 at y %v, under the status bar (%v)", r.Y, top)
	}
	if r := f.at(mui.RoleTextField, "给 AI 助手的话"); r.Y+r.H > h-bottom {
		t.Errorf("the input ends at y %v, on the gesture bar (from %v)", r.Y+r.H, h-bottom)
	}
	// The keyboard up: the input stays above it.
	const keyboard = 300
	f.tt.SetInsets(top, 0, keyboard, 0)
	f.settle()
	if r := f.at(mui.RoleTextField, "给 AI 助手的话"); r.Y+r.H > h-keyboard {
		t.Errorf("the input ends at y %v, under the keyboard (from %v)", r.Y+r.H, h-keyboard)
	}
}
