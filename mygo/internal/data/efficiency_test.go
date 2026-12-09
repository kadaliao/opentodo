// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/EfficiencyTests.swift:
// the efficiency module's wire format (EfficiencyCodecTests), its part in
// the dirty count and signing out (EfficiencyRepoTests "the dirty count and
// signing out cover them"), and two devices syncing it through the Go
// server (the SyncIntegrationTests extension). EfficiencyRepo isn't ported:
// the rows are written by the stand-ins in repo_stand_in_test.go, and the
// other six EfficiencyRepoTests, which test EfficiencyRepo itself, aren't
// here.

package data

import (
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

var d1115 = domain.NewDay(2026, 11, 15)

// EfficiencyRepoTests: "the dirty count and signing out cover them"
func TestEfficiencyDirtyAndClear(t *testing.T) {
	f := newDevice(t)
	h := f.addHabit(t, "喝水", domain.HabitGoalOnce, 1, "")
	f.checkIn(t, h, d1115, domain.None[float64]())
	s := domain.NewFocusSession(1)
	s.EndedAt = 2
	f.saveFocusSession(t, s)
	f.addCountdown(t, "x", domain.CountdownDays, d1115, domain.CountdownRepeatNone)
	expectEqual(t, dirtyCountOf(t, f.db), 4)
	must(t, ClearLocalData(ctx, f.db, NewKeyValueTokenStore(f.db)))
	left := []int{count(t, f.db, HabitTable), count(t, f.db, HabitCheckinTable), count(t, f.db, FocusSessionTable), count(t, f.db, CountdownTable)}
	expectSlice(t, left, []int{0, 0, 0, 0})
}

// EfficiencyCodecTests: "each kind survives the trip to the server and back"
func TestEfficiencyCodecRoundTrips(t *testing.T) {
	h := domain.NewHabit("h")
	h.Name, h.Emoji, h.Color = "喝水", domain.Some("💧"), domain.Some[int64](0xFF14A38B)
	h.GoalKind, h.Goal, h.Step, h.Unit = domain.HabitGoalCount, 8, 0.5, "杯"
	h.Frequency, h.Reminders, h.StartDate = domain.HabitTimes(3), []int{480, 1200}, domain.NewDay(2026, 11, 1)
	h.Section, h.ArchivedAt, h.SortOrder, h.CreatedAt, h.UpdatedAt = domain.HabitEvening, domain.Some[int64](9), 3, 1, 2

	c := domain.NewHabitCheckin("h", domain.NewDay(2026, 11, 2))
	c.Value, c.Status, c.CreatedAt, c.UpdatedAt, c.DeletedAt = 2.5, domain.CheckinAbandoned, 1, 2, domain.Some[int64](3)

	s := domain.NewFocusSession(1000)
	s.EndedAt, s.Duration, s.Kind, s.Completed = 9000, 7, domain.FocusStopwatch, true
	s.TaskID, s.Note, s.CreatedAt, s.UpdatedAt = domain.Some("t"), "备注", 1, 2

	d := domain.NewCountdown("d")
	d.Title, d.Kind, d.Date, d.Lunar, d.Repeats = "纪念日", domain.CountdownAnniversary, domain.NewDay(2020, 2, 29), false, domain.CountdownRepeatMonthly
	d.Emoji, d.ShowInToday, d.Reminders, d.PinnedAt = domain.Some("🎉"), true, []int{-1440 + 540}, domain.Some[int64](5)
	d.SortOrder, d.CreatedAt, d.UpdatedAt = 1, 1, 2

	hBack := HabitFromWire(trip(t, HabitToWire(h), 4))
	hWant := h
	hWant.Dirty, hWant.ServerVersion = false, 4
	expectTrue(t, hBack.Equal(hWant), "the habit comes back")

	cWant := c
	cWant.Dirty, cWant.ServerVersion = false, 4
	expectEqual(t, CheckinFromWire(trip(t, CheckinToWire(c), 4)), cWant)

	sWant := s
	sWant.Dirty, sWant.ServerVersion = false, 4
	expectEqual(t, FocusSessionFromWire(trip(t, FocusSessionToWire(s), 4)), sWant)

	dBack := CountdownFromWire(trip(t, CountdownToWire(d), 4))
	dWant := d
	dWant.Dirty, dWant.ServerVersion = false, 4
	expectTrue(t, dBack.Equal(dWant), "the countdown comes back")

	expectTrue(t, HabitToWire(h).Entity == "habit" && CheckinToWire(c).Entity == "checkin" &&
		FocusSessionToWire(s).Entity == "focus" && CountdownToWire(d).Entity == "countdown", "the entity names")
	expectEqual(t, CheckinToWire(c).JSON().Encoded(),
		`{"entity":"checkin","id":"`+c.ID+`","updatedAt":2,"deletedAt":3,"data":{"habitId":"h","day":"2026-11-02","value":2.5,"status":2,"createdAt":1}}`)
}

// EfficiencyCodecTests: "missing fields fall back to defaults; unknown numbers to the first case"
func TestEfficiencyCodecDefaults(t *testing.T) {
	record := func(entity, data string) WireRecord {
		return mustWire(t, `{"entity":"`+entity+`","id":"x","updatedAt":5,"deletedAt":null,"data":`+data+`}`)
	}
	h := HabitFromWire(record("habit", `{"name":"旧的","goalKind":9,"frequency":"nonsense","section":7}`))
	expectTrue(t, h.Name == "旧的" && h.GoalKind == domain.HabitGoalOnce && h.Goal == 1 && h.Step == 1 &&
		h.Frequency.Equal(domain.HabitDaily()) && h.Section == domain.HabitAnytime, "the habit's defaults")
	expectTrue(t, h.CreatedAt == 5 && !h.Dirty, "created when updated, clean")
	c := CheckinFromWire(record("checkin", `{"habitId":"h","day":"2026-11-02","status":5}`))
	expectTrue(t, c.Status == domain.CheckinPartial && c.Value == 0 && c.ID == "x", "the check-in's defaults")
	s := FocusSessionFromWire(record("focus", `{"startedAt":100}`))
	expectTrue(t, s.EndedAt == 100 && s.Duration == 0 && s.Kind == domain.FocusPomodoro && s.Completed && s.Note == "",
		"the focus session's defaults")
	d := CountdownFromWire(record("countdown", `{"title":"x","date":"2027-01-01","kind":8,"repeats":9,"lunar":1}`))
	expectTrue(t, d.Date == domain.NewDay(2027, 1, 1) && d.Kind == domain.CountdownDays && d.Repeats == domain.CountdownRepeatNone &&
		!d.Lunar && len(d.Reminders) == 0, "the countdown's defaults")
}

// The efficiency observations the Swift tests read once.

func habitsOf(t *testing.T, db *DB) []domain.Habit {
	t.Helper()
	return fetch(t, db, HabitTable, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
}

func checkinsOf(t *testing.T, db *DB, habitID domain.Opt[string]) []domain.HabitCheckin {
	t.Helper()
	if h, ok := habitID.Get(); ok {
		return fetch(t, db, HabitCheckinTable, "WHERE habit_id = ? AND deleted_at IS NULL ORDER BY day", h)
	}
	return fetch(t, db, HabitCheckinTable, "WHERE deleted_at IS NULL ORDER BY day")
}

func focusSessionsOf(t *testing.T, db *DB) []domain.FocusSession {
	t.Helper()
	return fetch(t, db, FocusSessionTable, "WHERE deleted_at IS NULL ORDER BY started_at")
}

func countdownsOf(t *testing.T, db *DB) []domain.Countdown {
	t.Helper()
	return fetch(t, db, CountdownTable, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at")
}

// SyncIntegrationTests: "habits, check-ins, focus and countdowns sync both ways; deletes travel"
func TestSyncIntegrationEfficiency(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)

	h := phone.addHabit(t, "喝水", domain.HabitGoalCount, 8, "杯")
	phone.checkIn(t, h, d1115, domain.None[float64]())
	session := domain.NewFocusSession(phone.nowMs())
	session.EndedAt, session.Duration = phone.nowMs()+1_500_000, 1500
	phone.saveFocusSession(t, session)
	cd := phone.addCountdown(t, "生日", domain.CountdownBirthday, domain.NewDay(1990, 3, 1), domain.CountdownRepeatYearly)
	expectEqual(t, phone.sync(t).Pushed, 4)

	mac.sync(t)
	expectSlice(t, mapOf(habitsOf(t, mac.db), func(x domain.Habit) string { return x.Name }), []string{"喝水"})
	expectSlice(t, mapOf(checkinsOf(t, mac.db, domain.Some(h)), func(x domain.HabitCheckin) float64 { return x.Value }), []float64{1})
	expectSlice(t, mapOf(focusSessionsOf(t, mac.db), func(x domain.FocusSession) string { return x.ID }), []string{session.ID})
	expectSlice(t, mapOf(countdownsOf(t, mac.db), func(x domain.Countdown) string { return x.Title }), []string{"生日"})
	expectEqual(t, dirtyCountOf(t, mac.db), 0)

	// Edits from the Mac come back.
	mac.advance(1)
	mac.checkIn(t, h, d1115, domain.None[float64]())
	mac.setCountdownPinned(t, cd, true)
	mac.sync(t)
	phone.sync(t)
	expectSlice(t, mapOf(checkinsOf(t, phone.db, domain.Some(h)), func(x domain.HabitCheckin) float64 { return x.Value }), []float64{2})
	pinned := countdownsOf(t, phone.db)
	expectTrue(t, len(pinned) > 0 && pinned[0].PinnedAt.OK, "the countdown is pinned on the phone")

	// Deletes travel, and the tombstones go once the server has them.
	phone.advance(2)
	phone.deleteHabit(t, h)
	phone.deleteFocusSession(t, session.ID)
	phone.deleteCountdown(t, cd)
	phone.sync(t)
	mac.sync(t)
	expectTrue(t, len(habitsOf(t, mac.db)) == 0, "no habits on the Mac")
	expectTrue(t, len(checkinsOf(t, mac.db, domain.None[string]())) == 0, "no check-ins on the Mac")
	expectTrue(t, len(focusSessionsOf(t, mac.db)) == 0, "no focus sessions on the Mac")
	expectTrue(t, len(countdownsOf(t, mac.db)) == 0, "no countdowns on the Mac")
	left := []int{count(t, mac.db, HabitTable), count(t, mac.db, HabitCheckinTable), count(t, mac.db, FocusSessionTable), count(t, mac.db, CountdownTable)}
	expectSlice(t, left, []int{0, 0, 0, 0})
}

// SyncIntegrationTests: "both devices checking in the same day offline end up with one check-in"
func TestSyncIntegrationSameDayOffline(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)
	h := phone.addHabit(t, "跑步", domain.HabitGoalCount, 5, "公里")
	phone.sync(t)
	mac.sync(t)

	phone.advance(1)
	phone.checkIn(t, h, d1115, domain.Some(3.0))
	mac.advance(2)
	mac.checkIn(t, h, d1115, domain.Some(5.0))
	phone.sync(t)
	mac.sync(t)
	phone.sync(t)

	for _, d := range []*device{phone, mac} {
		rows := fetch(t, d.db, HabitCheckinTable, "")
		expectEqual(t, len(rows), 1)
		if len(rows) == 1 {
			expectEqual(t, rows[0].Value, 5) // the later one
			expectEqual(t, rows[0].Status, domain.CheckinDone)
			expectEqual(t, rows[0].Dirty, false)
		}
	}
}
