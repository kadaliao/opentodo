// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/TagInput.swift.

package domain

import (
	"strings"
	"unicode"
)

// TagsTyped reads what was typed into 添加标签 / 新标签: one tag or several
// at once ("工作 紧急", "#工作 #紧急", "工作，紧急、家"). Spaces, commas, 、,
// ; and # all separate tags (a tag can't hold a space: quick add's `#tag`
// ends at one too). A tag typed like one in known but in other case
// (`opentodo` for OpenTodo) is taken as that one; each tag once, in the
// order typed.
func TagsTyped(text string, known []string) []string {
	parts := strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("#,，、;；", r)
	})
	var out []string
	for _, part := range parts {
		tag := part
		for _, k := range known {
			if strings.EqualFold(k, part) {
				tag = k
				break
			}
		}
		if !containsString(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}

func containsString(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
