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
		if o.TitleBarStyle != (mygo.WindowOptions{}).TitleBarStyle || o.TrafficLightPosition != nil || o.Vibrancy != mygo.VibrancyNone {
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
	if o.Vibrancy != mygo.VibrancySidebar {
		t.Errorf("darwin: material %q, want the sidebar's", o.Vibrancy)
	}
}

// alphaAt is how opaque the window's pixel at x, y DIPs is.
func alphaAt(tt *mui.Tester, x, y int) uint8 {
	img := tt.Image()
	sc := img.Bounds().Dx() / 1280
	return img.RGBAAt(x*sc, y*sc).A
}

// Over a Mac's material only the sidebar's card lets it through: around
// it, the list and the detail stay opaque; so does all of it with the
// sidebar hidden, in a phone's layout, and in a window without the
// material.
func TestMacGlass(t *testing.T) {
	withMac(t, true)
	tt := mui.NewTesterWith(func() { Shell(NewDemo(demoToday).Model()) }, 1280, 800, mui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.SetTitleBar(mui.TitleBar{Height: 28, Left: 78})
	card, margin, list, detail := [2]int{120, 600}, [2]int{3, 400}, [2]int{600, 600}, [2]int{1100, 600}
	opaque := func(where string, p [2]int, want bool) {
		t.Helper()
		if a := alphaAt(tt, p[0], p[1]); (a == 255) != want {
			t.Errorf("%s at %v: alpha %d, want opaque %v", where, p, a, want)
		}
	}
	for _, p := range [][2]int{card, margin, list, detail} {
		opaque("no material", p, true)
	}
	tt.SetVibrancy(true)
	opaque("the card", card, false)
	opaque("around the card", margin, true)
	opaque("the list", list, true)
	opaque("the detail", detail, true)
	click(t, tt, "显示或隐藏边栏")
	opaque("the sidebar hidden", card, true)
	opaque("the sidebar hidden", margin, true)
}

// Elsewhere the window has no material, and the sidebar draws its colour.
func TestNoGlassElsewhere(t *testing.T) {
	withMac(t, false)
	tt := mui.NewTesterWith(func() { Shell(NewDemo(demoToday).Model()) }, 1280, 800, mui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.SetVibrancy(true)
	for _, p := range [][2]int{{120, 600}, {3, 400}, {600, 600}} {
		if a := alphaAt(tt, p[0], p[1]); a != 255 {
			t.Errorf("at %v: alpha %d off a Mac", p, a)
		}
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

// searchModel is the demo with a search finding 部门周会.
func searchModel() *Model {
	m := NewDemo(demoToday).Model()
	m.Results = func() SearchResults {
		if m.Search.Get() == "" {
			return SearchResults{}
		}
		return SearchResults{Sections: []SearchSection{{Title: "任务", Items: []SearchItem{
			{ID: "task:x", Title: "部门周会", Task: true}, {ID: "task:y", Title: "周会纪要", Task: true}}}}}
	}
	return m
}

// A Mac's 搜索 opens a panel over the window, the list staying; Esc
// closes it. Elsewhere the sidebar has the field, and the results take
// the list's place.
func TestMacSearchPanel(t *testing.T) {
	withMac(t, true)
	m := searchModel()
	tt := mui.NewTesterWith(func() { Shell(m) }, 1280, 800, mui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.SetTitleBar(mui.TitleBar{Height: 28, Left: 78})
	if _, ok := tt.Find("关闭搜索"); ok {
		t.Fatal("the panel shows before 搜索")
	}
	click(t, tt, "搜索")
	if _, ok := tt.Find("关闭搜索"); !ok {
		t.Fatal("搜索 opened no panel")
	}
	m.Search.Set("周会")
	tt.Frame()
	has(t, tt, "部门周会")
	if _, ok := tt.Find("任务列表"); !ok {
		t.Error("the list went")
	}
	if _, ok := tt.Find("搜索结果"); ok {
		t.Error("the results took the list's place on a Mac")
	}
	// ↓ and Return open the second, closing the panel.
	var opened string
	m.OpenResult = func(id string) { opened = id }
	tt.KeyPress(0, mui.KeyDown)
	tt.KeyPress(0, mui.KeyEnter)
	tt.Frame()
	if opened != "task:y" {
		t.Errorf("↓ Return opened %q, want task:y", opened)
	}
	if _, ok := tt.Find("关闭搜索"); ok {
		t.Error("opening a result left the panel")
	}
	click(t, tt, "搜索")
	tt.KeyPress(0, mui.KeyEscape)
	tt.Frame()
	if _, ok := tt.Find("关闭搜索"); ok {
		t.Error("Esc left the panel")
	}
	if q := m.Search.Peek(); q != "" {
		t.Errorf("closing left %q typed", q)
	}
}

func TestSearchInSidebarElsewhere(t *testing.T) {
	withMac(t, false)
	m := searchModel()
	tt := mui.NewTesterWith(func() { Shell(m) }, 1280, 800, mui.TesterOptions{})
	t.Cleanup(tt.Close)
	m.Search.Set("周会")
	tt.Frame()
	if _, ok := tt.Find("搜索结果"); !ok {
		t.Error("no results in the list's place off a Mac")
	}
	if _, ok := tt.Find("关闭搜索"); ok {
		t.Error("a search panel off a Mac")
	}
}
