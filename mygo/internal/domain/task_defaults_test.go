// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/TaskDefaultsTests.swift
// (itself ported from app/test/task_defaults_test.dart). The Dart round trip
// went through `AppSettings` (the state layer); here it goes through the
// JSON TaskDefaults is stored as, which is what `AppSettings` nests.

package domain

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

func decodeTaskDefaults(t *testing.T, text string) TaskDefaults {
	t.Helper()
	var d TaskDefaults
	if err := json.Unmarshal([]byte(text), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// task defaults: "out of the box: 准时 with a time, nothing all day, spans of an hour"
func TestTaskDefaultsOutOfTheBox(t *testing.T) {
	d := StandardTaskDefaults()
	expectTrue(t, slices.Equal(d.RemindersFor(false), []int{0}), "准时 with a time")
	expectTrue(t, len(d.RemindersFor(true)) == 0, "nothing all day")
	expectEqual(t, d.SpanMinutes, 60)
}

// task defaults: "round trip, and bad or missing values fall back"
func TestTaskDefaultsRoundTrip(t *testing.T) {
	d := TaskDefaults{TimedReminders: []int{-30}, AllDayReminders: []int{540, -900}, SpanMinutes: 90}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	expectTrue(t, decodeTaskDefaults(t, string(data)).Equal(d), "decoded back the same")
	// The keys the Dart version writes.
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	keys := slices.Sorted(maps.Keys(fields))
	expectTrue(t, slices.Equal(keys, []string{"allDayReminders", "spanMinutes", "timedReminders"}), "the Dart keys")

	odd := decodeTaskDefaults(t, `{"timedReminders": "x", "spanMinutes": -5, "allDayReminders": [540, "y"]}`)
	expectTrue(t, slices.Equal(odd.TimedReminders, []int{0}), "unusable timed reminders fall back")
	expectTrue(t, slices.Equal(odd.AllDayReminders, []int{540}), "non-numbers are dropped")
	expectEqual(t, odd.SpanMinutes, 60)
	expectTrue(t, decodeTaskDefaults(t, "{}").Equal(StandardTaskDefaults()), "{} is the standard")
	want := StandardTaskDefaults()
	want.TimedReminders = []int{-5}
	want.SpanMinutes = 45
	expectTrue(t, decodeTaskDefaults(t, `{"spanMinutes": 45.0, "timedReminders": [-5.0]}`).Equal(want), "doubles read as whole numbers")
}

// Go only: the JSON is the Dart version's, in its order, and anything that
// isn't an object is the standard.
func TestTaskDefaultsJSON(t *testing.T) {
	expectEqual(t, StandardTaskDefaults().ToJSON().Encoded(), `{"timedReminders":[0],"allDayReminders":[],"spanMinutes":60}`)
	expectTrue(t, TaskDefaultsFromJSON(JSONArray()).Equal(StandardTaskDefaults()), "an array is the standard")
	expectTrue(t, decodeTaskDefaults(t, "null").Equal(StandardTaskDefaults()), "null is the standard")
	got := TaskDefaultsFromJSON(ParseJSON(`{"timedReminders":[-5.9,null,true,1e20],"spanMinutes":0.5}`).V)
	expectTrue(t, slices.Equal(got.TimedReminders, []int{-5}), "fractions truncate; null, bools and huge numbers drop")
	expectEqual(t, got.SpanMinutes, 0) // positive, then truncated, as Swift has it
}
