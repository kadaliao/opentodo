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
