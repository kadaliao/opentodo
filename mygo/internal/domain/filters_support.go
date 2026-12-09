// From apple/OpenTodoKit/Sources/OpenTodoDomain/Views.swift: the few
// functions a filter's date condition needs (FilterRule.Matcher), ported
// here until Views.swift is. They belong in views.go: when that file is
// ported, move them there unchanged and delete this file.

package domain

// IsOpen reports whether a task is open and not in the trash.
func IsOpen(t Task) bool { return t.Status == TaskStatusOpen && !t.TrashedAt.OK }

// LastDueDay returns the last day a dated task is on: its due date, or
// where its span ends. (Dart's `lastDueKey`.) The task must have a date.
func LastDueDay(t Task) Day {
	due := t.DueDate.OrElse(func() Day { panic("LastDueDay of a task without a date") })
	if !t.Duration.OK {
		return due
	}
	return SpanLastDay(due, t.DueTime, t.Duration)
}

// IsOverdue reports whether an open task's due moment has come: an earlier
// day, or today once its time is reached (the minute its 准时 reminder goes
// off). A span is due when it ends.
func IsOverdue(t Task, now LocalDateTime) bool {
	due, ok := t.DueDate.Get()
	if !IsOpen(t) || !ok {
		return false
	}
	if end, ok := SpanEnd(due, t.DueTime, t.Duration).Get(); ok {
		return !(now < end)
	}
	if due != now.Day() {
		return due < now.Day()
	}
	if time, ok := t.DueTime.Get(); ok {
		return time <= now.MinuteOfDay()
	}
	return false
}
