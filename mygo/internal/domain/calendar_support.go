// From apple/OpenTodoKit/Sources/OpenTodoDomain/Views.swift: the one
// function the calendar needs from it (calendar.go and calendar_extras.go
// order tasks by it), ported here until Views.swift is. It belongs in
// views.go: when that file is ported, it brings CompareByPriority along;
// delete this file then.

package domain

import "cmp"

// CompareByPriority orders tasks higher priority first, then newer first
// (later CreatedAt).
func CompareByPriority(a, b Task) int {
	if a.Priority != b.Priority {
		return cmp.Compare(b.Priority, a.Priority)
	}
	return cmp.Compare(b.CreatedAt, a.CreatedAt)
}
