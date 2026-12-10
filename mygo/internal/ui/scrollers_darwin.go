//go:build darwin && !ios

package ui

import (
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// systemLegacyScrollers reports whether the Mac shows the scroll bars that
// always show and take room (系统设置 › 外观 › 显示滚动条, with a mouse
// plugged in): NSScroller's preferredScrollerStyle is legacy.
func systemLegacyScrollers() bool {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL); err != nil {
		return false
	}
	c := objc.GetClass("NSScroller")
	if c == 0 {
		return false
	}
	return objc.Send[int](objc.ID(c), objc.RegisterName("preferredScrollerStyle")) == 0
}
