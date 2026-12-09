// Ported from apple/OpenTodoKit/Sources/OpenTodoData/JSONExtras.swift. In
// Swift these are an extension of the domain's JSONValue in the data layer;
// Go methods must be declared in their type's package, so they are here.
//
// What the data layer reads and builds JSON with, on top of JSONValue
// (Dart's `jsonDecode` / `jsonEncode`, keys kept in order): lenient typed
// reads that give None for a missing or mistyped value, and objects built
// from ordered pairs.
//
//	JSONValue.fields([("a", v), …])   JSONFields(JSONField("a", v), …)
//	v.pairs                           v.Pairs()
//	JSONValue(stringOrNil)            JSONStringOrNull(s)
//	JSONValue(intOrNil)               JSONIntOrNull(n), JSONInt64OrNull(n)
//	JSONValue(parsing: data)          ParseJSONBytes(data)
//	JSONValue.parse(text)             ParseJSON(text)
//	try JSONValue.decode(text)        DecodeJSON(text)          // error ErrNotJSON
//	v.encodedData                     v.EncodedBytes()
//	v.stringValue, v.arrayValue       v.StringValue(), v.ArrayValue()
//	v.boolValue, v.intValue           v.BoolValue(), v.IntValue() (v.Int64Value())
//	v.doubleValue, v.isObject         v.DoubleValue(), v.IsObject()

package domain

import (
	"errors"
	"math"
)

// ErrNotJSON is the error for text that isn't JSON (Swift's
// `JSONParseError`).
var ErrNotJSON = errors.New("not JSON")

// JSONFields returns an object with these fields, in this order; a key
// repeated keeps its first place and its last value.
func JSONFields(pairs ...JSONPair) JSONValue { return JSONObjectValue(NewJSONObject(pairs...)) }

// Pairs returns an object's fields in order; None for anything else. Don't
// modify the slice.
func (v JSONValue) Pairs() Opt[[]JSONPair] {
	if v.kind != JSONKindObject {
		return None[[]JSONPair]()
	}
	return Some(v.o.entries)
}

// JSONStringOrNull returns the string, or null for None.
func JSONStringOrNull(s Opt[string]) JSONValue {
	if !s.OK {
		return JSONNull()
	}
	return JSONString(s.V)
}

// JSONIntOrNull returns the integer, or null for None.
func JSONIntOrNull(n Opt[int]) JSONValue {
	if !n.OK {
		return JSONNull()
	}
	return JSONInt(n.V)
}

// JSONInt64OrNull returns the integer, or null for None; for epoch
// milliseconds.
func JSONInt64OrNull(n Opt[int64]) JSONValue {
	if !n.OK {
		return JSONNull()
	}
	return JSONInt64(n.V)
}

// ParseJSONBytes parses UTF-8 JSON; None if it isn't JSON.
func ParseJSONBytes(data []byte) Opt[JSONValue] { return ParseJSON(string(data)) }

// DecodeJSON parses text, with ErrNotJSON for text that isn't JSON.
func DecodeJSON(text string) (JSONValue, error) {
	v, ok := ParseJSON(text).Get()
	if !ok {
		return JSONValue{}, ErrNotJSON
	}
	return v, nil
}

// EncodedBytes returns Encoded as bytes.
func (v JSONValue) EncodedBytes() []byte { return []byte(v.Encoded()) }

// BoolValue returns the bool, when v is one; numbers are not bools.
func (v JSONValue) BoolValue() Opt[bool] {
	if v.kind != JSONKindBool {
		return None[bool]()
	}
	return Some(v.b)
}

// Int64Value returns a number as an integer, truncating a fraction like
// Dart's `(v as num).toInt()`; None for anything else, and for a double that
// is not finite or not below 9.2e18 in size.
func (v JSONValue) Int64Value() Opt[int64] {
	switch v.kind {
	case JSONKindInt:
		return Some(v.n)
	case JSONKindDouble:
		if !math.IsInf(v.d, 0) && !math.IsNaN(v.d) && math.Abs(v.d) < 9.2e18 {
			return Some(int64(v.d))
		}
	}
	return None[int64]()
}

// IntValue is Int64Value for numbers that fit an int (all of them on 64-bit
// platforms). Use Int64Value for epoch milliseconds.
func (v JSONValue) IntValue() Opt[int] {
	n, ok := v.Int64Value().Get()
	if !ok || int64(int(n)) != n {
		return None[int]()
	}
	return Some(int(n))
}

// DoubleValue returns a number, integer or not, as a float64.
func (v JSONValue) DoubleValue() Opt[float64] {
	switch v.kind {
	case JSONKindInt:
		return Some(float64(v.n))
	case JSONKindDouble:
		return Some(v.d)
	}
	return None[float64]()
}

// IsObject reports whether v is an object.
func (v JSONValue) IsObject() bool { return v.kind == JSONKindObject }
