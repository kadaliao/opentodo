// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/TaskText.swift.
//
// A task as plain text: what 复制 in its menu puts on the clipboard.

package domain

// TaskText is the title, then the notes from the next line on when there
// are any. Not the date, the tags or the subtasks, so that it pastes clean.
func TaskText(t Task) string {
	if t.Title == "" || t.Content == "" {
		return t.Title + t.Content
	}
	return t.Title + "\n" + t.Content
}
