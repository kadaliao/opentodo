package app

// Windows and Linux around the window (the Swift version's SystemServices
// and IntegrationSettings for the Mac, as far as they apply): the window
// closes to a tray icon so that reminders still go off (a menu of 打开
// OpenTodo, 快速添加, 退出), the app can start at login, runs once (a
// second launch brings the first one's window forward), and a global
// shortcut brings the window forward with the cursor in the quick-add
// field (there is no floating quick-add panel as on the Mac: a second
// window would need its own Live and database goroutine).
//
// The choices are this computer's, in key_values (KeyCloseToTray,
// KeyQuickAddShortcut, KeyQuickAddShortcutOn); 开机时启动 is the system's
// own (App.OpenAtLogin). Signing out clears key_values, and with them
// these choices, as it does 外观.
//
// Threading: everything here runs on the main thread (MyGo's events, tray
// menus, global shortcuts and the window's handlers all do), but
// LoadDesktop, which reads the database before the window, and the
// writes, which go through Live's database goroutine.
//
// Linux: a tray needs a StatusNotifierWatcher (KDE Plasma, most panels;
// GNOME only with the AppIndicator extension). MyGo makes the icon
// whether or not one is there, so before the window hides itself the
// session bus is asked whether a watcher runs (trayProblem); without one,
// closing the window quits, and 设置 says why. Global shortcuts under
// Wayland go through the desktop's portal (GNOME 48, KDE Plasma 6), which
// may refuse them or pick other keys; what it says shows under the
// shortcut.

import (
	"context"
	_ "embed"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// Keys of the desktop's choices in key_values. MyGo only (the Mac keeps
// its own in UserDefaults).
const (
	// KeyCloseToTray is "0" when closing the window quits; unset (the
	// default) keeps the app in the tray.
	KeyCloseToTray = "desktop.closeToTray"
	// KeyQuickAddShortcutOn is "1" while the global shortcut is on (off by
	// default: on Windows and Linux a global shortcut takes its keys from
	// every other app).
	KeyQuickAddShortcutOn = "desktop.quickAddShortcutOn"
	// KeyQuickAddShortcut is its keys, an accelerator; unset is
	// DefaultQuickAddShortcut.
	KeyQuickAddShortcut = "desktop.quickAddShortcut"
)

// DefaultQuickAddShortcut is the Mac's ⌃⇧A.
const DefaultQuickAddShortcut = "Ctrl+Shift+A"

// Lines 设置 says about the desktop.
const (
	trayMissingLinux = "没有找到托盘（GNOME 要装 AppIndicator 扩展），关闭窗口会退出 OpenTodo，提醒也就不会弹出。"
	trayFailed       = "托盘图标没能显示，关闭窗口会退出 OpenTodo。"
	// shortcutTaken is the Mac's hotKeyProblem for .taken.
	shortcutTaken       = "这个快捷键被别的应用占用了，换一个试试"
	shortcutUnsupported = "这个桌面用不了全局快捷键（Wayland 下要 GNOME 48 或 KDE Plasma 6 以上，并且安装了 OpenTodo）"
	shortcutDeclined    = "桌面没有接受这个快捷键，可以在系统设置里给它换一个"
	shortcutRebound     = "桌面把它设成了 "
)

// DesktopSystem is what the desktop part needs of the system: MyGo's
// (SystemDesktop), or a stand-in in tests.
type DesktopSystem interface {
	// NewTray shows the tray icon with its menu; the functions are the
	// menu's items. The returned function takes it away.
	NewTray(open, quickAdd, quit func()) (destroy func(), err error)
	// TrayProblem says why no tray shows, "" when one does (or it can't
	// tell).
	TrayProblem() string
	OpenAtLogin() bool
	SetOpenAtLogin(on bool) error
	// RegisterShortcut makes acc a global shortcut calling fn; onKeys hears
	// the keys a desktop that binds them itself chose ("" none).
	RegisterShortcut(acc string, onKeys func(keys string), fn func()) error
	UnregisterShortcut(acc string)
}

// DesktopWindow is what the desktop part does with the main window.
type DesktopWindow interface {
	Show()
	Hide()
	Quit()
}

// Desktop is the desktop part: nil on phones. Make it with LoadDesktop
// before the window, Attach it once the window is there.
type Desktop struct {
	sys DesktopSystem
	win DesktopWindow

	closeToTray bool
	shortcutOn  bool
	shortcut    string

	destroyTray func()
	trayErr     string
	loginErr    string
	// registered is the accelerator registered now, "" none; boundKeys
	// what a desktop that binds them said (None until it did).
	registered string
	boundKeys  domain.Opt[string]
	keyErr     string
	paused     bool
	quitting   bool

	// actions are the shell's (Live.Actions), once it is made.
	actions *ui.ShellActions
	// changed refreshes what 设置 shows, while it is made.
	changed func()
}

// LoadDesktop reads the desktop's choices (call it before the window, off
// any view: it reads the database). Nil where there is no desktop part
// (phones).
func LoadDesktop(ctx context.Context, db *data.DB, sys DesktopSystem) *Desktop {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return nil
	}
	d := &Desktop{sys: sys, closeToTray: true, shortcut: DefaultQuickAddShortcut}
	if v, err := db.GetValue(ctx, KeyCloseToTray); err == nil && v == domain.Some("0") {
		d.closeToTray = false
	}
	if v, err := db.GetValue(ctx, KeyQuickAddShortcutOn); err == nil && v == domain.Some("1") {
		d.shortcutOn = true
	}
	if v, err := db.GetValue(ctx, KeyQuickAddShortcut); err == nil && v.OK && v.V != "" {
		d.shortcut = v.V
	}
	return d
}

// StartsHidden reports whether the window should open hidden: started at
// login, into the tray.
func (d *Desktop) StartsHidden(openedAtLogin bool) bool {
	return openedAtLogin && d.closeToTray && d.sys.TrayProblem() == ""
}

// Attach takes over the window: the tray, closing to it, the shortcut.
// Main thread, once the window is made.
func (d *Desktop) Attach(win DesktopWindow) {
	d.win = win
	d.syncTray()
	d.syncShortcut()
}

// Quitting is for App.OnBeforeQuit: closes from now on close.
func (d *Desktop) Quitting() { d.quitting = true }

// Closing is for the window's OnClose: true when the close is to hide the
// window into the tray instead (the caller prevents it).
func (d *Desktop) Closing() bool {
	if d.quitting || !d.closeToTray || d.destroyTray == nil {
		return false
	}
	if p := d.sys.TrayProblem(); p != "" {
		d.trayErr = p
		d.refresh()
		return false
	}
	d.win.Hide()
	return true
}

// ShowWindow brings the window forward: the tray's 打开 OpenTodo, a second
// launch, a notification clicked.
func (d *Desktop) ShowWindow() {
	if d.win != nil {
		d.win.Show()
	}
}

// QuickAdd brings the window forward with the cursor in the quick-add
// field: the tray's 快速添加, the global shortcut.
func (d *Desktop) QuickAdd() {
	d.ShowWindow()
	if a := d.actions; a != nil && a.AddTask != nil {
		a.AddTask()
	}
}

// Detach takes the tray and the shortcut away (the app quits).
func (d *Desktop) Detach() {
	if d.destroyTray != nil {
		d.destroyTray()
		d.destroyTray = nil
	}
	if d.registered != "" {
		d.sys.UnregisterShortcut(d.registered)
		d.registered = ""
	}
}

func (d *Desktop) refresh() {
	if d.changed != nil {
		d.changed()
	}
}

// syncTray shows the tray while the window closes to it.
func (d *Desktop) syncTray() {
	if d.win == nil {
		return
	}
	switch {
	case d.closeToTray && d.destroyTray == nil:
		destroy, err := d.sys.NewTray(d.ShowWindow, d.QuickAdd, d.win.Quit)
		if err != nil {
			d.trayErr = trayFailed
		} else {
			d.destroyTray, d.trayErr = destroy, d.sys.TrayProblem()
		}
	case !d.closeToTray && d.destroyTray != nil:
		d.destroyTray()
		d.destroyTray, d.trayErr = nil, ""
	}
	d.refresh()
}

// syncShortcut registers the shortcut while it is on (and not paused for
// its field recording new keys), with the keys chosen.
func (d *Desktop) syncShortcut() {
	if d.win == nil {
		return
	}
	want := ""
	if d.shortcutOn && !d.paused {
		want = d.shortcut
	}
	if want == d.registered {
		d.refresh()
		return
	}
	if d.registered != "" {
		d.sys.UnregisterShortcut(d.registered)
		d.registered = ""
	}
	if !d.paused {
		d.keyErr = ""
		d.boundKeys = domain.None[string]()
	}
	if want != "" {
		acc := want
		err := d.sys.RegisterShortcut(acc, func(keys string) {
			if d.registered == acc {
				d.boundKeys = domain.Some(keys)
				d.refresh()
			}
		}, d.QuickAdd)
		switch {
		case err == nil:
			d.registered = acc
		case errors.Is(err, errors.ErrUnsupported):
			d.keyErr = shortcutUnsupported
		default:
			d.keyErr = shortcutTaken
		}
	}
	d.refresh()
}

// values are what 设置 shows.
func (d *Desktop) values() ui.DesktopValues {
	v := ui.DesktopValues{
		CloseToTray: d.closeToTray, TrayProblem: d.trayErr,
		OpenAtLogin: d.sys.OpenAtLogin(), OpenAtLoginProblem: d.loginErr,
		QuickAddKeyOn: d.shortcutOn, QuickAddKey: d.shortcut, DefaultQuickAddKey: DefaultQuickAddShortcut,
		QuickAddProblem: d.keyErr,
	}
	if keys, ok := d.boundKeys.Get(); ok && v.QuickAddProblem == "" {
		switch {
		case keys == "":
			v.QuickAddProblem = shortcutDeclined
		case !sameKeys(keys, d.shortcut):
			v.QuickAddProblem = shortcutRebound + keys
		}
	}
	return v
}

// sameKeys compares two ways of writing keys ("Ctrl+Shift+A",
// "<Control><Shift>a"), roughly: the letters of each, case aside.
func sameKeys(a, b string) bool {
	norm := func(s string) string {
		s = strings.ToLower(s)
		s = strings.NewReplacer("control", "ctrl", "<", "", ">", "+", " ", "").Replace(s)
		return strings.Trim(s, "+")
	}
	return norm(a) == norm(b)
}

// model is 通用's 后台运行 and 快速添加, over l's database goroutine.
func (d *Desktop) model(l *Live) *ui.DesktopSettings {
	shown := mui.NewSignalFunc(d.values(), func(a, b ui.DesktopValues) bool { return a == b })
	d.changed = func() { shown.Set(d.values()) }
	mui.OnCleanup(func() { d.changed = nil })
	store := func(key string, value domain.Opt[string]) {
		l.write(func(ctx context.Context) error { return l.db.SetValue(ctx, key, value) }, nil)
	}
	return &ui.DesktopSettings{
		Values: shown.Get,
		SetCloseToTray: func(on bool) {
			d.closeToTray = on
			if on {
				store(KeyCloseToTray, domain.None[string]())
			} else {
				store(KeyCloseToTray, domain.Some("0"))
			}
			d.syncTray()
		},
		SetOpenAtLogin: func(on bool) {
			d.loginErr = ""
			if err := d.sys.SetOpenAtLogin(on); err != nil {
				d.loginErr = "没能更改：" + err.Error()
			}
			d.refresh()
		},
		SetQuickAddKey: func(on bool, keys string) {
			if keys == "" {
				keys = DefaultQuickAddShortcut
			}
			if on != d.shortcutOn {
				d.shortcutOn = on
				if on {
					store(KeyQuickAddShortcutOn, domain.Some("1"))
				} else {
					store(KeyQuickAddShortcutOn, domain.None[string]())
				}
			}
			if keys != d.shortcut {
				d.shortcut = keys
				if sameKeys(keys, DefaultQuickAddShortcut) {
					store(KeyQuickAddShortcut, domain.None[string]())
				} else {
					store(KeyQuickAddShortcut, domain.Some(keys))
				}
			}
			d.syncShortcut()
		},
		PauseQuickAddKey: func(paused bool) {
			d.paused = paused
			d.syncShortcut()
		},
	}
}

// MARK: - The system

// trayIcon is the app's icon at 32 pixels, in color (Windows' and Linux's
// trays show icons in color).
//
//go:embed tray.png
var trayIcon []byte

// SystemDesktop is MyGo's desktop.
type SystemDesktop struct{}

func (SystemDesktop) NewTray(open, quickAdd, quit func()) (func(), error) {
	t, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "main",
		Icon:    trayIcon,
		ToolTip: "OpenTodo",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开 OpenTodo", Click: func(*mygo.MenuItem, *mygo.Window) { open() }},
			{Label: "快速添加", Click: func(*mygo.MenuItem, *mygo.Window) { quickAdd() }},
			mygo.Separator(),
			{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { quit() }},
		}),
	})
	if err != nil {
		return nil, err
	}
	return t.Destroy, nil
}

func (SystemDesktop) TrayProblem() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	if watcher, known := statusNotifierWatcher(); known && !watcher {
		return trayMissingLinux
	}
	return ""
}

func (SystemDesktop) OpenAtLogin() bool            { return mygo.App.OpenAtLogin() }
func (SystemDesktop) SetOpenAtLogin(on bool) error { return mygo.App.SetOpenAtLogin(on) }

func (SystemDesktop) RegisterShortcut(acc string, onKeys func(string), fn func()) error {
	return mygo.GlobalShortcut.RegisterWith(acc, mygo.GlobalShortcutOptions{Description: "快速添加", OnKeys: onKeys}, fn)
}

func (SystemDesktop) UnregisterShortcut(acc string) { mygo.GlobalShortcut.Unregister(acc) }

// statusNotifierWatcher asks the session bus whether a tray host runs
// (org.kde.StatusNotifierWatcher has an owner), with gdbus or dbus-send;
// known is false when neither is there to ask, or the bus doesn't answer.
// It waits at most half a second.
func statusNotifierWatcher() (watcher, known bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	const name = "org.kde.StatusNotifierWatcher"
	if out, err := exec.CommandContext(ctx, "gdbus", "call", "--session", "--dest", "org.freedesktop.DBus",
		"--object-path", "/org/freedesktop/DBus", "--method", "org.freedesktop.DBus.NameHasOwner", name).Output(); err == nil {
		return strings.Contains(string(out), "true"), true
	}
	if out, err := exec.CommandContext(ctx, "dbus-send", "--session", "--print-reply", "--dest=org.freedesktop.DBus",
		"/org/freedesktop/DBus", "org.freedesktop.DBus.NameHasOwner", "string:"+name).Output(); err == nil {
		return strings.Contains(string(out), "true"), true
	}
	return false, false
}

// MyGoWindow is the main window as the desktop part uses it.
type MyGoWindow struct{ W *mygo.Window }

func (w MyGoWindow) Show() {
	if w.W.IsMinimized() {
		w.W.Restore()
	}
	w.W.Show()
	w.W.Focus()
}

func (w MyGoWindow) Hide() { w.W.Hide() }
func (MyGoWindow) Quit()   { mygo.App.Quit() }
