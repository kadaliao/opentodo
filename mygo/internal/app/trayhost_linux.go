//go:build linux && !android

package app

// Whether a tray host runs, asked of the session bus through GIO, which
// GTK loads anyway: no command-line tool (gdbus, dbus-send) has to be
// installed, and none of them was on a Debian system with the app's
// package alone, where the window then hid itself with no tray to bring
// it back.

import (
	"sync"

	"github.com/ebitengine/purego"
)

var gio struct {
	once sync.Once
	ok   bool

	busGetSync   func(busType int32, cancellable uintptr, gerr *uintptr) uintptr
	call         func(conn uintptr, name, path, iface, method string, params, replyType uintptr, flags, timeout int32, cancellable uintptr, gerr *uintptr) uintptr
	newString    func(s string) uintptr
	newTuple     func(children *uintptr, n uintptr) uintptr
	childValue   func(v uintptr, i uintptr) uintptr
	boolean      func(v uintptr) int32
	variantUnref func(v uintptr)
	objectUnref  func(o uintptr)
	errorFree    func(e uintptr)
}

func loadGIO() bool {
	gio.once.Do(func() {
		lib, err := purego.Dlopen("libgio-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		for name, fn := range map[string]any{
			"g_bus_get_sync": &gio.busGetSync, "g_dbus_connection_call_sync": &gio.call,
			"g_variant_new_string": &gio.newString, "g_variant_new_tuple": &gio.newTuple,
			"g_variant_get_child_value": &gio.childValue, "g_variant_get_boolean": &gio.boolean,
			"g_variant_unref": &gio.variantUnref, "g_object_unref": &gio.objectUnref, "g_error_free": &gio.errorFree,
		} {
			sym, err := purego.Dlsym(lib, name)
			if err != nil {
				return
			}
			purego.RegisterFunc(fn, sym)
		}
		gio.ok = true
	})
	return gio.ok
}

// statusNotifierWatcher asks the session bus whether a tray host runs
// (org.kde.StatusNotifierWatcher has an owner). No session bus is no
// tray: the items are D-Bus objects. known is false only when GIO itself
// cannot be loaded. It waits at most half a second.
func statusNotifierWatcher() (watcher, known bool) {
	if !loadGIO() {
		return false, false
	}
	const sessionBus = 2
	var gerr uintptr
	conn := gio.busGetSync(sessionBus, 0, &gerr)
	if conn == 0 {
		if gerr != 0 {
			gio.errorFree(gerr)
		}
		return false, true
	}
	defer gio.objectUnref(conn)
	arg := gio.newString("org.kde.StatusNotifierWatcher")
	params := gio.newTuple(&arg, 1)
	reply := gio.call(conn, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "NameHasOwner",
		params, 0, 0, 500, 0, &gerr)
	if reply == 0 {
		if gerr != 0 {
			gio.errorFree(gerr)
		}
		return false, true
	}
	defer gio.variantUnref(reply)
	b := gio.childValue(reply, 0)
	defer gio.variantUnref(b)
	return gio.boolean(b) != 0, true
}
