// The optional value, Go's stand-in for Swift's `T?`. No Swift counterpart:
// it is how this port writes every Swift optional (fields, parameters and
// results alike), instead of pointers, so records stay comparable with `==`
// and 0 stays apart from "none" (a `dueTime` of 0 is midnight).
//
//	t.DueTime = Some(540)              // Swift: dueTime = 540
//	t.DueTime = None[int]()            // Swift: dueTime = nil
//	if m, ok := t.DueTime.Get(); ok {} // Swift: if let m = dueTime {}
//	t.DueTime.Or(0)                    // Swift: dueTime ?? 0
//	t.DueTime.OK                       // Swift: dueTime != nil
//	MapOpt(t.DueTime, TimeLabel)       // Swift: dueTime.map(timeLabel)
//
// Build values with Some and None only: an Opt with OK false and a non-zero
// V would compare unequal to None.

package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Opt is a value of type T that may be missing: Swift's `T?`. The zero
// value is None. When T is comparable, so is Opt[T], with `==`.
//
// As JSON (`encoding/json`) it is the value or `null`, like a Swift
// optional under Codable; with the `omitzero` option a None field is left
// out, like Swift's synthesized `encodeIfPresent`.
type Opt[T any] struct {
	// V is the value; the zero value of T when OK is false.
	V T
	// OK reports whether there is a value.
	OK bool
}

// Some returns an Opt holding v.
func Some[T any](v T) Opt[T] { return Opt[T]{V: v, OK: true} }

// None returns an empty Opt.
func None[T any]() Opt[T] { return Opt[T]{} }

// Get returns the value and whether there is one, for `if v, ok := o.Get(); ok`.
func (o Opt[T]) Get() (T, bool) { return o.V, o.OK }

// Or returns the value, or def when there is none (Swift's `??`).
func (o Opt[T]) Or(def T) T {
	if o.OK {
		return o.V
	}
	return def
}

// OrElse returns the value, or what f returns when there is none; f is only
// called then.
func (o Opt[T]) OrElse(f func() T) T {
	if o.OK {
		return o.V
	}
	return f()
}

// IsZero reports whether o is None. It lets `encoding/json`'s `omitzero`
// option leave None fields out.
func (o Opt[T]) IsZero() bool { return !o.OK }

// String formats o for debugging and test failures: "Some(v)" or "None".
func (o Opt[T]) String() string {
	if !o.OK {
		return "None"
	}
	return fmt.Sprintf("Some(%v)", o.V)
}

// MarshalJSON writes the value, or null for None.
func (o Opt[T]) MarshalJSON() ([]byte, error) {
	if !o.OK {
		return []byte("null"), nil
	}
	return json.Marshal(o.V)
}

// UnmarshalJSON reads null as None and anything else as the value.
func (o *Opt[T]) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*o = None[T]()
		return nil
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*o = Some(v)
	return nil
}

// MapOpt applies f to the value, if there is one (Swift's `Optional.map`).
func MapOpt[T, U any](o Opt[T], f func(T) U) Opt[U] {
	if !o.OK {
		return None[U]()
	}
	return Some(f(o.V))
}

// FlatMapOpt applies f to the value, if there is one, and returns what it
// returns (Swift's `Optional.flatMap`).
func FlatMapOpt[T, U any](o Opt[T], f func(T) Opt[U]) Opt[U] {
	if !o.OK {
		return None[U]()
	}
	return f(o.V)
}
