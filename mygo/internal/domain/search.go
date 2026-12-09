// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Search.swift.
//
// Search across tasks (titles, notes, subtasks, tags), lists, tags and
// saved filters, ported from `app/lib/domain/search.dart`.
//
// The query is split on spaces; everything found must contain every word,
// ignoring case. A leading `#` is dropped, so `#工作` finds the tag 工作.
// Titles and names can also be typed in pinyin: `zhoubao` or `zb` finds 周报
// (two letters at least, so one letter doesn't find half the list). The
// Swift version also looks for pinyin in the notes (the Dart version only
// in titles and names); subtasks and tags only as typed.
//
// Ranges to highlight are byte offsets into the Go string (TextRange),
// where Swift's are UTF-16 offsets; they cover the same characters. Where
// Swift counts UTF-16 code units for a rule (a snippet is the 12 code units
// before the match and 60 from it), this port counts them too.

package domain

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

// TextRange is a part of a string to highlight: byte offsets, the text is
// `s[r.Start:r.End]`. Swift's `Range<Int>` of UTF-16 offsets (its
// `TextRanges` is `[]TextRange`).
type TextRange struct{ Start, End int }

// SearchTerms returns the words of query: split on whitespace, a leading
// `#` dropped, in lower case.
func SearchTerms(query string) []string {
	var out []string
	var word []string // the characters of the word being read
	flush := func() {
		// Drop the leading `#`s.
		i := 0
		for i < len(word) && word[i] == "#" {
			i++
		}
		if i < len(word) {
			out = append(out, swiftLowercased(strings.Join(word[i:], "")))
		}
		word = word[:0]
	}
	// Swift splits on Characters whose scalars are all whitespace.
	for _, c := range splitCharacters(query) {
		if isAllWhitespace(c) {
			flush()
		} else {
			word = append(word, c)
		}
	}
	flush()
	return out
}

// isAllWhitespace reports whether every rune of s is whitespace (Swift's
// `unicodeScalars.allSatisfy(\.properties.isWhitespace)`; Go's
// unicode.IsSpace is the same White_Space property).
func isAllWhitespace(s string) bool {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// splitCharacters returns the Characters (grapheme clusters) of s, in
// order.
func splitCharacters(s string) []string {
	var out []string
	var seg graphemeSegmenter
	start := 0
	for i, r := range s {
		if seg.breakBefore(r) && i > 0 {
			out = append(out, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// searchPinyin returns where term is spelled in pinyin in text (see
// PinyinRanges); only for two letters or more.
func searchPinyin(text, term string) []TextRange {
	if utf16Count(term) < 2 {
		return nil
	}
	return PinyinRanges(text, term)
}

// searchHas reports whether text (lower is it in lower case) has term as
// it is or in pinyin.
func searchHas(text, lower, term string) bool {
	return strings.Contains(lower, term) || len(searchPinyin(text, term)) > 0
}

// FindRanges returns where terms occur in text (as typed, or also in pinyin
// when usePinyin, Swift's default), sorted and merged; byte offsets into
// text.
func FindRanges(text string, terms []string, usePinyin bool) []TextRange {
	// Lowercasing can change the length of a few characters; positions
	// would then be off, so don't highlight rather than highlight the wrong
	// part.
	lower, at, ok := lowerRunes(text)
	if !ok {
		return nil
	}
	var found []TextRange
	for _, term := range terms {
		t := []rune(term)
		// Swift loops forever on an empty term; it never gets one.
		if len(t) > 0 {
			for i := runeIndex(lower, t, 0); i >= 0; i = runeIndex(lower, t, i+len(t)) {
				found = append(found, TextRange{Start: at[i], End: at[i+len(t)]})
			}
		}
		if usePinyin {
			found = append(found, searchPinyin(text, term)...)
		}
	}
	slices.SortStableFunc(found, func(a, b TextRange) int { return cmp.Compare(a.Start, b.Start) })
	var merged []TextRange
	for _, r := range found {
		if n := len(merged); n > 0 && r.Start <= merged[n-1].End {
			merged[n-1].End = max(r.End, merged[n-1].End)
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}

// runeIndex returns where needle first occurs in haystack at or after
// from, or -1 (Swift's `utf16Index(of:in:from:)`, on runes).
func runeIndex(haystack, needle []rune, from int) int {
	for i := max(from, 0); i+len(needle) <= len(haystack); i++ {
		if slices.Equal(haystack[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

func searchHasAll(text string, terms []string) bool {
	lower := swiftLowercased(text)
	for _, term := range terms {
		if !searchHas(text, lower, term) {
			return false
		}
	}
	return true
}

// TagSuggestions returns the tags to offer while one is being typed (添加标签):
// all of tags when nothing is typed; else those search would find (ignoring
// case and a leading `#`, Chinese also in pinyin: `gz` for 工作), the ones
// that start with it first, each group in the order given.
func TagSuggestions(tags []string, typed string) []string {
	terms := SearchTerms(typed)
	if len(terms) == 0 {
		return tags
	}
	var starting, containing []string
	for _, tag := range tags {
		ranges := make([][]TextRange, len(terms))
		all := true
		for k, term := range terms {
			ranges[k] = FindRanges(tag, []string{term}, true)
			all = all && len(ranges[k]) > 0
		}
		if !all {
			continue
		}
		if ranges[0][0].Start == 0 {
			starting = append(starting, tag)
		} else {
			containing = append(containing, tag)
		}
	}
	return append(starting, containing...)
}

// TaskHit is a task search found, with what to highlight.
type TaskHit struct {
	Task        Task
	TitleRanges []TextRange
	// Snippet is a line from the notes, a subtask or the tags, when the
	// title alone doesn't show why the task was found.
	Snippet       Opt[string]
	SnippetRanges []TextRange
}

// SearchResults is what Search found.
type SearchResults struct {
	Tasks   []TaskHit
	Lists   []TaskList
	Tags    []string
	Filters []TaskFilter
	// MoreTasks is how many tasks were found beyond the ones listed.
	MoreTasks int
}

// IsEmpty reports whether nothing was found.
func (r SearchResults) IsEmpty() bool {
	return len(r.Tasks) == 0 && len(r.Lists) == 0 && len(r.Tags) == 0 && len(r.Filters) == 0
}

// SearchTaskLimit is how many tasks Search lists when the caller has no
// limit of its own (Swift's default `taskLimit`).
const SearchTaskLimit = 100

// Search finds query in everything; tasks in the trash are left out. Open
// tasks come before finished ones, and within those, title matches first,
// then the most recently changed. checklist is each task's subtasks by task
// id; lists, tags and filters may be nil (Swift's defaults are empty), and
// taskLimit is SearchTaskLimit unless the caller wants another.
func Search(
	query string,
	tasks []Task,
	checklist map[string][]ChecklistItem,
	lists []TaskList,
	tags []string,
	filters []TaskFilter,
	taskLimit int,
) SearchResults {
	terms := SearchTerms(query)
	if len(terms) == 0 {
		return SearchResults{}
	}

	type scored struct {
		hit   TaskHit
		score int
	}
	var hits []scored
	for _, t := range tasks {
		if t.TrashedAt.OK {
			continue
		}
		items := checklist[t.ID]
		title := swiftLowercased(t.Title)
		content := swiftLowercased(t.Content)
		inTitle := make([]bool, len(terms))
		titleHasAll, titleHasAny := true, false
		for k, w := range terms {
			inTitle[k] = searchHas(t.Title, title, w)
			titleHasAll = titleHasAll && inTitle[k]
			titleHasAny = titleHasAny || inTitle[k]
		}
		notesHan := HasHan(t.Content)
		found := true
		for k, w := range terms {
			if !(inTitle[k] ||
				strings.Contains(content, w) ||
				(notesHan && len(searchPinyin(t.Content, w)) > 0) ||
				slices.ContainsFunc(items, func(i ChecklistItem) bool { return strings.Contains(swiftLowercased(i.Title), w) }) ||
				slices.ContainsFunc(t.Tags, func(tag string) bool { return strings.Contains(swiftLowercased(tag), w) })) {
				found = false
				break
			}
		}
		if !found {
			continue
		}
		hit := TaskHit{Task: t, TitleRanges: FindRanges(t.Title, terms, true)}
		if !titleHasAll {
			var missing []string
			for k, w := range terms {
				if !inTitle[k] {
					missing = append(missing, w)
				}
			}
			if s, ok := searchSnippet(t, items, missing).Get(); ok {
				hit.Snippet = Some(s.text)
				hit.SnippetRanges = FindRanges(s.text, terms, s.fromNotes)
			}
		}
		score := 0
		if titleHasAll {
			score = 2
		} else if titleHasAny {
			score = 1
		}
		hits = append(hits, scored{hit, score})
	}
	slices.SortStableFunc(hits, func(a, b scored) int {
		ao, bo := a.hit.Task.Status == TaskStatusOpen, b.hit.Task.Status == TaskStatusOpen
		if ao != bo {
			if ao {
				return -1
			}
			return 1
		}
		if a.score != b.score {
			return cmp.Compare(b.score, a.score)
		}
		return cmp.Compare(b.hit.Task.UpdatedAt, a.hit.Task.UpdatedAt)
	})
	shown := make([]TaskHit, 0, min(len(hits), max(taskLimit, 0)))
	for _, h := range hits[:min(len(hits), max(taskLimit, 0))] {
		shown = append(shown, h.hit)
	}

	r := SearchResults{Tasks: shown, MoreTasks: len(hits) - len(shown)}
	for _, l := range lists {
		if searchHasAll(l.Name, terms) {
			r.Lists = append(r.Lists, l)
		}
	}
	for _, tag := range tags {
		if searchHasAll(tag, terms) {
			r.Tags = append(r.Tags, tag)
		}
	}
	for _, f := range filters {
		if searchHasAll(f.Name, terms) {
			r.Filters = append(r.Filters, f)
		}
	}
	return r
}

// searchSnippetText is a snippet and whether it's from the notes
// (highlighted with pinyin).
type searchSnippetText struct {
	text      string
	fromNotes bool
}

// searchSnippet returns the part of the notes around the first of the
// words the title lacks (missing), as typed or in pinyin; else the subtask
// that has it; else the tags.
func searchSnippet(t Task, items []ChecklistItem, missing []string) Opt[searchSnippetText] {
	content := dartTrimmed(collapsingWhitespace(t.Content))
	if lower, at, ok := lowerRunes(content); ok {
		// First occurrences, as rune indices (they order as Swift's UTF-16
		// offsets do).
		var found []int
		for _, w := range missing {
			if i := runeIndex(lower, []rune(w), 0); i >= 0 {
				found = append(found, i)
			}
		}
		if len(found) == 0 && HasHan(content) {
			for _, w := range missing {
				if r := searchPinyin(content, w); len(r) > 0 {
					i, _ := slices.BinarySearch(at, r[0].Start)
					found = append(found, i)
				}
			}
		}
		if len(found) > 0 {
			// The cut is in UTF-16 code units, as in Swift; a surrogate pair
			// cut in two leaves a U+FFFD, as Swift's decoding does.
			units := utf16.Encode([]rune(content))
			first := utf16Count(content[:at[slices.Min(found)]])
			const before, after = 12, 60
			start := 0
			if first > before {
				start = first - before
			}
			end := min(first+after, len(units))
			text := string(utf16.Decode(units[start:end]))
			if start > 0 {
				text = "…" + text
			}
			if end < len(units) {
				text += "…"
			}
			return Some(searchSnippetText{text, true})
		}
	}
	for _, i := range items {
		lower := swiftLowercased(i.Title)
		if slices.ContainsFunc(missing, func(w string) bool { return strings.Contains(lower, w) }) {
			box := "☐"
			if i.Done {
				box = "☑"
			}
			return Some(searchSnippetText{box + " " + i.Title, false})
		}
	}
	var tags []string
	for _, tag := range t.Tags {
		lower := swiftLowercased(tag)
		if slices.ContainsFunc(missing, func(w string) bool { return strings.Contains(lower, w) }) {
			tags = append(tags, "#"+tag)
		}
	}
	if len(tags) > 0 {
		return Some(searchSnippetText{strings.Join(tags, " "), false})
	}
	return None[searchSnippetText]()
}

// collapsingWhitespace returns s with each run of whitespace as one space
// (Dart's `replaceAll(RegExp(r'\s+'), ' ')`).
func collapsingWhitespace(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !inSpace {
				out.WriteByte(' ')
			}
			inSpace = true
		} else {
			out.WriteRune(r)
			inSpace = false
		}
	}
	return out.String()
}

// MARK: - Recent searches (Swift version only)

// RecentSearches is what was searched for lately, newest first, shown
// before anything is typed. Kept on this device only, in `key_values` under
// `search.recent` (`Keys.recentSearches`) as a JSON array of strings.
// Unreadable contents read as none. The zero value is empty.
type RecentSearches struct {
	queries []string
}

// RecentSearchesLimit is how many are kept.
const RecentSearchesLimit = 10

// NewRecentSearches returns these queries, normalized, blank ones and
// repeats left out, at most RecentSearchesLimit.
func NewRecentSearches(queries []string) RecentSearches {
	var out []string
	for _, q := range queries {
		q = normalizedSearch(q)
		if q != "" && !slices.ContainsFunc(out, func(o string) bool { return sameSearch(o, q) }) {
			out = append(out, q)
		}
	}
	return RecentSearches{queries: out[:min(len(out), RecentSearchesLimit)]}
}

// RecentSearchesFromJSON reads the stored text (Swift's `init(json:)`).
func RecentSearchesFromJSON(text Opt[string]) RecentSearches {
	var queries []string
	if s, ok := text.Get(); ok {
		if v, ok := ParseJSON(s).Get(); ok {
			for _, item := range v.ArrayValue().V {
				if q, ok := item.StringValue().Get(); ok {
					queries = append(queries, q)
				}
			}
		}
	}
	return NewRecentSearches(queries)
}

// Queries returns the queries, newest first. Don't modify the slice.
func (r RecentSearches) Queries() []string { return r.queries }

// Encode returns the text to store.
func (r RecentSearches) Encode() string {
	items := make([]JSONValue, len(r.queries))
	for i, q := range r.queries {
		items[i] = JSONString(q)
	}
	return JSONArray(items...).Encoded()
}

// IsEmpty reports whether there are none.
func (r RecentSearches) IsEmpty() bool { return len(r.queries) == 0 }

// Equal reports whether r and o hold the same queries.
func (r RecentSearches) Equal(o RecentSearches) bool { return slices.Equal(r.queries, o.queries) }

// Adding returns r with query first; the same query (ignoring case and
// extra spaces) moves up instead of showing twice. A blank one changes
// nothing.
func (r RecentSearches) Adding(query string) RecentSearches {
	q := normalizedSearch(query)
	if q == "" {
		return r
	}
	out := []string{q}
	for _, o := range r.queries {
		if !sameSearch(o, q) {
			out = append(out, o)
		}
	}
	return NewRecentSearches(out)
}

// Removing returns r without query (ignoring case and extra spaces).
func (r RecentSearches) Removing(query string) RecentSearches {
	q := normalizedSearch(query)
	var out []string
	for _, o := range r.queries {
		if !sameSearch(o, q) {
			out = append(out, o)
		}
	}
	return NewRecentSearches(out)
}

// normalizedSearch returns q trimmed, each run of spaces as one.
func normalizedSearch(q string) string { return dartTrimmed(collapsingWhitespace(q)) }

func sameSearch(a, b string) bool { return swiftLowercased(a) == swiftLowercased(b) }
