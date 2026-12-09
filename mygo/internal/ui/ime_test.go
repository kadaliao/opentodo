package ui

import (
	"testing"

	mui "github.com/egoist/mygo/ui"
)

// "buy milk" typed with Gboard, "milk" still underlined (composed), and
// the add button tapped: the task is "buy milk", not "buy" (Android,
// 2026-12-09). The button keeps the focus, so the composition is still
// there to commit.
func TestQuickAddKeepsWhatIsComposed(t *testing.T) {
	for _, w := range []float32{1280, 390} {
		tt := newShell(t, w, 844, false)
		click(t, tt, "新建任务")
		if !tt.Focused("添加任务") {
			t.Fatalf("%v: the quick-add field hasn't the focus", w)
		}
		tt.Type("buy ")
		tt.Compose("milk", 4)
		if it, ok := tt.AccessByRole(mui.RoleButton, "添加"); !ok {
			t.Fatalf("%v: no 添加 button", w)
		} else {
			tt.ClickAt(it.Bounds.Center())
		}
		tt.Frame()
		has(t, tt, "buy milk")
		if !tt.Focused("添加任务") {
			t.Errorf("%v: the field lost the focus", w)
		}
		// Empty, + only puts the cursor back in the field.
		if it, ok := tt.AccessByRole(mui.RoleButton, "添加"); ok {
			tt.ClickAt(it.Bounds.Center())
			tt.Frame()
		}
		has(t, tt, "buy milk")
		clean(t, tt)
	}
}
