// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/CalendarPrefsTests.swift.
// `CalendarPrefs` (app/lib/state/calendar_providers.dart): the Flutter
// version has no unit test of its own for it; these pin the JSON it writes
// and reads. Swift's JSONEncoder / JSONDecoder are `encoding/json` here,
// through MarshalJSON / UnmarshalJSON.

package domain

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

// decodeCalendarPrefs is the Swift tests' `decode(json)`.
func decodeCalendarPrefs(t *testing.T, text string) CalendarPrefs {
	t.Helper()
	var p CalendarPrefs
	if err := json.Unmarshal([]byte(text), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func encodeCalendarPrefs(t *testing.T, p CalendarPrefs) []byte {
	t.Helper()
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// calendar prefs.defaults: out of the box: the month, everything shown
func TestCalendarPrefsDefaults(t *testing.T) {
	p := StandardCalendarPrefs()
	expectEqual(t, p.Mode, CalendarModeMonth)
	expectTrue(t, p.ShowCompleted && p.ShowRepeats && p.ShowLunar, "everything shown")
	expectEqual(t, len(p.HiddenLists), 0)
	expectTrue(t, p.Filter().Equal(NewCalendarFilter()), "the default filter")
	expectEqual(t, CalendarPrefsStorageKey, "calendar.prefs")
}

// calendar prefs.readsFlutter: reads what the Flutter version writes
func TestCalendarPrefsReadsFlutter(t *testing.T) {
	// jsonEncode(CalendarPrefs(mode: week, showLunar: false, hiddenLists: {inbox, work}).toJson())
	p := decodeCalendarPrefs(t, `{"mode":"week","showCompleted":true,"showRepeats":false,"showLunar":false,"hiddenLists":["inbox","work"]}`)
	want := StandardCalendarPrefs()
	want.Mode = CalendarModeWeek
	want.ShowRepeats = false
	want.ShowLunar = false
	want.HiddenLists = idSet(InboxListID, "work")
	expectTrue(t, p.Equal(want), "the Flutter prefs")
	wantFilter := NewCalendarFilter()
	wantFilter.ShowRepeats = false
	wantFilter.HiddenLists = idSet("inbox", "work")
	expectTrue(t, p.Filter().Equal(wantFilter), "their filter")
}

// calendar prefs.roundTrip: writes the same keys and values, and reads
// them back
func TestCalendarPrefsRoundTrip(t *testing.T) {
	p := StandardCalendarPrefs()
	p.Mode = CalendarModeThreeDays
	p.ShowCompleted = false
	p.HiddenLists = idSet("b", "a")
	data := encodeCalendarPrefs(t, p)
	expectTrue(t, decodeCalendarPrefs(t, string(data)).Equal(p), "read back the same")
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	expectStrings(t, slices.Sorted(maps.Keys(fields)),
		"hiddenLists", "mode", "showCompleted", "showLunar", "showRepeats", "taskCard", "weeks")
	expectEqual(t, fields["mode"], any("threeDays"))
	expectEqual(t, fields["showCompleted"], any(false))
	lists, _ := fields["hiddenLists"].([]any)
	expectTrue(t, slices.Equal(lists, []any{"a", "b"}), `hiddenLists ["a", "b"]`)
}

// calendar prefs.fallbacks: unknown or missing values fall back to the
// defaults
func TestCalendarPrefsFallbacks(t *testing.T) {
	expectTrue(t, decodeCalendarPrefs(t, "{}").Equal(StandardCalendarPrefs()), "{} is the standard")
	odd := decodeCalendarPrefs(t, `{"mode":"decade","showCompleted":"no","showLunar":0,"hiddenLists":["work",3,null]}`)
	want := StandardCalendarPrefs()
	want.HiddenLists = idSet("work")
	expectTrue(t, odd.Equal(want), "only the list id kept")
	expectEqual(t, len(decodeCalendarPrefs(t, `{"hiddenLists":"work"}`).HiddenLists), 0)
	// Not an object at all.
	expectTrue(t, decodeCalendarPrefs(t, "[1]").Equal(StandardCalendarPrefs()), "an array is the standard")
}

// calendar prefs.filterAndCard: the filter and the card choice are kept;
// the Flutter version's JSON has neither
func TestCalendarPrefsFilterAndCard(t *testing.T) {
	p := StandardCalendarPrefs()
	p.FilterID = Some("important-week")
	p.TaskCard = true
	back := decodeCalendarPrefs(t, string(encodeCalendarPrefs(t, p)))
	expectTrue(t, back.FilterID == Some("important-week") && back.TaskCard, "filter and card kept")
	flutter := decodeCalendarPrefs(t, `{"mode":"week","showCompleted":true,"showRepeats":true,"showLunar":true,"hiddenLists":[]}`)
	expectTrue(t, !flutter.FilterID.OK && !flutter.TaskCard, "neither in the Flutter JSON")
	expectEqual(t, decodeCalendarPrefs(t, `{"filterId":"","taskCard":"yes"}`).FilterID, None[string]())
}

// Go only: the text written, in the keys' order, and stored text read back
// the way the data layer reads it.
func TestCalendarPrefsJSONText(t *testing.T) {
	expectEqual(t, StandardCalendarPrefs().ToJSON().Encoded(),
		`{"mode":"month","showCompleted":true,"showRepeats":true,"showLunar":true,"hiddenLists":[],"weeks":4,"taskCard":false}`)
	p := StandardCalendarPrefs()
	p.HiddenLists = idSet("work", "inbox")
	p.FilterID = Some("f/1")
	expectEqual(t, p.ToJSON().Encoded(),
		`{"mode":"month","showCompleted":true,"showRepeats":true,"showLunar":true,"hiddenLists":["inbox","work"],"weeks":4,"filterId":"f/1","taskCard":false}`)
	// What Swift's JSONEncoder wrote (keys in its order, `/` escaped).
	swift := `{"showLunar":true,"hiddenLists":["inbox","work"],"taskCard":false,"mode":"month","filterId":"f\/1","showCompleted":true,"showRepeats":true,"weeks":4}`
	expectTrue(t, CalendarPrefsFromJSON(ParseJSON(swift).V).Equal(p), "Swift's text read back")
	expectTrue(t, CalendarPrefsFromJSON(ParseJSON("not JSON").V).Equal(StandardCalendarPrefs()), "text that isn't JSON is the standard")
	// Whole numbers written as doubles count; huge ones clamp (and don't
	// wrap where int is 32 bits); fractions are unusable.
	expectEqual(t, CalendarPrefsFromJSON(ParseJSON(`{"weeks":3.0}`).V).Weeks, 3)
	expectEqual(t, CalendarPrefsFromJSON(ParseJSON(`{"weeks":4294967298}`).V).Weeks, 6)
	expectEqual(t, CalendarPrefsFromJSON(ParseJSON(`{"weeks":-4294967298}`).V).Weeks, 2)
	expectEqual(t, CalendarPrefsFromJSON(ParseJSON(`{"weeks":3.5}`).V).Weeks, 4)
}
