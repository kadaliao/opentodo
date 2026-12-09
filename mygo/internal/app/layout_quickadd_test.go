package app

import (
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
)

// Ctrl+N, and the tray's 快速添加 and the global shortcut (the shell's
// AddTask), put the cursor in a field on a board and a timeline too, not
// only in a list (found on Linux: with 收集箱 shown as a timeline, the
// global shortcut brought the window forward and the keys typed went
// nowhere).
func TestNewTaskReachesBoardAndTimeline(t *testing.T) {
	for _, layout := range []data.ListLayout{data.ListLayoutTimeline, data.ListLayoutBoard} {
		f := newFixture(t, 1280, 800, false, seedScreens)
		f.live.lay.setLayout("smart:inbox", string(layout))
		f.live.current.Set("smart:inbox")
		f.settle()

		f.press(mui.Cmd, mui.KeyN)
		f.tt.Type("键盘加的 " + string(layout))
		f.press(0, mui.KeyEnter)
		if _, ok := f.titled("键盘加的 " + string(layout)); !ok {
			t.Errorf("%s: Ctrl+N didn't reach a field", layout)
		}
		f.tt.Key(0, mui.KeyEscape)
		f.settle()

		f.live.Actions().AddTask()
		f.settle()
		f.tt.Type("快捷键加的 " + string(layout))
		f.press(0, mui.KeyEnter)
		if _, ok := f.titled("快捷键加的 " + string(layout)); !ok {
			t.Errorf("%s: AddTask didn't reach a field", layout)
		}
	}
}
