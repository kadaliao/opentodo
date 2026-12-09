// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/EfficiencyRemindersTests.swift,
// case for case. Habit and countdown reminders, in one budget with the
// tasks'.

package domain

import (
	"math"
	"slices"
	"testing"
)

var (
	effNow    = NewLocalDateTime(2026, 11, 16, 10, 0) // Monday 10:00
	effMonday = NewDay(2026, 11, 16)
)

// effShape is the Swift test's `shape`: "kind title at" per event.
func effShape(es []ReminderEvent) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, string(e.Kind)+" "+e.Title+" "+e.At.String())
	}
	return out
}

func expectShape(t *testing.T, got []ReminderEvent, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if g := effShape(got); !slices.Equal(g, want) {
		t.Errorf("got %q, want %q", g, want)
	}
}

// EfficiencyRemindersTests.habits: "a habit reminds on the days it is due,
// from its start, not once done or given up"
func TestEfficiencyRemindersHabits(t *testing.T) {
	run := makeHabit("run", func(h *Habit) {
		h.Name, h.Emoji = "跑步", Some("🏃")
		h.Frequency = HabitFrequency{Kind: HabitOnWeekdays, Days: []int{1, 3}}
		h.Reminders, h.StartDate = []int{7 * 60, 20 * 60}, NewDay(2026, 11, 1)
	})
	late := makeHabit("late", func(h *Habit) { h.Name, h.Reminders, h.StartDate = "读书", []int{21 * 60}, NewDay(2026, 11, 18) })
	archived := makeHabit("a", func(h *Habit) {
		h.Name, h.Reminders, h.StartDate, h.ArchivedAt = "旧的", []int{21 * 60}, NewDay(2026, 11, 1), Some[int64](1)
	})
	gone := makeHabit("g", func(h *Habit) {
		h.Name, h.Reminders, h.StartDate, h.DeletedAt = "删了", []int{21 * 60}, NewDay(2026, 11, 1), Some[int64](1)
	})
	events := HabitReminders([]Habit{run, late, archived, gone}, nil, effNow, HabitReminderDays)
	expectShape(t, events,
		"habit 🏃 跑步 2026-11-16T20:00", // 07:00 has gone by
		"habit 🏃 跑步 2026-11-18T07:00", "habit 🏃 跑步 2026-11-18T20:00",
		"habit 读书 2026-11-18T21:00", "habit 读书 2026-11-19T21:00", "habit 读书 2026-11-20T21:00",
		"habit 读书 2026-11-21T21:00", "habit 读书 2026-11-22T21:00",
	)
	expectTrue(t, len(events) > 0 && events[0].Body == "该打卡了", "该打卡了")

	// Done today, given up on Wednesday; a partial count still reminds.
	water := makeHabit("w", func(h *Habit) {
		h.Name, h.GoalKind, h.Goal, h.Unit = "喝水", HabitGoalCount, 8, "杯"
		h.Reminders, h.StartDate = []int{15 * 60}, NewDay(2026, 11, 1)
	})
	checkins := []HabitCheckin{
		makeCheckin("run", effMonday, func(c *HabitCheckin) { c.Value, c.Status = 1, CheckinDone }),
		makeCheckin("run", effMonday+2, func(c *HabitCheckin) { c.Status = CheckinAbandoned }),
		makeCheckin("w", effMonday, func(c *HabitCheckin) { c.Value, c.Status = 3, CheckinPartial }),
		makeCheckin("w", effMonday+1, func(c *HabitCheckin) { c.Value, c.Status, c.DeletedAt = 8, CheckinDone, Some[int64](5) }), // taken back
	}
	after := HabitReminders([]Habit{run, water}, checkins, effNow, 3)
	expectShape(t, after, "habit 喝水 2026-11-16T15:00", "habit 喝水 2026-11-17T15:00", "habit 喝水 2026-11-18T15:00")
	expectTrue(t, len(after) > 0 && after[0].Body == "今天的目标：8杯", "今天的目标：8杯")
}

// EfficiencyRemindersTests.timesPerWeek: "每周 N 次 stops reminding once the
// week has its N"
func TestEfficiencyRemindersTimesPerWeek(t *testing.T) {
	gym := makeHabit("gym", func(h *Habit) {
		h.Name, h.Frequency, h.Reminders, h.StartDate = "健身", HabitTimes(2), []int{18 * 60}, NewDay(2026, 11, 1)
	})
	done := func(d Day) HabitCheckin {
		return makeCheckin("gym", d, func(c *HabitCheckin) { c.Value, c.Status = 1, CheckinDone })
	}
	twice := []HabitCheckin{
		done(effMonday - 7), // last week's don't count
		done(effMonday),
	}
	expectEqual(t, len(HabitReminders([]Habit{gym}, twice, effNow, HabitReminderDays)), 6) // Tue–Sun, and next Monday… within 7 days
	full := append(slices.Clone(twice), done(effMonday+1))
	// This week is done (Mon, Tue): only next Monday, the 7th day.
	expectShape(t, HabitReminders([]Habit{gym}, full, effNow, HabitReminderDays))
	expectShape(t, HabitReminders([]Habit{gym}, full, effNow, 8), "habit 健身 2026-11-23T18:00")
}

// EfficiencyRemindersTests.countdowns: "a countdown reminds before its next
// occurrence"
func TestEfficiencyRemindersCountdowns(t *testing.T) {
	birthday := NewCountdown("b")
	birthday.Title, birthday.Kind, birthday.Date, birthday.Repeats = "妈妈生日", CountdownBirthday, NewDay(1960, 11, 18), CountdownRepeatYearly
	birthday.Emoji, birthday.Reminders = Some("🎂"), []int{CountdownReminder(1, 9*60), 8 * 60}
	events := CountdownReminders([]Countdown{birthday}, effNow)
	expectShape(t, events, "countdown 🎂 妈妈生日 2026-11-17T09:00", "countdown 🎂 妈妈生日 2026-11-18T08:00")
	var bodies []string
	for _, e := range events {
		bodies = append(bodies, e.Body)
	}
	expectTrue(t, slices.Equal(bodies, []string{"还有1天 · 11月18日", "就是今天 · 11月18日"}), "还有1天, 就是今天")
	// Once this year's have gone off: next year's.
	later := CountdownReminders([]Countdown{birthday}, NewLocalDateTime(2026, 11, 18, 9, 0))
	expectShape(t, later, "countdown 🎂 妈妈生日 2027-11-17T09:00", "countdown 🎂 妈妈生日 2027-11-18T08:00")
	// A one-off that has gone by, or one without reminders: nothing.
	past := NewCountdown("p")
	past.Title, past.Date, past.Reminders = "考试", NewDay(2026, 11, 1), []int{540}
	none := NewCountdown("n")
	none.Date = effMonday + 3
	expectEqual(t, len(CountdownReminders([]Countdown{past, none}, effNow)), 0)
}

// Not a Swift test: amountText and the `String(Double)` it falls back on,
// with what Swift prints for these values (checked against Swift 6.4).
func TestEfficiencyRemindersAmountText(t *testing.T) {
	expectEqual(t, amountText(8), "8")
	expectEqual(t, amountText(2.5), "2.5")
	expectEqual(t, amountText(math.Copysign(0, -1)), "0")
	expectEqual(t, amountText(999999999999999), "999999999999999")
	expectEqual(t, amountText(1e15), "1000000000000000.0")
	for x, want := range map[float64]string{
		9007199254740992: "9007199254740992.0", 9007199254740994: "9.007199254740994e+15", 1e16: "1e+16", 1e21: "1e+21",
		0.0001: "0.0001", 0.00001: "1e-05", 9.999999999999999e-05: "9.999999999999999e-05", 5e-324: "5e-324",
		123456789.125: "123456789.125", 0.1: "0.1", math.Inf(1): "inf", math.Inf(-1): "-inf",
	} {
		expectEqual(t, swiftDoubleString(x), want)
	}
	expectEqual(t, swiftDoubleString(math.NaN()), "nan")
	expectEqual(t, swiftDoubleString(math.Copysign(0, -1)), "-0.0")
}

// EfficiencyRemindersTests.together: "one budget of the soonest for tasks,
// habits and countdowns; ids never meet"
func TestEfficiencyRemindersTogether(t *testing.T) {
	task := NewTask("x")
	task.Title, task.DueDate, task.DueTime, task.Reminders = "开会", Some(effMonday), Some(15*60), []int{0}
	habit := makeHabit("x", func(h *Habit) { h.Name, h.Reminders, h.StartDate = "喝水", []int{15 * 60, 16 * 60}, effMonday })
	countdown := NewCountdown("x")
	countdown.Title, countdown.Date, countdown.Reminders = "生日", effMonday+1, []int{15*60 - 1440}
	all := AllUpcomingReminders([]Task{task}, []Habit{habit}, nil, []Countdown{countdown}, effNow, 3, nil)
	expectShape(t, all, "task 开会 2026-11-16T15:00", "habit 喝水 2026-11-16T15:00", "countdown 生日 2026-11-16T15:00")
	// Same id, same minute, three kinds: three notification ids. A task's
	// is the number the Dart version gave it.
	ids := map[int]bool{}
	for _, e := range all {
		ids[e.ID(testZone)] = true
	}
	expectEqual(t, len(ids), 3)
	expectEqual(t, all[0].ID(testZone), NotificationID("x", all[0].At, testZone))
	// Tasks alone: as before.
	expectTrue(t, slices.Equal(AllUpcomingReminders([]Task{task}, nil, nil, nil, effNow, MaxScheduledReminders, nil),
		UpcomingReminders([]Task{task}, effNow, MaxScheduledReminders, nil)), "the same as UpcomingReminders")
}
