package app

import (
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// Shell is the main window's shell over the database, as the app shows
// it, in the 外观 chosen; call it in the window's view. It returns the
// state behind it (for tests: Live.Wait).
func Shell(db *data.DB, repo *data.TaskRepo, opts Options) *Live {
	l := New(db, repo, opts)
	m := l.Model()
	showing(l, m) // debug_open.go
	ui.Shell(m)
	ui.UseAppearance(l.st.appearance.Get)
	return l
}
