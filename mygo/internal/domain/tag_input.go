// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/TagInput.swift.

package domain

import (
	"strings"
	"unicode"
)

func isTagSeparator(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("#,，、;；", r)
}

// TagsTyped reads what was typed into 添加标签 / 新标签: one tag or several
// at once ("工作 紧急", "#工作 #紧急", "工作，紧急、家"). Spaces, commas, 、,
// ; and # all separate tags (a tag can't hold a space: quick add's `#tag`
// ends at one too). A tag typed like one in known but in other case
// (`opentodo` for OpenTodo) is taken as that one; each tag once, in the
// order typed.
func TagsTyped(text string, known []string) []string {
	parts := strings.FieldsFunc(text, isTagSeparator)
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

// ReplaceTag replaces old with new in tags, keeping its place and dropping
// any duplicate that results (merging old into new when a task has both).
// Leaves tags untouched when old isn't there, is empty, or equals new.
func ReplaceTag(tags []string, old, new string) []string {
	if old == "" || new == "" || old == new || !containsString(tags, old) {
		return tags
	}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		next := tag
		if tag == old {
			next = new
		}
		if !containsString(out, next) {
			out = append(out, next)
		}
	}
	return out
}

// TagRenameKind is what renaming a tag resolves to (Swift's TagRename).
type TagRenameKind int

const (
	// TagRenameInvalid: blank, or contains a separator (space, comma, 、, ;, #).
	TagRenameInvalid TagRenameKind = iota
	// TagRenameUnchanged: the same name as before; nothing to do.
	TagRenameUnchanged
	// TagRenameRename: rename to To (Merged when To is another existing tag).
	TagRenameRename
)

// TagRename is the outcome of ResolveTagRename.
type TagRename struct {
	Kind   TagRenameKind
	To     string
	Merged bool
}

// ResolveTagRename validates and resolves text when renaming old, given the
// tags already in use (known). Trims surrounding whitespace and a leading #,
// requires a single tag without separators, allows changing old's own case,
// and adopts another existing tag's casing when only case differs.
func ResolveTagRename(text, old string, known []string) TagRename {
	if old == "" {
		return TagRename{Kind: TagRenameInvalid}
	}
	trimmed := strings.TrimSpace(text)
	candidate := strings.TrimPrefix(trimmed, "#")
	if candidate == "" || strings.IndexFunc(candidate, isTagSeparator) >= 0 {
		return TagRename{Kind: TagRenameInvalid}
	}
	if candidate == old {
		return TagRename{Kind: TagRenameUnchanged}
	}
	for _, k := range known {
		if k != old && k == candidate {
			return TagRename{Kind: TagRenameRename, To: k, Merged: true}
		}
	}
	for _, k := range known {
		if k != old && strings.EqualFold(k, candidate) {
			return TagRename{Kind: TagRenameRename, To: k, Merged: true}
		}
	}
	return TagRename{Kind: TagRenameRename, To: candidate}
}

func containsString(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
