// characters.go has no Swift counterpart (it is Swift's `Character`). Each
// expectation here is what Swift gives for `s.count` and `s.prefix(n)`; the
// whole was also checked against Swift for every code point and for random
// mixes of the hard cases.

package domain

import "testing"

func TestCharacterCount(t *testing.T) {
	for _, c := range []struct {
		s    string
		want int
	}{
		{"", 0},
		{"abc", 3},
		{"工作计划", 4},
		{"e\u0301", 1},  // e + combining acute
		{"\r\n", 1},     // CR LF
		{"\n\u0301", 2}, // nothing joins a control
		{"\U0001F468\u200D\U0001F469\u200D\U0001F467", 1},         // ZWJ sequence
		{"\U0001F44D\U0001F3FD", 1},                               // skin tone
		{"\U0001F1E8\U0001F1F3\U0001F1FA\U0001F1F8\U0001F1EF", 3}, // flags pair up
		{"1\uFE0F\u20E3", 1},                                      // keycap
		{"\u2764\uFE0F", 1},                                       // VS16
		{"\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F", 1}, // tag sequence
		{"\u1100\u1161\u11A8", 1},       // Hangul L V T
		{"\uAC01\u1161", 2},             // LVT doesn't take a V
		{"\u0915\u094D\u0937\u093F", 1}, // Indic conjunct (GB9c)
		{"\u0915\u094D\u200C\u0937", 2}, // ZWNJ breaks the conjunct
		{"\u0E01\u0E33", 1},             // Thai SARA AM is a spacing mark
		{"\u0600a", 1},                  // prepend
		{"a\u200Db", 2},                 // ZWJ joins only pictographs
	} {
		if got := characterCount(c.s); got != c.want {
			t.Errorf("characterCount(%+q) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestCharacterPrefix(t *testing.T) {
	expectEqual(t, characterPrefix("\U0001F468\u200D\U0001F469\u200D\U0001F467x y", 2), "\U0001F468\u200D\U0001F469\u200D\U0001F467x")
	expectEqual(t, characterPrefix("\U0001F1E8\U0001F1F3\U0001F1FA\U0001F1F8", 1), "\U0001F1E8\U0001F1F3")
	expectEqual(t, characterPrefix("ab", 5), "ab")
	expectEqual(t, characterPrefix("ab", 0), "")
	expectEqual(t, characterPrefix("e\u0301x", 1), "e\u0301")
}

// Foundation's `trimmingCharacters(in: .whitespacesAndNewlines)`, as Swift
// gives it: U+200B goes too, and it works on code points, not characters.
func TestFoundationTrimmed(t *testing.T) {
	for _, c := range []struct{ s, want string }{
		{"\u200b", ""},
		{"\u200b\u0301x", "\u0301x"},
		{" \u0301x", "\u0301x"},
		{"x \u0301", "x \u0301"},
		{"\u3000a\u3000", "a"},
		{"\u0085a\u2028", "a"},
		{"\ufeffa", "\ufeffa"},
		{"\u180ea", "\u180ea"},
	} {
		if got := foundationTrimmed(c.s); got != c.want {
			t.Errorf("foundationTrimmed(%+q) = %+q, want %+q", c.s, got, c.want)
		}
	}
	if got := trimSwiftWhitespaces("\u200b\u0009x\u00a0\u000a"); got != "x\u00a0\u000a" {
		t.Errorf("trimSwiftWhitespaces = %+q", got)
	}
}

// Foundation's `replacingOccurrences(of:with:)` and Swift's
// `split(separator:omittingEmptySubsequences: false)`, as Swift gives them.
func TestFoundationReplaceAllAndCharacterSplit(t *testing.T) {
	for _, c := range []struct{ s, old, new, want string }{
		{"#\u0301a#b", "#", " ", "#\u0301a b"},       // an accent on it: not a match
		{"#\u200da", "#", " ", " \u200da"},           // a joiner after it: a match
		{"#\u0903", "#", " ", " \u0903"},             // a spacing mark after it: a match
		{"\u0600#", "#", " ", "\u0600 "},             // a prepended mark before it: a match
		{"#\ufe0f\u20e3", "#", " ", "#\ufe0f\u20e3"}, // a keycap
		{"每星期\u0301一", "星期", "", "每星期\u0301一"},
		{"一个半个", "个", "", "一半"},
	} {
		if got := foundationReplaceAll(c.s, c.old, c.new); got != c.want {
			t.Errorf("foundationReplaceAll(%+q, %q) = %+q, want %+q", c.s, c.old, got, c.want)
		}
	}
	for _, c := range []struct {
		s    string
		want []string
	}{
		{"15:00", []string{"15", "00"}},
		{":", []string{"", ""}},
		{"15:\u030100", []string{"15:\u030100"}},
		{"15:\u200d00", []string{"15:\u200d00"}},
	} {
		expectSlice(t, characterSplit(c.s, ":"), c.want)
	}
}
