// The records of the efficiency module (效率模块, schema 8), ported from the
// model sections of apple/OpenTodoKit/Sources/OpenTodoDomain/Efficiency/:
// Habits.swift (Habit, HabitCheckin and their enums, HabitFrequency's rule
// text), Focus.swift (FocusSession, FocusKind), Countdowns.swift (Countdown
// and its enums), and UUIDv5.swift, which the check-in and focus session ids
// are worked out with.
//
// Declarations, constructors and enum raw values only, so the data layer
// can store and sync them. The logic in those files (checking in, streaks,
// the focus timer, countdown dates…) is ported separately; when it is, the
// declarations here can move into habits.go, focus.go and countdowns.go.
// Swift's Codable conformance isn't ported: nothing stores these as JSON.
//
// The conventions are models.go's: New… constructors set Swift's non-zero
// defaults (Dirty = true, Goal and Step 1, dates 2000-01-01), epoch
// milliseconds are int64, optionals are Opt. HabitCheckin and FocusSession
// compare with `==`; Habit and Countdown have slices and compare with
// Equal.

package domain

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// MARK: - Habits (Habits.swift)

// HabitCheckinNamespace is the namespace of HabitCheckin ids (UUID v5 of
// `<habitId>/<YYYY-MM-DD>`).
const HabitCheckinNamespace = "c5327d1b-9b1b-4a39-b591-86d48cf93de5"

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
// can't read is every day (ParseHabitFrequency).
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
		if n, err := strconv.Atoi(t); err == nil {
			if n >= 7 {
				return HabitDaily()
			}
			return HabitTimes(max(n, 1))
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
// shows them in).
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
	ID    string
	Name  string
	Emoji Opt[string]
	// Color is ARGB, as TaskList.Color.
	Color    Opt[int64]
	GoalKind HabitGoalKind
	// Goal is the amount a day needs for a HabitGoalCount goal (8); 1 for
	// HabitGoalOnce.
	Goal float64
	// Step is what one tap adds for a HabitGoalCount goal.
	Step float64
	// Unit is the unit of Goal (杯, 公里); empty for HabitGoalOnce.
	Unit      string
	Frequency HabitFrequency
	// Reminders are minutes after midnight, on each day the habit is due.
	Reminders []int
	// StartDate is the first day it counts from: earlier days are neither
	// due nor missed.
	StartDate Day
	Section   HabitSection
	// ArchivedAt is when it was archived (归档), epoch milliseconds: it
	// leaves the check-in page but keeps its history. None while active.
	ArchivedAt Opt[int64]
	SortOrder  float64

	CreatedAt     int64
	UpdatedAt     int64
	DeletedAt     Opt[int64]
	ServerVersion int64
	Dirty         bool
}

// NewHabit returns a habit with Swift's defaults: Goal and Step 1, every
// day, StartDate 2000-01-01, Dirty true; the rest zero.
func NewHabit(id string) Habit {
	return Habit{ID: id, Goal: 1, Step: 1, StartDate: NewDay(2000, 1, 1), Dirty: true}
}

// Equal reports whether h and o have the same fields. A nil and an empty
// Reminders are the same.
func (h Habit) Equal(o Habit) bool {
	return slices.Equal(h.Reminders, o.Reminders) && h.Frequency.Equal(o.Frequency) && h.fields() == o.fields()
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

// HabitCheckin is one day of one habit (打卡记录). `habit_checkins`.
// Comparable with `==`.
type HabitCheckin struct {
	// ID is HabitCheckinID(HabitID, Day).
	ID      string
	HabitID string
	Day     Day
	// Value is the amount recorded that day (1 for a single check-in).
	Value  float64
	Status CheckinStatus

	CreatedAt     int64
	UpdatedAt     int64
	DeletedAt     Opt[int64]
	ServerVersion int64
	Dirty         bool
}

// NewHabitCheckin returns habitID's check-in on day with Swift's defaults:
// the id worked out from the two (HabitCheckinID), Dirty true, the rest
// zero. Set ID afterwards for another id.
func NewHabitCheckin(habitID string, day Day) HabitCheckin {
	return HabitCheckin{ID: HabitCheckinID(habitID, day), HabitID: habitID, Day: day, Dirty: true}
}

// HabitCheckinID is the id of habitID's check-in on day: UUID v5 of
// `<habitId>/<YYYY-MM-DD>` in HabitCheckinNamespace, so two devices
// checking in the same day offline make one row. Swift's
// `HabitCheckin.id(habitId:day:)`.
func HabitCheckinID(habitID string, day Day) string {
	return UUIDv5(HabitCheckinNamespace, habitID+"/"+day.Key())
}

// MARK: - Focus (Focus.swift)

// FocusSessionNamespace is the namespace of FocusSession ids (UUID v5 of
// the start in milliseconds).
const FocusSessionNamespace = "ea7df1ed-2a57-4a2e-82ef-89138b88d69e"

// FocusKind is how a focus session counts. Stored and synced as the number.
type FocusKind int

const (
	// FocusPomodoro counts down a set length (番茄).
	FocusPomodoro FocusKind = 0
	// FocusStopwatch counts up until stopped (正计时).
	FocusStopwatch FocusKind = 1
)

// AllFocusKinds returns both, in order.
func AllFocusKinds() []FocusKind { return []FocusKind{FocusPomodoro, FocusStopwatch} }

// FocusKindOf returns the kind with this number; unknown numbers read as
// FocusPomodoro.
func FocusKindOf(raw int) FocusKind {
	k := FocusKind(raw)
	if k != FocusPomodoro && k != FocusStopwatch {
		return FocusPomodoro
	}
	return k
}

// String returns the Swift case name, for debugging.
func (k FocusKind) String() string {
	switch k {
	case FocusPomodoro:
		return "pomodoro"
	case FocusStopwatch:
		return "stopwatch"
	}
	return fmt.Sprintf("FocusKind(%d)", int(k))
}

// FocusSession is one stretch of focus, as recorded when it ends.
// `focus_sessions`. Comparable with `==`.
type FocusSession struct {
	// ID is FocusSessionID(StartedAt).
	ID string
	// StartedAt and EndedAt are epoch milliseconds.
	StartedAt int64
	EndedAt   int64
	// Duration is seconds of actual focus: EndedAt - StartedAt without the
	// pauses.
	Duration int
	Kind     FocusKind
	// Completed is, for a pomodoro, whether it ran its length (or was
	// finished on purpose) rather than being abandoned. Only those count
	// as 番茄. Always true for a stopwatch.
	Completed bool
	// TaskID is the task focused on, if any.
	TaskID Opt[string]
	// HabitID is the habit focused on, if any.
	HabitID Opt[string]
	Note    string

	CreatedAt     int64
	UpdatedAt     int64
	DeletedAt     Opt[int64]
	ServerVersion int64
	Dirty         bool
}

// NewFocusSession returns a session starting at startedAt with Swift's
// defaults: the id worked out from the start (FocusSessionID), a completed
// pomodoro, Dirty true, the rest zero. Set ID afterwards for another id.
func NewFocusSession(startedAt int64) FocusSession {
	return FocusSession{ID: FocusSessionID(startedAt), StartedAt: startedAt, Completed: true, Dirty: true}
}

// FocusSessionID is UUID v5 of the start (milliseconds) in
// FocusSessionNamespace: one timer run is one record, however often its end
// is saved. Swift's `FocusSession.id(startedAt:)`.
func FocusSessionID(startedAt int64) string {
	return UUIDv5(FocusSessionNamespace, strconv.FormatInt(startedAt, 10))
}

// MARK: - Countdowns (Countdowns.swift)

// CountdownKind is what kind of day it is; it decides how the card counts.
// Stored and synced as the number.
type CountdownKind int

const (
	// CountdownDays (倒数日) counts down to the date (and the days since,
	// once it's past). Swift's `.countdown`.
	CountdownDays CountdownKind = 0
	// CountdownAnniversary (纪念日) counts up from the date, once it has
	// come.
	CountdownAnniversary CountdownKind = 1
	// CountdownBirthday (生日) counts down to the next one, with the age it
	// brings.
	CountdownBirthday CountdownKind = 2
	// CountdownHoliday (节日) counts down to the next one.
	CountdownHoliday CountdownKind = 3
)

// AllCountdownKinds returns every kind, in order.
func AllCountdownKinds() []CountdownKind {
	return []CountdownKind{CountdownDays, CountdownAnniversary, CountdownBirthday, CountdownHoliday}
}

// CountdownKindOf returns the kind with this number; unknown numbers read as
// CountdownDays.
func CountdownKindOf(raw int) CountdownKind {
	k := CountdownKind(raw)
	if k < CountdownDays || k > CountdownHoliday {
		return CountdownDays
	}
	return k
}

// String returns the Swift case name, for debugging.
func (k CountdownKind) String() string {
	switch k {
	case CountdownDays:
		return "countdown"
	case CountdownAnniversary:
		return "anniversary"
	case CountdownBirthday:
		return "birthday"
	case CountdownHoliday:
		return "holiday"
	}
	return fmt.Sprintf("CountdownKind(%d)", int(k))
}

// CountdownRepeat is how a countdown repeats. Stored and synced as the
// number.
type CountdownRepeat int

const (
	CountdownRepeatNone    CountdownRepeat = 0
	CountdownRepeatYearly  CountdownRepeat = 1
	CountdownRepeatMonthly CountdownRepeat = 2
)

// AllCountdownRepeats returns every value, in order.
func AllCountdownRepeats() []CountdownRepeat {
	return []CountdownRepeat{CountdownRepeatNone, CountdownRepeatYearly, CountdownRepeatMonthly}
}

// CountdownRepeatOf returns the value with this number; unknown numbers read
// as CountdownRepeatNone.
func CountdownRepeatOf(raw int) CountdownRepeat {
	r := CountdownRepeat(raw)
	if r < CountdownRepeatNone || r > CountdownRepeatMonthly {
		return CountdownRepeatNone
	}
	return r
}

// String returns the Swift case name, for debugging.
func (r CountdownRepeat) String() string {
	switch r {
	case CountdownRepeatNone:
		return "none"
	case CountdownRepeatYearly:
		return "yearly"
	case CountdownRepeatMonthly:
		return "monthly"
	}
	return fmt.Sprintf("CountdownRepeat(%d)", int(r))
}

// Countdown is a countdown or anniversary (倒数日 / 纪念日 / 生日 / 节日).
// `countdowns`.
//
// Not comparable with `==` (Reminders is a slice): use Equal.
type Countdown struct {
	ID    string
	Title string
	Kind  CountdownKind
	// Date is the event's date (Gregorian, even for a lunar one).
	Date Day
	// Lunar: repeats by the lunar calendar (农历).
	Lunar   bool
	Repeats CountdownRepeat
	Emoji   Opt[string]
	// Color is ARGB, as TaskList.Color.
	Color Opt[int64]
	// ShowInToday: shown in the 今天 smart list on its day.
	ShowInToday bool
	// Reminders are minutes from the midnight that starts the day (the next
	// occurrence), like an all-day task's: -1440 + 540 is the day before at
	// 9:00.
	Reminders []int
	// PinnedAt is when it was pinned (置顶), epoch milliseconds; None if it
	// isn't.
	PinnedAt  Opt[int64]
	SortOrder float64

	CreatedAt     int64
	UpdatedAt     int64
	DeletedAt     Opt[int64]
	ServerVersion int64
	Dirty         bool
}

// NewCountdown returns a countdown with Swift's defaults: Date 2000-01-01,
// Dirty true, the rest zero.
func NewCountdown(id string) Countdown {
	return Countdown{ID: id, Date: NewDay(2000, 1, 1), Dirty: true}
}

// Equal reports whether c and o have the same fields. A nil and an empty
// Reminders are the same.
func (c Countdown) Equal(o Countdown) bool {
	return slices.Equal(c.Reminders, o.Reminders) && c.fields() == o.fields()
}

// countdownFields is Countdown without its slice, so the rest compares with
// `==`.
type countdownFields struct {
	ID, Title            string
	Kind                 CountdownKind
	Date                 Day
	Lunar                bool
	Repeats              CountdownRepeat
	Emoji                Opt[string]
	Color                Opt[int64]
	ShowInToday          bool
	PinnedAt             Opt[int64]
	SortOrder            float64
	CreatedAt, UpdatedAt int64
	DeletedAt            Opt[int64]
	ServerVersion        int64
	Dirty                bool
}

func (c Countdown) fields() countdownFields {
	return countdownFields{
		c.ID, c.Title, c.Kind, c.Date, c.Lunar, c.Repeats, c.Emoji, c.Color, c.ShowInToday, c.PinnedAt,
		c.SortOrder, c.CreatedAt, c.UpdatedAt, c.DeletedAt, c.ServerVersion, c.Dirty,
	}
}

// MARK: - UUID v5 (UUIDv5.swift)

// UUIDv5 returns the version 5 UUID (RFC 9562: SHA-1 of the namespace and
// the name's UTF-8 bytes) of name in namespace, lowercase with dashes, like
// Dart's `Uuid().v5`. For records whose id is worked out from what they
// are, so two devices that make "the same thing" offline make the same id.
// It panics if namespace isn't a UUID (a programming error, as Swift's
// preconditionFailure).
func UUIDv5(namespace, name string) string {
	ns, ok := parseUUID(namespace)
	if !ok {
		panic("not a UUID: " + namespace)
	}
	h := sha1.New()
	h.Write(ns[:])
	h.Write([]byte(name))
	sum := h.Sum(nil)[:16]
	sum[6] = sum[6]&0x0F | 0x50
	sum[8] = sum[8]&0x3F | 0x80
	return formatUUID([16]byte(sum))
}

// formatUUID writes 16 bytes as a lowercase UUID with dashes.
func formatUUID(b [16]byte) string {
	s := hex.EncodeToString(b[:])
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
}

// parseUUID reads `xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx` (either case), as
// Foundation's `UUID(uuidString:)`.
func parseUUID(s string) (b [16]byte, ok bool) {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return b, false
	}
	digits := s[0:8] + s[9:13] + s[14:18] + s[19:23] + s[24:36]
	if _, err := hex.Decode(b[:], []byte(digits)); err != nil {
		return b, false
	}
	return b, true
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
// spaces (Unicode Zs) and tabs, not line breaks.
func trimSwiftWhitespaces(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r == '\t' || unicode.Is(unicode.Zs, r) })
}
