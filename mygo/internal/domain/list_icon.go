// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/ListIcon.swift.
//
// A list's icon, as its `emoji` column holds it (the column and the sync
// format stay as they were; only what's written in them grew):
//
//   - an emoji, or a character or two typed in (“A”, “工作”'s “工”): shown
//     as text;
//   - `sf:<name>`: an SF Symbol, drawn in the list's colour
//     (TaskList.Color). Off Apple platforms the UI maps the name to an icon
//     of its own.
//
// The Flutter version shows an `sf:` value as no icon at all (its default),
// not as the text (`app/lib/domain/list_icon.dart`).
//
//	list.Icon()                  // Some(EmojiIcon("💼")) / Some(SymbolIcon("briefcase")) / None
//	list.TextEmoji()             // Some("💼") for text before a name; None for a symbol
//	CustomListIcon(" AI ")       // Some(EmojiIcon("AI")): at most two characters

package domain

import "strings"

// ListIconKind is which kind of icon a ListIcon is.
type ListIconKind int

const (
	// ListIconEmoji is text: an emoji or a character or two typed in.
	ListIconEmoji ListIconKind = iota
	// ListIconSymbol is an SF Symbol, by name.
	ListIconSymbol
)

// ListIcon is a list's icon: Swift's `.emoji(String)` or `.symbol(String)`.
// Comparable with `==`; build it with EmojiIcon or SymbolIcon.
type ListIcon struct {
	Kind ListIconKind
	// Value is the text of an emoji icon or the name of a symbol.
	Value string
}

// ListIconSymbolPrefix marks a stored symbol: `sf:<name>`.
const ListIconSymbolPrefix = "sf:"

// ListIconMaxCharacters is the most characters a typed-in icon keeps.
const ListIconMaxCharacters = 2

// EmojiIcon returns a text icon (Swift's `.emoji(e)`).
func EmojiIcon(text string) ListIcon { return ListIcon{Kind: ListIconEmoji, Value: text} }

// SymbolIcon returns a symbol icon (Swift's `.symbol(name)`).
func SymbolIcon(name string) ListIcon { return ListIcon{Kind: ListIconSymbol, Value: name} }

// ListIconFromStored returns the icon stored (a list's Emoji) stands for;
// None for none (Swift's `ListIcon(stored:)`).
func ListIconFromStored(stored Opt[string]) Opt[ListIcon] {
	s, ok := stored.Get()
	if !ok || s == "" {
		return None[ListIcon]()
	}
	// Swift's hasPrefix compares characters: "sf:" with a mark on the
	// colon is not the prefix.
	if characterPrefix(s, len(ListIconSymbolPrefix)) == ListIconSymbolPrefix {
		name := s[len(ListIconSymbolPrefix):]
		if name == "" {
			return None[ListIcon]()
		}
		return Some(SymbolIcon(name))
	}
	return Some(EmojiIcon(s))
}

// Stored returns what goes in the `emoji` column.
func (i ListIcon) Stored() string {
	if i.Kind == ListIconSymbol {
		return ListIconSymbolPrefix + i.Value
	}
	return i.Value
}

// CustomListIcon returns an icon typed in: the first two characters
// (grapheme clusters, as Swift counts them: 👨‍👩‍👧 is one), spaces trimmed;
// None when nothing's left (Swift's `ListIcon.custom`).
func CustomListIcon(text string) Opt[ListIcon] {
	trimmed := strings.TrimSpace(text)
	kept := strings.TrimSpace(characterPrefix(trimmed, ListIconMaxCharacters))
	if kept == "" {
		return None[ListIcon]()
	}
	return Some(EmojiIcon(kept))
}

// Icon returns the list's icon; None when it has none.
func (l TaskList) Icon() Opt[ListIcon] { return ListIconFromStored(l.Emoji) }

// TextEmoji returns the icon as text to put before the list's name (menus,
// pickers, the share sheet); None when there's none or it's a symbol.
func (l TaskList) TextEmoji() Opt[string] {
	icon, ok := l.Icon().Get()
	if !ok || icon.Kind != ListIconEmoji {
		return None[string]()
	}
	return Some(icon.Value)
}
