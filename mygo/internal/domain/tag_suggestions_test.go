// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/TagSuggestionsTests.swift,
// which checks TagSuggestions (search.go).

package domain

import (
	"slices"
	"testing"
)

var suggestionTags = []string{"OpenTodo", "homework", "工作", "加工", "Work", "豆瓣小工具"}

// tag suggestions.empty: nothing typed: every tag, in order
func TestTagSuggestionsEmpty(t *testing.T) {
	expectStrings(t, TagSuggestions(suggestionTags, ""), suggestionTags...)
	expectStrings(t, TagSuggestions(suggestionTags, "  # "), suggestionTags...)
}

// tag suggestions.typed: found ignoring case and a leading #, those
// starting with it first
func TestTagSuggestionsTyped(t *testing.T) {
	expectStrings(t, TagSuggestions(suggestionTags, "work"), "Work", "homework")
	expectStrings(t, TagSuggestions(suggestionTags, "#工"), "工作", "加工", "豆瓣小工具")
	expectStrings(t, TagSuggestions(suggestionTags, "OPEN"), "OpenTodo")
	expectTrue(t, len(TagSuggestions(suggestionTags, "周报")) == 0, "周报 matches no tag")
}

// tag suggestions.pinyin: Chinese in pinyin, two letters at least
func TestTagSuggestionsPinyin(t *testing.T) {
	expectStrings(t, TagSuggestions(suggestionTags, "gz"), "工作")
	expectStrings(t, TagSuggestions(suggestionTags, "dbx"), "豆瓣小工具")
	expectTrue(t, !slices.Contains(TagSuggestions(suggestionTags, "g"), "工作"), "g alone isn't pinyin")
}
