// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Pinyin.swift.
//
// Pinyin for Chinese text, ported from `app/lib/domain/pinyin.dart`: sorting
// titles in pinyin order, and finding 周报 by typing `zhoubao`, `zb` or
// `zhoub`.
//
// Each character has one reading from the table (pinyin_table.go), plus
// the other common readings of the polyphones listed in `polyphones`, so
// `yinhang` finds 银行. Readings are toneless, ü written v (a `u` typed
// matches it too).
//
// Positions: Swift's are UTF-16 offsets, as in Dart. Here a TextRange is
// byte offsets into the Go string (`text[r.Start:r.End]`), covering the
// same characters Swift's range covers. Comparisons of plain text are by
// UTF-16 code units, like Dart's `String.compareTo` (CompareUTF16), not by
// Go's byte order, so every client sorts alike.
//
// Swift → Go for the text helpers at the end of Pinyin.swift:
//
//	compareUTF16(a, b)          CompareUTF16(a, b)
//	utf16Contains(h, n)         strings.Contains(h, n)   // the same answer for valid UTF-8
//	utf16Index(of:in:from:)     index on runes (see FindRanges)
//	compareValues(a, b)         cmp.Compare(a, b)
//	s.lowercased()              swiftLowercased(s)       // strings.ToLower, but İ → i̇ as Swift
//	s.dartTrimmed               dartTrimmed(s)           // filters.go

package domain

import (
	"cmp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// polyphones is every reading of common polyphones (多音字); the first is
// the one used for sorting, where it differs from the table's.
var polyphones = []struct {
	char     rune
	readings []string
}{
	{'长', []string{"chang", "zhang"}},
	{'地', []string{"di", "de"}},
	{'茄', []string{"qie", "jia"}},
	{'行', []string{"xing", "hang"}},
	{'重', []string{"zhong", "chong"}},
	{'还', []string{"hai", "huan"}},
	{'都', []string{"dou", "du"}},
	{'的', []string{"de", "di"}},
	{'得', []string{"de", "dei"}},
	{'了', []string{"le", "liao"}},
	{'乐', []string{"le", "yue"}},
	{'觉', []string{"jue", "jiao"}},
	{'会', []string{"hui", "kuai"}},
	{'朝', []string{"chao", "zhao"}},
	{'调', []string{"diao", "tiao"}},
	{'数', []string{"shu", "shuo"}},
	{'着', []string{"zhe", "zhao", "zhuo"}},
	{'便', []string{"bian", "pian"}},
	{'藏', []string{"cang", "zang"}},
	{'传', []string{"chuan", "zhuan"}},
	{'弹', []string{"dan", "tan"}},
	{'差', []string{"cha", "chai", "ci"}},
	{'和', []string{"he", "huo", "hu"}},
	{'降', []string{"jiang", "xiang"}},
	{'角', []string{"jiao", "jue"}},
	{'卡', []string{"ka", "qia"}},
	{'落', []string{"luo", "la", "lao"}},
	{'没', []string{"mei", "mo"}},
	{'省', []string{"sheng", "xing"}},
	{'校', []string{"xiao", "jiao"}},
	{'薄', []string{"bao", "bo"}},
	{'称', []string{"cheng", "chen"}},
	{'系', []string{"xi", "ji"}},
	{'血', []string{"xue", "xie"}},
	{'盛', []string{"sheng", "cheng"}},
	{'参', []string{"can", "shen", "cen"}},
	{'单', []string{"dan", "shan", "chan"}},
	{'仇', []string{"chou", "qiu"}},
	{'大', []string{"da", "dai"}},
	{'给', []string{"gei", "ji"}},
	{'似', []string{"si", "shi"}},
	{'区', []string{"qu", "ou"}},
	{'期', []string{"qi", "ji"}},
	{'露', []string{"lu", "lou"}},
	{'解', []string{"jie", "xie"}},
	{'车', []string{"che", "ju"}},
	{'哪', []string{"na", "nei"}},
	{'那', []string{"na", "nei"}},
	{'壳', []string{"ke", "qiao"}},
	{'剥', []string{"bo", "bao"}},
	{'识', []string{"shi", "zhi"}},
	{'熟', []string{"shu", "shou"}},
	{'色', []string{"se", "shai"}},
	{'塞', []string{"sai", "se"}},
	{'恶', []string{"e", "wu"}},
	{'厦', []string{"sha", "xia"}},
	{'率', []string{"lv", "shuai"}},
	{'囤', []string{"dun", "tun"}},
	{'胖', []string{"pang", "pan"}},
	{'劲', []string{"jin", "jing"}},
	{'番', []string{"fan", "pan"}},
	{'粘', []string{"zhan", "nian"}},
	{'扎', []string{"zha", "za"}},
	{'咖', []string{"ka", "ga"}},
	{'尾', []string{"wei", "yi"}},
	{'秘', []string{"mi", "bi"}},
	{'泊', []string{"po", "bo"}},
	{'模', []string{"mo", "mu"}},
	{'曾', []string{"ceng", "zeng"}},
	{'仔', []string{"zi", "zai"}},
	{'奇', []string{"qi", "ji"}},
	{'抹', []string{"mo", "ma"}},
	{'宿', []string{"su", "xiu"}},
	{'亲', []string{"qin", "qing"}},
	{'圈', []string{"quan", "juan"}},
	{'绿', []string{"lv", "lu"}},
	{'六', []string{"liu", "lu"}},
}

// pinyinTable is the table, parsed once.
type pinyinTable struct {
	byCodePoint map[rune][]string
	// readings is one reading per code point from pinyinFirst, each a
	// one-element slice (shared, so lookups don't allocate); empty for none.
	readings [][]string
	// lettersByCodePoint and letters are the letters of every reading
	// (lettersMask), alongside.
	lettersByCodePoint map[rune]uint32
	letters            []uint32
}

var pinyinData = sync.OnceValue(func() *pinyinTable {
	known := make(map[rune][]string, len(polyphones))
	knownLetters := make(map[rune]uint32, len(polyphones))
	for _, p := range polyphones {
		known[p.char] = p.readings
		knownLetters[p.char] = lettersMask(p.readings)
	}

	var syllables [][]string
	for _, s := range strings.Split(pinyinSyllablesText, " ") {
		syllables = append(syllables, []string{s})
	}
	var digit [128]int
	for i := range digit {
		digit[i] = -1
	}
	for i := 0; i < len(pinyinAlphabet); i++ {
		digit[pinyinAlphabet[i]] = i
	}
	base := len(pinyinAlphabet)
	codes := pinyinCodesText
	out := make([][]string, 0, len(codes)/2)
	for i := 0; i+1 < len(codes); i += 2 {
		// Like Dart's `indexOf`, a character outside the alphabet is -1.
		n := digit[codes[i]]*base + digit[codes[i+1]]
		if n <= 0 || n >= len(syllables) {
			out = append(out, nil)
		} else {
			out = append(out, syllables[n])
		}
	}
	letters := make([]uint32, len(out))
	for i, r := range out {
		letters[i] = lettersMask(r)
	}
	return &pinyinTable{byCodePoint: known, readings: out, lettersByCodePoint: knownLetters, letters: letters}
})

// lettersMask returns the letters readings are spelled with, a bit each
// (a = bit 0); `u` along with `v`, as a typed `u` stands for ü.
func lettersMask(readings []string) uint32 {
	var m uint32
	for _, r := range readings {
		for i := 0; i < len(r); i++ {
			if u := r[i]; u >= 'a' && u <= 'z' {
				m |= 1 << (u - 'a')
				if u == 'v' {
					m |= 1 << ('u' - 'a')
				}
			}
		}
	}
	return m
}

// pinyinLetters returns the letters typing the character r in pinyin can
// use; 0 for anything that isn't a Chinese character.
func pinyinLetters(r rune) uint32 {
	data := pinyinData()
	if known, ok := data.lettersByCodePoint[r]; ok {
		return known
	}
	i := int(r) - pinyinFirst
	if i < 0 || i >= len(data.letters) {
		if r == 0x3007 {
			return lettersMask([]string{"ling"})
		}
		return 0
	}
	return data.letters[i]
}

// hasLetters reports whether text has every letter of term (lower-case
// ASCII) somewhere: as itself, ignoring case, or in a reading of one of its
// Chinese characters. Without them pinyinRanges can't find term, so most
// texts are ruled out without trying.
func hasLetters(text string, term string) bool {
	var need uint32
	for i := 0; i < len(term); i++ {
		need |= 1 << (term[i] - 'a')
	}
	var have uint32
	for _, u := range text {
		switch {
		case u >= 'a' && u <= 'z':
			have |= 1 << (u - 'a')
		case u >= 'A' && u <= 'Z':
			have |= 1 << (u - 'A')
		// KELVIN SIGN lower-cases to k; İ to i and a dot.
		case u == 0x212A:
			have |= 1 << ('k' - 'a')
		case u == 0x0130:
			have |= 1 << ('i' - 'a')
		case u < 0x80:
		default:
			have |= pinyinLetters(u)
		}
		if have&need == need {
			return true
		}
	}
	return false
}

// PinyinReadings returns the readings of the character r, most common
// first; empty for anything that isn't a Chinese character. The slice is
// shared: don't modify it.
func PinyinReadings(r rune) []string {
	data := pinyinData()
	if known, ok := data.byCodePoint[r]; ok {
		return known
	}
	i := int(r) - pinyinFirst
	if i < 0 || i >= len(data.readings) {
		if r == 0x3007 { // 〇
			return lingReading
		}
		return nil
	}
	return data.readings[i]
}

var lingReading = []string{"ling"}

// HasHan reports whether text has any Chinese character.
func HasHan(text string) bool {
	for _, r := range text {
		if len(PinyinReadings(r)) > 0 {
			return true
		}
	}
	return false
}

var sortKeys = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

// PinyinSortKey returns text as it sorts: each Chinese character spelled in
// pinyin, the rest in lower case. 爱 sorts with `ai`, between `ah` and `aj`.
func PinyinSortKey(text string) string {
	sortKeys.Lock()
	cached, ok := sortKeys.m[text]
	sortKeys.Unlock()
	if ok {
		return cached
	}
	var out strings.Builder
	for _, r := range text {
		if p := PinyinReadings(r); len(p) > 0 {
			out.WriteString(p[0])
		} else {
			out.WriteString(swiftLowercased(string(r)))
		}
	}
	key := out.String()
	sortKeys.Lock()
	if len(sortKeys.m) > 4000 {
		clear(sortKeys.m)
	}
	sortKeys.m[text] = key
	sortKeys.Unlock()
	return key
}

// ComparePinyin orders titles in pinyin order (A–Z, Chinese and Latin
// together); where two spell the same, by their characters. Negative, zero
// or positive, like a Dart comparator (and `slices.SortFunc`).
func ComparePinyin(a, b string) int {
	if c := CompareUTF16(PinyinSortKey(a), PinyinSortKey(b)); c != 0 {
		return c
	}
	return CompareUTF16(a, b)
}

// PinyinRanges returns where term (lower case, letters only) is spelled in
// text: each Chinese character can be typed as its whole pinyin or the
// start of it (`zb`, `zhoub`, `zhoubao` for 周报); anything else as itself,
// ignoring case; spaces inside the text can be left out. The ranges are
// byte offsets into text, not overlapping, left to right; empty when it
// isn't there or the term isn't letters.
func PinyinRanges(text, term string) []TextRange {
	return pinyinRanges(text, term, true)
}

// pinyinRanges is PinyinRanges; prefilter rules out a text lacking a
// letter of the term first (hasLetters), off only to check that it never
// changes an answer.
func pinyinRanges(text, term string, prefilter bool) []TextRange {
	if term == "" {
		return nil
	}
	for i := 0; i < len(term); i++ {
		if term[i] < 'a' || term[i] > 'z' {
			return nil
		}
	}
	if prefilter && !hasLetters(text, term) {
		return nil
	}
	// Runes, lowercased one for one (Swift: UTF-16 code units; a character
	// outside the BMP is never Chinese here and matches nothing either way).
	units, at, ok := lowerRunes(text)
	if !ok {
		return nil
	}
	n := len(term)
	var failed map[int]struct{}

	// The end of a match of term[j:] starting at units[i], or -1.
	var match func(i, j int) int
	match = func(i, j int) int {
		if j == n {
			return i
		}
		if i >= len(units) {
			return -1
		}
		key := i*(n+1) + j
		if _, f := failed[key]; f {
			return -1
		}
		c := units[i]
		end := -1
		if readings := PinyinReadings(c); len(readings) > 0 {
			for _, p := range readings {
				// The longest typed part of this reading first.
				k := 0
				for k < len(p) && j+k < n && sameLetter(term[j+k], p[k]) {
					k++
				}
				for k >= 1 && end < 0 {
					end = match(i+1, j+k)
					k--
				}
				if end >= 0 {
					break
				}
			}
		} else if c == rune(term[j]) {
			end = match(i+1, j+1)
		} else if j > 0 && (c == ' ' || c == '　') {
			end = match(i+1, j)
		}
		if end < 0 {
			if failed == nil {
				failed = map[int]struct{}{}
			}
			failed[key] = struct{}{}
		}
		return end
	}

	var out []TextRange
	for i := 0; i < len(units); {
		if end := match(i, 0); end > i {
			out = append(out, TextRange{Start: at[i], End: at[end]})
			i = end
		} else {
			i++
		}
	}
	return out
}

// sameLetter compares a typed letter against a reading's: `u` also stands
// for ü (v).
func sameLetter(typed, reading byte) bool {
	return typed == reading || (typed == 'u' && reading == 'v')
}

// MARK: - Text helpers shared by the domain

// CompareUTF16 compares like Dart's `String.compareTo`: by UTF-16 code
// units, so a character above U+FFFF sorts before U+E000–U+FFFF (Go's byte
// order puts it after). Negative, zero or positive.
func CompareUTF16(a, b string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	if i == n {
		// One is the start of the other.
		return cmp.Compare(len(a), len(b))
	}
	// Back to the start of the character the two differ in; both strings
	// have the same bytes before it.
	for i > 0 && !utf8.RuneStart(a[i]) {
		i--
	}
	ra, _ := utf8.DecodeRuneInString(a[i:])
	rb, _ := utf8.DecodeRuneInString(b[i:])
	if c := cmp.Compare(firstUTF16Unit(ra), firstUTF16Unit(rb)); c != 0 {
		return c
	}
	// Both outside the BMP with the same high surrogate: the low ones
	// compare as the code points do.
	return cmp.Compare(ra, rb)
}

// firstUTF16Unit returns the first UTF-16 code unit of r: r itself, or its
// high surrogate.
func firstUTF16Unit(r rune) rune {
	if r >= 0x10000 {
		return 0xD800 + (r-0x10000)>>10
	}
	return r
}

// utf16Count returns how many UTF-16 code units s has (Swift's
// `s.utf16.count`).
func utf16Count(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// swiftLowercased returns s as Swift's `lowercased()` does: every
// character's full lowercase mapping. That is Go's `strings.ToLower` except
// for İ (U+0130), which becomes i and a combining dot (U+0307), the one
// character whose lower case is longer.
func swiftLowercased(s string) string {
	if strings.ContainsRune(s, 'İ') {
		s = strings.ReplaceAll(s, "İ", "i̇")
	}
	return strings.ToLower(s)
}

// lowerRunes returns text lowercased as Swift's `lowercased()` does, rune
// for rune, with the byte offset each rune starts at in text (and len(text)
// at the end). ok is false when lowercasing changes the length (İ): Swift
// then gives up on positions rather than mark the wrong part.
func lowerRunes(text string) (lower []rune, at []int, ok bool) {
	lower = make([]rune, 0, len(text))
	at = make([]int, 0, len(text)+1)
	for i, r := range text {
		if r == 'İ' {
			return nil, nil, false
		}
		lower = append(lower, unicode.ToLower(r))
		at = append(at, i)
	}
	return lower, append(at, len(text)), true
}
