// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/HabitsTests.swift,
// case for case, its UUID v5 suite included (it tests uuid_v5.go).
// Habits (效率模块). New in the Swift version, no Dart counterpart.
// 2026-11-16 is a Monday.

package domain

import (
	"encoding/hex"
	"encoding/json"
	"slices"
	"testing"
)

// makeHabit is Swift's `Habit(id:…)`: NewHabit, then set changes the
// fields the test names.
func makeHabit(id string, set func(*Habit)) Habit {
	h := NewHabit(id)
	if set != nil {
		set(&h)
	}
	return h
}

// makeCheckin is Swift's `HabitCheckin(habitId:day:…)`.
func makeCheckin(habitID string, day Day, set func(*HabitCheckin)) HabitCheckin {
	c := NewHabitCheckin(habitID, day)
	if set != nil {
		set(&c)
	}
	return c
}

// habitDone is the Swift tests' `done(h, days...)`: a done check-in of 1 on
// each day.
func habitDone(h Habit, days ...Day) []HabitCheckin {
	out := make([]HabitCheckin, len(days))
	for i, d := range days {
		out[i] = makeCheckin(h.ID, d, func(c *HabitCheckin) { c.Value, c.Status = 1, CheckinDone })
	}
	return out
}

func noCheckin() Opt[HabitCheckin] { return None[HabitCheckin]() }

func dayRange(from, through Day) []Day {
	var out []Day
	for d := from; d <= through; d++ {
		out = append(out, d)
	}
	return out
}

// MARK: - UUID v5

// UUIDv5Tests.matchesTheStandardVectors
func TestUUIDv5MatchesTheStandardVectors(t *testing.T) {
	// RFC 9562 / Python's uuid.uuid5(NAMESPACE_DNS, "python.org").
	expectEqual(t, UUIDv5("6ba7b810-9dad-11d1-80b4-00c04fd430c8", "python.org"), "886313e1-3b8a-5372-9b90-0c9aee199e5d")
	// Non-ASCII names hash their UTF-8 bytes, as Dart's uuid package does.
	expectEqual(t, UUIDv5("b3e0b216-dc4f-4498-98bb-c1e895f8613a", "任务/2026-11-15"), "184269d4-d65e-5290-a6ff-eef39ee7feb2")
}

// UUIDv5Tests.sha1
func TestUUIDv5SHA1(t *testing.T) {
	sum := func(b []byte) string { d := sha1Digest(b); return hex.EncodeToString(d[:]) }
	expectEqual(t, sum(nil), "da39a3ee5e6b4b0d3255bfef95601890afd80709")
	// Several blocks.
	a := make([]byte, 1000)
	for i := range a {
		a[i] = 0x61
	}
	expectEqual(t, sum(a), "291e9a6c66994949b57ba5e650361e98fc36b1ba")
}

// MARK: - Habit model

// HabitModelTests.frequencyRules
func TestHabitModelFrequencyRules(t *testing.T) {
	expectEqual(t, HabitDaily().Rule(), "FREQ=DAILY")
	expectEqual(t, HabitWeekdays(5, 1, 3, 3, 9).Rule(), "FREQ=WEEKLY;BYDAY=MO,WE,FR")
	expectEqual(t, HabitTimes(3).Rule(), "FREQ=WEEKLY;TIMES=3")
	for _, f := range []HabitFrequency{HabitDaily(), HabitWeekdays(6, 7), HabitTimes(2)} {
		expectTrue(t, ParseHabitFrequency(f.Rule()).Equal(f), f.Rule()+" reads back")
	}
	expectTrue(t, ParseHabitFrequency("freq=weekly; byday=tu,th").Equal(HabitFrequency{Kind: HabitOnWeekdays, Days: []int{2, 4}}),
		"lower case and spaces")
}

// HabitModelTests.oddFrequenciesFallBack
func TestHabitModelOddFrequenciesFallBack(t *testing.T) {
	daily := HabitDaily()
	for _, rule := range []string{"", "FREQ=MONTHLY", "FREQ=WEEKLY;BYDAY=XX", "FREQ=WEEKLY", "FREQ=WEEKLY;TIMES=9"} {
		expectTrue(t, ParseHabitFrequency(rule).Equal(daily), rule+" is daily")
	}
	expectTrue(t, ParseHabitFrequency("FREQ=WEEKLY;TIMES=0").Equal(HabitTimes(1)), "TIMES=0 is once a week")
	expectTrue(t, HabitWeekdays(1, 2, 3, 4, 5, 6, 7).Equal(daily), "all seven days are daily")
	expectTrue(t, HabitWeekdays().Equal(daily), "no day is daily")
}

// HabitModelTests.jsonUsesSimpleTypes
func TestHabitModelJSONUsesSimpleTypes(t *testing.T) {
	h := makeHabit("h", func(h *Habit) {
		h.Name, h.Emoji, h.GoalKind, h.Goal, h.Unit = "喝水", Some("💧"), HabitGoalCount, 8, "杯"
		h.Frequency, h.Reminders, h.StartDate = HabitWeekdays(1, 2, 3, 4, 5), []int{540, 900}, NewDay(2026, 11, 1)
		h.Section = HabitMorning
	})
	data, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		t.Fatal(err)
	}
	expectEqual(t, obj["frequency"], any("FREQ=WEEKLY;BYDAY=MO,TU,WE,TH,FR"))
	expectEqual(t, obj["startDate"], any("2026-11-01"))
	expectEqual(t, obj["goalKind"], any(1.0))
	expectEqual(t, obj["section"], any(1.0))
	var back Habit
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	expectTrue(t, back.Equal(h), "the habit reads back")
}

// HabitModelTests.unknownNumbersReadAsDefaults
func TestHabitModelUnknownNumbersReadAsDefaults(t *testing.T) {
	var b struct {
		G HabitGoalKind `json:"g"`
		S HabitSection  `json:"s"`
		C CheckinStatus `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"g":7,"s":9,"c":5}`), &b); err != nil {
		t.Fatal(err)
	}
	expectTrue(t, b.G == HabitGoalOnce && b.S == HabitAnytime && b.C == CheckinPartial, "the defaults")
}

// HabitModelTests.checkinIdComesFromHabitAndDay
func TestHabitModelCheckinIDComesFromHabitAndDay(t *testing.T) {
	a := NewHabitCheckin("h1", NewDay(2026, 11, 15))
	expectEqual(t, a.ID, "5de93b98-aaee-566e-85ce-8e8a4f8b1e8a")
	expectEqual(t, a.ID, makeCheckin("h1", MustParseDay("2026-11-15"), func(c *HabitCheckin) { c.Value = 3 }).ID)
	expectTrue(t, a.ID != NewHabitCheckin("h1", NewDay(2026, 11, 16)).ID, "another day, another id")
	expectTrue(t, a.ID != NewHabitCheckin("h2", NewDay(2026, 11, 15)).ID, "another habit, another id")
}

// HabitModelTests.sectionsShowMorningFirstAnytimeLast
func TestHabitModelSectionsShowMorningFirstAnytimeLast(t *testing.T) {
	expectTrue(t, slices.Equal(HabitSectionDisplayOrder(), []HabitSection{HabitMorning, HabitAfternoon, HabitEvening, HabitAnytime}),
		"morning, afternoon, evening, anytime")
}

// MARK: - Checking in

var checkInDay = NewDay(2026, 11, 15)

// CheckInTests.onceIsDoneAtOnce
func TestCheckInOnceIsDoneAtOnce(t *testing.T) {
	h := NewHabit("h")
	c := CheckIn(h, checkInDay, noCheckin(), None[float64](), 100)
	expectTrue(t, c.Status == CheckinDone && c.Value == 1, "done, 1")
	expectEqual(t, c.ID, HabitCheckinID("h", checkInDay))
	expectTrue(t, c.CreatedAt == 100 && c.UpdatedAt == 100 && c.Dirty, "stamped and dirty")
	// Again: still once.
	expectEqual(t, CheckIn(h, checkInDay, Some(c), None[float64](), 200).Value, 1.0)
}

// CheckInTests.countAddsUpToTheGoal
func TestCheckInCountAddsUpToTheGoal(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.GoalKind, h.Goal, h.Step, h.Unit = HabitGoalCount, 3, 1, "杯" })
	c := CheckIn(h, checkInDay, noCheckin(), None[float64](), 1)
	expectTrue(t, c.Status == CheckinPartial && c.Value == 1, "1 of 3")
	c = CheckIn(h, checkInDay, Some(c), None[float64](), 2)
	expectTrue(t, c.Status == CheckinPartial && c.Value == 2, "2 of 3")
	c = CheckIn(h, checkInDay, Some(c), None[float64](), 3)
	expectTrue(t, c.Status == CheckinDone && c.Value == 3, "3 of 3: done")
	expectTrue(t, c.CreatedAt == 1 && c.UpdatedAt == 3, "created at the first, updated at the last")
	c = CheckIn(h, checkInDay, Some(c), Some(2.5), 4)
	expectTrue(t, c.Status == CheckinDone && c.Value == 5.5, "past the goal: still done")
}

// CheckInTests.setValueCanTakeItBack
func TestCheckInSetValueCanTakeItBack(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.GoalKind, h.Goal = HabitGoalCount, 2 })
	c := SetCheckinValue(h, checkInDay, Some(CheckIn(h, checkInDay, noCheckin(), Some(2.0), 1)), 1, 2)
	expectTrue(t, c.Status == CheckinPartial && c.Value == 1, "back to partial")
	expectEqual(t, SetCheckinValue(h, checkInDay, Some(c), -4, 3).Value, 0.0)
}

// CheckInTests.abandonKeepsTheAmount
func TestCheckInAbandonKeepsTheAmount(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.GoalKind, h.Goal = HabitGoalCount, 8 })
	c := AbandonDay(h, checkInDay, Some(CheckIn(h, checkInDay, noCheckin(), None[float64](), 1)), 2)
	expectTrue(t, c.Status == CheckinAbandoned && c.Value == 1, "given up, the amount kept")
	// Checking in afterwards takes it back.
	expectEqual(t, CheckIn(h, checkInDay, Some(c), Some(7.0), 3).Status, CheckinDone)
}

// CheckInTests.aTombstoneComesBackUnderTheSameId
func TestCheckInATombstoneComesBackUnderTheSameID(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.GoalKind, h.Goal = HabitGoalCount, 8 })
	old := makeCheckin("h", checkInDay, func(c *HabitCheckin) {
		c.Value, c.Status, c.CreatedAt, c.UpdatedAt, c.DeletedAt = 5, CheckinPartial, 1, 2, Some[int64](2)
		c.ServerVersion, c.Dirty = 7, false
	})
	old.ID = HabitCheckinID("h", checkInDay)
	c := CheckIn(h, checkInDay, Some(old), None[float64](), 10)
	expectEqual(t, c.ID, old.ID)
	expectTrue(t, !c.DeletedAt.OK && c.Value == 1 && c.ServerVersion == 7 && c.Dirty, "brought back afresh")
}

// MARK: - Habit days

var habitToday = NewDay(2026, 11, 18) // Wednesday

// HabitDayTests.dueFromTheStartOnItsWeekdays
func TestHabitDayDueFromTheStartOnItsWeekdays(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.Frequency, h.StartDate = HabitWeekdays(1, 3, 5), NewDay(2026, 11, 17) })
	expectTrue(t, !IsDue(h, NewDay(2026, 11, 16)), "Monday, before the start")
	expectTrue(t, !IsDue(h, NewDay(2026, 11, 17)), "Tuesday")
	expectTrue(t, IsDue(h, NewDay(2026, 11, 18)), "Wednesday")
	expectTrue(t, IsDue(h, NewDay(2026, 11, 20)), "Friday")
	expectTrue(t, !IsDue(h, NewDay(2026, 11, 22)), "Sunday")
	w := makeHabit("w", func(h *Habit) { h.Frequency, h.StartDate = HabitTimes(3), NewDay(2026, 11, 1) })
	for _, d := range dayRange(NewDay(2026, 11, 16), NewDay(2026, 11, 22)) {
		expectTrue(t, IsDue(w, d), "every day of a weekly count: "+d.Key())
	}
}

// HabitDayTests.states
func TestHabitDayStates(t *testing.T) {
	h := makeHabit("h", func(h *Habit) {
		h.GoalKind, h.Goal, h.Frequency, h.StartDate = HabitGoalCount, 4, HabitWeekdays(1, 2, 3, 4, 5), NewDay(2026, 11, 10)
	})
	s := func(d Day, c ...HabitCheckin) HabitDayState {
		checkin := noCheckin()
		if len(c) > 0 {
			checkin = Some(c[0])
		}
		return DayState(h, d, checkin, habitToday)
	}
	state := func(k HabitDayStateKind) HabitDayState { return HabitDayState{Kind: k} }
	expectEqual(t, s(NewDay(2026, 11, 9)), state(HabitDayBeforeStart))
	expectEqual(t, s(NewDay(2026, 11, 15)), state(HabitDayNotDue)) // Sunday
	expectEqual(t, s(NewDay(2026, 11, 16)), state(HabitDayMissed))
	expectEqual(t, s(habitToday), state(HabitDayPending))
	expectEqual(t, s(NewDay(2026, 11, 19)), state(HabitDayFuture))
	d16 := NewDay(2026, 11, 16)
	expectEqual(t, s(d16, makeCheckin("h", d16, func(c *HabitCheckin) { c.Value = 1 })),
		HabitDayState{Kind: HabitDayPartial, Fraction: 0.25})
	expectEqual(t, s(d16, makeCheckin("h", d16, func(c *HabitCheckin) { c.Value = 0 })), state(HabitDayMissed))
	expectEqual(t, s(d16, makeCheckin("h", d16, func(c *HabitCheckin) { c.Status = CheckinAbandoned })), state(HabitDayAbandoned))
	// A record wins over the schedule: done on a Sunday, or before the start.
	d15, d2 := NewDay(2026, 11, 15), NewDay(2026, 11, 2)
	expectEqual(t, s(d15, makeCheckin("h", d15, func(c *HabitCheckin) { c.Value, c.Status = 4, CheckinDone })), state(HabitDayDone))
	expectEqual(t, s(d2, makeCheckin("h", d2, func(c *HabitCheckin) { c.Value, c.Status = 4, CheckinDone })), state(HabitDayDone))
	// Deleted rows don't count.
	expectEqual(t, s(d16, makeCheckin("h", d16, func(c *HabitCheckin) { c.Status, c.DeletedAt = CheckinDone, Some[int64](1) })),
		state(HabitDayMissed))
}

// HabitDayTests.aWeeklyCountHabitDoesNotMissSingleDays
func TestHabitDayAWeeklyCountHabitDoesNotMissSingleDays(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.Frequency, h.StartDate = HabitTimes(2), NewDay(2026, 11, 1) })
	expectEqual(t, DayState(h, NewDay(2026, 11, 16), noCheckin(), habitToday), HabitDayState{Kind: HabitDayNotDue})
	expectEqual(t, DayState(h, habitToday, noCheckin(), habitToday), HabitDayState{Kind: HabitDayPending})
}

// HabitDayTests.dayStatesAcrossTheEndOfTheMonth
func TestHabitDayDayStatesAcrossTheEndOfTheMonth(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2026, 1, 1) })
	checkins := append(habitDone(h, NewDay(2026, 1, 31), NewDay(2026, 2, 1)),
		makeCheckin("other", NewDay(2026, 1, 30), func(c *HabitCheckin) { c.Status = CheckinDone }))
	all := DayStates(h, checkins, NewDay(2026, 1, 30), NewDay(2026, 2, 2), NewDay(2026, 2, 2))
	var days []Day
	var states []HabitDayStateKind
	for _, e := range all {
		days = append(days, e.Day)
		states = append(states, e.State.Kind)
	}
	expectTrue(t, slices.Equal(days, []Day{NewDay(2026, 1, 30), NewDay(2026, 1, 31), NewDay(2026, 2, 1), NewDay(2026, 2, 2)}),
		"the four days")
	expectTrue(t, slices.Equal(states, []HabitDayStateKind{HabitDayMissed, HabitDayDone, HabitDayDone, HabitDayPending}),
		"missed, done, done, pending")
	expectEqual(t, len(DayStates(h, nil, NewDay(2026, 2, 2), NewDay(2026, 2, 1), habitToday)), 0)
}

// MARK: - Habit streaks

// HabitStreakTests.dailyTodayStillOpenDoesNotBreak
func TestHabitStreakDailyTodayStillOpenDoesNotBreak(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2026, 11, 1) })
	cs := habitDone(h, NewDay(2026, 11, 15), NewDay(2026, 11, 16), NewDay(2026, 11, 17))
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 18)), HabitStreak{Current: 3, Longest: 3, Unit: StreakDays})
	expectEqual(t, Streak(h, append(slices.Clone(cs), habitDone(h, NewDay(2026, 11, 18))...), NewDay(2026, 11, 18)).Current, 4)
	// Yesterday missed: back to 0 (today open).
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 19)), HabitStreak{Current: 0, Longest: 3, Unit: StreakDays})
}

// HabitStreakTests.missedAndAbandonedDaysBreak
func TestHabitStreakMissedAndAbandonedDaysBreak(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2026, 11, 1) })
	cs := append(habitDone(h, NewDay(2026, 11, 1), NewDay(2026, 11, 2), NewDay(2026, 11, 3), NewDay(2026, 11, 5), NewDay(2026, 11, 7)),
		makeCheckin("h", NewDay(2026, 11, 6), func(c *HabitCheckin) { c.Value, c.Status = 1, CheckinAbandoned }))
	s := Streak(h, cs, NewDay(2026, 11, 7))
	expectTrue(t, s.Current == 1 && s.Longest == 3, "current 1, longest 3")
}

// HabitStreakTests.partialDaysBreak
func TestHabitStreakPartialDaysBreak(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.GoalKind, h.Goal, h.StartDate = HabitGoalCount, 8, NewDay(2026, 11, 1) })
	cs := append(habitDone(h, NewDay(2026, 11, 1)), makeCheckin("h", NewDay(2026, 11, 2), func(c *HabitCheckin) { c.Value = 5 }))
	cs = append(cs, habitDone(h, NewDay(2026, 11, 3))...)
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 3)), HabitStreak{Current: 1, Longest: 1, Unit: StreakDays})
}

// HabitStreakTests.daysOffDoNotBreakAndCountWhenCheckedIn
func TestHabitStreakDaysOffDoNotBreakAndCountWhenCheckedIn(t *testing.T) {
	// Weekdays only; Friday 11-20 to Monday 11-23 across a weekend.
	h := makeHabit("h", func(h *Habit) { h.Frequency, h.StartDate = HabitWeekdays(1, 2, 3, 4, 5), NewDay(2026, 11, 1) })
	cs := habitDone(h, NewDay(2026, 11, 19), NewDay(2026, 11, 20), NewDay(2026, 11, 23))
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 23)).Current, 3)
	expectEqual(t, Streak(h, append(slices.Clone(cs), habitDone(h, NewDay(2026, 11, 22))...), NewDay(2026, 11, 23)).Current, 4)
	// On Sunday the streak is still alive.
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 22)).Current, 2)
}

// HabitStreakTests.acrossTheNewYearAndALeapDay
func TestHabitStreakAcrossTheNewYearAndALeapDay(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2027, 12, 1) })
	var cs []HabitCheckin
	for _, d := range dayRange(NewDay(2027, 12, 30), NewDay(2028, 1, 2)) {
		cs = append(cs, makeCheckin("h", d, func(c *HabitCheckin) { c.Status = CheckinDone }))
	}
	expectEqual(t, Streak(h, cs, NewDay(2028, 1, 2)).Current, 4)
	leap := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2028, 2, 1) })
	ls := habitDone(leap, NewDay(2028, 2, 28), NewDay(2028, 2, 29), NewDay(2028, 3, 1))
	expectEqual(t, Streak(leap, ls, NewDay(2028, 3, 1)).Current, 3)
	// Skipping the leap day breaks it.
	expectEqual(t, Streak(leap, habitDone(leap, NewDay(2028, 2, 28), NewDay(2028, 3, 1)), NewDay(2028, 3, 1)).Current, 1)
}

// HabitStreakTests.futureAndOtherHabitsCheckinsAreIgnored
func TestHabitStreakFutureAndOtherHabitsCheckinsAreIgnored(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2026, 11, 1) })
	cs := append(habitDone(h, NewDay(2026, 11, 17), NewDay(2026, 11, 19)),
		makeCheckin("x", NewDay(2026, 11, 16), func(c *HabitCheckin) { c.Status = CheckinDone }))
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 17)), HabitStreak{Current: 1, Longest: 1, Unit: StreakDays})
}

// HabitStreakTests.nothingYet
func TestHabitStreakNothingYet(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2026, 12, 1) })
	expectEqual(t, Streak(h, nil, NewDay(2026, 11, 18)), HabitStreak{Current: 0, Longest: 0, Unit: StreakDays})
	w := makeHabit("w", func(h *Habit) { h.Frequency, h.StartDate = HabitTimes(3), NewDay(2026, 12, 1) })
	expectEqual(t, Streak(w, nil, NewDay(2026, 11, 18)).Unit, StreakWeeks)
}

// HabitStreakTests.weeklyCountsWholeWeeksFromMonday
func TestHabitStreakWeeklyCountsWholeWeeksFromMonday(t *testing.T) {
	// Three times a week, from Monday 2026-11-02.
	h := makeHabit("h", func(h *Habit) { h.Frequency, h.StartDate = HabitTimes(3), NewDay(2026, 11, 2) })
	var cs []HabitCheckin
	cs = append(cs, habitDone(h, NewDay(2026, 11, 2), NewDay(2026, 11, 4), NewDay(2026, 11, 8))...)   // week 1: 3, ending on Sunday
	cs = append(cs, habitDone(h, NewDay(2026, 11, 9), NewDay(2026, 11, 10), NewDay(2026, 11, 11))...) // week 2: 3
	cs = append(cs, habitDone(h, NewDay(2026, 11, 16))...)                                            // this week: 1 so far
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 18)), HabitStreak{Current: 2, Longest: 2, Unit: StreakWeeks})
	more := append(slices.Clone(cs), habitDone(h, NewDay(2026, 11, 17), NewDay(2026, 11, 18))...)
	expectEqual(t, Streak(h, more, NewDay(2026, 11, 18)).Current, 3)
	// Next Monday the short week is over: broken.
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 23)), HabitStreak{Current: 0, Longest: 2, Unit: StreakWeeks})
}

// HabitStreakTests.weeklyFirstWeekNeedsOnlyTheDaysItHad
func TestHabitStreakWeeklyFirstWeekNeedsOnlyTheDaysItHad(t *testing.T) {
	// Starts on Saturday: two days left in its first week, needs 2 of 3.
	h := makeHabit("h", func(h *Habit) { h.Frequency, h.StartDate = HabitTimes(3), NewDay(2026, 11, 7) })
	cs := append(habitDone(h, NewDay(2026, 11, 7), NewDay(2026, 11, 8)),
		habitDone(h, NewDay(2026, 11, 9), NewDay(2026, 11, 10), NewDay(2026, 11, 12))...)
	expectEqual(t, Streak(h, cs, NewDay(2026, 11, 16)).Current, 2)
	// Weeks across the new year: Monday 2029-12-31.
	y := makeHabit("y", func(h *Habit) { h.Frequency, h.StartDate = HabitTimes(1), NewDay(2029, 12, 24) })
	ys := habitDone(y, NewDay(2029, 12, 24), NewDay(2030, 1, 6))
	expectEqual(t, Streak(y, ys, NewDay(2030, 1, 7)).Current, 2)
}

// HabitStreakTests.totals
func TestHabitStreakTotals(t *testing.T) {
	h := NewHabit("h")
	cs := append(habitDone(h, NewDay(2026, 1, 1), NewDay(2026, 1, 2)),
		makeCheckin("h", NewDay(2026, 1, 3), func(c *HabitCheckin) { c.Value = 1 }),
		makeCheckin("h", NewDay(2026, 1, 4), func(c *HabitCheckin) { c.Status, c.DeletedAt = CheckinDone, Some[int64](5) }),
		makeCheckin("x", NewDay(2026, 1, 5), func(c *HabitCheckin) { c.Status = CheckinDone }))
	expectEqual(t, TotalCheckins(h, cs), 2)
}

// MARK: - Habit month rate

// HabitRateTests.dailyInALeapFebruary
func TestHabitRateDailyInALeapFebruary(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2028, 1, 1) })
	var cs []HabitCheckin
	for _, d := range dayRange(NewDay(2028, 2, 1), NewDay(2028, 2, 29)) {
		if d.Day()%2 == 1 {
			cs = append(cs, makeCheckin("h", d, func(c *HabitCheckin) { c.Status = CheckinDone }))
		}
	}
	expectEqual(t, MonthCompletionRate(h, cs, 2028, 2, NewDay(2028, 3, 5)), Some(15.0/29.0))
	// Mid-month counts through today only.
	expectEqual(t, MonthCompletionRate(h, cs, 2028, 2, NewDay(2028, 2, 4)), Some(2.0/4.0))
}

// HabitRateTests.fromTheStartAndNilBeforeIt
func TestHabitRateFromTheStartAndNilBeforeIt(t *testing.T) {
	h := makeHabit("h", func(h *Habit) { h.StartDate = NewDay(2026, 11, 20) })
	cs := habitDone(h, NewDay(2026, 11, 20), NewDay(2026, 11, 21), NewDay(2026, 11, 3))
	expectEqual(t, MonthCompletionRate(h, cs, 2026, 11, NewDay(2026, 11, 30)), Some(2.0/11.0))
	expectEqual(t, MonthCompletionRate(h, cs, 2026, 10, NewDay(2026, 11, 30)), None[float64]())
	expectEqual(t, MonthCompletionRate(h, cs, 2026, 12, NewDay(2026, 11, 30)), None[float64]())
}

// HabitRateTests.weekdaysIgnoreDaysOff
func TestHabitRateWeekdaysIgnoreDaysOff(t *testing.T) {
	// December 2026: 23 weekdays.
	h := makeHabit("h", func(h *Habit) { h.Frequency, h.StartDate = HabitWeekdays(1, 2, 3, 4, 5), NewDay(2026, 1, 1) })
	cs := habitDone(h, NewDay(2026, 12, 1), NewDay(2026, 12, 5), NewDay(2026, 12, 6))
	expectEqual(t, MonthCompletionRate(h, cs, 2026, 12, NewDay(2027, 1, 1)), Some(1.0/23.0))
}

// HabitRateTests.weeklyCountsPerWeek
func TestHabitRateWeeklyCountsPerWeek(t *testing.T) {
	// Twice a week in February 2026 (starts on a Sunday, 4 more full weeks ending 3-1).
	h := makeHabit("h", func(h *Habit) { h.Frequency, h.StartDate = HabitTimes(2), NewDay(2026, 1, 1) })
	var cs []HabitCheckin
	cs = append(cs, habitDone(h, NewDay(2026, 2, 1))...)                                         // week of 1-26: 1 day in February, wants 1
	cs = append(cs, habitDone(h, NewDay(2026, 2, 2), NewDay(2026, 2, 3), NewDay(2026, 2, 4))...) // 3 of 2: capped
	cs = append(cs, habitDone(h, NewDay(2026, 2, 10))...)                                        // 1 of 2
	// Weeks: 2-1 (1 day, want 1), 2-2, 2-9, 2-16, 2-23 (want 2 each, 2-23..28 has 6 days) = 9.
	expectEqual(t, MonthCompletionRate(h, cs, 2026, 2, NewDay(2026, 3, 1)), Some(4.0/9.0))
}

// MARK: - Today's habits

// TodayHabitsTests.bySectionInOrder
func TestTodayHabitsBySectionInOrder(t *testing.T) {
	hs := []Habit{
		makeHabit("a", func(h *Habit) { h.Section, h.SortOrder = HabitAnytime, 1 }),
		makeHabit("b", func(h *Habit) { h.Section, h.SortOrder = HabitEvening, 2 }),
		makeHabit("c", func(h *Habit) { h.Section, h.SortOrder = HabitMorning, 3 }),
		makeHabit("d", func(h *Habit) { h.Section, h.SortOrder = HabitMorning, 1 }),
		makeHabit("e", func(h *Habit) { h.Section, h.ArchivedAt = HabitEvening, Some[int64](1) }),
		makeHabit("f", func(h *Habit) { h.Section, h.DeletedAt = HabitEvening, Some[int64](1) }),
		makeHabit("g", func(h *Habit) { h.StartDate = NewDay(2026, 11, 19) }),
		makeHabit("h", func(h *Habit) { h.Frequency = HabitFrequency{Kind: HabitOnWeekdays, Days: []int{1, 2}} }),
	}
	groups := TodayHabits(hs, nil, habitToday)
	var sections []HabitSection
	var ids [][]string
	for _, g := range groups {
		sections = append(sections, g.Section)
		var gs []string
		for _, h := range g.Habits {
			gs = append(gs, h.ID)
		}
		ids = append(ids, gs)
	}
	expectTrue(t, slices.Equal(sections, []HabitSection{HabitMorning, HabitEvening, HabitAnytime}), "morning, evening, anytime")
	expectTrue(t, slices.EqualFunc(ids, [][]string{{"d", "c"}, {"b"}, {"a"}}, slices.Equal), "d c / b / a")
}

// TodayHabitsTests.weeklyCountHabitsLeaveOnceTheWeekIsDone
func TestTodayHabitsWeeklyCountHabitsLeaveOnceTheWeekIsDone(t *testing.T) {
	h := makeHabit("w", func(h *Habit) { h.Frequency = HabitTimes(2) })
	hs := []Habit{h}
	expectEqual(t, len(TodayHabits(hs, habitDone(h, NewDay(2026, 11, 16)), habitToday)), 1)
	expectEqual(t, len(TodayHabits(hs, habitDone(h, NewDay(2026, 11, 16), NewDay(2026, 11, 17)), habitToday)), 0)
	// Last week's don't count.
	expectEqual(t, len(TodayHabits(hs, habitDone(h, NewDay(2026, 11, 14), NewDay(2026, 11, 15)), habitToday)), 1)
	// Checked in today: stays, to show it done.
	expectEqual(t, len(TodayHabits(hs, habitDone(h, NewDay(2026, 11, 16), NewDay(2026, 11, 18)), habitToday)), 1)
}

// MARK: - Habit day completion

// HabitDayCompletionTests.countsDueHabitsDone
func TestHabitDayCompletionCountsDueHabitsDone(t *testing.T) {
	a := NewHabit("a")
	b := makeHabit("b", func(h *Habit) { h.Frequency = HabitWeekdays(1) })
	c := makeHabit("c", func(h *Habit) { h.ArchivedAt = Some[int64](1) })
	d := NewDay(2026, 11, 16) // Monday
	cs := append(habitDone(a, d), habitDone(c, d)...)
	pair := func(done, due int) [2]int { return [2]int{done, due} }
	expectEqual(t, pair(DayCompletion([]Habit{a, b, c}, cs, d)), [2]int{1, 2})
	expectEqual(t, pair(DayCompletion([]Habit{a, b, c}, cs, d+1)), [2]int{0, 1})
	expectEqual(t, pair(DayCompletion(nil, nil, d)), [2]int{0, 0})
}
