// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/SelectionTests.swift,
// itself from the group "the selection" of `app/test/selection_test.dart`.
// Its third test ("a new view starts afresh") is about the state layer
// clearing the selection when the view changes; here only Clear is
// checked. The widget tests of that file (the panel, the phone's bar) are
// for the UI; the clicks they make are checked through TapTask below.

package domain

import (
	"maps"
	"testing"
)

// expectIDs is `#expect(s.ids == [...])`.
func expectIDs(t *testing.T, s TaskSelection, ids ...string) {
	t.Helper()
	if !maps.Equal(s.IDs, idSet(ids...)) {
		t.Errorf("got %v, want %v", s.IDs, ids)
	}
}

// selection.toggle: ⌘-click brings the open task along; again takes one out
func TestSelectionToggle(t *testing.T) {
	var s TaskSelection
	s.Toggle("b", Some("a"))
	expectIDs(t, s, "a", "b")
	s.Toggle("a", None[string]())
	expectIDs(t, s, "b")
	s.Toggle("b", None[string]())
	expectTrue(t, !s.Active(), "nothing picked")
}

// selection.range: Shift-click takes the range from the last pick, either
// way
func TestSelectionRange(t *testing.T) {
	order := []string{"a", "b", "c", "d", "e"}
	var s TaskSelection
	s.Toggle("b", None[string]())
	s.Extend("d", order, None[string]())
	expectIDs(t, s, "b", "c", "d")
	s.Extend("a", order, None[string]())
	expectIDs(t, s, "a", "b", "c", "d")
	s.Clear()
	// Nothing picked yet: from the task open in the detail.
	s.Extend("c", order, Some("e"))
	expectIDs(t, s, "c", "d", "e")
}

// selection.selectAllAndClear: select all, and clearing starts afresh
func TestSelectionSelectAllAndClear(t *testing.T) {
	var s TaskSelection
	s.SelectAll([]string{"a", "b"})
	expectIDs(t, s, "a", "b")
	expectEqual(t, s.Anchor, Some("a"))
	s.Clear()
	expectTrue(t, len(s.IDs) == 0 && !s.Anchor.OK, "cleared")
	s.Start("x")
	expectIDs(t, s, "x")
	expectEqual(t, s.Anchor, Some("x"))
}

// The clicks of the widget tests ("desktop: ⌘-click and Shift-click pick
// tasks", "phone: 多选 from the menu; taps pick").

// selection.desktopClicks: desktop clicks: plain opens, ⌘ and Shift pick
func TestSelectionDesktopClicks(t *testing.T) {
	// The inbox shows 丁 丙 乙 甲.
	order := []string{"丁", "丙", "乙", "甲"}
	var s TaskSelection
	none := None[string]()
	expectEqual(t, TapTask("丁", &s, order, none, 0, false), Some("丁"))
	expectTrue(t, !s.Active(), "nothing picked")
	expectEqual(t, TapTask("乙", &s, order, Some("丁"), TapModifiersCommand, false), none)
	expectIDs(t, s, "丁", "乙")
	// Shift-click from 乙 to 甲 adds 甲; ⌘-click adds 丙.
	TapTask("甲", &s, order, Some("丁"), TapModifiersShift, false)
	expectEqual(t, len(s.IDs), 3)
	TapTask("丙", &s, order, Some("丁"), TapModifiersCommand, false)
	expectEqual(t, len(s.IDs), 4)
	// A plain click stops picking and opens.
	expectEqual(t, TapTask("甲", &s, order, Some("丁"), 0, false), Some("甲"))
	expectTrue(t, !s.Active(), "picking stopped")
}

// selection.phoneTaps: phone: once picking, a tap picks instead of opening
func TestSelectionPhoneTaps(t *testing.T) {
	var s TaskSelection
	none := None[string]()
	expectEqual(t, TapTask("甲", &s, nil, none, 0, true), Some("甲"))
	s.Start("甲")
	expectEqual(t, TapTask("丙", &s, nil, none, 0, true), none)
	expectIDs(t, s, "甲", "丙")
	TapTask("甲", &s, nil, none, 0, true)
	TapTask("丙", &s, nil, none, 0, true)
	expectTrue(t, !s.Active(), "nothing picked")
}
