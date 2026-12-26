// Swift's `Character`: an extended grapheme cluster, what a person sees as
// one character (👨‍👩‍👧, 🇨🇳, 1️⃣, 각, क्षि). No Swift file of its own: Swift
// strings count, take prefixes and drop by Characters, and Go's standard
// library has no grapheme segmentation, so the ports that need it share
// these helpers. Positions given to the UI are still byte offsets (see
// docs/mygo.md); these are for rules that count characters.
//
// The rules are Unicode's (UAX #29, with the Indic conjunct rule GB9c). The
// character classes come from the `unicode` package; the Extended
// Pictographic and Indic consonant sets, which it lacks, are the ones Swift
// uses, and the whole was checked against Swift (6.4, macOS 26) code point
// by code point.

package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// characterPrefix returns the first n characters of s (all of s if it has
// fewer). Swift's `String(s.prefix(n))`.
func characterPrefix(s string, n int) string {
	if n <= 0 {
		return ""
	}
	var seg graphemeSegmenter
	count := 0
	for i, r := range s {
		if seg.breakBefore(r) {
			if count == n {
				return s[:i]
			}
			count++
		}
	}
	return s
}

// FirstCharacter returns the first character of s, "" for "". Swift's
// `String(s.prefix(1))`.
func FirstCharacter(s string) string { return characterPrefix(s, 1) }

// characterCount returns how many characters s has. Swift's `s.count`.
func characterCount(s string) int {
	var seg graphemeSegmenter
	count := 0
	for _, r := range s {
		if seg.breakBefore(r) {
			count++
		}
	}
	return count
}

// isFoundationWhitespace reports whether r is in Foundation's
// `CharacterSet.whitespacesAndNewlines`: Unicode White_Space (what
// unicode.IsSpace and Swift's `isWhitespace` take) and U+200B ZERO WIDTH
// SPACE, which Foundation's set still has. Checked against Swift (6.4,
// macOS 26) code point by code point.
func isFoundationWhitespace(r rune) bool { return unicode.IsSpace(r) || r == 0x200B }

// foundationTrimmed is Swift's `s.trimmingCharacters(in:
// .whitespacesAndNewlines)`: code points (not characters) in that set taken
// off both ends, so a space with an accent on it loses the space.
func foundationTrimmed(s string) string { return strings.TrimFunc(s, isFoundationWhitespace) }

// foundationReplaceAll is Swift's `s.replacingOccurrences(of: old, with:
// new)`. Foundation matches at its own composed-character boundaries, not
// at Swift's characters: a match doesn't count when the code point after
// it is a combining one (Grapheme_Cluster_Break Extend), so a # with
// U+0301 on it stays, but it does count before a spacing mark or U+200D
// ZERO WIDTH JOINER, which a Swift Character would take in. Checked
// against Swift (6.4, macOS 26) for every code point after a match. old
// must not start with a combining code point, and its text must have no
// other canonical spelling (true of the punctuation and words the ports
// replace).
func foundationReplaceAll(s, old, new string) string {
	if old == "" {
		return s
	}
	var b strings.Builder
	i := 0
	for {
		k := strings.Index(s[i:], old)
		if k < 0 {
			break
		}
		at, end := i+k, i+k+len(old)
		if next, _ := utf8.DecodeRuneInString(s[end:]); end < len(s) && graphemeClassOf(next) == gcExtend {
			_, size := utf8.DecodeRuneInString(s[at:])
			b.WriteString(s[i : at+size])
			i = at + size
			continue
		}
		b.WriteString(s[i:at])
		b.WriteString(new)
		i = end
	}
	b.WriteString(s[i:])
	return b.String()
}

// graphemeSegmenter finds the boundaries between characters, fed one rune
// at a time.
type graphemeSegmenter struct {
	started bool
	prev    graphemeClass
	// inPict: the runes so far end with Extended_Pictographic Extend*.
	inPict bool
	// pictZWJ: they end with Extended_Pictographic Extend* ZWJ (GB11).
	pictZWJ bool
	// riRun: how many Regional_Indicators they end with (GB12, GB13).
	riRun int
	// conjunct: 1 after an Indic consonant and its extends, 2 once a linker
	// (virama) has followed (GB9c).
	conjunct int
}

// breakBefore reports whether a character starts at r, the rune after the
// ones fed so far, and takes r in.
func (g *graphemeSegmenter) breakBefore(r rune) bool {
	cur := graphemeClassOf(r)
	pict := unicode.Is(extendedPictographic, r)
	consonant := unicode.Is(indicConsonant, r)
	linker := isIndicLinker(r)

	brk := true
	if g.started {
		brk = g.boundary(cur, pict, consonant)
	}

	// Carry the state on to the next rune.
	g.started = true
	g.prev = cur
	g.pictZWJ = cur == gcZWJ && g.inPict
	switch {
	case pict:
		g.inPict = true
	case cur != gcExtend:
		g.inPict = false
	}
	if cur == gcRegionalIndicator {
		g.riRun++
	} else {
		g.riRun = 0
	}
	switch {
	case consonant:
		g.conjunct = 1
	case linker:
		if g.conjunct > 0 {
			g.conjunct = 2
		}
	case (cur == gcExtend || cur == gcZWJ) && r != 0x200C:
		// InCB=Extend (which ZWNJ isn't) keeps the state.
	default:
		g.conjunct = 0
	}
	return brk
}

func (g *graphemeSegmenter) boundary(cur graphemeClass, pict, consonant bool) bool {
	prev := g.prev
	switch {
	case prev == gcCR && cur == gcLF: // GB3
		return false
	case prev == gcCR || prev == gcLF || prev == gcControl: // GB4
		return true
	case cur == gcCR || cur == gcLF || cur == gcControl: // GB5
		return true
	case prev == gcL && (cur == gcL || cur == gcV || cur == gcLV || cur == gcLVT): // GB6
		return false
	case (prev == gcLV || prev == gcV) && (cur == gcV || cur == gcT): // GB7
		return false
	case (prev == gcLVT || prev == gcT) && cur == gcT: // GB8
		return false
	case cur == gcExtend || cur == gcZWJ || cur == gcSpacingMark: // GB9, GB9a
		return false
	case prev == gcPrepend: // GB9b
		return false
	case consonant && g.conjunct == 2: // GB9c
		return false
	case pict && g.pictZWJ: // GB11
		return false
	case prev == gcRegionalIndicator && cur == gcRegionalIndicator: // GB12, GB13
		return g.riRun%2 == 0
	}
	return true // GB999
}

type graphemeClass uint8

const (
	gcOther graphemeClass = iota
	gcCR
	gcLF
	gcControl
	gcExtend
	gcZWJ
	gcRegionalIndicator
	gcPrepend
	gcSpacingMark
	gcL
	gcV
	gcT
	gcLV
	gcLVT
)

// graphemeClassOf returns r's Grapheme_Cluster_Break property.
func graphemeClassOf(r rune) graphemeClass {
	switch {
	case r < 0x20 || r >= 0x7F && r < 0xA0:
		switch r {
		case '\r':
			return gcCR
		case '\n':
			return gcLF
		}
		return gcControl
	case r < 0x300:
		if r == 0xAD {
			return gcControl
		}
		return gcOther
	case r == 0x200D:
		return gcZWJ
	case r >= 0x1100 && r <= 0x115F || r >= 0xA960 && r <= 0xA97C:
		return gcL
	case r >= 0x1160 && r <= 0x11A7 || r >= 0xD7B0 && r <= 0xD7C6:
		return gcV
	case r >= 0x11A8 && r <= 0x11FF || r >= 0xD7CB && r <= 0xD7FB:
		return gcT
	case r >= 0xAC00 && r <= 0xD7A3:
		if (r-0xAC00)%28 == 0 {
			return gcLV
		}
		return gcLVT
	case unicode.Is(unicode.Regional_Indicator, r):
		return gcRegionalIndicator
	case r >= 0x1F3FB && r <= 0x1F3FF, // emoji modifiers
		unicode.In(r, unicode.Mn, unicode.Me, unicode.Other_Grapheme_Extend),
		unicode.Is(graphemeExtendMore, r):
		if unicode.Is(graphemeSpacingMarkMore, r) {
			return gcSpacingMark
		}
		return gcExtend
	case unicode.Is(unicode.Prepended_Concatenation_Mark, r), unicode.Is(graphemePrependMore, r):
		return gcPrepend
	case unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp, unicode.Cf), unicode.Is(graphemeControlMore, r):
		return gcControl
	case unicode.Is(unicode.Mc, r) && !unicode.Is(graphemeNotSpacingMark, r),
		unicode.Is(graphemeSpacingMarkMore, r):
		return gcSpacingMark
	}
	return gcOther
}

// isIndicLinker reports whether r is a virama that links consonants into a
// conjunct (InCB=Linker).
func isIndicLinker(r rune) bool {
	switch r {
	case 0x094D, 0x09CD, 0x0ACD, 0x0B4D, 0x0C4D, 0x0D4D:
		return true
	}
	return false
}

// The tables below are what Swift uses where the `unicode` package's
// categories don't give it, found by asking Swift about every code point.

// graphemeExtendMore is Extend beyond Mn, Me and Other_Grapheme_Extend.
var graphemeExtendMore = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x200C, Hi: 0x200C, Stride: 1},
	},
}

// graphemeSpacingMarkMore is SpacingMark outside Mc.
var graphemeSpacingMarkMore = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x0E33, Hi: 0x0E33, Stride: 1},
		{Lo: 0x0EB3, Hi: 0x0EB3, Stride: 1},
	},
}

// graphemeNotSpacingMark is Mc that is not SpacingMark.
var graphemeNotSpacingMark = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x102B, Hi: 0x102C, Stride: 1},
		{Lo: 0x1038, Hi: 0x1038, Stride: 1},
		{Lo: 0x1062, Hi: 0x1064, Stride: 1},
		{Lo: 0x1067, Hi: 0x106D, Stride: 1},
		{Lo: 0x1083, Hi: 0x1083, Stride: 1},
		{Lo: 0x1087, Hi: 0x108C, Stride: 1},
		{Lo: 0x108F, Hi: 0x108F, Stride: 1},
		{Lo: 0x109A, Hi: 0x109C, Stride: 1},
		{Lo: 0x1A61, Hi: 0x1A61, Stride: 1},
		{Lo: 0x1A63, Hi: 0x1A64, Stride: 1},
		{Lo: 0xAA7B, Hi: 0xAA7B, Stride: 1},
		{Lo: 0xAA7D, Hi: 0xAA7D, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0x11720, Hi: 0x11721, Stride: 1},
	},
}

// graphemePrependMore is Prepend beyond Prepended_Concatenation_Mark.
var graphemePrependMore = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x0D4E, Hi: 0x0D4E, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0x111C2, Hi: 0x111C3, Stride: 1},
		{Lo: 0x113D1, Hi: 0x113D1, Stride: 1},
		{Lo: 0x1193F, Hi: 0x1193F, Stride: 1},
		{Lo: 0x11941, Hi: 0x11941, Stride: 1},
		{Lo: 0x11A84, Hi: 0x11A89, Stride: 1},
		{Lo: 0x11D46, Hi: 0x11D46, Stride: 1},
		{Lo: 0x11F02, Hi: 0x11F02, Stride: 1},
	},
}

// graphemeControlMore is Control beyond Cc, Zl, Zp and Cf: unassigned
// default ignorables.
var graphemeControlMore = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x2065, Hi: 0x2065, Stride: 1},
		{Lo: 0xFFF0, Hi: 0xFFF8, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0xE0000, Hi: 0xE0FFF, Stride: 1},
	},
}

// extendedPictographic is the Extended_Pictographic property as Swift has
// it, which GB11 joins with ZWJ (👨‍👩‍👧).
var extendedPictographic = rangeTable(
	0xA9, 0xA9, 0xAE, 0xAE, 0x203C, 0x203C, 0x2049, 0x2049, 0x2122, 0x2122, 0x2139, 0x2139,
	0x2194, 0x2199, 0x21A9, 0x21AA, 0x231A, 0x231B, 0x2328, 0x2328, 0x23CF, 0x23CF, 0x23E9, 0x23F3,
	0x23F8, 0x23FA, 0x24C2, 0x24C2, 0x25AA, 0x25AB, 0x25B6, 0x25B6, 0x25C0, 0x25C0, 0x25FB, 0x25FE,
	0x2600, 0x2604, 0x260E, 0x260E, 0x2611, 0x2611, 0x2614, 0x2615, 0x2618, 0x2618, 0x261D, 0x261D,
	0x2620, 0x2620, 0x2622, 0x2623, 0x2626, 0x2626, 0x262A, 0x262A, 0x262E, 0x262F, 0x2638, 0x263A,
	0x2640, 0x2640, 0x2642, 0x2642, 0x2648, 0x2653, 0x265F, 0x2660, 0x2663, 0x2663, 0x2665, 0x2666,
	0x2668, 0x2668, 0x267B, 0x267B, 0x267E, 0x267F, 0x2692, 0x2697, 0x2699, 0x2699, 0x269B, 0x269C,
	0x26A0, 0x26A1, 0x26A7, 0x26A7, 0x26AA, 0x26AB, 0x26B0, 0x26B1, 0x26BD, 0x26BE, 0x26C4, 0x26C5,
	0x26C8, 0x26C8, 0x26CE, 0x26CF, 0x26D1, 0x26D1, 0x26D3, 0x26D4, 0x26E9, 0x26EA, 0x26F0, 0x26F5,
	0x26F7, 0x26FA, 0x26FD, 0x26FD, 0x2702, 0x2702, 0x2705, 0x2705, 0x2708, 0x270D, 0x270F, 0x270F,
	0x2712, 0x2712, 0x2714, 0x2714, 0x2716, 0x2716, 0x271D, 0x271D, 0x2721, 0x2721, 0x2728, 0x2728,
	0x2733, 0x2734, 0x2744, 0x2744, 0x2747, 0x2747, 0x274C, 0x274C, 0x274E, 0x274E, 0x2753, 0x2755,
	0x2757, 0x2757, 0x2763, 0x2764, 0x2795, 0x2797, 0x27A1, 0x27A1, 0x27B0, 0x27B0, 0x27BF, 0x27BF,
	0x2934, 0x2935, 0x2B05, 0x2B07, 0x2B1B, 0x2B1C, 0x2B50, 0x2B50, 0x2B55, 0x2B55, 0x3030, 0x3030,
	0x303D, 0x303D, 0x3297, 0x3297, 0x3299, 0x3299,
	0x1F004, 0x1F004, 0x1F02C, 0x1F02F, 0x1F094, 0x1F09F, 0x1F0AF, 0x1F0B0, 0x1F0C0, 0x1F0C0,
	0x1F0CF, 0x1F0D0, 0x1F0F6, 0x1F0FF, 0x1F170, 0x1F171, 0x1F17E, 0x1F17F, 0x1F18E, 0x1F18E,
	0x1F191, 0x1F19A, 0x1F1AE, 0x1F1E5, 0x1F201, 0x1F20F, 0x1F21A, 0x1F21A, 0x1F22F, 0x1F22F,
	0x1F232, 0x1F23A, 0x1F23C, 0x1F23F, 0x1F249, 0x1F25F, 0x1F266, 0x1F321, 0x1F324, 0x1F393,
	0x1F396, 0x1F397, 0x1F399, 0x1F39B, 0x1F39E, 0x1F3F0, 0x1F3F3, 0x1F3F5, 0x1F3F7, 0x1F3FA,
	0x1F400, 0x1F4FD, 0x1F4FF, 0x1F53D, 0x1F549, 0x1F54E, 0x1F550, 0x1F567, 0x1F56F, 0x1F570,
	0x1F573, 0x1F57A, 0x1F587, 0x1F587, 0x1F58A, 0x1F58D, 0x1F590, 0x1F590, 0x1F595, 0x1F596,
	0x1F5A4, 0x1F5A5, 0x1F5A8, 0x1F5A8, 0x1F5B1, 0x1F5B2, 0x1F5BC, 0x1F5BC, 0x1F5C2, 0x1F5C4,
	0x1F5D1, 0x1F5D3, 0x1F5DC, 0x1F5DE, 0x1F5E1, 0x1F5E1, 0x1F5E3, 0x1F5E3, 0x1F5E8, 0x1F5E8,
	0x1F5EF, 0x1F5EF, 0x1F5F3, 0x1F5F3, 0x1F5FA, 0x1F64F, 0x1F680, 0x1F6C5, 0x1F6CB, 0x1F6D2,
	0x1F6D5, 0x1F6E5, 0x1F6E9, 0x1F6E9, 0x1F6EB, 0x1F6F0, 0x1F6F3, 0x1F6FF, 0x1F7DA, 0x1F7FF,
	0x1F80C, 0x1F80F, 0x1F848, 0x1F84F, 0x1F85A, 0x1F85F, 0x1F888, 0x1F88F, 0x1F8AE, 0x1F8AF,
	0x1F8BC, 0x1F8BF, 0x1F8C2, 0x1F8CF, 0x1F8D9, 0x1F8FF, 0x1F90C, 0x1F93A, 0x1F93C, 0x1F945,
	0x1F947, 0x1F9FF, 0x1FA58, 0x1FA5F, 0x1FA6E, 0x1FAFF, 0x1FC00, 0x1FFFD,
)

// indicConsonant is InCB=Consonant as Swift has it: the consonants a
// linker joins into a conjunct (GB9c).
var indicConsonant = rangeTable(
	0x0915, 0x0939, 0x0958, 0x095F, 0x0978, 0x097F, 0x0995, 0x09A8, 0x09AA, 0x09B0, 0x09B2, 0x09B2,
	0x09B6, 0x09B9, 0x09DC, 0x09DD, 0x09DF, 0x09DF, 0x09F0, 0x09F1, 0x0A95, 0x0AA8, 0x0AAA, 0x0AB0,
	0x0AB2, 0x0AB3, 0x0AB5, 0x0AB9, 0x0AF9, 0x0AF9, 0x0B15, 0x0B28, 0x0B2A, 0x0B30, 0x0B32, 0x0B33,
	0x0B35, 0x0B39, 0x0B5C, 0x0B5D, 0x0B5F, 0x0B5F, 0x0B71, 0x0B71, 0x0C15, 0x0C28, 0x0C2A, 0x0C39,
	0x0C58, 0x0C5A, 0x0D15, 0x0D3A, 0x1000, 0x102A, 0x103F, 0x103F, 0x1050, 0x1055, 0x105A, 0x105D,
	0x1061, 0x1061, 0x1065, 0x1066, 0x106E, 0x1070, 0x1075, 0x1081, 0x108E, 0x108E, 0x1780, 0x17B3,
	0x1A20, 0x1A54, 0x1B0B, 0x1B0C, 0x1B13, 0x1B33, 0x1B45, 0x1B4C, 0x1B83, 0x1BA0, 0x1BAE, 0x1BAF,
	0x1BBB, 0x1BBD, 0xA989, 0xA98B, 0xA98F, 0xA9B2, 0xA9E0, 0xA9E4, 0xA9E7, 0xA9EF, 0xA9FA, 0xA9FE,
	0xAA60, 0xAA6F, 0xAA71, 0xAA73, 0xAA7A, 0xAA7A, 0xAA7E, 0xAA7F, 0xAAE0, 0xAAEA, 0xABC0, 0xABDA,
	0x10A00, 0x10A00, 0x10A10, 0x10A13, 0x10A15, 0x10A17, 0x10A19, 0x10A35, 0x11103, 0x11126,
	0x11144, 0x11144, 0x11147, 0x11147, 0x11380, 0x11389, 0x1138B, 0x1138B, 0x1138E, 0x1138E,
	0x11390, 0x113B5, 0x11900, 0x11906, 0x11909, 0x11909, 0x1190C, 0x11913, 0x11915, 0x11916,
	0x11918, 0x1192F, 0x11A00, 0x11A00, 0x11A0B, 0x11A32, 0x11A50, 0x11A50, 0x11A5C, 0x11A83,
	0x11F04, 0x11F10, 0x11F12, 0x11F33,
)

// rangeTable builds a table from sorted lo, hi pairs.
func rangeTable(bounds ...rune) *unicode.RangeTable {
	t := &unicode.RangeTable{}
	for i := 0; i+1 < len(bounds); i += 2 {
		lo, hi := bounds[i], bounds[i+1]
		if hi <= 0xFFFF {
			t.R16 = append(t.R16, unicode.Range16{Lo: uint16(lo), Hi: uint16(hi), Stride: 1})
			if hi <= unicode.MaxLatin1 {
				t.LatinOffset++
			}
		} else {
			t.R32 = append(t.R32, unicode.Range32{Lo: uint32(lo), Hi: uint32(hi), Stride: 1})
		}
	}
	return t
}

// The helpers the AI assistant (internal/assistant) shares with the domain:
// it trims, lowercases, cuts and prints text as Swift does too.

// FoundationTrimmed is Swift's `s.trimmingCharacters(in:
// .whitespacesAndNewlines)` (foundationTrimmed).
func FoundationTrimmed(s string) string { return foundationTrimmed(s) }

// CharacterPrefix is Swift's `String(s.prefix(n))`: the first n characters
// (characterPrefix).
func CharacterPrefix(s string, n int) string { return characterPrefix(s, n) }

// SwiftLowercased is Swift's `s.lowercased()` (swiftLowercased).
func SwiftLowercased(s string) string { return swiftLowercased(s) }

// AmountText writes an amount without a trailing `.0`: 8, 2.5 (amountText;
// the assistant's `ChangeDescriber.number`).
func AmountText(x float64) string { return amountText(x) }
