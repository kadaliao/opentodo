// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Selection.swift.
//
// Several tasks picked at once (多选), ported from the logic of
// `app/lib/state/selection.dart`: ⌘-click to pick or unpick, Shift-click for
// a range in the order shown, select all, clear, and on a touch screen a
// picking mode where a tap picks. A plain value: the list, the board, the
// timeline and the calendar each keep one in their state and pass it in.
//
// The Dart notifier also clears itself when the view or module changes;
// that is the state layer's job (reset the value when the view changes).

package domain

import (
	"maps"
	"slices"
)

// TaskSelection is the tasks picked, and where a Shift-click range starts.
// The zero value is nothing picked.
//
// A value, as in Swift: the methods replace IDs with a new set rather than
// change the one there, so a copy never changes under another. Don't modify
// IDs in place either. Compare with Equal.
type TaskSelection struct {
	IDs map[string]struct{}
	// Anchor is where a Shift-click range starts: the task picked last.
	Anchor Opt[string]
}

// NewTaskSelection returns a selection of ids.
func NewTaskSelection(ids []string, anchor Opt[string]) TaskSelection {
	return TaskSelection{IDs: idSet(ids...), Anchor: anchor}
}

func idSet(ids ...string) map[string]struct{} {
	s := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		s[id] = struct{}{}
	}
	return s
}

// Active reports whether any task is picked.
func (s TaskSelection) Active() bool { return len(s.IDs) > 0 }

// Contains reports whether id is picked.
func (s TaskSelection) Contains(id string) bool {
	_, ok := s.IDs[id]
	return ok
}

// Equal reports whether s and o pick the same tasks from the same anchor.
func (s TaskSelection) Equal(o TaskSelection) bool {
	return s.Anchor == o.Anchor && maps.Equal(s.IDs, o.IDs)
}

// Start starts picking with id (from a task's menu: 多选).
func (s *TaskSelection) Start(id string) {
	*s = NewTaskSelection([]string{id}, Some(id))
}

// Toggle adds id or takes it out. Starting from nothing, the task open in
// the detail (current) comes along, as a ⌘-click does elsewhere.
func (s *TaskSelection) Toggle(id string, current Opt[string]) {
	ids := maps.Clone(s.IDs)
	if ids == nil {
		ids = map[string]struct{}{}
	}
	if c, ok := current.Get(); len(ids) == 0 && ok && c != id {
		ids[c] = struct{}{}
	}
	if _, ok := ids[id]; ok {
		delete(ids, id)
	} else {
		ids[id] = struct{}{}
	}
	*s = TaskSelection{IDs: ids, Anchor: Some(id)}
}

// Extend adds every task from the anchor (or current) to id, in the order
// shown (order). When either end isn't in order, toggles id.
func (s *TaskSelection) Extend(id string, order []string, current Opt[string]) {
	from := slices.Index(order, s.Anchor.Or(current.Or(id)))
	to := slices.Index(order, id)
	if from < 0 || to < 0 {
		s.Toggle(id, current)
		return
	}
	ids := maps.Clone(s.IDs)
	if ids == nil {
		ids = map[string]struct{}{}
	}
	for _, x := range order[min(from, to) : max(from, to)+1] {
		ids[x] = struct{}{}
	}
	*s = TaskSelection{IDs: ids, Anchor: Some(s.Anchor.Or(order[from]))}
}

// SelectAll picks every task in order.
func (s *TaskSelection) SelectAll(order []string) {
	anchor := None[string]()
	if len(order) > 0 {
		anchor = Some(order[0])
	}
	*s = NewTaskSelection(order, anchor)
}

// Clear picks nothing.
func (s *TaskSelection) Clear() {
	*s = TaskSelection{}
}

// TapModifiers is the keys held during a click: ⌘ (Ctrl elsewhere) and
// Shift. A bit set.
type TapModifiers int

const (
	TapModifiersCommand TapModifiers = 1
	TapModifiersShift   TapModifiers = 2
)

// Contains reports whether every key of o is held in m.
func (m TapModifiers) Contains(o TapModifiers) bool { return m&o == o }

// TapTask is what a click or tap on a task in a list, on the board, the
// timeline or the calendar does (Dart's `tapTask`): with ⌘ adds it to the
// selection or takes it out; with Shift picks everything up to it in order;
// while picking on a touch screen a tap picks or unpicks; otherwise it
// stops picking and opens the task. current is the task open in the
// detail. Returns the task to open, if any.
func TapTask(id string, selection *TaskSelection, order []string, current Opt[string], modifiers TapModifiers, touch bool) Opt[string] {
	switch {
	case touch && selection.Active():
		selection.Toggle(id, None[string]())
	case modifiers.Contains(TapModifiersCommand):
		selection.Toggle(id, current)
	case modifiers.Contains(TapModifiersShift):
		selection.Extend(id, order, current)
	default:
		if selection.Active() {
			selection.Clear()
		}
		return Some(id)
	}
	return None[string]()
}
