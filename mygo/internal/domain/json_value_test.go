// JSONValue's tests. Swift has them in the data layer's test target: the
// `JSONTests` suite of
// apple/OpenTodoKit/Tests/OpenTodoDataTests/SyncCodecTests.swift ("the
// domain's JSONValue, as the data layer relies on it"), ported here with
// the data layer's helpers (json_extras.go) they use.

package domain

import (
	"slices"
	"strings"
	"testing"
)

func mustDecodeJSON(t *testing.T, text string) JSONValue {
	t.Helper()
	v, err := DecodeJSON(text)
	if err != nil {
		t.Fatalf("DecodeJSON(%q): %v", text, err)
	}
	return v
}

func expectJSON(t *testing.T, got, want JSONValue) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// JSONTests: "keys keep their order, both ways"
func TestJSONOrder(t *testing.T) {
	text := `{"z":1,"a":[true,false,null],"m":{"b":"x","a":-0.5}}`
	expectEqual(t, mustDecodeJSON(t, text).Encoded(), text)
	expectEqual(t, JSONFields(JSONField("b", JSONInt(1)), JSONField("a", JSONInt(2))).Encoded(), `{"b":1,"a":2}`)
	var keys []string
	for _, p := range mustDecodeJSON(t, text).Pairs().V {
		keys = append(keys, p.Key)
	}
	expectTrue(t, slices.Equal(keys, []string{"z", "a", "m"}), "keys in order")
}

// JSONTests: "writes what Dart's jsonEncode writes"
func TestJSONDartStyle(t *testing.T) {
	v := JSONArray(JSONString("a/b \"q\" \\ \n\t\u0001 中文 😀"), JSONInt(-3), JSONDouble(512), JSONDouble(0.25), JSONDouble(1e21))
	expectEqual(t, v.Encoded(), `["a/b \"q\" \\ \n\t\u0001 中文 😀",-3,512.0,0.25,1e+21]`)
}

// JSONTests: "reads escapes, surrogate pairs and number kinds"
func TestJSONParsing(t *testing.T) {
	expectJSON(t, mustDecodeJSON(t, `"中😀\/"`), JSONString("中😀/"))
	expectJSON(t, mustDecodeJSON(t, "12"), JSONInt(12))
	expectJSON(t, mustDecodeJSON(t, "12.0"), JSONDouble(12))
	expectJSON(t, mustDecodeJSON(t, "1e3"), JSONDouble(1000))
	expectJSON(t, mustDecodeJSON(t, " [ ] "), JSONArray())
	expectJSON(t, mustDecodeJSON(t, "{}"), JSONFields())
	for _, bad := range []string{"", "[1,]", `{"a"}`, "01", "tru", `"abc`, "1 2", "{'a':1}"} {
		if ParseJSON(bad).OK {
			t.Errorf("ParseJSON(%q) should be None", bad)
		}
	}
}

// JSONTests: "Bool and numbers stay apart; reads are lenient"
func TestJSONKinds(t *testing.T) {
	items := mustDecodeJSON(t, `[1,true,0,2.9,"x"]`).ArrayValue().V
	var bools []Opt[bool]
	var ints []Opt[int]
	var strs []Opt[string]
	for _, item := range items {
		bools = append(bools, item.BoolValue())
		ints = append(ints, item.IntValue())
		strs = append(strs, item.StringValue())
	}
	expectTrue(t, slices.Equal(bools, []Opt[bool]{None[bool](), Some(true), None[bool](), None[bool](), None[bool]()}), "bools")
	expectTrue(t, slices.Equal(ints, []Opt[int]{Some(1), None[int](), Some(0), Some(2), None[int]()}), "ints")
	expectTrue(t, slices.Equal(strs, []Opt[string]{None[string](), None[string](), None[string](), None[string](), Some("x")}), "strings")
}

// Go only: edge cases where the bytes must match Swift's JSONValue (each
// checked against it), which a byte-for-byte round trip of stored rules
// depends on.
func TestJSONMatchesSwift(t *testing.T) {
	for _, c := range []struct{ in, out string }{
		{`{"a":1,"a":2,"b":3,"a":4}`, `{"a":4,"b":3}`}, // first place, last value
		{`[-0, -0.0, 0.0, 0e0, 1.0e+2, 1E2]`, `[-0.0,-0.0,0.0,0.0,100.0,100.0]`},
		{`9223372036854775807`, `9223372036854775807`},
		{`9223372036854775808`, `9223372036854776000.0`}, // past int64: a double
		{`[1e-7,0.000001,123456789012345680000,5e-324]`, `[1e-7,0.000001,123456789012345680000.0,5e-324]`},
		{`1e400`, `Infinity`},
		{`"\uD83D\uDE00 \uD83Dx \uDE00 \uD83D\uD83D\uDE00"`, `"😀 ` + "\uFFFD" + `x ` + "\uFFFD" + ` ` + "\uFFFD" + `😀"`},
		{`"\u+041\u-000"`, `"A\u0000"`},            // Swift reads the four characters as UInt16(_:radix:)
		{"\"\xe2\x82A\xff\"", "\"\uFFFDA\uFFFD\""}, // invalid UTF-8, as Swift reads it
		{"\"\u2028\x7f\"", "\"\u2028\x7f\""},
	} {
		v, ok := ParseJSON(c.in).Get()
		if !ok {
			t.Errorf("ParseJSON(%q) = None", c.in)
			continue
		}
		expectEqual(t, v.Encoded(), c.out)
	}
	for _, bad := range []string{`"\u-001"`, `"\u12"`, `"a` + "\x01" + `b"`, strings.Repeat("[", 10_000) + strings.Repeat("]", 10_000)} {
		if ParseJSON(bad).OK {
			t.Errorf("ParseJSON(%.20q…) should be None", bad)
		}
	}
	expectTrue(t, ParseJSON(strings.Repeat("[", 9_999)+strings.Repeat("]", 9_999)).OK, "9999 levels deep parses")
}

// Go only: objects keep their order through Set and Delete, and copies
// don't share changes.
func TestJSONObjectEditing(t *testing.T) {
	o := NewJSONObject(JSONField("b", JSONInt(1)), JSONField("a", JSONInt(2)), JSONField("b", JSONInt(3)))
	expectTrue(t, slices.Equal(o.Keys(), []string{"b", "a"}), "a repeated key keeps its first place")
	expectJSON(t, o.Get("b").V, JSONInt(3))
	copied := o
	o.Set("a", JSONString("x"))
	o.Set("c", JSONNull())
	o.Delete("b")
	expectEqual(t, JSONObjectValue(o).Encoded(), `{"a":"x","c":null}`)
	expectEqual(t, JSONObjectValue(copied).Encoded(), `{"b":3,"a":2}`)
	expectTrue(t, !o.Get("b").OK && o.Get("c").OK, "a deleted key is gone; a null one is there")

	// Reads through a missing field are None, like Swift's optional chaining.
	v := mustDecodeJSON(t, `{"error":{"code":"expired"},"n":null}`)
	expectEqual(t, v.Get("error").V.Get("code").V.StringValue(), Some("expired"))
	expectEqual(t, v.Get("missing").V.Get("code").V.StringValue(), None[string]())
	expectTrue(t, v.Get("n").OK && !v.Get("missing").OK, "null is there; missing isn't")
	expectEqual(t, JSONStringOrNull(None[string]()).Encoded(), "null")
	expectEqual(t, JSONInt64OrNull(Some(int64(1_794_708_000_000))).Encoded(), "1794708000000")
	expectEqual(t, JSONDouble(2.5).IntValue(), Some(2))
	expectEqual(t, JSONInt(3).DoubleValue(), Some(3.0))
	expectTrue(t, !JSONInt(1).Equal(JSONDouble(1)), "an integer never equals a double")
}
