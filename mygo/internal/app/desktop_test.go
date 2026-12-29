package app

// The desktop part (desktop.go) over a stand-in system: the tray comes and
// goes with 关闭窗口后留在托盘, closing hides the window while it is on,
// the global shortcut registers, brings the window forward with the cursor
// in the quick-add field, and says what went wrong; the choices are
// stored. Goldens of 通用 with its rows.

import (
	"context"
	"errors"
	"fmt"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

type fakeDesktop struct {
	trays       int // shown now
	trayProblem string
	trayErr     error
	menu        struct{ open, quickAdd, quit func() }
	login       bool
	loginErr    error
	shortcuts   map[string]func()
	onKeys      map[string]func(string)
	registerErr error
	log         []string
}

func newFakeDesktop() *fakeDesktop {
	return &fakeDesktop{shortcuts: map[string]func(){}, onKeys: map[string]func(string){}}
}

func (s *fakeDesktop) NewTray(open, quickAdd, quit func()) (func(), error) {
	if s.trayErr != nil {
		return nil, s.trayErr
	}
	s.trays++
	s.menu.open, s.menu.quickAdd, s.menu.quit = open, quickAdd, quit
	s.log = append(s.log, "tray")
	return func() { s.trays--; s.log = append(s.log, "no tray") }, nil
}

func (s *fakeDesktop) TrayProblem() string { return s.trayProblem }
func (s *fakeDesktop) OpenAtLogin() bool   { return s.login }

func (s *fakeDesktop) SetOpenAtLogin(on bool) error {
	if s.loginErr != nil {
		return s.loginErr
	}
	s.login = on
	return nil
}

func (s *fakeDesktop) RegisterShortcut(acc string, onKeys func(string), fn func()) error {
	if s.registerErr != nil {
		return s.registerErr
	}
	s.shortcuts[acc], s.onKeys[acc] = fn, onKeys
	s.log = append(s.log, "register "+acc)
	return nil
}

func (s *fakeDesktop) UnregisterShortcut(acc string) {
	delete(s.shortcuts, acc)
	delete(s.onKeys, acc)
	s.log = append(s.log, "unregister "+acc)
}

type fakeWindow struct{ log []string }

func (w *fakeWindow) Show() { w.log = append(w.log, "show") }
func (w *fakeWindow) Hide() { w.log = append(w.log, "hide") }
func (w *fakeWindow) Quit() { w.log = append(w.log, "quit") }

// desktopFixture is the shell with the desktop part over sys, attached to
// a stand-in window; prepare writes stored choices first.
func desktopFixture(t *testing.T, sys *fakeDesktop, dark bool, prepare func(db *data.DB)) (*fixture, *Desktop, *fakeWindow) {
	t.Helper()
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if prepare != nil {
		prepare(db)
	}
	d := LoadDesktop(context.Background(), db, sys)
	win := &fakeWindow{}
	d.Attach(win)
	f := newFixtureWith(t, fixtureOptions{w: 1280, h: 800, dark: dark, db: db, seed: seedScreens, desktop: d})
	return f, d, win
}

func (f *fixture) value(key string) domain.Opt[string] {
	f.t.Helper()
	v, err := f.db.GetValue(context.Background(), key)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

// flip clicks the switch labelled label.
func (f *fixture) flip(label string) {
	f.t.Helper()
	sw, ok := f.tt.AccessByRole(mui.RoleSwitch, label)
	if !ok {
		f.t.Fatalf("no switch %q", label)
	}
	f.tt.ClickAt(sw.Bounds.Center())
	f.settle()
}

func TestDesktopTray(t *testing.T) {
	sys := newFakeDesktop()
	f, d, win := desktopFixture(t, sys, false, nil)
	// On by default: the tray shows, closing hides the window.
	if sys.trays != 1 {
		t.Fatalf("%d trays", sys.trays)
	}
	if !d.Closing() || win.log[len(win.log)-1] != "hide" {
		t.Errorf("close: %v", win.log)
	}
	// The menu: 打开 OpenTodo shows it, 快速添加 too with the cursor in the
	// field, 退出 quits.
	sys.menu.open()
	sys.menu.quickAdd()
	f.settle()
	if !f.tt.Focused("添加任务") {
		t.Error("快速添加 didn't focus the field")
	}
	sys.menu.quit()
	if got := fmt.Sprint(win.log); got != "[hide show show quit]" {
		t.Errorf("window: %s", got)
	}

	// Off: no tray, closing closes, and it's stored.
	f.openSettings()
	f.flip("关闭窗口后留在托盘")
	if sys.trays != 0 || d.Closing() {
		t.Errorf("off: %d trays, closing hides", sys.trays)
	}
	if v := f.value(KeyCloseToTray); v != domain.Some("0") {
		t.Errorf("stored %v", v)
	}
	if LoadDesktop(context.Background(), f.db, sys).closeToTray {
		t.Error("not kept for the next start")
	}
	f.flip("关闭窗口后留在托盘")
	if sys.trays != 1 || f.value(KeyCloseToTray).OK {
		t.Errorf("on again: %d trays, stored %v", sys.trays, f.value(KeyCloseToTray))
	}

	// Quitting: closes close.
	d.Quitting()
	if d.Closing() {
		t.Error("closing hid the window while quitting")
	}
}

// fakeTrayIcon stands in for a mygo.Tray's clicks.
type fakeTrayIcon struct{ clicked func() }

func (i *fakeTrayIcon) OnClick(fn func()) func() {
	i.clicked = fn
	return func() { i.clicked = nil }
}

// Issue #22: a click on the tray icon brings the window back, as the
// menu's 打开 OpenTodo does. A double click is two clicks (Windows): the
// window stays.
func TestDesktopTrayClick(t *testing.T) {
	_, d, win := desktopFixture(t, newFakeDesktop(), false, nil)
	icon := &fakeTrayIcon{}
	openOnClick(icon, d.ShowWindow)
	if icon.clicked == nil {
		t.Fatal("nothing hears a click on the icon")
	}
	d.Closing()
	icon.clicked()
	icon.clicked()
	if got := fmt.Sprint(win.log); got != "[hide show show]" {
		t.Errorf("window: %s", got)
	}
}

// Linux without a tray host (GNOME without the extension): the window
// closes, and 设置 says why; the switch can't be turned on.
func TestDesktopWithoutATrayHost(t *testing.T) {
	sys := newFakeDesktop()
	sys.trayProblem = trayMissingLinux
	f, d, win := desktopFixture(t, sys, false, nil)
	if d.Closing() || len(win.log) != 0 {
		t.Errorf("closing hid the window: %v", win.log)
	}
	if d.StartsHidden(true) {
		t.Error("starts hidden with nowhere to come back from")
	}
	f.openSettings()
	f.has(trayMissingLinux)
	if sw, ok := f.tt.AccessByRole(mui.RoleSwitch, "关闭窗口后留在托盘"); !ok || !sw.Disabled {
		t.Errorf("the switch: %+v %v", sw, ok)
	}
}

func TestDesktopOpenAtLogin(t *testing.T) {
	sys := newFakeDesktop()
	f, _, _ := desktopFixture(t, sys, false, nil)
	f.openSettings()
	f.flip("开机时启动")
	if !sys.login {
		t.Error("not set")
	}
	sys.loginErr = errors.New("拒绝访问")
	f.flip("开机时启动")
	f.has("没能更改：拒绝访问")
	if !sys.login {
		t.Error("changed though refused")
	}
}

func TestDesktopQuickAddShortcut(t *testing.T) {
	sys := newFakeDesktop()
	f, _, win := desktopFixture(t, sys, false, nil)
	// Off by default: on Windows and Linux it takes the keys from every app.
	if len(sys.shortcuts) != 0 {
		t.Fatalf("registered %v", sys.shortcuts)
	}
	f.openSettings()
	f.flip("用快捷键快速添加")
	fn := sys.shortcuts[DefaultQuickAddShortcut]
	if fn == nil {
		t.Fatalf("not registered: %v", sys.log)
	}
	if f.value(KeyQuickAddShortcutOn) != domain.Some("1") {
		t.Error("not stored")
	}
	// Pressed with 设置 open, in a list that adds nowhere (已完成): the
	// window comes forward, 设置 goes, the cursor is in 收集箱's field.
	f.click("完成")
	f.click("已完成")
	fn()
	f.settle()
	if win.log[len(win.log)-1] != "show" {
		t.Errorf("window: %v", win.log)
	}
	if got := f.live.current.Peek(); got != "smart:inbox" {
		t.Errorf("view %q", got)
	}
	if !f.tt.Focused("添加任务") {
		t.Error("the field isn't focused")
	}

	// A desktop that binds the keys itself (Wayland) and declines them.
	f.openSettings()
	sys.onKeys[DefaultQuickAddShortcut]("")
	f.settle()
	f.has(shortcutDeclined)
	// Other keys it picked.
	sys.onKeys[DefaultQuickAddShortcut]("Ctrl+Alt+Q")
	f.settle()
	f.has(shortcutRebound + "Ctrl+Alt+Q")
	sys.onKeys[DefaultQuickAddShortcut]("<Control><Shift>a")
	f.settle()
	f.hasNot(shortcutDeclined, shortcutRebound+"Ctrl+Alt+Q")

	// Taken by another app.
	f.flip("用快捷键快速添加")
	if len(sys.shortcuts) != 0 {
		t.Errorf("still registered: %v", sys.log)
	}
	sys.registerErr = errors.New("taken")
	f.flip("用快捷键快速添加")
	f.has(shortcutTaken)
	// A desktop without global shortcuts.
	f.flip("用快捷键快速添加")
	sys.registerErr = fmt.Errorf("no portal: %w", errors.ErrUnsupported)
	f.flip("用快捷键快速添加")
	f.has(shortcutUnsupported)
}

// Stored keys come back at the next start.
func TestDesktopStoredShortcut(t *testing.T) {
	sys := newFakeDesktop()
	desktopFixture(t, sys, false, func(db *data.DB) {
		ctx := context.Background()
		_ = db.SetValue(ctx, KeyQuickAddShortcutOn, domain.Some("1"))
		_ = db.SetValue(ctx, KeyQuickAddShortcut, domain.Some("Ctrl+Alt+T"))
	})
	if sys.shortcuts["Ctrl+Alt+T"] == nil {
		t.Errorf("registered: %v", sys.log)
	}
}

// Goldens: 通用 with 后台运行 and 快速添加, light and dark, and with what
// can go wrong said.
func TestDesktopSettingsGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		dark bool
		bad  bool
	}{
		{"settings-general-desktop", false, false},
		{"settings-general-desktop-dark", true, false},
		{"settings-general-desktop-problems", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			sys := newFakeDesktop()
			sys.login = true
			if c.bad {
				sys.trayProblem = trayMissingLinux
				sys.registerErr = errors.New("taken")
			}
			f, _, _ := desktopFixture(t, sys, c.dark, func(db *data.DB) {
				_ = db.SetValue(context.Background(), KeyQuickAddShortcutOn, domain.Some("1"))
			})
			f.openSettings()
			f.clean()
			golden.Match(t, f.tt, "testdata/"+c.name+".png")
		})
	}
}
