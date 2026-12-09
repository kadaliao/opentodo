package app

import (
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// Android's back is Escape to MyGo, and the app keeps it only while a
// screen takes Escape: one that always did kept the app from ever leaving
// (seen on the emulator, 2026-12-09). Here a shortcut made before the
// shell stands for Android, which gets the key when nothing in the app
// takes it.

// backFixture opens the shell w×h; *left counts the backs that went on to
// the system.
func backFixture(t *testing.T, w, h float32, left *int) *fixture {
	t.Helper()
	f := newFixtureWith(t, fixtureOptions{w: w, h: h, seed: seedAll, before: func() {
		mui.Shortcut(0, mui.KeyEscape, func() { *left++ })
	}})
	return f
}

func (f *fixture) back() {
	f.tt.Key(0, mui.KeyEscape)
	f.settle()
}

func TestPhoneBackGoesUpThenLeaves(t *testing.T) {
	left := 0
	f := backFixture(t, 390, 844, &left)
	expectLeft := func(n int) {
		t.Helper()
		if left != n {
			t.Fatalf("the system got %d backs, want %d", left, n)
		}
	}
	// 今天, a task in it: back to 今天, to the views, then out.
	f.openOnPhone(844, "写第四季度工作总结")
	f.has("子任务")
	f.back()
	f.has("已过期")
	expectLeft(0)
	f.back()
	f.has("清单")
	expectLeft(0)
	f.back()
	expectLeft(1)
	f.has("清单")

	// Another tab: back to 任务 first.
	f.openModule("日历")
	f.back()
	expectLeft(1)
	f.has("清单")

	// The calendar's task: back to the calendar.
	f.openModule("日历")
	f.click("写第四季度工作总结")
	f.has("子任务")
	f.back()
	f.hasNot("子任务")
	f.has("今天, 周一")
	expectLeft(1)

	// A module's page: back to the module.
	f.setModules(domain.FeatureModuleFocus)
	f.openModule("专注")
	f.click("专注设置")
	f.has("长休息间隔")
	f.back()
	f.hasNot("长休息间隔")
	f.has("开始专注")
	f.back()
	f.has("清单")
	expectLeft(1)

	// 设置 and 账号 over the tabs.
	f.click("设置")
	f.has("功能模块")
	f.back()
	f.hasNot("功能模块")
	expectLeft(1)
	f.back()
	expectLeft(2)
	f.clean()
}

// A computer's window has no back of its own: Escape with nothing to go
// back to goes on.
func TestDesktopEscapeGoesOnAtTheRoot(t *testing.T) {
	left := 0
	f := backFixture(t, 1280, 800, &left)
	f.back()
	if left != 1 {
		t.Fatalf("Escape went on %d times, want 1", left)
	}
	f = backFixture(t, 800, 700, &left)
	f.openOnPhone(844, "写第四季度工作总结")
	f.back()
	if left != 1 {
		t.Fatalf("Escape closing the detail went on too")
	}
	f.back()
	if left != 2 {
		t.Fatalf("Escape went on %d times, want 2", left)
	}
}

// openOnPhone scrolls the list of a phone h tall until the task's row is
// whole, under what may stand above it (今日计划), and opens it.
func (f *fixture) openOnPhone(h float32, title string) {
	f.t.Helper()
	for range 20 {
		it, ok := f.tt.AccessByRole(mui.RoleListItem, title)
		if ok && it.Bounds.H > 0 && it.Bounds.Y > 0 && it.Bounds.Y+it.Bounds.H < h-120 {
			f.tt.ClickAt(it.Bounds.Center())
			f.settle()
			return
		}
		f.tt.Scroll(mui.Point{X: 195, Y: h / 2}, 0, 120)
		f.tt.Advance(time.Second)
		f.settle()
	}
	f.t.Fatalf("%q doesn't come into view", title)
}
