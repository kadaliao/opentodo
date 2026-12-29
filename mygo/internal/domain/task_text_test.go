// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/TaskTextTests.swift.

package domain

import "testing"

func TestTaskText(t *testing.T) {
	for _, c := range []struct{ name, title, notes, want string }{
		{"the title alone without notes", "买牛奶", "", "买牛奶"},
		{"the notes follow on the next line", "买牛奶", "两盒，低脂", "买牛奶\n两盒，低脂"},
		{"notes of several lines", "买牛奶", "两盒\n\n低脂", "买牛奶\n两盒\n\n低脂"},
		{"no title leaves no empty line", "", "两盒，低脂", "两盒，低脂"},
		{"nothing at all", "", "", ""},
	} {
		task := NewTask("a")
		task.Title, task.Content = c.title, c.notes
		task.DueDate, task.Tags = Some(NewDay(2026, 11, 26)), []string{"生活"}
		if got := TaskText(task); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
