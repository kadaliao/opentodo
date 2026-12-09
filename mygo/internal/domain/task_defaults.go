// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/TaskDefaults.swift.
//
// What a task gets when the person doesn't say: its reminders when it is
// given a date or a time, and how long a new span lasts. Set in 设置.
// Ported from `app/lib/domain/task_defaults.dart`.
//
// JSON as the Dart `toJson` / `fromJson` writes and reads it (it sits under
// `defaults` in the settings JSON in `key_values`): `timedReminders`,
// `allDayReminders`, `spanMinutes`. Reading never fails: a missing or
// unusable value takes the standard one, and non-numbers in a list are
// dropped. ToJSON / TaskDefaultsFromJSON work on a JSONValue; MarshalJSON
// and UnmarshalJSON do the same for `encoding/json` (Swift's Codable).

package domain

import (
	"math"
	"slices"
)

// TaskDefaults is what a task gets when the person doesn't say. Not
// comparable with `==` (it has slices): use Equal.
//
// The zero value is not the standard: start from StandardTaskDefaults.
type TaskDefaults struct {
	// TimedReminders is for a task with a time: 准时 unless the person chose
	// otherwise.
	TimedReminders []int
	// AllDayReminders is for an all-day task: none unless the person chose,
	// say, 当天 09:00.
	AllDayReminders []int
	// SpanMinutes is how long a span is when the person first asks for one.
	SpanMinutes int
}

// StandardTaskDefaults returns the defaults out of the box (Swift's
// `TaskDefaults.standard`, and `TaskDefaults()`): 准时 with a time, nothing
// all day, spans of DefaultSpanMinutes.
func StandardTaskDefaults() TaskDefaults {
	return TaskDefaults{TimedReminders: []int{0}, AllDayReminders: []int{}, SpanMinutes: DefaultSpanMinutes}
}

// RemindersFor returns the reminders for an all-day task or a timed one.
func (d TaskDefaults) RemindersFor(allDay bool) []int {
	if allDay {
		return d.AllDayReminders
	}
	return d.TimedReminders
}

// Equal reports whether d and e are the same. A nil and an empty list are
// the same.
func (d TaskDefaults) Equal(e TaskDefaults) bool {
	return slices.Equal(d.TimedReminders, e.TimedReminders) &&
		slices.Equal(d.AllDayReminders, e.AllDayReminders) &&
		d.SpanMinutes == e.SpanMinutes
}

// ToJSON returns the object the Dart version writes.
func (d TaskDefaults) ToJSON() JSONValue {
	return JSONFields(
		JSONField("timedReminders", intsJSON(d.TimedReminders)),
		JSONField("allDayReminders", intsJSON(d.AllDayReminders)),
		JSONField("spanMinutes", JSONInt(d.SpanMinutes)),
	)
}

// TaskDefaultsFromJSON reads the object; anything missing or unusable takes
// the standard value, and anything that isn't an object is the standard.
func TaskDefaultsFromJSON(v JSONValue) TaskDefaults {
	standard := StandardTaskDefaults()
	o, ok := v.ObjectValue().Get()
	if !ok {
		return standard
	}
	ints := func(key string) Opt[[]int] {
		items, ok := o.Get(key).V.ArrayValue().Get()
		if !ok {
			return None[[]int]()
		}
		out := []int{}
		for _, item := range items {
			if n, ok := lossyNumber(item).Get(); ok {
				out = append(out, int(int64(n)))
			}
		}
		return Some(out)
	}
	spanMinutes := standard.SpanMinutes
	if span, ok := lossyNumber(o.Get("spanMinutes").V).Get(); ok && span > 0 {
		spanMinutes = int(int64(span))
	}
	return TaskDefaults{
		TimedReminders:  ints("timedReminders").Or(standard.TimedReminders),
		AllDayReminders: ints("allDayReminders").Or(standard.AllDayReminders),
		SpanMinutes:     spanMinutes,
	}
}

// MarshalJSON writes ToJSON.
func (d TaskDefaults) MarshalJSON() ([]byte, error) { return d.ToJSON().EncodedBytes(), nil }

// UnmarshalJSON reads with TaskDefaultsFromJSON; it never fails.
func (d *TaskDefaults) UnmarshalJSON(data []byte) error {
	*d = TaskDefaultsFromJSON(ParseJSONBytes(data).V)
	return nil
}

// lossyNumber reads a JSON value that is a number (kept, as Dart's
// `num.toInt()` would truncate it later) or anything else (None). A number
// Swift's JSONDecoder reads as an Int is kept whatever its size; any other
// must be finite and below 1e15 in size.
func lossyNumber(v JSONValue) Opt[float64] {
	if i, ok := swiftDecodedInt(v).Get(); ok {
		return Some(float64(i))
	}
	if d, ok := v.DoubleValue().Get(); ok && !math.IsInf(d, 0) && !math.IsNaN(d) && math.Abs(d) < 1e15 {
		return Some(d)
	}
	return None[float64]()
}

func intsJSON(ns []int) JSONValue {
	items := make([]JSONValue, len(ns))
	for i, n := range ns {
		items[i] = JSONInt(n)
	}
	return JSONArray(items...)
}
