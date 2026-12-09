// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/JSONValue.swift.
//
// JSON that reads and writes like Dart's `jsonDecode` / `jsonEncode`, for
// data stored or synced as JSON text that must come back byte for byte
// (a filter's rule, with fields from a newer version kept as they were).
//
// Unlike `encoding/json` into maps, objects keep their keys in order,
// numbers keep whether they were written as integers, and the output has
// Dart's form: no spaces, keys in order, non-ASCII as is, `/` not escaped,
// control characters as `\n` or `\u001f`, doubles as Dart prints them
// (`1.0`, `1e+21`). Don't pass a JSONValue through `encoding/json`: it
// escapes `<`, `>` and `&` and would change the bytes.
//
// Swift → Go:
//
//	JSONValue(parsing: text)          ParseJSON(text)              // Opt[JSONValue]
//	.null / .bool(b) / .int(n)         JSONNull() / JSONBool(b) / JSONInt(n), JSONInt64(n)
//	.double(d) / .string(s)            JSONDouble(d) / JSONString(s)
//	.array([…])                        JSONArray(…)
//	.object(o)                         JSONObjectValue(o)
//	switch v { case .int(let n): … }   switch v.Kind() { case JSONKindInt: … }
//	v.string / v.array / v.object      v.StringValue() / v.ArrayValue() / v.ObjectValue()  // Opt
//	v["field"]                         v.Get("field")               // Opt[JSONValue]
//	v["a"]?["b"]?.string               v.Get("a").V.Get("b").V.StringValue()
//	v.encoded()                        v.Encoded()
//	a == b                             a.Equal(b)
//
//	JSONObject()                       JSONObject{} (empty), NewJSONObject(pairs…)
//	["k": v, …]  (literal)             NewJSONObject(JSONField("k", v), …)
//	o["k"]                             o.Get("k")
//	o["k"] = v / o["k"] = nil          o.Set("k", v) / o.Delete("k")
//	o.keys, o.entries                  o.Keys(), o.Entries()
//
// The zero JSONValue is null, and every accessor on null (or on a value of
// another kind) gives None; so the `.V` of a missing field is null and a
// chain of Gets through `.V` reads like Swift's optional chaining.
//
// Values are immutable: don't modify a slice passed to JSONArray or got
// from ArrayValue, Entries or Pairs. JSONObject's Set and Delete copy before
// they write, so a copied object never changes under another.

package domain

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// JSONKind is which kind of JSON value a JSONValue is: Swift's enum cases.
type JSONKind int

const (
	JSONKindNull JSONKind = iota
	JSONKindBool
	// JSONKindInt is a number written without a fraction or exponent that
	// fits 64 bits.
	JSONKindInt
	// JSONKindDouble is any other number.
	JSONKindDouble
	JSONKindString
	JSONKindArray
	// JSONKindObject is an object whose keys keep their order.
	JSONKindObject
)

// JSONValue is a JSON value: null, a bool, an integer, a double, a string,
// an array or an object (keys in order). The zero value is null.
//
// Not comparable with `==` (arrays and objects are slices): use Equal.
type JSONValue struct {
	kind JSONKind
	b    bool
	n    int64
	d    float64
	s    string
	a    []JSONValue
	o    JSONObject
}

// JSONNull returns null (the zero JSONValue).
func JSONNull() JSONValue { return JSONValue{} }

// JSONBool returns a bool.
func JSONBool(b bool) JSONValue { return JSONValue{kind: JSONKindBool, b: b} }

// JSONInt returns an integer.
func JSONInt(n int) JSONValue { return JSONValue{kind: JSONKindInt, n: int64(n)} }

// JSONInt64 returns an integer; for epoch milliseconds and other values that
// may not fit a 32-bit int.
func JSONInt64(n int64) JSONValue { return JSONValue{kind: JSONKindInt, n: n} }

// JSONDouble returns a double, written as Dart writes doubles (`512.0`).
func JSONDouble(d float64) JSONValue { return JSONValue{kind: JSONKindDouble, d: d} }

// JSONString returns a string.
func JSONString(s string) JSONValue { return JSONValue{kind: JSONKindString, s: s} }

// JSONArray returns an array of items. It keeps the slice: don't modify it
// afterwards.
func JSONArray(items ...JSONValue) JSONValue {
	if items == nil {
		items = []JSONValue{}
	}
	return JSONValue{kind: JSONKindArray, a: items}
}

// JSONObjectValue returns an object (Swift's `.object(o)`).
func JSONObjectValue(o JSONObject) JSONValue { return JSONValue{kind: JSONKindObject, o: o} }

// Kind returns which kind of value v is.
func (v JSONValue) Kind() JSONKind { return v.kind }

// StringValue returns the string, when v is one. (Swift's `string`, and
// `stringValue` from the data layer.)
func (v JSONValue) StringValue() Opt[string] {
	if v.kind != JSONKindString {
		return None[string]()
	}
	return Some(v.s)
}

// ArrayValue returns the items, when v is an array. (Swift's `array`, and
// `arrayValue`.) Don't modify the slice.
func (v JSONValue) ArrayValue() Opt[[]JSONValue] {
	if v.kind != JSONKindArray {
		return None[[]JSONValue]()
	}
	return Some(v.a)
}

// ObjectValue returns the object, when v is one. (Swift's `object`.)
func (v JSONValue) ObjectValue() Opt[JSONObject] {
	if v.kind != JSONKindObject {
		return None[JSONObject]()
	}
	return Some(v.o)
}

// Get returns the value for key, when v is an object that has it (Swift's
// subscript). The `.V` of the result is null when it hasn't, so Gets chain:
// `v.Get("a").V.Get("b")`.
func (v JSONValue) Get(key string) Opt[JSONValue] {
	if v.kind != JSONKindObject {
		return None[JSONValue]()
	}
	return v.o.Get(key)
}

// Equal reports whether v and w are the same value: the same kind, and for
// objects the same keys in the same order. An integer never equals a
// double, and doubles compare as `==` does (NaN is unequal to itself).
func (v JSONValue) Equal(w JSONValue) bool {
	if v.kind != w.kind {
		return false
	}
	switch v.kind {
	case JSONKindNull:
		return true
	case JSONKindBool:
		return v.b == w.b
	case JSONKindInt:
		return v.n == w.n
	case JSONKindDouble:
		return v.d == w.d
	case JSONKindString:
		return v.s == w.s
	case JSONKindArray:
		if len(v.a) != len(w.a) {
			return false
		}
		for i := range v.a {
			if !v.a[i].Equal(w.a[i]) {
				return false
			}
		}
		return true
	default:
		return v.o.Equal(w.o)
	}
}

// String returns Encoded, so values print as their JSON.
func (v JSONValue) String() string { return v.Encoded() }

// MARK: - JSONObject

// JSONPair is one key and value of a JSONObject.
type JSONPair struct {
	Key   string
	Value JSONValue
}

// JSONField returns the pair key: value, for NewJSONObject and JSONFields.
func JSONField(key string, value JSONValue) JSONPair { return JSONPair{Key: key, Value: value} }

// JSONObject is a JSON object whose keys keep their order. The zero value is
// an empty object. Copies are independent: Set and Delete copy before they
// write.
//
// Not comparable with `==`: use Equal.
type JSONObject struct {
	entries []JSONPair
}

// NewJSONObject returns an object with these pairs in this order (Swift's
// dictionary literal); a key repeated keeps its first place and its last
// value.
func NewJSONObject(pairs ...JSONPair) JSONObject {
	var o JSONObject
	o.entries = make([]JSONPair, 0, len(pairs))
	for _, p := range pairs {
		o.put(p.Key, p.Value)
	}
	return o
}

// Len returns the number of keys.
func (o JSONObject) Len() int { return len(o.entries) }

// Keys returns the keys in order.
func (o JSONObject) Keys() []string {
	keys := make([]string, len(o.entries))
	for i, e := range o.entries {
		keys[i] = e.Key
	}
	return keys
}

// Entries returns the pairs in order. Don't modify the slice.
func (o JSONObject) Entries() []JSONPair { return o.entries }

// Get returns the value for key, if the object has it.
func (o JSONObject) Get(key string) Opt[JSONValue] {
	for _, e := range o.entries {
		if e.Key == key {
			return Some(e.Value)
		}
	}
	return None[JSONValue]()
}

// Set sets key's value: in its place if the object has it, else at the end.
func (o *JSONObject) Set(key string, value JSONValue) {
	o.entries = append(make([]JSONPair, 0, len(o.entries)+1), o.entries...)
	o.put(key, value)
}

// Delete removes key, if the object has it (Swift's `o[key] = nil`).
func (o *JSONObject) Delete(key string) {
	for i, e := range o.entries {
		if e.Key == key {
			entries := make([]JSONPair, 0, len(o.entries)-1)
			entries = append(entries, o.entries[:i]...)
			o.entries = append(entries, o.entries[i+1:]...)
			return
		}
	}
}

// Equal reports whether o and p have the same keys, in the same order,
// with equal values.
func (o JSONObject) Equal(p JSONObject) bool {
	if len(o.entries) != len(p.entries) {
		return false
	}
	for i, e := range o.entries {
		if e.Key != p.entries[i].Key || !e.Value.Equal(p.entries[i].Value) {
			return false
		}
	}
	return true
}

// put sets key in place, without copying: for objects being built.
func (o *JSONObject) put(key string, value JSONValue) {
	for i := range o.entries {
		if o.entries[i].Key == key {
			o.entries[i].Value = value
			return
		}
	}
	o.entries = append(o.entries, JSONPair{Key: key, Value: value})
}

// MARK: - Encoding

// Encoded returns the text Dart's `jsonEncode` writes for this value.
func (v JSONValue) Encoded() string {
	var out strings.Builder
	v.write(&out)
	return out.String()
}

func (v JSONValue) write(out *strings.Builder) {
	switch v.kind {
	case JSONKindNull:
		out.WriteString("null")
	case JSONKindBool:
		if v.b {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case JSONKindInt:
		out.WriteString(strconv.FormatInt(v.n, 10))
	case JSONKindDouble:
		out.WriteString(dartDoubleString(v.d))
	case JSONKindString:
		writeJSONString(v.s, out)
	case JSONKindArray:
		out.WriteByte('[')
		for i, item := range v.a {
			if i > 0 {
				out.WriteByte(',')
			}
			item.write(out)
		}
		out.WriteByte(']')
	case JSONKindObject:
		out.WriteByte('{')
		for i, e := range v.o.entries {
			if i > 0 {
				out.WriteByte(',')
			}
			writeJSONString(e.Key, out)
			out.WriteByte(':')
			e.Value.write(out)
		}
		out.WriteByte('}')
	}
}

// writeJSONString writes s quoted. Invalid UTF-8 (which a Swift string
// can't hold) is written as U+FFFD.
func writeJSONString(s string, out *strings.Builder) {
	const hex = "0123456789abcdef"
	s = toValidUTF8(s)
	out.WriteByte('"')
	run := 0 // start of bytes not yet written
	for i := 0; i < len(s); i++ {
		c := s[i]
		var esc string
		switch c {
		case '"':
			esc = `\"`
		case '\\':
			esc = `\\`
		case 0x08:
			esc = `\b`
		case '\t':
			esc = `\t`
		case '\n':
			esc = `\n`
		case 0x0C:
			esc = `\f`
		case '\r':
			esc = `\r`
		default:
			if c >= 0x20 {
				continue
			}
			esc = `\u00` + string(hex[c>>4]) + string(hex[c&0xF])
		}
		out.WriteString(s[run:i])
		out.WriteString(esc)
		run = i + 1
	}
	out.WriteString(s[run:])
	out.WriteByte('"')
}

// dartDoubleString is Dart's `double.toString()` (the JavaScript number
// format, with `.0` on whole numbers below 1e21).
func dartDoubleString(d float64) string {
	switch {
	case math.IsNaN(d):
		return "NaN"
	case math.IsInf(d, 0):
		if d < 0 {
			return "-Infinity"
		}
		return "Infinity"
	case d == 0:
		if math.Signbit(d) {
			return "-0.0"
		}
		return "0.0"
	}
	// The shortest digits that round-trip, as Swift's description has them
	// too, laid out the Dart way.
	text := strconv.FormatFloat(math.Abs(d), 'e', -1, 64) // d.ddde±xx
	e := strings.IndexByte(text, 'e')
	exp, _ := strconv.Atoi(text[e+1:])
	digits := strings.Replace(text[:e], ".", "", 1)
	digits = strings.TrimRight(digits, "0")
	if digits == "" {
		digits = "0"
	}
	// Position of the decimal point after the first digit of digits.
	n := exp + 1
	k := len(digits)
	sign := ""
	if d < 0 {
		sign = "-"
	}
	var body string
	switch {
	case k <= n && n <= 21:
		body = digits + strings.Repeat("0", n-k) + ".0"
	case 0 < n && n <= 21:
		body = digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		body = "0." + strings.Repeat("0", -n) + digits
	default:
		e := n - 1
		mantissa := digits
		if k > 1 {
			mantissa = digits[:1] + "." + digits[1:]
		}
		expSign := "+"
		if e < 0 {
			expSign = "-"
		}
		body = mantissa + "e" + expSign + strconv.Itoa(max(e, -e))
	}
	return sign + body
}

// MARK: - Parsing

// ParseJSON parses JSON text as Dart's `jsonDecode` does; None where that
// throws a `FormatException`. Numbers without a fraction or exponent that
// fit 64 bits are JSONKindInt, the rest JSONKindDouble. Invalid UTF-8 in the
// text reads as U+FFFD, as it does when Swift makes a string of the bytes.
// (Swift's `JSONValue(parsing:)`, and the data layer's `parse`.)
func ParseJSON(text string) Opt[JSONValue] {
	p := jsonParser{text: toValidUTF8(text)}
	p.skipSpace()
	v, ok := p.value()
	if !ok {
		return None[JSONValue]()
	}
	p.skipSpace()
	if !p.atEnd() {
		return None[JSONValue]()
	}
	return Some(v)
}

type jsonParser struct {
	text  string
	i     int
	depth int
}

func (p *jsonParser) atEnd() bool { return p.i >= len(p.text) }

func (p *jsonParser) skipSpace() {
	for p.i < len(p.text) {
		switch p.text[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *jsonParser) literal(word string) bool {
	if !strings.HasPrefix(p.text[p.i:], word) {
		return false
	}
	p.i += len(word)
	return true
}

func (p *jsonParser) value() (JSONValue, bool) {
	if p.i >= len(p.text) {
		return JSONValue{}, false
	}
	switch p.text[p.i] {
	case '{':
		return p.object()
	case '[':
		return p.array()
	case '"':
		s, ok := p.string()
		return JSONString(s), ok
	case 't':
		return JSONBool(true), p.literal("true")
	case 'f':
		return JSONBool(false), p.literal("false")
	case 'n':
		return JSONNull(), p.literal("null")
	default:
		return p.number()
	}
}

func (p *jsonParser) object() (JSONValue, bool) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth >= 10_000 {
		return JSONValue{}, false
	}
	p.i++
	var o JSONObject
	p.skipSpace()
	if p.i < len(p.text) && p.text[p.i] == '}' {
		p.i++
		return JSONObjectValue(o), true
	}
	for {
		p.skipSpace()
		if p.i >= len(p.text) || p.text[p.i] != '"' {
			return JSONValue{}, false
		}
		key, ok := p.string()
		if !ok {
			return JSONValue{}, false
		}
		p.skipSpace()
		if p.i >= len(p.text) || p.text[p.i] != ':' {
			return JSONValue{}, false
		}
		p.i++
		p.skipSpace()
		v, ok := p.value()
		if !ok {
			return JSONValue{}, false
		}
		o.put(key, v)
		p.skipSpace()
		if p.i >= len(p.text) {
			return JSONValue{}, false
		}
		switch p.text[p.i] {
		case ',':
			p.i++
		case '}':
			p.i++
			return JSONObjectValue(o), true
		default:
			return JSONValue{}, false
		}
	}
}

func (p *jsonParser) array() (JSONValue, bool) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth >= 10_000 {
		return JSONValue{}, false
	}
	p.i++
	a := []JSONValue{}
	p.skipSpace()
	if p.i < len(p.text) && p.text[p.i] == ']' {
		p.i++
		return JSONArray(a...), true
	}
	for {
		p.skipSpace()
		v, ok := p.value()
		if !ok {
			return JSONValue{}, false
		}
		a = append(a, v)
		p.skipSpace()
		if p.i >= len(p.text) {
			return JSONValue{}, false
		}
		switch p.text[p.i] {
		case ',':
			p.i++
		case ']':
			p.i++
			return JSONArray(a...), true
		default:
			return JSONValue{}, false
		}
	}
}

// string reads a string from its opening quote. Escaped UTF-16 units are
// decoded as Swift decodes them: a surrogate that isn't part of a pair is
// U+FFFD.
func (p *jsonParser) string() (string, bool) {
	p.i++ // the opening quote
	start := p.i
	var out strings.Builder
	escaped := false
	high := -1 // an escaped high surrogate waiting for its low half
	flushHigh := func() {
		if high >= 0 {
			out.WriteRune(utf8.RuneError)
			high = -1
		}
	}
	run := p.i // start of plain bytes not yet copied
	flush := func(end int) {
		if end > run {
			flushHigh()
			out.WriteString(p.text[run:end])
		}
	}
	for p.i < len(p.text) {
		b := p.text[p.i]
		if b == '"' {
			if !escaped {
				s := p.text[start:p.i]
				p.i++
				return s, true
			}
			flush(p.i)
			flushHigh()
			p.i++
			return out.String(), true
		}
		if b < 0x20 {
			return "", false
		}
		if b != '\\' {
			p.i++
			continue
		}
		escaped = true
		flush(p.i)
		p.i++
		if p.i >= len(p.text) {
			return "", false
		}
		var unit rune
		switch p.text[p.i] {
		case '"':
			unit = '"'
		case '\\':
			unit = '\\'
		case '/':
			unit = '/'
		case 'b':
			unit = 0x08
		case 'f':
			unit = 0x0C
		case 'n':
			unit = '\n'
		case 'r':
			unit = '\r'
		case 't':
			unit = '\t'
		case 'u':
			if p.i+4 >= len(p.text) {
				return "", false
			}
			n, ok := parseHex16(p.text[p.i+1 : p.i+5])
			if !ok {
				return "", false
			}
			unit = rune(n)
			p.i += 4
		default:
			return "", false
		}
		switch {
		case utf16.IsSurrogate(unit) && unit < 0xDC00: // high
			flushHigh()
			high = int(unit)
		case utf16.IsSurrogate(unit): // low
			if high >= 0 {
				out.WriteRune(utf16.DecodeRune(rune(high), unit))
				high = -1
			} else {
				out.WriteRune(utf8.RuneError)
			}
		default:
			flushHigh()
			out.WriteRune(unit)
		}
		p.i++
		run = p.i
	}
	return "", false
}

// parseHex16 reads the four bytes after `\u` as Swift's
// `UInt16(_:radix: 16)` does, which also takes a sign: "+041" is 0x41 and
// "-000" is 0.
func parseHex16(s string) (uint16, bool) {
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	if s == "" {
		return 0, false
	}
	var n uint16
	for i := 0; i < len(s); i++ {
		c := s[i]
		var digit byte
		switch {
		case c >= '0' && c <= '9':
			digit = c - '0'
		case c >= 'a' && c <= 'f':
			digit = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			digit = c - 'A' + 10
		default:
			return 0, false
		}
		n = n<<4 | uint16(digit)
	}
	if neg && n != 0 {
		return 0, false
	}
	return n, true
}

func (p *jsonParser) number() (JSONValue, bool) {
	start := p.i
	isInt := true
	digits := func() int {
		s := p.i
		for p.i < len(p.text) && p.text[p.i] >= '0' && p.text[p.i] <= '9' {
			p.i++
		}
		return p.i - s
	}
	if p.i < len(p.text) && p.text[p.i] == '-' {
		p.i++
	}
	if p.i >= len(p.text) || p.text[p.i] < '0' || p.text[p.i] > '9' {
		return JSONValue{}, false
	}
	if p.text[p.i] == '0' {
		p.i++
	} else {
		digits()
	}
	if p.i < len(p.text) && p.text[p.i] == '.' {
		isInt = false
		p.i++
		if digits() == 0 {
			return JSONValue{}, false
		}
	}
	if p.i < len(p.text) && (p.text[p.i] == 'e' || p.text[p.i] == 'E') {
		isInt = false
		p.i++
		if p.i < len(p.text) && (p.text[p.i] == '+' || p.text[p.i] == '-') {
			p.i++
		}
		if digits() == 0 {
			return JSONValue{}, false
		}
	}
	text := p.text[start:p.i]
	if isInt {
		// Dart reads "-0" as the double -0.0.
		if text == "-0" {
			return JSONDouble(math.Copysign(0, -1)), true
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return JSONInt64(n), true
		}
	}
	// Out of range is ±Inf (or 0), as Swift's Double(text) has it.
	d, _ := strconv.ParseFloat(text, 64)
	return JSONDouble(d), true
}

// toValidUTF8 replaces invalid UTF-8 with U+FFFD the way Swift does when it
// makes a String of bytes: one U+FFFD for each maximal subpart of an
// ill-formed sequence (Unicode's recommended practice), not one per byte or
// one per run.
func toValidUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var out strings.Builder
	out.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			out.WriteByte(c)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r != utf8.RuneError || size > 1 {
			out.WriteString(s[i : i+size])
			i += size
			continue
		}
		// How many bytes after the lead the longest valid prefix of a
		// sequence takes.
		lo, hi := byte(0x80), byte(0xBF)
		need := 0
		switch {
		case c >= 0xC2 && c <= 0xDF:
			need = 1
		case c == 0xE0:
			need, lo = 2, 0xA0
		case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
			need = 2
		case c == 0xED:
			need, hi = 2, 0x9F
		case c == 0xF0:
			need, lo = 3, 0x90
		case c >= 0xF1 && c <= 0xF3:
			need = 3
		case c == 0xF4:
			need, hi = 3, 0x8F
		}
		j := i + 1
		for k := 0; k < need && j < len(s); k++ {
			if s[j] < lo || s[j] > hi {
				break
			}
			j++
			lo, hi = 0x80, 0xBF
		}
		out.WriteRune(utf8.RuneError)
		i = j
	}
	return out.String()
}
