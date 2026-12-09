package ui

import "testing"

// The sidebar's search names its shortcut as the system writes it: ⌘F on
// a Mac, Ctrl+F on Windows and Linux, nothing on a phone or a tablet.
func TestShortcutHints(t *testing.T) {
	defer func(os string) { keysOS = os }(keysOS)
	for _, c := range []struct{ os, hint string }{
		{"darwin", "⌘F"}, {"windows", "Ctrl+F"}, {"linux", "Ctrl+F"}, {"android", ""}, {"ios", ""},
	} {
		keysOS = c.os
		if got := shortcutHint("F"); got != c.hint {
			t.Errorf("%s: %q, want %q", c.os, got, c.hint)
		}
		tt := newShell(t, 1280, 800, false)
		for _, other := range []string{"⌘F", "Ctrl+F"} {
			if shows := tt.HasText(other); shows != (other == c.hint) {
				t.Errorf("%s: %q showing: %v", c.os, other, shows)
			}
		}
	}
}
