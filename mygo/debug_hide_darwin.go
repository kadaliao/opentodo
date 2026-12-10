//go:build otdebug && darwin

package main

import (
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// hideBehindDesktop puts the window one level below the desktop picture,
// as the Swift app's -OTHiddenWindows does: nobody sees it come and go,
// and `screencapture -l` still captures it.
//
// MyGo draws no frames while nothing of a window shows (its occlusion
// state), which is always so behind the desktop: the window's class is
// told to answer that it shows, so that it draws as the data comes in.
// Only this debug build does that.
//
// below is how many levels under the desktop's: a window further below
// shows through the material of one above it.
func hideBehindDesktop(w *mygo.Window, below int32) {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	var levelForKey func(int32) int32
	purego.RegisterLibFunc(&levelForKey, cg, "CGWindowLevelForKey")
	var classOf func(uintptr) uintptr
	purego.RegisterLibFunc(&classOf, lib, "object_getClass")
	var replaceMethod func(cls, sel, imp uintptr, types string) uintptr
	purego.RegisterLibFunc(&replaceMethod, lib, "class_replaceMethod")

	win := objc.ID(w.NativeHandle())
	const visible = 1 << 1 // NSWindowOcclusionStateVisible
	imp := objc.NewIMP(func(objc.ID, objc.SEL) uint { return visible })
	replaceMethod(classOf(uintptr(win)), uintptr(objc.RegisterName("occlusionState")), uintptr(imp), "Q@:")

	const desktopKey = 2 // kCGDesktopWindowLevelKey
	level := levelForKey(desktopKey) - below
	objc.Send[objc.ID](win, objc.RegisterName("setLevel:"), int(level))
}
