package ui

import (
	"testing"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/ui/icons"
)

// A Mac's window hides its title bar and keeps the traffic lights in the
// sidebar; the others' keep theirs.
func TestWindowChrome(t *testing.T) {
	for _, goos := range []string{"windows", "linux", "android", "ios"} {
		var o mygo.WindowOptions
		WindowChrome(goos, &o)
		if o.TitleBarStyle != (mygo.WindowOptions{}).TitleBarStyle || o.TrafficLightPosition != nil {
			t.Errorf("%s: the window's options changed: %+v", goos, o)
		}
	}
	var o mygo.WindowOptions
	WindowChrome("darwin", &o)
	if o.TitleBarStyle != mygo.TitleBarHidden {
		t.Errorf("darwin: title bar style %v, want hidden", o.TitleBarStyle)
	}
	if p := o.TrafficLightPosition; p == nil || p.X != 19 || p.Y != 20 {
		t.Errorf("darwin: traffic lights at %v, want 19, 20", p)
	}
}

// withMac draws as on a Mac (on), or as on Windows and Linux.
func withMac(t *testing.T, on bool) {
	t.Helper()
	was := macChrome
	macChrome = on
	t.Cleanup(func() { macChrome = was })
}

// On a Mac the sidebar runs up under the traffic lights with the button
// that hides it; hidden, the list's header makes room for them and takes
// the button. The AI 助手 ✦ is in the menu bar instead (编辑 › AI 助手).
func TestMacChrome(t *testing.T) {
	withMac(t, true)
	m := NewDemo(demoToday).Model()
	m.Assistant = &AssistantModel{Shown: mui.NewSignal(false)}
	tt := mui.NewTesterWith(func() { Shell(m) }, 1280, 800, mui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.SetTitleBar(mui.TitleBar{Height: 28, Left: 78})
	has(t, tt, "最近7天")
	if _, ok := tt.Find("AI 助手"); ok {
		t.Error("a Mac's list header has the AI 助手 button")
	}
	bar, ok := tt.Find("显示或隐藏边栏")
	if !ok {
		t.Fatal("no sidebar button")
	}
	if bar.X > 240 || bar.Y > 20 {
		t.Errorf("the sidebar button is at %v, want the sidebar's top", bar)
	}
	click(t, tt, "显示或隐藏边栏")
	hasNot(t, tt, "最近7天")
	again, ok := tt.Find("显示或隐藏边栏")
	if !ok {
		t.Fatal("no sidebar button with the sidebar hidden")
	}
	if again.X < 78 {
		t.Errorf("the button is at %v, under the traffic lights", again)
	}
	click(t, tt, "显示或隐藏边栏")
	has(t, tt, "最近7天")

	// Full screen: the lights hide, and the room for them goes.
	tt.SetTitleBar(mui.TitleBar{})
	if _, ok := tt.Find("显示或隐藏边栏"); ok {
		t.Error("the sidebar's top row shows in full screen")
	}
}

// Windows and Linux: none of it, and the ✦ stays.
func TestNoMacChromeElsewhere(t *testing.T) {
	withMac(t, false)
	m := NewDemo(demoToday).Model()
	m.Assistant = &AssistantModel{Shown: mui.NewSignal(false)}
	tt := mui.NewTesterWith(func() { Shell(m) }, 1280, 800, mui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.SetTitleBar(mui.TitleBar{Height: 28, Left: 78})
	if _, ok := tt.Find("显示或隐藏边栏"); ok {
		t.Error("a sidebar button off a Mac")
	}
	if _, ok := tt.Find("AI 助手"); !ok {
		t.Error("no AI 助手 button off a Mac")
	}
}

// A Mac draws the SF Symbols the Swift app names, the others the Lucide
// icons.
func TestSymbols(t *testing.T) {
	was := sfSymbols
	t.Cleanup(func() { sfSymbols = was })

	sfSymbols = false
	for _, n := range []string{"inbox", "sun", "panel-left", "sf:briefcase.fill", "no-such-icon"} {
		if svg, sf := glyphOf(n, 16, false, icons.SFRegular); svg == nil || sf {
			t.Errorf("%s: SF Symbol %v off a Mac", n, sf)
		}
	}
	if macIcon("chart.bar.xaxis", "chart-column") != "chart-column" {
		t.Error("macIcon off a Mac isn't the Lucide icon")
	}

	if !icons.SFAvailable() {
		return
	}
	sfSymbols = true
	for _, n := range []string{"inbox", "sun", "panel-left", "sf:folder"} {
		svg, sf := glyphOf(n, 16, false, icons.SFRegular)
		if svg == nil || !sf {
			t.Errorf("%s: no SF Symbol on a Mac", n)
		}
	}
	if _, sf := glyphOf("sf:no.such.symbol.anywhere", 16, false, icons.SFRegular); sf {
		t.Error("a symbol the system doesn't have")
	}
}

// The menu bar's items act on the window: 前往 › 明天 opens it, 显示 ›
// 显示或隐藏边栏 hides the sidebar.
func TestMacMenu(t *testing.T) {
	withMac(t, true)
	m := NewDemo(demoToday).Model()
	tt := mui.NewTesterWith(func() { Shell(m) }, 1280, 800, mui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.SetTitleBar(mui.TitleBar{Height: 28, Left: 78})
	item := func(menu, label string) *mygo.MenuItem {
		for _, m := range macMenuItems() {
			if m.Label != menu {
				continue
			}
			for _, it := range m.Submenu {
				if it.Label == label {
					return it
				}
			}
		}
		t.Fatalf("no %s › %s", menu, label)
		return nil
	}
	for _, want := range [][3]string{{"文件", "新建任务", "Cmd+N"}, {"编辑", "AI 助手", "Cmd+K"}, {"前往", "收集箱", "Cmd+Shift+4"}, {"OpenTodo", "设置…", "Cmd+,"}} {
		if a := item(want[0], want[1]).Accelerator; a != want[2] {
			t.Errorf("%s › %s: %q, want %q", want[0], want[1], a, want[2])
		}
	}
	item("前往", "明天").Click(nil, nil)
	tt.Frame()
	if c := m.Current.Peek(); c != "smart:tomorrow" {
		t.Errorf("前往 › 明天 opened %q", c)
	}
	item("显示", "显示或隐藏边栏").Click(nil, nil)
	tt.Frame()
	hasNot(t, tt, "最近7天")
}
