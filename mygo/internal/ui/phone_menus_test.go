package ui

import (
	"testing"

	mui "github.com/egoist/mygo/ui"
)

// A phone draws its menus in the window (Android's PopupMenu has no
// submenus: MyGo flattens them to “分组：时间 › 按时间”); a desktop keeps
// the system's.
func TestPhonesDrawTheirMenus(t *testing.T) {
	if p, ok := menuPresentation(true); !ok || p != mui.PopoverMenus {
		t.Errorf("phone: %v %v", p, ok)
	}
	if _, ok := menuPresentation(false); ok {
		t.Error("a desktop changes its menus")
	}
}
