// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/ListIconTests.swift.
//
// A list's icon as its `emoji` column holds it (list_icon.go).

package domain

import "testing"

// ListIcon: "emoji, symbol, nothing"
func TestListIconParse(t *testing.T) {
	expectEqual(t, ListIconFromStored(Some("💼")), Some(EmojiIcon("💼")))
	expectEqual(t, ListIconFromStored(Some("sf:briefcase")), Some(SymbolIcon("briefcase")))
	expectEqual(t, ListIconFromStored(None[string]()), None[ListIcon]())
	expectEqual(t, ListIconFromStored(Some("")), None[ListIcon]())
	expectEqual(t, ListIconFromStored(Some("sf:")), None[ListIcon]())
	expectEqual(t, SymbolIcon("cart").Stored(), "sf:cart")
	expectEqual(t, EmojiIcon("AI").Stored(), "AI")
	// Go only: Swift's hasPrefix compares characters, so a mark on the colon
	// makes it text.
	expectEqual(t, ListIconFromStored(Some("sf:\u0301x")), Some(EmojiIcon("sf:\u0301x")))
}

// ListIcon: "typed in: trimmed, two characters at most"
func TestListIconCustom(t *testing.T) {
	expectEqual(t, CustomListIcon("  AI "), Some(EmojiIcon("AI")))
	expectEqual(t, CustomListIcon("工作计划"), Some(EmojiIcon("工作")))
	expectEqual(t, CustomListIcon("\U0001F468\u200D\U0001F469\u200D\U0001F467x y"), Some(EmojiIcon("\U0001F468\u200D\U0001F469\u200D\U0001F467x")))
	expectEqual(t, CustomListIcon("a b"), Some(EmojiIcon("a")))
	expectEqual(t, CustomListIcon("   "), None[ListIcon]())
}

// ListIcon: "text before a name: emoji only"
func TestListIconTextEmoji(t *testing.T) {
	list := func(emoji Opt[string]) TaskList {
		l := NewTaskList("l")
		l.Emoji = emoji
		return l
	}
	expectEqual(t, list(Some("🛒")).TextEmoji(), Some("🛒"))
	expectEqual(t, list(Some("sf:cart")).TextEmoji(), None[string]())
	expectEqual(t, list(Some("sf:cart")).Icon(), Some(SymbolIcon("cart")))
	expectEqual(t, NewTaskList("l").TextEmoji(), None[string]())
}
