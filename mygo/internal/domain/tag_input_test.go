// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/TagInputTests.swift.

package domain

import (
	"slices"
	"testing"
)

func TestTagsTypedOneOrSeveral(t *testing.T) {
	for text, want := range map[string][]string{
		"工作":      {"工作"},
		"  #工作  ": {"工作"},
		"工作 紧急":   {"工作", "紧急"},
		"#工作 #紧急": {"工作", "紧急"},
		"#工作#紧急":  {"工作", "紧急"},
		"工作，紧急、家;读书,运动；出行": {"工作", "紧急", "家", "读书", "运动", "出行"},
		"工作\n紧急\t家":        {"工作", "紧急", "家"},
		"":                 nil,
		" # ，、 ":           nil,
		"工作 工作 #工作":        {"工作"},
	} {
		if got := TagsTyped(text, nil); !slices.Equal(got, want) {
			t.Errorf("TagsTyped(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestTagsTypedKnownKeepTheirCase(t *testing.T) {
	got := TagsTyped("opentodo 工作 OPENTODO", []string{"OpenTodo"})
	if want := []string{"OpenTodo", "工作"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
