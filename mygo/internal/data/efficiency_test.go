// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/EfficiencyTests.swift,
// every case: EfficiencyRepo and its rows (EfficiencyRepoTests), the wire
// format (EfficiencyCodecTests), and two devices syncing the module through
// the Go server (the SyncIntegrationTests extension). Plus one case not in
// Swift: every write tells DB.Subscribe once it is committed.

package data

import (
	"strconv"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

var d1115 = domain.NewDay(2026, 11, 15)

// effFixture is Swift's EfficiencyFixture: an in-memory database, a clock
// and an EfficiencyRepo on them.
type effFixture struct {
	db    *DB
	clock *testClock
	repo  *EfficiencyRepo
}

func newEffFixture(t *testing.T) effFixture {
	t.Helper()
	db := newDB(t)
	clock := newTestClock()
	return effFixture{db: db, clock: clock, repo: NewEfficiencyRepo(db, EfficiencyRepoOptions{Now: clock.Now})}
}

// checkin is the day's check-in row, tombstones included.
func (f effFixture) checkin(t *testing.T, habitID string, day domain.Day) domain.Opt[domain.HabitCheckin] {
	t.Helper()
	return read(t, f.db, func(tx Tx) (domain.Opt[domain.HabitCheckin], error) {
		return HabitCheckinTable.Get(ctx, tx, domain.HabitCheckinID(habitID, day))
	})
}

// requireCheckin is `try #require(try await f.checkin(h, day))`.
func (f effFixture) requireCheckin(t *testing.T, habitID string, day domain.Day) domain.HabitCheckin {
	t.Helper()
	c := f.checkin(t, habitID, day)
	if !c.OK {
		t.Fatalf("no check-in of %s on %v", habitID, day)
	}
	return c.V
}

// The repository's calls that return a value, as `try` in a test. Shared
// with the sync integration tests and the focus timer's.

func addHabit(t *testing.T, r *EfficiencyRepo, a AddHabitArgs) string {
	t.Helper()
	id, err := r.AddHabit(ctx, a)
	must(t, err)
	return id
}

func addCountdown(t *testing.T, r *EfficiencyRepo, a AddCountdownArgs) string {
	t.Helper()
	id, err := r.AddCountdown(ctx, a)
	must(t, err)
	return id
}

func checkIn(t *testing.T, r *EfficiencyRepo, habitID string, day domain.Day, amount domain.Opt[float64]) domain.Opt[domain.HabitCheckin] {
	t.Helper()
	c, err := r.CheckIn(ctx, habitID, day, amount)
	must(t, err)
	return c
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

func habitNames(hs []domain.Habit) []string {
	return mapOf(hs, func(h domain.Habit) string { return h.Name })
}

// MARK: - EfficiencyRepoTests

// EfficiencyRepoTests: "a habit: added at the end, edited, ordered, archived, all stamped and dirty"
func TestEfficiencyRepoHabits(t *testing.T) {
	f := newEffFixture(t)
	a := addHabit(t, f.repo, AddHabitArgs{Name: "喝水", GoalKind: domain.HabitGoalCount, Goal: some(8.0), Unit: "杯",
		Frequency: domain.HabitWeekdays(1, 3, 5)})
	f.clock.advance(time.Second)
	b := addHabit(t, f.repo, AddHabitArgs{Name: "跑步", Reminders: []int{7 * 60}, Section: domain.HabitMorning})
	habits := habitsOf(t, f.db)
	expectSlice(t, habitNames(habits), []string{"喝水", "跑步"})
	if len(habits) != 2 {
		t.FailNow()
	}
	expectEqual(t, habits[0].StartDate, d1115) // today
	expectTrue(t, habits[0].Frequency.Equal(domain.HabitWeekdays(1, 3, 5)), "on Monday, Wednesday and Friday")
	expectTrue(t, habits[0].Dirty && habits[1].Dirty, "all dirty")
	expectEqual(t, a[14], '7')

	write(t, f.db, func(tx Tx) error { return exec(ctx, tx, "UPDATE habits SET dirty = 0") })
	f.clock.advance(time.Minute)
	must(t, f.repo.UpdateHabit(ctx, a, func(h *domain.Habit) { h.Goal = 6 }))
	must(t, f.repo.SetHabitOrders(ctx, map[string]float64{b: -1}))
	must(t, f.repo.SetHabitArchived(ctx, a, true))
	habits = habitsOf(t, f.db)
	expectSlice(t, habitNames(habits), []string{"跑步", "喝水"})
	if len(habits) != 2 {
		t.FailNow()
	}
	h := habits[1]
	expectTrue(t, h.Goal == 6 && h.ArchivedAt == some(f.clock.ms()) && h.Dirty && h.UpdatedAt == f.clock.ms(),
		"edited, archived, stamped and dirty")
	must(t, f.repo.SetHabitArchived(ctx, a, false))
	expectEqual(t, habitsOf(t, f.db)[1].ArchivedAt, domain.None[int64]())
}

// EfficiencyRepoTests: "check-ins: one row a day, counted up to the goal, taken back and brought back under the same id"
func TestEfficiencyRepoCheckins(t *testing.T) {
	f := newEffFixture(t)
	h := addHabit(t, f.repo, AddHabitArgs{Name: "喝水", GoalKind: domain.HabitGoalCount, Goal: some(3.0), Step: some(1.0), Unit: "杯"})
	got := checkIn(t, f.repo, h, d1115, domain.None[float64]())
	if !got.OK {
		t.Fatal("no check-in")
	}
	c := got.V
	expectTrue(t, c.Value == 1 && c.Status == domain.CheckinPartial, "one of three")
	expectEqual(t, c.ID, domain.UUIDv5(domain.HabitCheckinNamespace, h+"/2026-11-15"))
	checkIn(t, f.repo, h, d1115, some(2.0))
	c = f.requireCheckin(t, h, d1115)
	expectTrue(t, c.Value == 3 && c.Status == domain.CheckinDone && c.Dirty, "three of three, done, dirty")
	created := c.CreatedAt

	f.clock.advance(time.Minute)
	must(t, f.repo.UndoCheckin(ctx, h, d1115))
	expectEqual(t, f.checkin(t, h, d1115).V.DeletedAt, some(f.clock.ms()))
	expectEqual(t, len(checkinsOf(t, f.db, some(h))), 0)

	// Back again: same id, starting afresh.
	checkIn(t, f.repo, h, d1115, domain.None[float64]())
	c = f.requireCheckin(t, h, d1115)
	expectTrue(t, !c.DeletedAt.OK && c.Value == 1 && c.CreatedAt == created, "back, afresh, created when it first was")

	_, err := f.repo.SetCheckinValue(ctx, h, d1115, 5)
	must(t, err)
	expectEqual(t, f.checkin(t, h, d1115).V.Status, domain.CheckinDone)
	_, err = f.repo.AbandonDay(ctx, h, d1115.AddDays(1))
	must(t, err)
	expectEqual(t, f.checkin(t, h, d1115.AddDays(1)).V.Status, domain.CheckinAbandoned)
	expectEqual(t, len(checkinsOf(t, f.db, domain.None[string]())), 2)

	// A habit that isn't there takes no check-in.
	expectEqual(t, checkIn(t, f.repo, "nope", d1115, domain.None[float64]()).OK, false)
}

// EfficiencyRepoTests: "deleting a habit takes its check-ins with it"
func TestEfficiencyRepoDeleteHabit(t *testing.T) {
	f := newEffFixture(t)
	h := addHabit(t, f.repo, AddHabitArgs{Name: "读书"})
	checkIn(t, f.repo, h, d1115, domain.None[float64]())
	checkIn(t, f.repo, h, d1115.AddDays(1), domain.None[float64]())
	must(t, f.repo.DeleteHabit(ctx, h))
	expectEqual(t, len(habitsOf(t, f.db)), 0)
	expectEqual(t, len(checkinsOf(t, f.db, domain.None[string]())), 0)
	tombstones := read(t, f.db, func(tx Tx) (int, error) {
		return HabitCheckinTable.Count(ctx, tx, "WHERE deleted_at IS NOT NULL AND dirty = 1")
	})
	expectEqual(t, tombstones, 2)
}

// EfficiencyRepoTests: "a focus session saved twice is one row; edited; deleted"
func TestEfficiencyRepoFocus(t *testing.T) {
	f := newEffFixture(t)
	start := f.clock.ms()
	s := domain.NewFocusSession(start)
	s.EndedAt, s.Duration, s.Kind, s.TaskID = start+25*60_000, 1500, domain.FocusPomodoro, some("t")
	must(t, f.repo.SaveFocusSession(ctx, s))
	sessions := focusSessionsOf(t, f.db)
	if len(sessions) == 0 {
		t.Fatal("not saved")
	}
	first := sessions[0]
	f.clock.advance(time.Minute)
	must(t, f.repo.SaveFocusSession(ctx, s))
	all := focusSessionsOf(t, f.db)
	expectEqual(t, len(all), 1)
	if len(all) != 1 {
		t.FailNow()
	}
	expectEqual(t, all[0].ID, domain.UUIDv5(domain.FocusSessionNamespace, strconv.FormatInt(start, 10)))
	expectTrue(t, all[0].CreatedAt == first.CreatedAt && all[0].UpdatedAt == f.clock.ms(), "created once, updated now")

	must(t, f.repo.UpdateFocusSession(ctx, s.ID, func(s *domain.FocusSession) { s.Note = "写周报" }))
	expectEqual(t, focusSessionsOf(t, f.db)[0].Note, "写周报")
	must(t, f.repo.DeleteFocusSession(ctx, s.ID))
	expectEqual(t, len(focusSessionsOf(t, f.db)), 0)
	// Saving it again brings it back.
	must(t, f.repo.SaveFocusSession(ctx, s))
	expectEqual(t, len(focusSessionsOf(t, f.db)), 1)
}

// EfficiencyRepoTests: "countdowns: added, edited, pinned, deleted"
func TestEfficiencyRepoCountdowns(t *testing.T) {
	f := newEffFixture(t)
	id := addCountdown(t, f.repo, AddCountdownArgs{Title: "生日", Kind: domain.CountdownBirthday, Date: domain.NewDay(1990, 3, 1),
		Lunar: true, Repeats: domain.CountdownRepeatYearly, Reminders: []int{-900}})
	must(t, f.repo.UpdateCountdown(ctx, id, func(c *domain.Countdown) { c.ShowInToday = true }))
	must(t, f.repo.SetCountdownPinned(ctx, id, true))
	cs := countdownsOf(t, f.db)
	if len(cs) == 0 {
		t.Fatal("not added")
	}
	c := cs[0]
	expectTrue(t, c.Title == "生日" && c.Kind == domain.CountdownBirthday && c.Lunar && c.Repeats == domain.CountdownRepeatYearly,
		"as added")
	expectSlice(t, c.Reminders, []int{-900})
	expectTrue(t, c.ShowInToday && c.PinnedAt == some(f.clock.ms()) && c.Dirty, "edited, pinned, dirty")
	must(t, f.repo.SetCountdownPinned(ctx, id, false))
	expectEqual(t, countdownsOf(t, f.db)[0].PinnedAt, domain.None[int64]())
	must(t, f.repo.DeleteCountdown(ctx, id))
	expectEqual(t, len(countdownsOf(t, f.db)), 0)
}

// EfficiencyRepoTests: "many at once: one transaction, each row stamped and dirty, a row already there replaced keeping its createdAt"
func TestEfficiencyRepoInsertAll(t *testing.T) {
	f := newEffFixture(t)
	first := addHabit(t, f.repo, AddHabitArgs{ID: some("h1"), Name: "旧名字"})
	created := habitsOf(t, f.db)[0].CreatedAt
	write(t, f.db, func(tx Tx) error { return exec(ctx, tx, "UPDATE habits SET dirty = 0, server_version = 7") })
	f.clock.advance(time.Minute)
	start := f.clock.ms() - 3_600_000

	h1 := domain.NewHabit(first)
	h1.Name, h1.GoalKind, h1.Goal, h1.StartDate, h1.SortOrder = "喝水", domain.HabitGoalCount, 8, d1115, 2
	h2 := domain.NewHabit("h2")
	h2.Name, h2.StartDate, h2.ArchivedAt, h2.SortOrder = "跑步", d1115, some[int64](5), 1
	c1 := domain.NewHabitCheckin(first, d1115)
	c1.Value, c1.Status = 3, domain.CheckinPartial
	c2 := domain.NewHabitCheckin("h2", d1115.AddDays(-1))
	c2.Value, c2.Status = 0, domain.CheckinAbandoned
	s := domain.NewFocusSession(start)
	s.EndedAt, s.Duration, s.Kind = start+1_500_000, 1500, domain.FocusPomodoro
	cd := domain.NewCountdown("c1")
	cd.Title, cd.Date, cd.PinnedAt, cd.SortOrder = "考试", d1115.AddDays(10), some[int64](9), 1
	must(t, f.repo.InsertAll(ctx, []domain.Habit{h1, h2}, []domain.HabitCheckin{c1, c2}, []domain.FocusSession{s}, []domain.Countdown{cd}))

	habits := fetch(t, f.db, HabitTable, "ORDER BY sort_order")
	expectSlice(t, habitNames(habits), []string{"跑步", "喝水"})
	if len(habits) != 2 {
		t.FailNow()
	}
	expectTrue(t, habits[1].CreatedAt == created && habits[1].ServerVersion == 7, "the row already there keeps its createdAt and version")
	expectTrue(t, habits[0].CreatedAt == f.clock.ms() && habits[0].ArchivedAt == some[int64](5), "a new row: created now, archived as given")
	checkins := fetch(t, f.db, HabitCheckinTable, "")
	sessions := fetch(t, f.db, FocusSessionTable, "")
	countdowns := fetch(t, f.db, CountdownTable, "")
	expectTrue(t, len(checkins) == 2 && len(sessions) == 1 && len(countdowns) == 1, "every row written")
	if len(countdowns) != 1 {
		t.FailNow()
	}
	// Taken as given: no status worked out again, the pin kept.
	expectEqual(t, f.checkin(t, first, d1115).V.Status, domain.CheckinPartial)
	expectEqual(t, countdowns[0].PinnedAt, some[int64](9))
	var stamps []int64
	var dirty []bool
	for _, h := range habits {
		stamps, dirty = append(stamps, h.UpdatedAt), append(dirty, h.Dirty)
	}
	for _, c := range checkins {
		stamps, dirty = append(stamps, c.UpdatedAt), append(dirty, c.Dirty)
	}
	for _, s := range sessions {
		stamps, dirty = append(stamps, s.UpdatedAt), append(dirty, s.Dirty)
	}
	for _, c := range countdowns {
		stamps, dirty = append(stamps, c.UpdatedAt), append(dirty, c.Dirty)
	}
	for i := range stamps {
		expectEqual(t, stamps[i], f.clock.ms())
		expectEqual(t, dirty[i], true)
	}
	expectEqual(t, read(t, f.db, func(tx Tx) (int, error) { return HabitCheckinTable.Count(ctx, tx, "WHERE created_at = 0") }), 0)
}

// EfficiencyRepoTests: "the dirty count and signing out cover them"
func TestEfficiencyDirtyAndClear(t *testing.T) {
	f := newEffFixture(t)
	h := addHabit(t, f.repo, AddHabitArgs{Name: "喝水"})
	checkIn(t, f.repo, h, d1115, domain.None[float64]())
	s := domain.NewFocusSession(1)
	s.EndedAt = 2
	must(t, f.repo.SaveFocusSession(ctx, s))
	addCountdown(t, f.repo, AddCountdownArgs{Title: "x", Date: d1115})
	expectEqual(t, dirtyCountOf(t, f.db), 4)
	must(t, ClearLocalData(ctx, f.db, NewKeyValueTokenStore(f.db)))
	left := []int{count(t, f.db, HabitTable), count(t, f.db, HabitCheckinTable), count(t, f.db, FocusSessionTable), count(t, f.db, CountdownTable)}
	expectSlice(t, left, []int{0, 0, 0, 0})
}

// Not in Swift's tests: subscribers hear of every repository write once it
// is committed, and of none that fails.
func TestEfficiencyRepoWritesTellSubscribers(t *testing.T) {
	f := newEffFixture(t)
	var heard int
	cancel := f.db.Subscribe(func() { heard++ })
	defer cancel()
	h := addHabit(t, f.repo, AddHabitArgs{Name: "喝水"})
	checkIn(t, f.repo, h, d1115, domain.None[float64]())
	must(t, f.repo.UndoCheckin(ctx, h, d1115))
	must(t, f.repo.DeleteHabit(ctx, h))
	must(t, f.repo.SaveFocusSession(ctx, domain.NewFocusSession(1)))
	addCountdown(t, f.repo, AddCountdownArgs{Title: "x", Date: d1115})
	must(t, f.repo.InsertAll(ctx, nil, nil, nil, nil))
	expectEqual(t, heard, 7)
	// An id that is taken: the insert fails and nobody hears of it.
	_, err := f.repo.AddHabit(ctx, AddHabitArgs{ID: some(h), Name: "again"})
	expectTrue(t, err != nil, "adding a habit under a taken id fails")
	expectEqual(t, heard, 7)
}

// MARK: - EfficiencyCodecTests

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

// MARK: - With the Go server

// SyncIntegrationTests: "habits, check-ins, focus and countdowns sync both ways; deletes travel"
func TestSyncIntegrationEfficiency(t *testing.T) {
	phone, mac := twoDevices(t)
	email := newEmail()
	phone.signIn(t, email, true)
	mac.signIn(t, email, false)
	p, m := phone.eff, mac.eff

	h := addHabit(t, p, AddHabitArgs{Name: "喝水", GoalKind: domain.HabitGoalCount, Goal: some(8.0), Unit: "杯"})
	checkIn(t, p, h, d1115, domain.None[float64]())
	session := domain.NewFocusSession(phone.now.UnixMilli())
	session.EndedAt, session.Duration = phone.now.UnixMilli()+1_500_000, 1500
	must(t, p.SaveFocusSession(ctx, session))
	cd := addCountdown(t, p, AddCountdownArgs{Title: "生日", Kind: domain.CountdownBirthday, Date: domain.NewDay(1990, 3, 1),
		Repeats: domain.CountdownRepeatYearly})
	expectEqual(t, phone.sync(t).Pushed, 4)

	mac.sync(t)
	expectSlice(t, habitNames(habitsOf(t, mac.db)), []string{"喝水"})
	expectSlice(t, mapOf(checkinsOf(t, mac.db, some(h)), func(x domain.HabitCheckin) float64 { return x.Value }), []float64{1})
	expectSlice(t, mapOf(focusSessionsOf(t, mac.db), func(x domain.FocusSession) string { return x.ID }), []string{session.ID})
	expectSlice(t, mapOf(countdownsOf(t, mac.db), func(x domain.Countdown) string { return x.Title }), []string{"生日"})
	expectEqual(t, dirtyCountOf(t, mac.db), 0)

	// Edits from the Mac come back.
	mac.advance(1)
	checkIn(t, m, h, d1115, domain.None[float64]())
	must(t, m.SetCountdownPinned(ctx, cd, true))
	mac.sync(t)
	phone.sync(t)
	expectSlice(t, mapOf(checkinsOf(t, phone.db, some(h)), func(x domain.HabitCheckin) float64 { return x.Value }), []float64{2})
	pinned := countdownsOf(t, phone.db)
	expectTrue(t, len(pinned) > 0 && pinned[0].PinnedAt.OK, "the countdown is pinned on the phone")

	// Deletes travel, and the tombstones go once the server has them.
	phone.advance(2)
	must(t, p.DeleteHabit(ctx, h))
	must(t, p.DeleteFocusSession(ctx, session.ID))
	must(t, p.DeleteCountdown(ctx, cd))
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
	p, m := phone.eff, mac.eff
	h := addHabit(t, p, AddHabitArgs{Name: "跑步", GoalKind: domain.HabitGoalCount, Goal: some(5.0), Unit: "公里"})
	phone.sync(t)
	mac.sync(t)

	phone.advance(1)
	checkIn(t, p, h, d1115, some(3.0))
	mac.advance(2)
	checkIn(t, m, h, d1115, some(5.0))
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
