// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Filters.swift.
//
// Saved filters (过滤器), ported from `app/lib/domain/filters.dart`: rules
// that gather tasks from every list, such as "high priority this week in
// 工作".
//
// A rule is a set of conditions joined by 且 (all must hold) or 或 (any
// may). Each condition looks at one field of a task and lists the values it
// accepts; it can be turned around to exclude them instead. A condition
// with no values is left out, so an empty rule matches every task.
//
// Stored as JSON in `TaskFilter.Rule` and synced as is:
//
//	{"match": "all", "conditions": [
//	  {"field": "list", "values": ["inbox", "<list id>"]},
//	  {"field": "date", "values": ["today", "overdue"]},
//	  {"field": "tag", "values": ["工作", ""], "exclude": true},
//	  {"field": "priority", "values": ["high"]},
//	  {"field": "keyword", "values": ["周报"]}
//	]}
//
// The tag value `""` stands for a task without tags. Conditions on a field
// this version doesn't know (written by a newer one) are kept as they are
// and left out when matching. Encode writes exactly what the Dart version's
// `jsonEncode` does (see json_value.go).
//
// Swift → Go:
//
//	FilterRule()                    NewFilterRule()      // matchAll true; the zero FilterRule is 或
//	FilterRule(conditions: cs)      NewFilterRule(cs...)
//	FilterRule(matchAll: false, …)  FilterRule{Conditions: cs}
//	FilterCondition(.list, vs)      NewFilterCondition(FilterFieldList, vs, false)
//	FilterRule.parse(text)          ParseFilterRule(text)
//	a == b                          a.Equal(b)

package domain

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// FilterField is the field of a task a condition looks at. The values are
// stored and synced.
type FilterField string

const (
	FilterFieldList     FilterField = "list"
	FilterFieldTag      FilterField = "tag"
	FilterFieldDate     FilterField = "date"
	FilterFieldPriority FilterField = "priority"
	FilterFieldKeyword  FilterField = "keyword"
)

// AllFilterFields returns every field, in the order the form shows them
// (Swift's `allCases`).
func AllFilterFields() []FilterField {
	return []FilterField{FilterFieldList, FilterFieldTag, FilterFieldDate, FilterFieldPriority, FilterFieldKeyword}
}

// FilterFieldOf returns the field stored as raw; None for one this version
// doesn't know (Swift's `init?(rawValue:)`).
func FilterFieldOf(raw string) Opt[FilterField] {
	f := FilterField(raw)
	if slices.Contains(AllFilterFields(), f) {
		return Some(f)
	}
	return None[FilterField]()
}

// Label returns the field's name in the form.
func (f FilterField) Label() string {
	switch f {
	case FilterFieldList:
		return "清单"
	case FilterFieldTag:
		return "标签"
	case FilterFieldDate:
		return "日期"
	case FilterFieldPriority:
		return "优先级"
	case FilterFieldKeyword:
		return "内容"
	}
	return string(f)
}

// index returns the field's place in the form (Dart's `index`).
func (f FilterField) index() int { return slices.Index(AllFilterFields(), f) }

// DateChoice is a date choice a filter offers. The values are stored and
// synced.
type DateChoice string

const (
	DateChoiceOverdue   DateChoice = "overdue"
	DateChoiceToday     DateChoice = "today"
	DateChoiceTomorrow  DateChoice = "tomorrow"
	DateChoiceThisWeek  DateChoice = "thisWeek"
	DateChoiceNext7     DateChoice = "next7"
	DateChoiceNextWeek  DateChoice = "nextWeek"
	DateChoiceThisMonth DateChoice = "thisMonth"
	DateChoiceNone      DateChoice = "none"
)

// AllDateChoices returns every choice, in order (Swift's `allCases`).
func AllDateChoices() []DateChoice {
	return []DateChoice{
		DateChoiceOverdue, DateChoiceToday, DateChoiceTomorrow, DateChoiceThisWeek,
		DateChoiceNext7, DateChoiceNextWeek, DateChoiceThisMonth, DateChoiceNone,
	}
}

// DateChoiceOf returns the choice stored as raw; None for anything else
// (Swift's `init?(rawValue:)`).
func DateChoiceOf(raw string) Opt[DateChoice] {
	c := DateChoice(raw)
	if slices.Contains(AllDateChoices(), c) {
		return Some(c)
	}
	return None[DateChoice]()
}

// Label returns the choice as the picker shows it.
func (c DateChoice) Label() string {
	switch c {
	case DateChoiceOverdue:
		return "已过期"
	case DateChoiceToday:
		return "今天"
	case DateChoiceTomorrow:
		return "明天"
	case DateChoiceThisWeek:
		return "本周"
	case DateChoiceNext7:
		return "最近7天"
	case DateChoiceNextWeek:
		return "下周"
	case DateChoiceThisMonth:
		return "本月"
	case DateChoiceNone:
		return "无日期"
	}
	return string(c)
}

// PriorityChoice is a priority value as a filter stores it.
type PriorityChoice struct {
	Key      string
	Priority Priority
	Label    string
}

// PriorityChoices are the priority values a filter stores, highest first.
// Don't modify them.
var PriorityChoices = [...]PriorityChoice{
	{"high", PriorityHigh, "高"},
	{"medium", PriorityMedium, "中"},
	{"low", PriorityLow, "低"},
	{"none", PriorityNone, "无"},
}

// PriorityKey returns the value a filter stores for p (`high`, `medium`,
// `low`, `none`).
func PriorityKey(p Priority) string {
	for _, c := range PriorityChoices {
		if c.Priority == p {
			return c.Key
		}
	}
	return PriorityChoices[len(PriorityChoices)-1].Key
}

// NoTag is the tag value that stands for "no tags".
const NoTag = ""

// FilterCondition is one condition of a rule. Build one with
// NewFilterCondition or FilterConditionFromJSON; treat the fields as read
// only (Swift's are `let`). Compare with Equal.
type FilterCondition struct {
	// Field is None for a condition from a newer version; see Raw.
	Field  Opt[FilterField]
	Values []string
	// Exclude keeps the tasks that *don't* match instead (不包含).
	Exclude bool
	// Raw is a condition this version can't read, kept so saving doesn't
	// drop it.
	Raw Opt[JSONObject]
}

// NewFilterCondition returns a condition on field accepting values (or,
// with exclude, rejecting them).
func NewFilterCondition(field FilterField, values []string, exclude bool) FilterCondition {
	return FilterCondition{Field: Some(field), Values: values, Exclude: exclude}
}

// FilterConditionFromJSON reads one condition of a stored rule; one it
// can't read is kept raw.
func FilterConditionFromJSON(j JSONObject) FilterCondition {
	name, okName := j.Get("field").V.StringValue().Get()
	field, okField := FilterFieldOf(name).Get()
	values, okValues := j.Get("values").V.ArrayValue().Get()
	if !okName || !okField || !okValues {
		return FilterCondition{Raw: Some(j)}
	}
	strs := []string{}
	for _, v := range values {
		if s, ok := v.StringValue().Get(); ok {
			strs = append(strs, s)
		}
	}
	exclude := j.Get("exclude")
	return NewFilterCondition(field, strs, exclude.OK && exclude.V.Equal(JSONBool(true)))
}

// IsKnown reports whether this version can read the condition.
func (c FilterCondition) IsKnown() bool { return c.Field.OK }

// IsActive reports whether it takes part in matching.
func (c FilterCondition) IsActive() bool {
	return c.IsKnown() && slices.ContainsFunc(c.Values, func(v string) bool {
		return c.Field.V != FilterFieldKeyword || dartTrimmed(v) != ""
	})
}

// Copy returns a copy with some parts changed (Dart's `copyWith`); always
// a known condition. The condition must be known unless field is given.
func (c FilterCondition) Copy(field Opt[FilterField], values Opt[[]string], exclude Opt[bool]) FilterCondition {
	f, ok := field.Get()
	if !ok {
		f = c.Field.OrElse(func() FilterField { panic("FilterCondition.Copy of an unknown condition") })
	}
	return NewFilterCondition(f, values.Or(c.Values), exclude.Or(c.Exclude))
}

// ToJSON returns the condition as stored.
func (c FilterCondition) ToJSON() JSONValue {
	if raw, ok := c.Raw.Get(); ok {
		return JSONObjectValue(raw)
	}
	values := make([]JSONValue, len(c.Values))
	for i, v := range c.Values {
		values[i] = JSONString(v)
	}
	o := NewJSONObject(JSONField("field", JSONString(string(c.Field.V))), JSONField("values", JSONArray(values...)))
	if c.Exclude {
		o.Set("exclude", JSONBool(true))
	}
	return JSONObjectValue(o)
}

// Equal reports whether c and d are the same condition.
func (c FilterCondition) Equal(d FilterCondition) bool {
	return c.Field == d.Field && slices.Equal(c.Values, d.Values) && c.Exclude == d.Exclude &&
		c.Raw.OK == d.Raw.OK && c.Raw.V.Equal(d.Raw.V)
}

// FilterRule is a saved filter's rule. Compare with Equal.
//
// The zero value joins its conditions by 或; Swift's `FilterRule()` (and
// `init(conditions:)`) is NewFilterRule, which joins them by 且.
type FilterRule struct {
	// MatchAll is 且 (true) or 或.
	MatchAll   bool
	Conditions []FilterCondition
}

// NewFilterRule returns a rule joining conditions by 且; no conditions is
// the empty rule.
func NewFilterRule(conditions ...FilterCondition) FilterRule {
	return FilterRule{MatchAll: true, Conditions: conditions}
}

// FilterRuleFromJSON reads a stored rule.
func FilterRuleFromJSON(j JSONObject) FilterRule {
	var conditions []FilterCondition
	for _, v := range j.Get("conditions").V.ArrayValue().V {
		if o, ok := v.ObjectValue().Get(); ok {
			conditions = append(conditions, FilterConditionFromJSON(o))
		}
	}
	match := j.Get("match")
	return FilterRule{MatchAll: !(match.OK && match.V.Equal(JSONString("any"))), Conditions: conditions}
}

// ParseFilterRule reads the stored text; anything unreadable is an empty
// rule.
func ParseFilterRule(text string) FilterRule {
	v, ok := ParseJSON(text).Get()
	if !ok {
		return NewFilterRule()
	}
	o, ok := v.ObjectValue().Get()
	if !ok {
		return NewFilterRule()
	}
	return FilterRuleFromJSON(o)
}

// ToJSON returns the rule as stored.
func (r FilterRule) ToJSON() JSONValue {
	match := "any"
	if r.MatchAll {
		match = "all"
	}
	conditions := make([]JSONValue, len(r.Conditions))
	for i, c := range r.Conditions {
		conditions[i] = c.ToJSON()
	}
	return JSONFields(JSONField("match", JSONString(match)), JSONField("conditions", JSONArray(conditions...)))
}

// Encode returns the text to store, as the Dart version writes it.
func (r FilterRule) Encode() string { return r.ToJSON().Encoded() }

// Copy returns a copy with some parts changed.
func (r FilterRule) Copy(matchAll Opt[bool], conditions Opt[[]FilterCondition]) FilterRule {
	return FilterRule{MatchAll: matchAll.Or(r.MatchAll), Conditions: conditions.Or(r.Conditions)}
}

// Equal reports whether r and s are the same rule.
func (r FilterRule) Equal(s FilterRule) bool {
	return r.MatchAll == s.MatchAll && slices.EqualFunc(r.Conditions, s.Conditions, FilterCondition.Equal)
}

// IsSimple reports whether the simple form (one row per field, everything
// 包含, joined by 且) can show this rule.
func (r FilterRule) IsSimple() bool {
	if !r.MatchAll {
		return false
	}
	seen := map[FilterField]bool{}
	for _, c := range r.Conditions {
		field, ok := c.Field.Get()
		if !ok {
			return false
		}
		if !c.IsActive() {
			continue
		}
		if c.Exclude || seen[field] {
			return false
		}
		seen[field] = true
		if field == FilterFieldKeyword && len(c.Values) > 1 {
			return false
		}
	}
	return true
}

// ValuesOf returns the values the simple form shows for field.
func (r FilterRule) ValuesOf(field FilterField) []string {
	var out []string
	for _, c := range r.Conditions {
		if c.Field == Some(field) && c.IsActive() && !c.Exclude {
			out = append(out, c.Values...)
		}
	}
	return out
}

// WithValues replaces field's row in the simple form; no values removes
// it. (Like the Dart version, the result is joined by 且.)
func (r FilterRule) WithValues(field FilterField, values []string) FilterRule {
	var out []FilterCondition
	placed := false
	for _, c := range r.Conditions {
		if c.Field != Some(field) {
			out = append(out, c)
		} else if !placed && len(values) > 0 {
			out = append(out, NewFilterCondition(field, values, false))
			placed = true
		}
	}
	if !placed && len(values) > 0 {
		out = append(out, NewFilterCondition(field, values, false))
	}
	// Keep the rows in the order the form shows them.
	end := len(AllFilterFields())
	place := func(c FilterCondition) int {
		if f, ok := c.Field.Get(); ok {
			return f.index()
		}
		return end
	}
	slices.SortStableFunc(out, func(a, b FilterCondition) int { return place(a) - place(b) })
	return NewFilterRule(out...)
}

// Tidy leaves out conditions with nothing chosen.
func (r FilterRule) Tidy() FilterRule {
	var kept []FilterCondition
	for _, c := range r.Conditions {
		if c.IsActive() || !c.IsKnown() {
			kept = append(kept, c)
		}
	}
	return r.Copy(None[bool](), Some(kept))
}

// RenamingTag replaces old with new in every tag condition's values,
// keeping position and deduplicating. Leaves Exclude, NoTag (`""`), other
// fields and unknown conditions as they are.
func (r FilterRule) RenamingTag(old, new string) FilterRule {
	if old == "" || new == "" || old == new {
		return r
	}
	changed := false
	next := make([]FilterCondition, len(r.Conditions))
	for i, c := range r.Conditions {
		if c.Field == Some(FilterFieldTag) {
			values := ReplaceTag(c.Values, old, new)
			if !slices.Equal(values, c.Values) {
				changed = true
				c = c.Copy(None[FilterField](), Some(values), None[bool]())
			}
		}
		next[i] = c
	}
	if !changed {
		return r
	}
	return r.Copy(None[bool](), Some(next))
}

// Matcher returns a test for tasks as of now. Trashed tasks never match.
func (r FilterRule) Matcher(now LocalDateTime) func(Task) bool {
	var tests []func(Task) bool
	for _, c := range r.Conditions {
		if c.IsActive() {
			tests = append(tests, conditionTest(c, now))
		}
	}
	if len(tests) == 0 {
		return func(t Task) bool { return !t.TrashedAt.OK }
	}
	if r.MatchAll {
		return func(t Task) bool {
			if t.TrashedAt.OK {
				return false
			}
			for _, test := range tests {
				if !test(t) {
					return false
				}
			}
			return true
		}
	}
	return func(t Task) bool {
		if t.TrashedAt.OK {
			return false
		}
		for _, test := range tests {
			if test(t) {
				return true
			}
		}
		return false
	}
}

// QuickAddHints returns where a task typed into the filter's quick-add
// field goes: into the list, tag, day and priority the rule asks for, when
// it asks for one.
func (r FilterRule) QuickAddHints(today Day) FilterQuickAddHints {
	if !r.MatchAll {
		return FilterQuickAddHints{}
	}
	included := func(c FilterCondition, f FilterField) bool {
		return c.Field == Some(f) && c.IsActive() && !c.Exclude
	}
	only := func(f FilterField) Opt[string] {
		var cs []FilterCondition
		for _, c := range r.Conditions {
			if included(c, f) {
				cs = append(cs, c)
			}
		}
		if len(cs) == 1 && len(cs[0].Values) == 1 {
			return Some(cs[0].Values[0])
		}
		return None[string]()
	}
	var h FilterQuickAddHints
	for _, c := range r.Conditions {
		if !included(c, FilterFieldTag) {
			continue
		}
		if i := slices.IndexFunc(c.Values, func(v string) bool { return v != NoTag }); i >= 0 {
			h.Tag = Some(c.Values[i])
			break
		}
	}
	switch only(FilterFieldDate) {
	case Some("today"):
		h.Date = Some(today)
	case Some("tomorrow"):
		h.Date = Some(today + 1)
	}
	h.ListID = only(FilterFieldList)
	if p, ok := only(FilterFieldPriority).Get(); ok {
		for _, c := range PriorityChoices {
			if c.Key == p {
				h.Priority = Some(c.Priority)
				break
			}
		}
	}
	return h
}

// FilterQuickAddHints is what FilterRule.QuickAddHints gives a new task;
// None where the rule doesn't say.
type FilterQuickAddHints struct {
	ListID   Opt[string]
	Date     Opt[Day]
	Tag      Opt[string]
	Priority Opt[Priority]
}

func conditionTest(c FilterCondition, now LocalDateTime) func(Task) bool {
	values := make(map[string]bool, len(c.Values))
	for _, v := range c.Values {
		values[v] = true
	}
	var test func(Task) bool
	switch c.Field.V {
	case FilterFieldList:
		test = func(t Task) bool { return values[t.ListID] }
	case FilterFieldTag:
		test = func(t Task) bool {
			if len(t.Tags) == 0 {
				return values[NoTag]
			}
			return slices.ContainsFunc(t.Tags, func(tag string) bool { return values[tag] })
		}
	case FilterFieldPriority:
		test = func(t Task) bool { return values[PriorityKey(t.Priority)] }
	case FilterFieldKeyword:
		test = keywordTest(c.Values)
	case FilterFieldDate:
		test = dateTest(values, now)
	default:
		panic("conditionTest of an unknown condition")
	}
	if c.Exclude {
		return func(t Task) bool { return !test(t) }
	}
	return test
}

func keywordTest(values []string) func(Task) bool {
	var words []string
	for _, v := range values {
		if w := dartTrimmed(v); w != "" {
			words = append(words, swiftLowercased(w))
		}
	}
	return func(t Task) bool {
		title, content := swiftLowercased(t.Title), swiftLowercased(t.Content)
		return slices.ContainsFunc(words, func(w string) bool {
			return strings.Contains(title, w) || strings.Contains(content, w)
		})
	}
}

func dateTest(values map[string]bool, now LocalDateTime) func(Task) bool {
	today := now.Day()
	weekStart := today.StartOfWeek()
	// Inclusive ranges of days.
	type dayRange struct{ lo, hi Day }
	var ranges []dayRange
	for v := range values {
		choice, known := DateChoiceOf(v).Get()
		if !known {
			// A custom range (Swift version); anything else is from a newer
			// version and left out, as the Dart version does.
			if r, ok := FilterDateRangeOf(v).Get(); ok {
				ranges = append(ranges, dayRange{r.Start, r.End})
			}
			continue
		}
		switch choice {
		case DateChoiceToday:
			ranges = append(ranges, dayRange{today, today})
		case DateChoiceTomorrow:
			ranges = append(ranges, dayRange{today + 1, today + 1})
		case DateChoiceThisWeek:
			ranges = append(ranges, dayRange{weekStart, weekStart + 6})
		case DateChoiceNext7:
			ranges = append(ranges, dayRange{today, today + 6})
		case DateChoiceNextWeek:
			ranges = append(ranges, dayRange{weekStart + 7, weekStart + 13})
		case DateChoiceThisMonth:
			ranges = append(ranges, dayRange{today.StartOfMonth(), today.EndOfMonth()})
		case DateChoiceOverdue, DateChoiceNone:
		}
	}
	none := values[string(DateChoiceNone)]
	overdue := values[string(DateChoiceOverdue)]
	return func(t Task) bool {
		first, ok := t.DueDate.Get()
		if !ok {
			return none
		}
		if overdue && IsOverdue(t, now) {
			return true
		}
		// A span is on every day it covers.
		last := LastDueDay(t)
		return slices.ContainsFunc(ranges, func(r dayRange) bool { return first <= r.hi && last >= r.lo })
	}
}

// DescribeValues returns what the picker shows for the chosen values, e.g.
// `今天、明天`. With today, a custom range in this year leaves the year
// out.
func DescribeValues(field FilterField, values []string, lists map[string]TaskList, today Opt[Day]) string {
	if len(values) == 0 {
		return "所有"
	}
	one := func(v string) string {
		switch field {
		case FilterFieldList:
			if v == InboxListID {
				return "收集箱"
			}
			if l, ok := lists[v]; ok {
				return l.Name
			}
			return "已删除的清单"
		case FilterFieldTag:
			if v == NoTag {
				return "无标签"
			}
			return v
		case FilterFieldDate:
			if c, ok := DateChoiceOf(v).Get(); ok {
				return c.Label()
			}
			if r, ok := FilterDateRangeOf(v).Get(); ok {
				return r.Label(today)
			}
			return v
		case FilterFieldPriority:
			for _, c := range PriorityChoices {
				if c.Key == v {
					return c.Label
				}
			}
			return v
		case FilterFieldKeyword:
			return "“" + v + "”"
		}
		return v
	}
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = one(v)
	}
	return strings.Join(out, "、")
}

// MARK: - Swift version only

// FilterDateRange is a date condition's custom range (自定义范围): from
// Start to End, both days included. Stored among the condition's values as
// `"2026-11-01~2026-11-30"`. The Dart version reads a date value it doesn't
// know as nothing (it leaves it out when matching, shows it as written in
// the picker, and keeps it when saving), so older versions don't fail on
// it: they just don't match on the range. Comparable with `==`.
type FilterDateRange struct {
	Start, End Day
}

// NewFilterDateRange returns the range between the two days, in either
// order.
func NewFilterDateRange(a, b Day) FilterDateRange {
	return FilterDateRange{Start: min(a, b), End: max(a, b)}
}

// FilterDateRangeOf reads a stored value; None for anything else (the
// DateChoice names). Swift's `init?(value:)`.
func FilterDateRangeOf(value string) Opt[FilterDateRange] {
	parts := strings.Split(value, "~")
	if len(parts) != 2 || characterCount(parts[0]) != 10 || characterCount(parts[1]) != 10 {
		return None[FilterDateRange]()
	}
	a, okA := ParseDay(parts[0]).Get()
	b, okB := ParseDay(parts[1]).Get()
	if !okA || !okB {
		return None[FilterDateRange]()
	}
	return Some(NewFilterDateRange(a, b))
}

// Value returns the value to store.
func (r FilterDateRange) Value() string { return r.Start.Key() + "~" + r.End.Key() }

// Contains reports whether day is in the range.
func (r FilterDateRange) Contains(day Day) bool { return r.Start <= day && day <= r.End }

// Label returns `11月1日–11月30日`, `11月3日` for one day; years shown when
// not today's (always without today).
func (r FilterDateRange) Label(today Opt[Day]) string {
	thisYear := false
	if d, ok := today.Get(); ok {
		thisYear = r.Start.Year() == d.Year() && r.End.Year() == d.Year()
	}
	text := func(d Day, year bool) string {
		s := ""
		if year {
			s = strconv.Itoa(d.Year()) + "年"
		}
		return s + strconv.Itoa(d.Month()) + "月" + strconv.Itoa(d.Day()) + "日"
	}
	if r.Start == r.End {
		return text(r.Start, !thisYear)
	}
	endYear := !thisYear && r.End.Year() != r.Start.Year()
	return text(r.Start, !thisYear) + "–" + text(r.End, endYear)
}

// DateRange returns the custom range among a date condition's values, if
// there is one.
func (c FilterCondition) DateRange() Opt[FilterDateRange] {
	if c.Field != Some(FilterFieldDate) {
		return None[FilterDateRange]()
	}
	for _, v := range c.Values {
		if r := FilterDateRangeOf(v); r.OK {
			return r
		}
	}
	return None[FilterDateRange]()
}

// ValuesSettingRange returns the values with the custom range set to r
// (None takes it out); it replaces any range already there, keeping its
// place. Swift's `values(settingRange:)`.
func (c FilterCondition) ValuesSettingRange(r Opt[FilterDateRange]) []string {
	out := []string{}
	placed := false
	for _, v := range c.Values {
		if FilterDateRangeOf(v).OK {
			if !placed && r.OK {
				out = append(out, r.V.Value())
			}
			placed = true
		} else {
			out = append(out, v)
		}
	}
	if !placed && r.OK {
		out = append(out, r.V.Value())
	}
	return out
}

// SortedFilters returns the filters in the order the sidebar shows them:
// by SortOrder, then CreatedAt (as `TaskRepo.watchFilters` reads them);
// deleted ones left out.
func SortedFilters(filters []TaskFilter) []TaskFilter {
	var out []TaskFilter
	for _, f := range filters {
		if !f.DeletedAt.OK {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b TaskFilter) int {
		if a.SortOrder != b.SortOrder {
			if a.SortOrder < b.SortOrder {
				return -1
			}
			return 1
		}
		if a.CreatedAt != b.CreatedAt {
			if a.CreatedAt < b.CreatedAt {
				return -1
			}
			return 1
		}
		return 0
	})
	return out
}

// PlanFilterMove returns, for dragging filter movingID in the sidebar so it
// lands at index of the filters as shown (counting it where it was), the
// new SortOrders to save, usually just the moved filter's (see PlanMove).
// Empty when it doesn't move or isn't there.
func PlanFilterMove(filters []TaskFilter, movingID string, index int) map[string]float64 {
	shown := SortedFilters(filters)
	ids := make([]string, len(shown))
	byID := make(map[string]float64, len(shown))
	for i, f := range shown {
		ids[i] = f.ID
		if _, ok := byID[f.ID]; !ok {
			byID[f.ID] = f.SortOrder
		}
	}
	from := slices.Index(ids, movingID)
	if from < 0 || index == from || index == from+1 {
		return map[string]float64{}
	}
	plan := PlanMove(ids, movingID, index, func(id string) float64 { return byID[id] })
	out := map[string]float64{}
	for id, order := range plan {
		if old, ok := byID[id]; !ok || old != order {
			out[id] = order
		}
	}
	return out
}

// dartTrimmed returns s without leading and trailing whitespace (Dart's
// `String.trim()`, as Swift's `dartTrimmed` does it: Unicode White_Space).
func dartTrimmed(s string) string { return strings.TrimFunc(s, unicode.IsSpace) }
