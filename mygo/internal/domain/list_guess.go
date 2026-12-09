// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Insights/ListGuess.swift.
//
// Guessing the list and tags of a task typed into 收集箱 from the words of
// its title (自动归类: “买橙子” → 购物), on the device, without a model.
// Build an index from past tasks once (it takes a few milliseconds for
// thousands), then each guess is a handful of map lookups.
//
//	index := NewListGuessIndex(tasks, DefaultListGuessMinimumSamples)
//	g := index.Guess("买橙子", DefaultListGuessThreshold)
//	if list, ok := g.List.Get(); ok { … list.Key, list.Confidence … }
//	g.Tags        // [{Key: "购物", Confidence: 0.8}]
//
// Words: Chinese is cut into overlapping pairs of characters (二元组:
// 买牛奶 → 买牛、牛奶), each character also counting as a weaker word on its
// own (so 买橙子 still finds 买 when no pair was seen); letters and digits
// are cut into words (lowercased). Characters are Swift's (grapheme
// clusters), and whether one is a letter or a number is decided by its
// first code point as Swift's `Character.isLetter` / `isNumber` decide it.
//
// Each word votes for the lists (tags) of the past tasks it appears in:
// the share of those tasks in each list, smoothed toward the overall
// shares, weighted by how rare the word is (common words say little). The
// confidence of a list is its share of the votes (0…1). No guess below the
// threshold, for lists or tags with fewer than minimumSamples past tasks,
// or for 收集箱 itself (the place it is already going). A title and list
// seen many times (a repeating task's finished copies) counts once.
//
// The arithmetic is Swift's, step for step, each product rounded on its
// own (no fused multiply-add). With the same `log` the confidences are the
// same doubles; math.Log and Apple's libm `log` differ in the last bit for
// about 7% of arguments, so a confidence can be a few units in the last
// place off (at most 4 in 160,000 compared guesses, none of which chose
// different lists or tags or put them in another order). Titles are
// trimmed as Foundation trims them (foundationTrimmed). Titles, words and
// tags are map keys byte for byte; Swift's dictionaries also take
// canonically equivalent spellings (é as one code point or as e and an
// accent) as the same key, which typed text practically never shows.

package domain

import (
	"cmp"
	"math"
	"unicode"
)

// ListGuessCharacterWeight is how much a word of a single character counts,
// against a pair.
const ListGuessCharacterWeight = 0.3

// listGuessSmoothing is the pseudo-count pulling a word's shares toward the
// overall shares.
const listGuessSmoothing = 1.0

// DefaultListGuessMinimumSamples is how many past tasks a list or tag needs
// before it is guessed (Swift's default `minimumSamples`).
const DefaultListGuessMinimumSamples = 5

// DefaultListGuessThreshold is the least confidence a guess needs (Swift's
// default `threshold`).
const DefaultListGuessThreshold = 0.6

// ScoredKey is a list id, or a tag, and how sure the guess is. Comparable
// with `==`.
type ScoredKey struct {
	// Key is a list id, or a tag.
	Key        string
	Confidence float64
}

// ListGuessResult is a guess.
type ListGuessResult struct {
	// List is the list, when sure enough.
	List Opt[ScoredKey]
	// Tags are the tags sure enough, most sure first.
	Tags []ScoredKey
}

// IsEmpty reports whether nothing was sure enough.
func (r ListGuessResult) IsEmpty() bool { return !r.List.OK && len(r.Tags) == 0 }

type listGuessWordStats struct {
	tasks int
	lists map[string]int
	tags  map[string]int
}

// ListGuessIndex is what past tasks say about where words go. Build it
// with NewListGuessIndex; it is read-only afterwards, so it can be shared.
type ListGuessIndex struct {
	words      map[string]*listGuessWordStats
	listCounts map[string]int
	tagCounts  map[string]int
	// tagNames maps a lowercased tag to it as first written.
	tagNames       map[string]string
	total          int
	minimumSamples int
}

// NewListGuessIndex builds the index from tasks: every task not deleted
// (finished and trashed ones too: they still say where such tasks go),
// each title-and-list once.
func NewListGuessIndex(tasks []Task, minimumSamples int) ListGuessIndex {
	ix := ListGuessIndex{
		words:          map[string]*listGuessWordStats{},
		listCounts:     map[string]int{},
		tagCounts:      map[string]int{},
		tagNames:       map[string]string{},
		minimumSamples: minimumSamples,
	}
	seen := map[string]bool{}
	for _, t := range tasks {
		if t.DeletedAt.OK {
			continue
		}
		title := swiftLowercased(foundationTrimmed(t.Title))
		key := t.ListID + "\x01" + title
		if title == "" || seen[key] {
			continue
		}
		seen[key] = true
		ix.total++
		ix.listCounts[t.ListID]++
		tags := map[string]bool{}
		for _, tag := range t.Tags {
			lower := swiftLowercased(tag)
			tags[lower] = true
			if _, ok := ix.tagNames[lower]; !ok {
				ix.tagNames[lower] = tag
			}
		}
		for tag := range tags {
			ix.tagCounts[tag]++
		}
		counted := map[string]bool{}
		for _, w := range guessWords(title) {
			if counted[w.word] {
				continue
			}
			counted[w.word] = true
			s := ix.words[w.word]
			if s == nil {
				s = &listGuessWordStats{lists: map[string]int{}, tags: map[string]int{}}
				ix.words[w.word] = s
			}
			s.tasks++
			s.lists[t.ListID]++
			for tag := range tags {
				s.tags[tag]++
			}
		}
	}
	return ix
}

// MinimumSamples returns how many past tasks a list or tag needs.
func (ix ListGuessIndex) MinimumSamples() int { return ix.minimumSamples }

// Guess returns the list and tags for a new task called title; empty when
// nothing is at least threshold sure.
func (ix ListGuessIndex) Guess(title string, threshold float64) ListGuessResult {
	type hit struct {
		weight float64
		stats  *listGuessWordStats
	}
	var found []hit
	for _, w := range guessWords(swiftLowercased(title)) {
		if s := ix.words[w.word]; s != nil {
			found = append(found, hit{w.weight, s})
		}
	}
	if ix.total <= 0 || len(found) == 0 {
		return ListGuessResult{}
	}

	listVotes := map[string]float64{}
	tagVotes := map[string]float64{}
	weightSum := 0.0
	n := float64(ix.total)
	for _, h := range found {
		idf := math.Log((n + 1) / (float64(h.stats.tasks) + 0.5))
		if !(idf > 0) {
			continue
		}
		w := float64(h.weight * idf)
		weightSum += w
		df := float64(h.stats.tasks)
		for list, all := range ix.listCounts {
			p := (float64(h.stats.lists[list]) + float64(listGuessSmoothing*float64(all))/n) / (df + listGuessSmoothing)
			listVotes[list] += float64(w * p)
		}
		for tag, all := range ix.tagCounts {
			if all < ix.minimumSamples {
				continue
			}
			p := (float64(h.stats.tags[tag]) + float64(listGuessSmoothing*float64(all))/n) / (df + listGuessSmoothing)
			tagVotes[tag] += float64(w * p)
		}
	}
	if !(weightSum > 0) {
		return ListGuessResult{}
	}

	var result ListGuessResult
	// The most votes; of a tie, the smallest id.
	bestKey, bestVotes, voted := "", 0.0, false
	for list, votes := range listVotes {
		if !voted || votes > bestVotes || (votes == bestVotes && list < bestKey) {
			bestKey, bestVotes, voted = list, votes, true
		}
	}
	if voted {
		confidence := bestVotes / weightSum
		if bestKey != InboxListID && ix.listCounts[bestKey] >= ix.minimumSamples && confidence >= threshold {
			result.List = Some(ScoredKey{Key: bestKey, Confidence: confidence})
		}
	}
	for tag, votes := range tagVotes {
		if confidence := votes / weightSum; confidence >= threshold {
			name, ok := ix.tagNames[tag]
			if !ok {
				name = tag
			}
			result.Tags = append(result.Tags, ScoredKey{Key: name, Confidence: confidence})
		}
	}
	// Every name once, so no ties: the map's order doesn't show.
	result.Tags = sortedBy(result.Tags, func(a, b ScoredKey) int {
		if a.Confidence != b.Confidence {
			return cmp.Compare(b.Confidence, a.Confidence)
		}
		return cmp.Compare(a.Key, b.Key)
	})
	return result
}

// guessWord is a word of a title and its weight.
type guessWord struct {
	word   string
	weight float64
}

// guessWords returns the words of text (already lowercased) with their
// weights: single Chinese characters (ListGuessCharacterWeight), then the
// pairs of a run of them (1), and runs of letters or digits (1) that
// aren't all digits.
func guessWords(text string) []guessWord {
	var out []guessWord
	var han []string
	latin := ""
	flushHan := func() {
		for _, c := range han {
			out = append(out, guessWord{c, ListGuessCharacterWeight})
		}
		for i := 0; i+1 < len(han); i++ {
			out = append(out, guessWord{han[i] + han[i+1], 1})
		}
		han = han[:0]
	}
	flushLatin := func() {
		// Numbers (dates, amounts) say nothing about where a task goes.
		if latin != "" && !allCharacters(latin, swiftCharacterIsNumber) {
			out = append(out, guessWord{latin, 1})
		}
		latin = ""
	}
	for _, c := range splitCharacters(text) {
		switch {
		case isHanCharacter(c):
			flushLatin()
			han = append(han, c)
		case swiftCharacterIsLetter(c) || swiftCharacterIsNumber(c):
			flushHan()
			latin += c
		default:
			flushHan()
			flushLatin()
		}
	}
	flushHan()
	flushLatin()
	return out
}

// allCharacters reports whether every character of s passes test.
func allCharacters(s string, test func(c string) bool) bool {
	for _, c := range splitCharacters(s) {
		if !test(c) {
			return false
		}
	}
	return true
}

// firstRune returns the first code point of c; -1 for "".
func firstRune(c string) rune {
	for _, r := range c {
		return r
	}
	return -1
}

// isHanCharacter reports whether the character c starts with a CJK
// ideograph (the unified blocks, extension A–F and the compatibility
// ideographs).
func isHanCharacter(c string) bool {
	r := firstRune(c)
	return (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0x20000 && r <= 0x2FA1F)
}

// swiftCharacterIsLetter is Swift's `Character.isLetter`: whether its first
// code point is Alphabetic. Checked against Swift 6.4 on macOS 26 code
// point by code point: the same but for 35 private-use code points Apple's
// Unicode data makes letters, added here.
func swiftCharacterIsLetter(c string) bool {
	r := firstRune(c)
	return unicode.IsLetter(r) || unicode.Is(unicode.Nl, r) || unicode.Is(unicode.Other_Alphabetic, r) ||
		unicode.Is(applePrivateLetters, r)
}

// swiftCharacterIsNumber is Swift's `Character.isNumber`: whether its first
// code point has a numeric type. Go's tables have the N categories; the
// ideographs Unicode gives a numeric value (一, 万, 參 …) and 8 cuneiform
// signs are added here, from the same code point by code point check.
func swiftCharacterIsNumber(c string) bool {
	r := firstRune(c)
	return unicode.IsNumber(r) || unicode.Is(numericIdeographs, r)
}

var applePrivateLetters = rangeTable(
	0xF882, 0xF882, 0xF89A, 0xF89E, 0xF8A2, 0xF8A7, 0xF8B8, 0xF8B8, 0xF8C1, 0xF8D6,
)

var numericIdeographs = rangeTable(
	0x3405, 0x3405, 0x3483, 0x3483, 0x382A, 0x382A, 0x3B4D, 0x3B4D, 0x4E00, 0x4E00,
	0x4E03, 0x4E03, 0x4E07, 0x4E07, 0x4E09, 0x4E09, 0x4E24, 0x4E24, 0x4E5D, 0x4E5D,
	0x4E8C, 0x4E8C, 0x4E94, 0x4E94, 0x4E96, 0x4E96, 0x4EAC, 0x4EAC, 0x4EBF, 0x4EC0,
	0x4EDF, 0x4EDF, 0x4EE8, 0x4EE8, 0x4F0D, 0x4F0D, 0x4F70, 0x4F70, 0x4FE9, 0x4FE9,
	0x5006, 0x5006, 0x5104, 0x5104, 0x5146, 0x5146, 0x5169, 0x5169, 0x516B, 0x516B,
	0x516D, 0x516D, 0x5341, 0x5341, 0x5343, 0x5345, 0x534C, 0x534C, 0x53C1, 0x53C4,
	0x56DB, 0x56DB, 0x58F1, 0x58F1, 0x58F9, 0x58F9, 0x5E7A, 0x5E7A, 0x5EFE, 0x5EFF,
	0x5F0C, 0x5F0E, 0x5F10, 0x5F10, 0x62D0, 0x62D0, 0x62FE, 0x62FE, 0x634C, 0x634C,
	0x67D2, 0x67D2, 0x6D1E, 0x6D1E, 0x6F06, 0x6F06, 0x7396, 0x7396, 0x767E, 0x767E,
	0x7695, 0x7695, 0x79ED, 0x79ED, 0x8086, 0x8086, 0x842C, 0x842C, 0x8CAE, 0x8CAE,
	0x8CB3, 0x8CB3, 0x8D30, 0x8D30, 0x920E, 0x920E, 0x94A9, 0x94A9, 0x9621, 0x9621,
	0x9646, 0x9646, 0x964C, 0x964C, 0x9678, 0x9678, 0x96F6, 0x96F6, 0xF96B, 0xF96B,
	0xF973, 0xF973, 0xF978, 0xF978, 0xF9B2, 0xF9B2, 0xF9D1, 0xF9D1, 0xF9D3, 0xF9D3,
	0xF9FD, 0xF9FD, 0x12038, 0x12039, 0x12079, 0x12079, 0x12226, 0x12226, 0x1222B, 0x1222B,
	0x1230B, 0x1230B, 0x1230D, 0x1230D, 0x12399, 0x12399, 0x20001, 0x20001, 0x20064, 0x20064,
	0x200E2, 0x200E2, 0x20121, 0x20121, 0x2092A, 0x2092A, 0x20983, 0x20983, 0x2098C, 0x2098C,
	0x2099C, 0x2099C, 0x20AEA, 0x20AEA, 0x20AFD, 0x20AFD, 0x20B19, 0x20B19, 0x22390, 0x22390,
	0x22998, 0x22998, 0x23B1B, 0x23B1B, 0x2626D, 0x2626D, 0x2F890, 0x2F890,
)
