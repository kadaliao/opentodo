// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/CalendarPrefs.swift.
//
// How the calendar looks, kept on this device (never synced). Ported from
// `CalendarPrefs` in `app/lib/state/calendar_providers.dart`.
//
// Stored as JSON under CalendarPrefsStorageKey (`calendar.prefs`) in
// `key_values`, the same JSON the Flutter version writes: `mode` (a
// CalendarMode name), `showCompleted`, `showRepeats`, `showLunar`,
// `hiddenLists` (list ids). Decoding never fails: a missing or unusable
// value takes the default, so does an unknown mode, and non-strings in
// `hiddenLists` are dropped.
//
// Keys of the Swift version's own, which the Flutter version ignores (and
// leaves out when it saves): `weeks`, the multi-week view's length;
// `filterId`, the saved filter (过滤器) the calendar shows only the tasks
// of; `taskCard`, a click on a task shows its card rather than the detail.
//
// ToJSON / CalendarPrefsFromJSON work on a JSONValue; MarshalJSON and
// UnmarshalJSON do the same for `encoding/json` (Swift's Codable). Reading
// the stored text: CalendarPrefsFromJSON(ParseJSON(text).V), which is the
// standard for text that isn't JSON, as the Swift version's
// `(try? JSONDecoder().decode(…)) ?? CalendarPrefs()` is.
//
// The keys are written in the order above. Swift's JSONEncoder writes the
// same keys and values in an order that changes from run to run, and
// writes `/` as `\/`; each version reads the other's. JSON that no version
// writes can read differently from Swift's JSONDecoder, which takes the
// first of a key written twice (here the last, as JSONValue keeps it),
// leaves out a string with a lone surrogate, invalid UTF-8 or a raw control
// character (here they read as U+FFFD, or the whole text isn't JSON), and
// fails on a `weeks` of -2^63 or just below it that isn't written as a
// plain integer, such as -9223372036854775809 or -9223372036854775808.0
// (here 2 weeks).

package domain

import (
	"maps"
	"slices"
)

// CalendarPrefsStorageKey is the `key_values` key (`Keys.calendarPrefs` in
// the Dart version).
const CalendarPrefsStorageKey = "calendar.prefs"

// CalendarPrefs is how the calendar looks. The zero value is not the
// standard: start from StandardCalendarPrefs. Compare with Equal.
type CalendarPrefs struct {
	Mode          CalendarMode
	ShowCompleted bool
	ShowRepeats   bool
	// ShowLunar shows lunar days, festivals, and 休 / 班 from the holiday
	// schedule.
	ShowLunar   bool
	HiddenLists map[string]struct{}
	// Weeks is how many weeks the multi-week view shows, within
	// MinMultiWeeks...MaxMultiWeeks (SetWeeks keeps it there).
	Weeks int
	// FilterID is the saved filter (TaskFilter.ID) whose tasks alone the
	// calendar shows; None for all.
	FilterID Opt[string]
	// TaskCard: a click on a task shows its card instead of opening the
	// detail.
	TaskCard bool
}

// StandardCalendarPrefs returns the prefs out of the box (Swift's
// `CalendarPrefs.standard`, and `CalendarPrefs()`): the month, everything
// shown, DefaultMultiWeeks weeks, no filter, a click opens the detail.
func StandardCalendarPrefs() CalendarPrefs {
	return CalendarPrefs{
		Mode:          CalendarModeMonth,
		ShowCompleted: true,
		ShowRepeats:   true,
		ShowLunar:     true,
		HiddenLists:   map[string]struct{}{},
		Weeks:         DefaultMultiWeeks,
	}
}

// SetWeeks sets Weeks, clamped to MinMultiWeeks...MaxMultiWeeks as Swift's
// initializer clamps its `weeks`.
func (p *CalendarPrefs) SetWeeks(weeks int) { p.Weeks = clampWeeks(weeks) }

// Filter returns what the calendar's entries are filtered by
// (CalendarEntries). It has its own copy of HiddenLists.
func (p CalendarPrefs) Filter() CalendarFilter {
	hidden := maps.Clone(p.HiddenLists)
	if hidden == nil {
		hidden = map[string]struct{}{}
	}
	return CalendarFilter{ShowCompleted: p.ShowCompleted, ShowRepeats: p.ShowRepeats, HiddenLists: hidden}
}

// Equal reports whether p and q are the same. A nil and an empty
// HiddenLists are the same.
func (p CalendarPrefs) Equal(q CalendarPrefs) bool {
	return p.Mode == q.Mode && p.ShowCompleted == q.ShowCompleted && p.ShowRepeats == q.ShowRepeats &&
		p.ShowLunar == q.ShowLunar && sameSet(p.HiddenLists, q.HiddenLists) && p.Weeks == q.Weeks &&
		p.FilterID == q.FilterID && p.TaskCard == q.TaskCard
}

// ToJSON returns the object to store: `filterId` only when there is one,
// HiddenLists sorted, so the same prefs always give the same text.
func (p CalendarPrefs) ToJSON() JSONValue {
	ids := slices.Sorted(maps.Keys(p.HiddenLists))
	lists := make([]JSONValue, len(ids))
	for i, id := range ids {
		lists[i] = JSONString(id)
	}
	fields := []JSONPair{
		JSONField("mode", JSONString(string(p.Mode))),
		JSONField("showCompleted", JSONBool(p.ShowCompleted)),
		JSONField("showRepeats", JSONBool(p.ShowRepeats)),
		JSONField("showLunar", JSONBool(p.ShowLunar)),
		JSONField("hiddenLists", JSONArray(lists...)),
		JSONField("weeks", JSONInt(p.Weeks)),
	}
	if id, ok := p.FilterID.Get(); ok {
		fields = append(fields, JSONField("filterId", JSONString(id)))
	}
	fields = append(fields, JSONField("taskCard", JSONBool(p.TaskCard)))
	return JSONFields(fields...)
}

// CalendarPrefsFromJSON reads the stored object; anything missing or
// unusable takes the standard value, and anything that isn't an object is
// the standard.
func CalendarPrefsFromJSON(v JSONValue) CalendarPrefs {
	p := StandardCalendarPrefs()
	if !v.IsObject() {
		return p
	}
	field := func(key string) JSONValue { return v.Get(key).V }
	p.Mode = CalendarModeByName(field("mode").StringValue()).Or(CalendarModeMonth)
	p.ShowCompleted = field("showCompleted").BoolValue().Or(true)
	p.ShowRepeats = field("showRepeats").BoolValue().Or(true)
	p.ShowLunar = field("showLunar").BoolValue().Or(true)
	for _, item := range field("hiddenLists").ArrayValue().V {
		if id, ok := item.StringValue().Get(); ok {
			p.HiddenLists[id] = struct{}{}
		}
	}
	// Clamped as an int64, so a huge number can't wrap where int is 32
	// bits.
	weeks := swiftDecodedInt(field("weeks")).Or(DefaultMultiWeeks)
	p.Weeks = int(min(max(weeks, MinMultiWeeks), MaxMultiWeeks))
	if id, ok := field("filterId").StringValue().Get(); ok && id != "" {
		p.FilterID = Some(id)
	}
	p.TaskCard = field("taskCard").BoolValue().Or(false)
	return p
}

// MarshalJSON writes ToJSON.
func (p CalendarPrefs) MarshalJSON() ([]byte, error) { return p.ToJSON().EncodedBytes(), nil }

// UnmarshalJSON reads with CalendarPrefsFromJSON; it never fails.
func (p *CalendarPrefs) UnmarshalJSON(data []byte) error {
	*p = CalendarPrefsFromJSON(ParseJSONBytes(data).V)
	return nil
}
