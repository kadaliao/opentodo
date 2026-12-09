// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Efficiency/Habits.swift.
//
// Habits (习惯打卡): the records and the pure logic for checking in,
// streaks, rates and the calendar. New in the Swift version (roadmap M5);
// there is no Dart code behind it. The data conventions are written up in
// `docs/apple.md` (效率模块).
//
// A Habit is what to keep doing and how often; a HabitCheckin is what
// happened on one day. A check-in's id is worked out from the habit and the
// day (HabitCheckinID), so two devices that check in the same day offline
// end up with one row after syncing (the later write wins).
//
// Days are Days and weeks start on Monday (Day.StartOfWeek). "Today" is
// passed in, so nothing here depends on the clock or the time zone.
//
// The conventions are models.go's: New… constructors set Swift's non-zero
// defaults (Dirty = true, Goal and Step 1, StartDate 2000-01-01), epoch
// milliseconds are int64, optionals are Opt. HabitCheckin compares with
// `==`; Habit and HabitFrequency have slices and compare with Equal. As
// JSON (`encoding/json`, Swift's Codable) the records use Swift's keys, the
// frequency is its rule text and enums are their numbers.
//
// Swift's defaulted parameters are explicit here:
//
//	checkIn(h, on: d, existing: nil, now: n)     CheckIn(h, d, None[HabitCheckin](), None[float64](), n)
//	checkIn(h, on: d, existing: c, amount: 2.5, now: n)  CheckIn(h, d, Some(c), Some(2.5), n)
//	dayState(h, on: d, checkin: nil, today: t)   DayState(h, d, None[HabitCheckin](), t)

package domain

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// HabitCheckinNamespace is the namespace of HabitCheckin ids (UUID v5 of
// `<habitId>/<YYYY-MM-DD>`).
const HabitCheckinNamespace = "c5327d1b-9b1b-4a39-b591-86d48cf93de5"

// MARK: - Model

// HabitGoalKind is how a day counts as done. Stored and synced as the
// number.
type HabitGoalKind int

const (
	// HabitGoalOnce: one check-in finishes the day.
	HabitGoalOnce HabitGoalKind = 0
	// HabitGoalCount: the day is done once the amount reaches Habit.Goal
	// (8 杯水).
	HabitGoalCount HabitGoalKind = 1
)

// AllHabitGoalKinds returns every kind, in order.
func AllHabitGoalKinds() []HabitGoalKind { return []HabitGoalKind{HabitGoalOnce, HabitGoalCount} }

// HabitGoalKindOf returns the kind with this number; unknown numbers read
// as HabitGoalOnce.
func HabitGoalKindOf(raw int) HabitGoalKind {
	k := HabitGoalKind(raw)
	if k != HabitGoalOnce && k != HabitGoalCount {
		return HabitGoalOnce
	}
	return k
}

// String returns the Swift case name, for debugging.
func (k HabitGoalKind) String() string {
	switch k {
	case HabitGoalOnce:
		return "once"
	case HabitGoalCount:
		return "count"
	}
	return fmt.Sprintf("HabitGoalKind(%d)", int(k))
}

// UnmarshalJSON reads the number; unknown numbers read as HabitGoalOnce.
func (k *HabitGoalKind) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*k = HabitGoalKindOf(n)
	return nil
}

// HabitFrequencyKind is which case of HabitFrequency it is.
type HabitFrequencyKind int

const (
	// HabitEveryDay is Swift's `.daily`.
	HabitEveryDay HabitFrequencyKind = iota
	// HabitOnWeekdays is `.onWeekdays(days)`: on HabitFrequency.Days.
	HabitOnWeekdays
	// HabitTimesPerWeek is `.timesPerWeek(n)`: any days, HabitFrequency.Times
	// of them each week.
	HabitTimesPerWeek
)

// HabitFrequency is which days a habit asks for: Swift's enum with
// associated values, as a kind and its payload. The zero value is every
// day.
//
// Stored and synced as text in the style of a task's RRULE (Rule):
// `FREQ=DAILY`, `FREQ=WEEKLY;BYDAY=MO,WE,FR`, `FREQ=WEEKLY;TIMES=3`. Text it
// can't read is every day (ParseHabitFrequency). As JSON it is that text.
//
// Not comparable with `==` (Days is a slice): use Equal.
type HabitFrequency struct {
	Kind HabitFrequencyKind
	// Days are the weekdays of HabitOnWeekdays, Monday 1 … Sunday 7. Build
	// it with HabitWeekdays, which sorts them and drops duplicates and
	// numbers out of range.
	Days []int
	// Times is HabitTimesPerWeek's count (1–7).
	Times int
}

// HabitDaily returns every day (Swift's `.daily`).
func HabitDaily() HabitFrequency { return HabitFrequency{Kind: HabitEveryDay} }

// HabitTimes returns so many days a week (`.timesPerWeek(n)`), as given.
func HabitTimes(n int) HabitFrequency { return HabitFrequency{Kind: HabitTimesPerWeek, Times: n} }

// HabitWeekdays returns these weekdays (Monday 1 … Sunday 7), tidied:
// sorted, without duplicates or numbers out of range; no valid day, or all
// seven, is every day. Swift's `HabitFrequency.weekdays(_:)`.
func HabitWeekdays(days ...int) HabitFrequency {
	var set []int
	for _, d := range days {
		if d >= 1 && d <= 7 && !slices.Contains(set, d) {
			set = append(set, d)
		}
	}
	if len(set) == 0 || len(set) == 7 {
		return HabitDaily()
	}
	slices.Sort(set)
	return HabitFrequency{Kind: HabitOnWeekdays, Days: set}
}

var habitDayCodes = []string{"MO", "TU", "WE", "TH", "FR", "SA", "SU"}

// Rule returns the text the frequency is stored and synced as.
func (f HabitFrequency) Rule() string {
	switch f.Kind {
	case HabitOnWeekdays:
		codes := make([]string, len(f.Days))
		for i, d := range f.Days {
			codes[i] = habitDayCodes[d-1]
		}
		return "FREQ=WEEKLY;BYDAY=" + strings.Join(codes, ",")
	case HabitTimesPerWeek:
		return "FREQ=WEEKLY;TIMES=" + strconv.Itoa(f.Times)
	}
	return "FREQ=DAILY"
}

// ParseHabitFrequency reads stored or synced text (Swift's
// `HabitFrequency(rule:)`); what it can't read is every day.
func ParseHabitFrequency(rule string) HabitFrequency {
	parts := map[string]string{}
	for _, p := range swiftSplit(strings.ToUpper(rule), ';', -1) {
		kv := swiftSplit(p, '=', 1)
		if len(kv) == 2 {
			parts[trimSwiftWhitespaces(kv[0])] = trimSwiftWhitespaces(kv[1])
		}
	}
	if parts["FREQ"] != "WEEKLY" {
		return HabitDaily()
	}
	if t, ok := parts["TIMES"]; ok {
		// Swift's Int(t): 64 bits on every platform.
		if n, err := strconv.ParseInt(t, 10, 64); err == nil {
			if n >= 7 {
				return HabitDaily()
			}
			return HabitTimes(int(max(n, 1)))
		}
	}
	if byDay, ok := parts["BYDAY"]; ok {
		var days []int
		for _, code := range swiftSplit(byDay, ',', -1) {
			if i := slices.Index(habitDayCodes, trimSwiftWhitespaces(code)); i >= 0 {
				days = append(days, i+1)
			}
		}
		return HabitWeekdays(days...)
	}
	return HabitDaily()
}

// Equal reports whether f and g are the same case with the same payload.
func (f HabitFrequency) Equal(g HabitFrequency) bool {
	if f.Kind != g.Kind {
		return false
	}
	switch f.Kind {
	case HabitOnWeekdays:
		return slices.Equal(f.Days, g.Days)
	case HabitTimesPerWeek:
		return f.Times == g.Times
	}
	return true
}

// String returns the rule, for debugging.
func (f HabitFrequency) String() string { return f.Rule() }

// MarshalText writes the rule, so the frequency is a JSON string.
func (f HabitFrequency) MarshalText() ([]byte, error) { return []byte(f.Rule()), nil }

// UnmarshalText reads a rule with ParseHabitFrequency; it never fails.
func (f *HabitFrequency) UnmarshalText(text []byte) error {
	*f = ParseHabitFrequency(string(text))
	return nil
}

// HabitSection is the part of the day a habit is shown under on the
// check-in page. Stored and synced as the number.
type HabitSection int

const (
	HabitAnytime   HabitSection = 0
	HabitMorning   HabitSection = 1
	HabitAfternoon HabitSection = 2
	HabitEvening   HabitSection = 3
)

// AllHabitSections returns every section, in order (not the order the page
// shows them in: HabitSectionDisplayOrder).
func AllHabitSections() []HabitSection {
	return []HabitSection{HabitAnytime, HabitMorning, HabitAfternoon, HabitEvening}
}

// HabitSectionOf returns the section with this number; unknown numbers read
// as HabitAnytime.
func HabitSectionOf(raw int) HabitSection {
	s := HabitSection(raw)
	if s < HabitAnytime || s > HabitEvening {
		return HabitAnytime
	}
	return s
}

// UnmarshalJSON reads the number; unknown numbers read as HabitAnytime.
func (s *HabitSection) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*s = HabitSectionOf(n)
	return nil
}

// HabitSectionDisplayOrder returns the order the page shows the sections
// in: morning first, anytime last. Swift's `HabitSection.displayOrder`.
func HabitSectionDisplayOrder() []HabitSection {
	return []HabitSection{HabitMorning, HabitAfternoon, HabitEvening, HabitAnytime}
}

// Name returns the section's title: 任意时间, 上午, 下午, 晚上.
func (s HabitSection) Name() string {
	switch s {
	case HabitMorning:
		return "上午"
	case HabitAfternoon:
		return "下午"
	case HabitEvening:
		return "晚上"
	}
	return "任意时间"
}

// String returns the Swift case name, for debugging.
func (s HabitSection) String() string {
	switch s {
	case HabitAnytime:
		return "anytime"
	case HabitMorning:
		return "morning"
	case HabitAfternoon:
		return "afternoon"
	case HabitEvening:
		return "evening"
	}
	return fmt.Sprintf("HabitSection(%d)", int(s))
}

// Habit is a habit (习惯). `habits`.
//
// Not comparable with `==` (Reminders and Frequency have slices): use
// Equal.
type Habit struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Emoji Opt[string] `json:"emoji,omitzero"`
	// Color is ARGB, as TaskList.Color.
	Color    Opt[int64]    `json:"color,omitzero"`
	GoalKind HabitGoalKind `json:"goalKind"`
	// Goal is the amount a day needs for a HabitGoalCount goal (8); 1 for
	// HabitGoalOnce.
	Goal float64 `json:"goal"`
	// Step is what one tap adds for a HabitGoalCount goal.
	Step float64 `json:"step"`
	// Unit is the unit of Goal (杯, 公里); empty for HabitGoalOnce.
	Unit      string         `json:"unit"`
	Frequency HabitFrequency `json:"frequency"`
	// Reminders are minutes after midnight, on each day the habit is due.
	Reminders []int `json:"reminders"`
	// StartDate is the first day it counts from: earlier days are neither
	// due nor missed.
	StartDate Day          `json:"startDate"`
	Section   HabitSection `json:"section"`
	// ArchivedAt is when it was archived (归档), epoch milliseconds: it
	// leaves the check-in page but keeps its history. None while active.
	ArchivedAt Opt[int64] `json:"archivedAt,omitzero"`
	SortOrder  float64    `json:"sortOrder"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewHabit returns a habit with Swift's defaults: Goal and Step 1, every
// day, StartDate 2000-01-01, Dirty true; the rest zero.
func NewHabit(id string) Habit {
	return Habit{ID: id, Goal: 1, Step: 1, StartDate: NewDay(2000, 1, 1), Dirty: true}
}

// Target returns what a day needs: Goal for a count (never below 0), 1 for
// a single check-in.
func (h Habit) Target() float64 {
	if h.GoalKind != HabitGoalCount {
		return 1
	}
	// Swift's max(goal, 0).
	if 0 >= h.Goal {
		return 0
	}
	return h.Goal
}

// Equal reports whether h and o have the same fields. A nil and an empty
// Reminders are the same.
func (h Habit) Equal(o Habit) bool {
	return slices.Equal(h.Reminders, o.Reminders) && h.Frequency.Equal(o.Frequency) && h.fields() == o.fields()
}

// MarshalJSON writes the habit as Swift's Codable does: empty Reminders as
// `[]`, never `null`.
func (h Habit) MarshalJSON() ([]byte, error) {
	type plain Habit
	p := plain(h)
	if p.Reminders == nil {
		p.Reminders = []int{}
	}
	return json.Marshal(p)
}

// habitFields is Habit without its slices, so the rest compares with `==`.
type habitFields struct {
	ID, Name             string
	Emoji                Opt[string]
	Color                Opt[int64]
	GoalKind             HabitGoalKind
	Goal, Step           float64
	Unit                 string
	StartDate            Day
	Section              HabitSection
	ArchivedAt           Opt[int64]
	SortOrder            float64
	CreatedAt, UpdatedAt int64
	DeletedAt            Opt[int64]
	ServerVersion        int64
	Dirty                bool
}

func (h Habit) fields() habitFields {
	return habitFields{
		h.ID, h.Name, h.Emoji, h.Color, h.GoalKind, h.Goal, h.Step, h.Unit, h.StartDate, h.Section, h.ArchivedAt,
		h.SortOrder, h.CreatedAt, h.UpdatedAt, h.DeletedAt, h.ServerVersion, h.Dirty,
	}
}

// CheckinStatus is what a check-in says about its day. Stored and synced as
// the number.
type CheckinStatus int

const (
	// CheckinPartial: something recorded, not (yet) done: 3 of 8 杯.
	CheckinPartial CheckinStatus = 0
	CheckinDone    CheckinStatus = 1
	// CheckinAbandoned: given up on that day (放弃): shown as failed,
	// counts as not done.
	CheckinAbandoned CheckinStatus = 2
)

// AllCheckinStatuses returns every status, in order.
func AllCheckinStatuses() []CheckinStatus {
	return []CheckinStatus{CheckinPartial, CheckinDone, CheckinAbandoned}
}

// CheckinStatusOf returns the status with this number; unknown numbers read
// as CheckinPartial.
func CheckinStatusOf(raw int) CheckinStatus {
	s := CheckinStatus(raw)
	if s < CheckinPartial || s > CheckinAbandoned {
		return CheckinPartial
	}
	return s
}

// String returns the Swift case name, for debugging.
func (s CheckinStatus) String() string {
	switch s {
	case CheckinPartial:
		return "partial"
	case CheckinDone:
		return "done"
	case CheckinAbandoned:
		return "abandoned"
	}
	return fmt.Sprintf("CheckinStatus(%d)", int(s))
}

// UnmarshalJSON reads the number; unknown numbers read as CheckinPartial.
func (s *CheckinStatus) UnmarshalJSON(data []byte) error {
	n, ok, err := decodeJSONInt(data)
	if err != nil || !ok {
		return err
	}
	*s = CheckinStatusOf(n)
	return nil
}

// HabitCheckin is one day of one habit (打卡记录). `habit_checkins`.
// Comparable with `==`.
type HabitCheckin struct {
	// ID is HabitCheckinID(HabitID, Day).
	ID      string `json:"id"`
	HabitID string `json:"habitId"`
	Day     Day    `json:"day"`
	// Value is the amount recorded that day (1 for a single check-in).
	Value  float64       `json:"value"`
	Status CheckinStatus `json:"status"`

	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
	DeletedAt     Opt[int64] `json:"deletedAt,omitzero"`
	ServerVersion int64      `json:"serverVersion"`
	Dirty         bool       `json:"dirty"`
}

// NewHabitCheckin returns habitID's check-in on day with Swift's defaults:
// the id worked out from the two (HabitCheckinID), Dirty true, the rest
// zero. Set ID afterwards for another id.
func NewHabitCheckin(habitID string, day Day) HabitCheckin {
	return HabitCheckin{ID: HabitCheckinID(habitID, day), HabitID: habitID, Day: day, Dirty: true}
}

// HabitCheckinID is the id of habitID's check-in on day: UUID v5 of
// `<habitId>/<YYYY-MM-DD>` in HabitCheckinNamespace. Swift's
// `HabitCheckin.id(habitId:day:)`.
func HabitCheckinID(habitID string, day Day) string {
	return UUIDv5(HabitCheckinNamespace, habitID+"/"+day.Key())
}

// IsDone reports whether the check-in is live and done.
func (c HabitCheckin) IsDone() bool { return !c.DeletedAt.OK && c.Status == CheckinDone }

// MARK: - Checking in

// CheckIn returns the check-in after a tap on day: a single check-in is
// done; a count adds amount (None: habit.Step) and is done once it reaches
// the goal. existing is that day's row if there is one (a tombstone starts
// afresh, under the same id). now is epoch milliseconds. Swift's
// `checkIn(_:on:existing:amount:now:)`.
func CheckIn(habit Habit, day Day, existing Opt[HabitCheckin], amount Opt[float64], now int64) HabitCheckin {
	value := 1.0
	if habit.GoalKind != HabitGoalOnce {
		live := 0.0
		if c, ok := existing.Get(); ok && !c.DeletedAt.OK {
			live = c.Value
		}
		value = live + amount.Or(habit.Step)
	}
	return habitRecorded(habit, day, existing, value, now)
}

// SetCheckinValue returns the check-in with the day's amount set to value
// (typed in, or taken back to 0; below 0 is 0). Done when it reaches the
// target.
func SetCheckinValue(habit Habit, day Day, existing Opt[HabitCheckin], value float64, now int64) HabitCheckin {
	return habitRecorded(habit, day, existing, max(value, 0), now)
}

// AbandonDay returns the check-in that gives up on day (放弃), keeping what
// was recorded.
func AbandonDay(habit Habit, day Day, existing Opt[HabitCheckin], now int64) HabitCheckin {
	c := habitCheckinBase(habit, day, existing, now)
	c.Status = CheckinAbandoned
	return c
}

func habitRecorded(habit Habit, day Day, existing Opt[HabitCheckin], value float64, now int64) HabitCheckin {
	c := habitCheckinBase(habit, day, existing, now)
	c.Value = value
	c.Status = CheckinPartial
	if value > 0 && value >= habit.Target() {
		c.Status = CheckinDone
	}
	return c
}

func habitCheckinBase(habit Habit, day Day, existing Opt[HabitCheckin], now int64) HabitCheckin {
	if c, ok := existing.Get(); ok && !c.DeletedAt.OK {
		c.UpdatedAt = now
		c.Dirty = true
		return c
	}
	// A fresh row, or a tombstone brought back: same id, so sync merges.
	c := NewHabitCheckin(habit.ID, day)
	c.CreatedAt = now
	c.UpdatedAt = now
	if old, ok := existing.Get(); ok {
		c.CreatedAt = old.CreatedAt
		c.ServerVersion = old.ServerVersion
	}
	return c
}

// MARK: - Days

// IsDue reports whether day is one the habit asks for: on or after its
// start, and on one of its weekdays. Every day qualifies for
// HabitTimesPerWeek (any day of the week will do). Archiving doesn't change
// it.
func IsDue(habit Habit, day Day) bool {
	if day < habit.StartDate {
		return false
	}
	return habitScheduled(habit.Frequency, day)
}

func habitScheduled(f HabitFrequency, day Day) bool {
	if f.Kind == HabitOnWeekdays {
		return slices.Contains(f.Days, day.Weekday())
	}
	return true
}

// HabitDayStateKind is which case of HabitDayState it is.
type HabitDayStateKind int

const (
	// HabitDayBeforeStart: before the habit started, nothing recorded.
	HabitDayBeforeStart HabitDayStateKind = iota
	// HabitDayNotDue: not one of its days (or, for HabitTimesPerWeek, a
	// past day left empty), nothing recorded.
	HabitDayNotDue
	HabitDayDone
	// HabitDayPartial: some amount recorded, short of the goal
	// (HabitDayState.Fraction).
	HabitDayPartial
	HabitDayAbandoned
	// HabitDayMissed: a due day gone by with nothing recorded.
	HabitDayMissed
	// HabitDayPending: today, due, nothing yet.
	HabitDayPending
	// HabitDayFuture: after today.
	HabitDayFuture
)

// HabitDayState is how one day of a habit looks on the calendar and the
// heat map: Swift's enum, whose `.partial` carries the fraction done.
// Comparable with `==`.
type HabitDayState struct {
	Kind HabitDayStateKind
	// Fraction is the fraction done of HabitDayPartial, 0..<1; 0 for the
	// other kinds.
	Fraction float64
}

// String returns the Swift case, for debugging: "missed", "partial(0.25)".
func (s HabitDayState) String() string {
	names := [...]string{"beforeStart", "notDue", "done", "partial", "abandoned", "missed", "pending", "future"}
	if s.Kind < 0 || int(s.Kind) >= len(names) {
		return fmt.Sprintf("HabitDayState(%d)", int(s.Kind))
	}
	if s.Kind == HabitDayPartial {
		return "partial(" + strconv.FormatFloat(s.Fraction, 'g', -1, 64) + ")"
	}
	return names[s.Kind]
}

// DayState returns the state of day. What was recorded wins over the
// schedule, so a check-in on a day off still shows as done. checkin is that
// day's row, if any. Swift's `dayState(_:on:checkin:today:)`.
func DayState(habit Habit, day Day, checkin Opt[HabitCheckin], today Day) HabitDayState {
	if c, ok := checkin.Get(); ok && !c.DeletedAt.OK {
		switch c.Status {
		case CheckinDone:
			return HabitDayState{Kind: HabitDayDone}
		case CheckinAbandoned:
			return HabitDayState{Kind: HabitDayAbandoned}
		case CheckinPartial:
			if c.Value > 0 {
				fraction := 0.0
				if t := habit.Target(); t > 0 {
					fraction = min(c.Value/t, 0.999)
				}
				return HabitDayState{Kind: HabitDayPartial, Fraction: fraction}
			}
		}
	}
	switch {
	case day < habit.StartDate:
		return HabitDayState{Kind: HabitDayBeforeStart}
	case day > today:
		return HabitDayState{Kind: HabitDayFuture}
	case !habitScheduled(habit.Frequency, day):
		return HabitDayState{Kind: HabitDayNotDue}
	case day == today:
		return HabitDayState{Kind: HabitDayPending}
	case habit.Frequency.Kind == HabitTimesPerWeek:
		return HabitDayState{Kind: HabitDayNotDue}
	}
	return HabitDayState{Kind: HabitDayMissed}
}

// HabitDayEntry is one day with its state: Swift's `(day:, state:)` tuple of
// dayStates.
type HabitDayEntry struct {
	Day   Day
	State HabitDayState
}

// DayStates returns every day from from through through with its state, in
// order (a month view, a heat map). checkins may hold other habits' rows.
func DayStates(habit Habit, checkins []HabitCheckin, from, through, today Day) []HabitDayEntry {
	if from > through {
		return nil
	}
	log := newHabitLog(habit, checkins)
	out := make([]HabitDayEntry, 0, int(through-from)+1)
	for d := from; d <= through; d++ {
		c, ok := log.byDay[d]
		checkin := None[HabitCheckin]()
		if ok {
			checkin = Some(c)
		}
		out = append(out, HabitDayEntry{Day: d, State: DayState(habit, d, checkin, today)})
	}
	return out
}

// habitLog is the check-ins of one habit, live ones only, by day. Swift's
// HabitLog.
type habitLog struct {
	byDay map[Day]HabitCheckin
}

func newHabitLog(habit Habit, checkins []HabitCheckin) habitLog {
	log := habitLog{byDay: map[Day]HabitCheckin{}}
	for _, c := range checkins {
		if c.HabitID != habit.ID || c.DeletedAt.OK {
			continue
		}
		// Ids are per day, so at most one; keep the latest edit if not.
		if old, ok := log.byDay[c.Day]; ok && old.UpdatedAt > c.UpdatedAt {
			continue
		}
		log.byDay[c.Day] = c
	}
	return log
}

func (l habitLog) isDone(d Day) bool {
	c, ok := l.byDay[d]
	return ok && c.Status == CheckinDone
}

// doneDays returns the done days, sorted.
func (l habitLog) doneDays() []Day {
	var out []Day
	for _, c := range l.byDay {
		if c.Status == CheckinDone {
			out = append(out, c.Day)
		}
	}
	slices.Sort(out)
	return out
}

func (l habitLog) doneCount(from, through Day) int {
	n := 0
	for d := from; d <= through; d++ {
		if l.isDone(d) {
			n++
		}
	}
	return n
}

// MARK: - Streaks and totals

// StreakUnit is what a streak counts.
type StreakUnit int

const (
	StreakDays StreakUnit = iota
	// StreakWeeks is for HabitTimesPerWeek: whole weeks that reached the
	// count.
	StreakWeeks
)

// String returns the Swift case name, for debugging.
func (u StreakUnit) String() string {
	if u == StreakWeeks {
		return "weeks"
	}
	return "days"
}

// HabitStreak is the current and the longest streak. Comparable with `==`.
type HabitStreak struct {
	Current int
	Longest int
	Unit    StreakUnit
}

// Streak returns the current and the longest streak (连续打卡) as of today.
//
// By day (every day, or set weekdays): a streak is a run of done days in
// which no due day was left undone. Days off don't break it (and count when
// checked in anyway); today doesn't break it until it's over; an abandoned
// day breaks it like a missed one. The current streak is the run that
// reaches today (or yesterday's, while today is still open).
//
// By week (HabitTimesPerWeek n): weeks from Monday, a week kept when it has
// n done days (the habit's first week only needs as many as it had days
// left). The current week doesn't break it until it's over.
func Streak(habit Habit, checkins []HabitCheckin, today Day) HabitStreak {
	log := newHabitLog(habit, checkins)
	// The earliest of the start and the first done day up to today.
	first := habit.StartDate
	if done := log.doneDays(); len(done) > 0 && done[0] <= today {
		first = min(first, done[0])
	}
	if first > today {
		unit := StreakDays
		if habit.Frequency.isWeekly() {
			unit = StreakWeeks
		}
		return HabitStreak{Unit: unit}
	}

	if habit.Frequency.Kind == HabitTimesPerWeek {
		n := habit.Frequency.Times
		run, longest := 0, 0
		week := first.StartOfWeek()
		thisWeek := today.StartOfWeek()
		for week <= thisWeek {
			count := log.doneCount(week, min(week+6, today))
			needed := min(n, int(week+6-habit.StartDate)+1)
			if count >= max(needed, 1) {
				run++
			} else if week < thisWeek && needed > 0 {
				run = 0
			}
			longest = max(longest, run)
			week += 7
		}
		return HabitStreak{Current: run, Longest: longest, Unit: StreakWeeks}
	}

	run, longest := 0, 0
	for d := first; d <= today; d++ {
		if log.isDone(d) {
			run++
		} else if IsDue(habit, d) && d < today {
			run = 0
		}
		longest = max(longest, run)
	}
	return HabitStreak{Current: run, Longest: longest, Unit: StreakDays}
}

func (f HabitFrequency) isWeekly() bool { return f.Kind == HabitTimesPerWeek }

// TotalCheckins returns how many days were checked in as done, ever.
func TotalCheckins(habit Habit, checkins []HabitCheckin) int {
	return len(newHabitLog(habit, checkins).doneDays())
}

// MonthCompletionRate returns the share of the month's due days that were
// done (0…1), counting from the habit's start through today; None when no
// day of the month counts yet. Check-ins on days off don't raise it. For
// HabitTimesPerWeek n each week (or the part of it in the month) asks for
// up to n days.
func MonthCompletionRate(habit Habit, checkins []HabitCheckin, year, month int, today Day) Opt[float64] {
	first := NewDay(year, month, 1)
	return HabitCompletionRate(habit, checkins, first, first.EndOfMonth(), today)
}

// HabitCompletionRate returns the same share over any stretch from…through
// (the review page's week or month): due days from the habit's start
// through today that were done; None when no day counts yet.
// HabitTimesPerWeek n asks for up to n days of each week, capped by the
// days of that week inside the stretch.
func HabitCompletionRate(habit Habit, checkins []HabitCheckin, from, through, today Day) Opt[float64] {
	done, wanted := HabitCompletion(habit, checkins, from, through, today)
	if wanted == 0 {
		return None[float64]()
	}
	return Some(float64(done) / float64(wanted))
}

// HabitCompletion returns the counts behind HabitCompletionRate: done and
// wanted days.
func HabitCompletion(habit Habit, checkins []HabitCheckin, from, through, today Day) (done, wanted int) {
	start := max(from, habit.StartDate)
	end := min(through, today)
	if start > end {
		return 0, 0
	}
	log := newHabitLog(habit, checkins)

	if habit.Frequency.Kind == HabitTimesPerWeek {
		n := habit.Frequency.Times
		for week := start.StartOfWeek(); week <= end; week += 7 {
			a, b := max(week, start), min(week+6, end)
			target := min(n, int(b-a)+1)
			wanted += target
			done += min(target, log.doneCount(a, b))
		}
	} else {
		for d := start; d <= end; d++ {
			if IsDue(habit, d) {
				wanted++
				if log.isDone(d) {
					done++
				}
			}
		}
	}
	return done, wanted
}

// MARK: - Today

// HabitGroup is the habits of one section on the check-in page.
type HabitGroup struct {
	Section HabitSection
	Habits  []Habit
}

// TodayHabits returns the habits to check in on today, by section (上午,
// 下午, 晚上, 任意; empty sections left out), each in SortOrder. Left out:
// deleted, archived, not started, not due today, and HabitTimesPerWeek
// habits whose week is already complete (unless today was one of its
// days).
func TodayHabits(habits []Habit, checkins []HabitCheckin, today Day) []HabitGroup {
	var shown []Habit
	for _, h := range habits {
		if h.DeletedAt.OK || h.ArchivedAt.OK || !IsDue(h, today) {
			continue
		}
		if h.Frequency.Kind == HabitTimesPerWeek {
			log := newHabitLog(h, checkins)
			if _, ok := log.byDay[today]; !ok && log.doneCount(today.StartOfWeek(), today-1) >= h.Frequency.Times {
				continue
			}
		}
		shown = append(shown, h)
	}
	var out []HabitGroup
	for _, s := range HabitSectionDisplayOrder() {
		var hs []Habit
		for _, h := range shown {
			if h.Section == s {
				hs = append(hs, h)
			}
		}
		if len(hs) == 0 {
			continue
		}
		slices.SortStableFunc(hs, func(a, b Habit) int {
			if a.SortOrder != b.SortOrder {
				return cmp.Compare(a.SortOrder, b.SortOrder)
			}
			return strings.Compare(a.ID, b.ID)
		})
		out = append(out, HabitGroup{Section: s, Habits: hs})
	}
	return out
}

// DayCompletion returns how many of the habits due on day were done that
// day, out of how many were due (deleted and archived habits left out):
// the rings of the week strip.
func DayCompletion(habits []Habit, checkins []HabitCheckin, day Day) (done, due int) {
	for _, h := range habits {
		if h.DeletedAt.OK || h.ArchivedAt.OK || !IsDue(h, day) {
			continue
		}
		due++
		if newHabitLog(h, checkins).isDone(day) {
			done++
		}
	}
	return done, due
}

// MARK: - Helpers

// swiftSplit is Swift's `split(separator:maxSplits:)` with its default of
// omitting empty pieces (which don't count towards maxSplits); maxSplits < 0
// is no limit.
func swiftSplit(s string, sep byte, maxSplits int) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] != sep {
			continue
		}
		appended := false
		if i > start {
			out = append(out, s[start:i])
			appended = true
		}
		start = i + 1
		if appended && maxSplits >= 0 && len(out) == maxSplits {
			break
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// trimSwiftWhitespaces is Swift's `trimmingCharacters(in: .whitespaces)`:
// spaces (Unicode Zs), tabs and U+200B ZERO WIDTH SPACE (Foundation's set
// still has it), not line breaks.
func trimSwiftWhitespaces(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r == '\t' || r == 0x200B || unicode.Is(unicode.Zs, r) })
}
