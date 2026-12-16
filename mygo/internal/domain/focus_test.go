// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/FocusTests.swift,
// case for case. Focus (效率模块). New in the Swift version, no Dart
// counterpart.

package domain

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

const focusT0 int64 = 1_800_000_000_000 // some moment, epoch ms

func focusMins(m int) int64 { return focusT0 + int64(m)*60_000 }
func focusSec(s int) int64  { return focusT0 + int64(s)*1000 }

var focusNewYork = func() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	return loc
}()

// focusMs is the epoch ms of a wall-clock time in loc (Shanghai unless
// given).
func focusMs(y, m, d, h, mi int, loc ...*time.Location) int64 {
	zone := testZone
	if len(loc) > 0 {
		zone = loc[0]
	}
	return NewLocalDateTime(y, m, d, h, mi).Time(zone).Unix() * 1000
}

// focusSessionOpts are the Swift helper's defaulted arguments; the zero
// value is a completed pomodoro without a task.
type focusSessionOpts struct {
	kind      FocusKind
	abandoned bool
	task      Opt[string]
}

// focusSession is the Swift tests' `session(start, minutes:…)`.
func focusSession(start int64, minutes int, opts ...focusSessionOpts) FocusSession {
	var o focusSessionOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	s := NewFocusSession(start)
	s.EndedAt = start + int64(minutes)*60_000
	s.Duration = minutes * 60
	s.Kind = o.kind
	s.Completed = !o.abandoned
	s.TaskID = o.task
	return s
}

func newFocusTimer() FocusTimer { return NewFocusTimer(StandardFocusSettings(), FocusPomodoro) }

func focusTimerWith(set func(*FocusSettings)) FocusTimer {
	s := StandardFocusSettings()
	set(&s)
	return NewFocusTimer(s, FocusPomodoro)
}

var (
	focusNoID         = None[string]()
	focusPhaseIdle    = FocusPhase{Kind: FocusIdle}
	focusPhaseRunning = FocusPhase{Kind: FocusFocusing}
)

// MARK: - Focus settings

// FocusSettingsTests.defaults
func TestFocusSettingsDefaults(t *testing.T) {
	s := StandardFocusSettings()
	expectTrue(t, s.PomodoroMinutes == 25 && s.ShortBreakMinutes == 5 && s.LongBreakMinutes == 15, "25, 5, 15")
	expectTrue(t, s.LongBreakEvery == 4 && !s.AutoStartNext, "every 4, no auto start")
	expectEqual(t, FocusSettingsStorageKey, "focus.settings")
}

// FocusSettingsTests.jsonRoundTripAndBadFieldsFallBack
func TestFocusSettingsJSONRoundTripAndBadFieldsFallBack(t *testing.T) {
	s := StandardFocusSettings()
	s.PomodoroMinutes, s.ShortBreakMinutes, s.LongBreakMinutes, s.LongBreakEvery, s.AutoStartNext = 50, 10, 20, 2, true
	expectEqual(t, DecodeFocusSettings(Some(s.JSON())), s)
	expectEqual(t, DecodeFocusSettings(None[string]()), StandardFocusSettings())
	expectEqual(t, DecodeFocusSettings(Some("not json")), StandardFocusSettings())
	odd := DecodeFocusSettings(Some(`{"pomodoroMinutes":"x","shortBreakMinutes":0,"longBreakMinutes":30,"extra":1}`))
	want := StandardFocusSettings()
	want.LongBreakMinutes = 30
	expectEqual(t, odd, want)
}

// MARK: - Focus session

// FocusSessionTests.idComesFromTheStart
func TestFocusSessionIDComesFromTheStart(t *testing.T) {
	expectEqual(t, NewFocusSession(focusT0).ID, FocusSessionID(focusT0))
	expectTrue(t, NewFocusSession(focusT0).ID != NewFocusSession(focusT0+1).ID, "another start, another id")
	expectEqual(t, len(NewFocusSession(focusT0).ID), 36)
}

// FocusSessionTests.onlyFinishedPomodorosCount
func TestFocusSessionOnlyFinishedPomodorosCount(t *testing.T) {
	expectTrue(t, focusSession(focusT0, 25).IsPomodoro(), "a finished pomodoro")
	expectTrue(t, !focusSession(focusT0, 25, focusSessionOpts{abandoned: true}).IsPomodoro(), "not an abandoned one")
	expectTrue(t, !focusSession(focusT0, 25, focusSessionOpts{kind: FocusStopwatch}).IsPomodoro(), "not a stopwatch")
}

// FocusSessionTests.unknownKindReadsAsPomodoro
func TestFocusSessionUnknownKindReadsAsPomodoro(t *testing.T) {
	var b struct {
		K FocusKind `json:"k"`
	}
	b.K = FocusStopwatch
	if err := json.Unmarshal([]byte(`{"k":9}`), &b); err != nil {
		t.Fatal(err)
	}
	expectEqual(t, b.K, FocusPomodoro)
}

// MARK: - Focus timer

// FocusTimerTests.aPomodoroWithAPause
func TestFocusTimerAPomodoroWithAPause(t *testing.T) {
	tm := newFocusTimer()
	expectTrue(t, tm.Phase() == focusPhaseIdle && tm.Remaining(focusT0) == Some(1500) && tm.Elapsed(focusT0) == 0, "idle, 25 minutes to go")
	tm.Start(focusT0, Some("task"), focusNoID)
	expectTrue(t, tm.Phase() == focusPhaseRunning && tm.IsRunning(), "focusing")
	expectEqual(t, tm.Remaining(focusMins(5)), Some(1200))
	expectEqual(t, tm.Progress(focusMins(5)), Some(0.2))
	expectEqual(t, tm.UpNext(), FocusStepShortBreak)
	tm.Pause(focusMins(10))
	expectTrue(t, tm.Phase() == FocusPhase{Kind: FocusPaused} && tm.Elapsed(focusMins(14)) == 600 && !tm.IsRunning(), "paused at 10")
	expectEqual(t, len(tm.Tick(focusMins(60))), 0) // paused: the clock doesn't run out
	tm.Resume(focusMins(15))
	expectEqual(t, tm.Remaining(focusMins(20)), Some(600))
	expectEqual(t, len(tm.Tick(focusSec(30*60-1))), 0)
	s := tm.Tick(focusMins(31))
	if len(s) != 1 {
		t.Fatalf("got %d sessions, want 1", len(s))
	}
	expectTrue(t, s[0].StartedAt == focusT0 && s[0].EndedAt == focusMins(30), "ended when it ran out, not when ticked")
	expectTrue(t, s[0].Duration == 1500 && s[0].Kind == FocusPomodoro && s[0].Completed && s[0].TaskID == Some("task"), "a full pomodoro")
	expectEqual(t, s[0].ID, FocusSessionID(focusT0))
	expectTrue(t, tm.Phase() == focusPhaseIdle && tm.UpNext() == FocusStepShortBreak && tm.CycleCount() == 1, "idle, a short break due")
	expectEqual(t, tm.Remaining(focusMins(31)), Some(300))
}

// FocusTimerTests.breaksWaitForATapWithoutAutoStart
func TestFocusTimerBreaksWaitForATapWithoutAutoStart(t *testing.T) {
	tm := newFocusTimer()
	tm.Start(focusT0, focusNoID, focusNoID)
	tm.Tick(focusMins(25))
	tm.StartBreak(focusMins(26))
	expectEqual(t, tm.Phase(), RestingPhase(FocusStepShortBreak))
	expectEqual(t, tm.Remaining(focusMins(28)), Some(180))
	expectEqual(t, tm.Progress(focusMins(27)), Some(0.2))
	tm.Pause(focusMins(28)) // breaks don't pause
	expectEqual(t, tm.Phase(), RestingPhase(FocusStepShortBreak))
	expectEqual(t, len(tm.Tick(focusMins(40))), 0)
	expectTrue(t, tm.Phase() == focusPhaseIdle && tm.UpNext() == FocusStepFocus, "idle, focus next")
}

// FocusTimerTests.everyFourthIsFollowedByTheLongBreak
func TestFocusTimerEveryFourthIsFollowedByTheLongBreak(t *testing.T) {
	tm := newFocusTimer()
	at := 0
	for i := 1; i <= 4; i++ {
		tm.Start(focusMins(at), focusNoID, focusNoID)
		brk := FocusStepShortBreak
		if i == 4 {
			brk = FocusStepLongBreak
		}
		expectEqual(t, tm.UpNext(), brk)
		expectEqual(t, len(tm.Tick(focusMins(at+25))), 1)
		at += 25
		tm.StartBreak(focusMins(at))
		expectEqual(t, tm.Phase(), RestingPhase(brk))
		tm.Tick(focusMins(at + 30))
		at += 30
	}
	expectEqual(t, tm.CycleCount(), 0)
	tm.Start(focusMins(at), focusNoID, focusNoID)
	expectEqual(t, tm.UpNext(), FocusStepShortBreak)
}

// FocusTimerTests.autoStartKeepsCyclingWhileAway
func TestFocusTimerAutoStartKeepsCyclingWhileAway(t *testing.T) {
	tm := focusTimerWith(func(s *FocusSettings) { s.AutoStartNext = true })
	tm.Start(focusT0, focusNoID, focusNoID)
	// 4 × 25 focus + 3 × 5 short = 115, then a long break of 15: the
	// fifth pomodoro starts at 130.
	s := tm.Tick(focusMins(131))
	var starts []int64
	for _, x := range s {
		starts = append(starts, x.StartedAt)
		expectTrue(t, x.Duration == 1500 && x.Completed, "a full pomodoro")
	}
	expectTrue(t, slices.Equal(starts, []int64{focusMins(0), focusMins(30), focusMins(60), focusMins(90)}), "four pomodoros")
	expectTrue(t, tm.Phase() == focusPhaseRunning && tm.StartedAt() == Some(focusMins(130)) && tm.CycleCount() == 0, "the fifth running")
	expectEqual(t, tm.Remaining(focusMins(131)), Some(24*60))
}

// FocusTimerTests.survivesBeingSavedAndReadBack
func TestFocusTimerSurvivesBeingSavedAndReadBack(t *testing.T) {
	tm := newFocusTimer()
	tm.Start(focusT0, Some("x"), focusNoID)
	tm.Pause(focusMins(5))
	tm.Resume(focusMins(10))
	data, err := json.Marshal(tm)
	if err != nil {
		t.Fatal(err)
	}
	var back FocusTimer
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	expectEqual(t, back, tm)
	// The app was killed; it comes back after the pomodoro would have ended.
	s := back.Tick(focusMins(90))
	expectTrue(t, len(s) == 1 && s[0].EndedAt == focusMins(30) && s[0].Duration == 1500 && s[0].TaskID == Some("x"),
		"the pomodoro ended at 30")
}

// FocusTimerTests.abandonRecordsOnlyFromFiveMinutes
func TestFocusTimerAbandonRecordsOnlyFromFiveMinutes(t *testing.T) {
	tm := newFocusTimer()
	tm.Start(focusT0, focusNoID, focusNoID)
	expectEqual(t, tm.Abandon(focusSec(299)), None[FocusSession]())
	expectTrue(t, tm.Phase() == focusPhaseIdle && tm.UpNext() == FocusStepFocus, "idle, focus next")

	tm.Start(focusT0, focusNoID, focusNoID)
	tm.Pause(focusMins(4))
	tm.Resume(focusMins(20))
	expectEqual(t, tm.Abandon(focusSec(20*60+59)), None[FocusSession]()) // 4:59 without the pause

	tm.Start(focusT0, focusNoID, focusNoID)
	tm.Pause(focusMins(3))
	tm.Resume(focusMins(10))
	s, ok := tm.Abandon(focusMins(12)).Get()
	expectTrue(t, ok && s.Duration == 300 && !s.Completed && s.EndedAt == focusMins(12), "5 minutes, not completed")
	expectTrue(t, ok && !s.IsPomodoro(), "not a 番茄")
	expectTrue(t, tm.CycleCount() == 0 && tm.UpNext() == FocusStepFocus, "no cycle")
}

// FocusTimerTests.completingEarly
func TestFocusTimerCompletingEarly(t *testing.T) {
	tm := newFocusTimer()
	tm.Start(focusT0, focusNoID, focusNoID)
	s, ok := tm.Complete(focusMins(20)).Get()
	expectTrue(t, ok && s.Duration == 1200 && s.Completed, "20 minutes, completed")
	expectTrue(t, tm.Phase() == focusPhaseIdle && tm.UpNext() == FocusStepShortBreak && tm.CycleCount() == 1, "a short break due")

	tm.Start(focusMins(30), focusNoID, focusNoID) // skips the break
	expectEqual(t, tm.Complete(focusMins(32)), None[FocusSession]())
	expectTrue(t, tm.Phase() == focusPhaseIdle && tm.UpNext() == FocusStepFocus && tm.CycleCount() == 1, "too short: no break, no cycle")
}

// FocusTimerTests.aFullPomodoroShorterThanTheMinimumIsStillRecorded
func TestFocusTimerAFullPomodoroShorterThanTheMinimumIsStillRecorded(t *testing.T) {
	tm := focusTimerWith(func(s *FocusSettings) { s.PomodoroMinutes = 2 })
	tm.Start(focusT0, focusNoID, focusNoID)
	s := tm.Tick(focusMins(2))
	expectTrue(t, len(s) > 0 && s[0].Duration == 120, "two minutes recorded")
}

// FocusTimerTests.skippingBreaks
func TestFocusTimerSkippingBreaks(t *testing.T) {
	tm := focusTimerWith(func(s *FocusSettings) { s.LongBreakEvery = 1 })
	tm.Start(focusT0, focusNoID, focusNoID)
	tm.Tick(focusMins(25))
	expectEqual(t, tm.UpNext(), FocusStepLongBreak)
	tm.SkipBreak(focusMins(26))
	expectTrue(t, tm.Phase() == focusPhaseIdle && tm.UpNext() == FocusStepFocus && tm.CycleCount() == 0, "skipped the long break")

	a := focusTimerWith(func(s *FocusSettings) { s.AutoStartNext = true })
	a.Start(focusT0, focusNoID, focusNoID)
	a.Tick(focusMins(26))
	expectEqual(t, a.Phase(), RestingPhase(FocusStepShortBreak))
	a.SkipBreak(focusMins(27))
	expectTrue(t, a.Phase() == focusPhaseRunning && a.StartedAt() == Some(focusMins(27)), "the next pomodoro at once")
	// Abandoning a break is skipping it.
	a.Tick(focusMins(52))
	expectTrue(t, a.Abandon(focusMins(53)) == None[FocusSession]() && a.Phase() == focusPhaseRunning && a.StartedAt() == Some(focusMins(53)),
		"abandoning the break starts the next pomodoro")
}

// FocusTimerTests.eventsOutOfPlaceAreIgnored
func TestFocusTimerEventsOutOfPlaceAreIgnored(t *testing.T) {
	tm := newFocusTimer()
	idleTimer := tm
	tm.Pause(focusT0)
	tm.Resume(focusT0)
	tm.SkipBreak(focusT0)
	tm.StartBreak(focusT0)
	expectTrue(t, tm.Complete(focusT0) == None[FocusSession]() && tm.Abandon(focusT0) == None[FocusSession](), "nothing to end")
	expectEqual(t, tm, idleTimer)
	tm.Start(focusT0, focusNoID, focusNoID)
	runningTimer := tm
	tm.Start(focusMins(1), focusNoID, focusNoID)
	tm.Resume(focusMins(1))
	tm.SetMode(FocusStopwatch)
	expectEqual(t, tm, runningTimer)
}

// FocusTimerTests.stopwatch
func TestFocusTimerStopwatch(t *testing.T) {
	tm := NewFocusTimer(StandardFocusSettings(), FocusStopwatch)
	expectTrue(t, tm.Length() == None[int]() && tm.Remaining(focusT0) == None[int]() && tm.Progress(focusT0) == None[float64](),
		"no length")
	tm.Start(focusT0, focusNoID, Some("h"))
	expectEqual(t, tm.UpNext(), FocusStepFocus)
	expectEqual(t, len(tm.Tick(focusMins(600))), 0) // never runs out
	tm.Pause(focusMins(30))
	tm.Resume(focusMins(40))
	expectEqual(t, tm.Elapsed(focusMins(50)), 40*60)
	s, ok := tm.Complete(focusMins(50)).Get()
	expectTrue(t, ok && s.Kind == FocusStopwatch && s.Duration == 2400 && s.HabitID == Some("h") && s.Completed, "40 minutes for h")
	expectTrue(t, ok && !s.IsPomodoro() && tm.Phase() == focusPhaseIdle && tm.UpNext() == FocusStepFocus, "not a 番茄; idle")
	// Too short.
	tm.Start(focusMins(60), focusNoID, focusNoID)
	expectEqual(t, tm.Complete(focusMins(64)), None[FocusSession]())
	// Abandoned stopwatch focus is kept from five minutes on.
	tm.Start(focusMins(70), focusNoID, focusNoID)
	expectEqual(t, tm.Abandon(focusMins(80)).V.Duration, 600)
}

// FocusTimerTests.switchingModes
func TestFocusTimerSwitchingModes(t *testing.T) {
	tm := newFocusTimer()
	tm.SetMode(FocusStopwatch)
	expectTrue(t, tm.Mode == FocusStopwatch && tm.Length() == None[int](), "a stopwatch has no length")
	tm.SetMode(FocusPomodoro)
	expectEqual(t, tm.Length(), Some(1500))
}

// MARK: - Focus statistics

// FocusStatsTests.todayAndTotal
func TestFocusStatsTodayAndTotal(t *testing.T) {
	deleted := NewFocusSession(focusMs(2026, 11, 15, 16, 0))
	deleted.Duration, deleted.DeletedAt = 999, Some[int64](1)
	s := []FocusSession{
		focusSession(focusMs(2026, 11, 15, 9, 0), 25),
		focusSession(focusMs(2026, 11, 15, 10, 0), 25, focusSessionOpts{abandoned: true}),
		focusSession(focusMs(2026, 11, 15, 14, 0), 40, focusSessionOpts{kind: FocusStopwatch}),
		focusSession(focusMs(2026, 11, 14, 9, 0), 25),
		deleted,
	}
	expectEqual(t, FocusSummaryOn(s, NewDay(2026, 11, 15), testZone), FocusSummary{Seconds: 90 * 60, Pomodoros: 1, Sessions: 3})
	expectEqual(t, FocusSummaryBetween(s, None[Day](), None[Day](), testZone), FocusSummary{Seconds: 115 * 60, Pomodoros: 2, Sessions: 4})
	expectEqual(t, FocusSummaryOn(s, NewDay(2026, 11, 16), testZone), FocusSummary{})
}

// FocusStatsTests.theDayDependsOnTheZoneGivenNotTheMachine
func TestFocusStatsTheDayDependsOnTheZoneGivenNotTheMachine(t *testing.T) {
	// 07:00 on the 16th in Shanghai is 18:00 on the 15th in New York.
	s := []FocusSession{focusSession(focusMs(2026, 11, 16, 7, 0), 25)}
	expectEqual(t, FocusSummaryOn(s, NewDay(2026, 11, 16), testZone).Sessions, 1)
	expectEqual(t, FocusSummaryOn(s, NewDay(2026, 11, 15), focusNewYork).Sessions, 1)
	expectEqual(t, s[0].Start(focusNewYork), NewLocalDateTime(2026, 11, 15, 18, 0))
}

// FocusStatsTests.aSessionCountsOnTheDayItStarted
func TestFocusStatsASessionCountsOnTheDayItStarted(t *testing.T) {
	s := []FocusSession{focusSession(focusMs(2026, 12, 31, 23, 50), 25)}
	expectEqual(t, FocusSummaryOn(s, NewDay(2026, 12, 31), testZone).Seconds, 1500)
	expectEqual(t, FocusSummaryOn(s, NewDay(2027, 1, 1), testZone).Seconds, 0)
}

func focusBarStarts(bars []FocusBar) []Day {
	var out []Day
	for _, b := range bars {
		out = append(out, b.Start)
	}
	return out
}

func focusBarSeconds(bars []FocusBar) []int {
	var out []int
	for _, b := range bars {
		out = append(out, b.Seconds)
	}
	return out
}

// FocusStatsTests.seriesByDayAcrossTheEndOfAMonth
func TestFocusStatsSeriesByDayAcrossTheEndOfAMonth(t *testing.T) {
	s := []FocusSession{
		focusSession(focusMs(2028, 2, 28, 9, 0), 25),
		focusSession(focusMs(2028, 2, 29, 9, 0), 25),
		focusSession(focusMs(2028, 2, 29, 20, 0), 30, focusSessionOpts{kind: FocusStopwatch}),
		focusSession(focusMs(2028, 3, 2, 9, 0), 25),
		focusSession(focusMs(2028, 3, 9, 9, 0), 25), // outside
	}
	bars := FocusSeries(s, NewDay(2028, 2, 28), NewDay(2028, 3, 2), FocusByDay, testZone)
	expectTrue(t, slices.Equal(focusBarStarts(bars), []Day{NewDay(2028, 2, 28), NewDay(2028, 2, 29), NewDay(2028, 3, 1), NewDay(2028, 3, 2)}),
		"a bar a day")
	expectTrue(t, slices.Equal(focusBarSeconds(bars), []int{1500, 3300, 0, 1500}), "seconds")
	var pomodoros []int
	for _, b := range bars {
		pomodoros = append(pomodoros, b.Pomodoros)
	}
	expectTrue(t, slices.Equal(pomodoros, []int{1, 1, 0, 1}), "pomodoros")
	expectEqual(t, len(FocusSeries(s, NewDay(2028, 3, 2), NewDay(2028, 3, 1), FocusByDay, testZone)), 0)
}

// FocusStatsTests.seriesByWeekStartsOnMonday
func TestFocusStatsSeriesByWeekStartsOnMonday(t *testing.T) {
	// 2026-12-28 is a Monday; the week runs into 2027.
	s := []FocusSession{
		focusSession(focusMs(2026, 12, 27, 9, 0), 10), // Sunday: the week before
		focusSession(focusMs(2026, 12, 28, 9, 0), 20),
		focusSession(focusMs(2027, 1, 3, 22, 0), 30), // Sunday: same week
		focusSession(focusMs(2027, 1, 4, 9, 0), 40),
	}
	bars := FocusSeries(s, NewDay(2026, 12, 27), NewDay(2027, 1, 4), FocusByWeek, testZone)
	expectTrue(t, slices.Equal(focusBarStarts(bars), []Day{NewDay(2026, 12, 21), NewDay(2026, 12, 28), NewDay(2027, 1, 4)}), "Mondays")
	expectTrue(t, slices.Equal(focusBarSeconds(bars), []int{600, 3000, 2400}), "seconds")
}

// FocusStatsTests.seriesByMonthIncludesEmptyMonths
func TestFocusStatsSeriesByMonthIncludesEmptyMonths(t *testing.T) {
	s := []FocusSession{focusSession(focusMs(2026, 11, 30, 9, 0), 10), focusSession(focusMs(2027, 1, 31, 9, 0), 20)}
	bars := FocusSeries(s, NewDay(2026, 11, 15), NewDay(2027, 1, 31), FocusByMonth, testZone)
	expectTrue(t, slices.Equal(focusBarStarts(bars), []Day{NewDay(2026, 11, 1), NewDay(2026, 12, 1), NewDay(2027, 1, 1)}), "the 1sts")
	expectTrue(t, slices.Equal(focusBarSeconds(bars), []int{600, 0, 1200}), "seconds")
}

// FocusStatsTests.byTaskAndByList
func TestFocusStatsByTaskAndByList(t *testing.T) {
	a, b, c := NewTask("a"), NewTask("b"), NewTask("c")
	a.ListID, b.ListID = "work", "work"
	tasks := []Task{a, b, c}
	task := func(id string) focusSessionOpts { return focusSessionOpts{task: Some(id)} }
	s := []FocusSession{
		focusSession(focusT0, 10, task("a")),
		focusSession(focusT0+1, 30, task("b")),
		focusSession(focusT0+2, 15, task("c")),
		focusSession(focusT0+3, 5),
		focusSession(focusT0+4, 5, task("gone")),
	}
	expectTrue(t, slices.Equal(FocusByTask(s), []FocusShare{
		{Some("b"), 1800}, {Some("c"), 900}, {Some("a"), 600}, {None[string](), 300}, {Some("gone"), 300},
	}), "by task")
	expectTrue(t, slices.Equal(FocusByList(s, tasks), []FocusShare{
		{Some("work"), 2400}, {Some(InboxListID), 900}, {None[string](), 600},
	}), "by list")
}

// FocusStatsTests.sessionsInARange
func TestFocusStatsSessionsInARange(t *testing.T) {
	s := []FocusSession{
		focusSession(focusMs(2026, 11, 14, 23, 59), 5),
		focusSession(focusMs(2026, 11, 15, 0, 0), 5),
		focusSession(focusMs(2026, 11, 16, 0, 0), 5),
	}
	expectEqual(t, len(FocusSessions(s, NewDay(2026, 11, 15), NewDay(2026, 11, 15), testZone)), 1)
}

// FocusStatsTests.timelineClipsToTheDay
func TestFocusStatsTimelineClipsToTheDay(t *testing.T) {
	paused := NewFocusSession(focusMs(2026, 11, 15, 9, 0))
	paused.EndedAt, paused.Duration = focusMs(2026, 11, 15, 10, 0), 1800
	s := []FocusSession{
		focusSession(focusMs(2026, 11, 15, 14, 0), 25),
		focusSession(focusMs(2026, 11, 14, 23, 40), 40), // into the 15th
		paused, // with a pause
		focusSession(focusMs(2026, 11, 15, 23, 50), 30), // into the 16th
		focusSession(focusMs(2026, 11, 16, 0, 0), 25),   // next day
		focusSession(focusMs(2026, 11, 14, 23, 0), 60),  // ends at midnight
	}
	items := FocusTimeline(s, NewDay(2026, 11, 15), testZone)
	var starts, ends []int
	for _, it := range items {
		starts = append(starts, it.StartMinute)
		ends = append(ends, it.EndMinute)
	}
	expectTrue(t, slices.Equal(starts, []int{0, 9 * 60, 14 * 60, 23*60 + 50}), "starts")
	expectTrue(t, slices.Equal(ends, []int{20, 10 * 60, 14*60 + 25, 1440}), "ends")
}

// MARK: - Focus additions

// FocusAdditionsTests.endsAt
func TestFocusAdditionsEndsAt(t *testing.T) {
	tm := newFocusTimer()
	expectEqual(t, tm.EndsAt(focusT0), None[int64]())
	tm.Start(focusT0, focusNoID, focusNoID)
	expectEqual(t, tm.EndsAt(focusT0), Some(focusMins(25)))
	tm.Pause(focusMins(5))
	expectEqual(t, tm.EndsAt(focusMins(6)), None[int64]())
	tm.Resume(focusMins(10))
	expectEqual(t, tm.EndsAt(focusMins(10)), Some(focusMins(30)))
	s := NewFocusTimer(StandardFocusSettings(), FocusStopwatch)
	s.Start(focusT0, focusNoID, focusNoID)
	expectEqual(t, s.EndsAt(focusT0), None[int64]())
}

// FocusAdditionsTests.endSoundDefaultsOn
func TestFocusAdditionsEndSoundDefaultsOn(t *testing.T) {
	expectTrue(t, StandardFocusSettings().EndSound, "on by default")
	expectTrue(t, DecodeFocusSettings(Some("{}")).EndSound, "on when missing")
	off := StandardFocusSettings()
	off.EndSound = false
	expectTrue(t, !DecodeFocusSettings(Some(off.JSON())).EndSound, "off reads back off")
}

// FocusAdditionsTests.soundsReadBack
func TestFocusAdditionsSoundsReadBack(t *testing.T) {
	d := DecodeFocusSettings(Some("{}"))
	expectEqual(t, d.FocusEndSound, "bowl")
	expectEqual(t, d.BreakEndSound, "marimba")
	expectEqual(t, d.AmbientSound, "")
	expectEqual(t, d.AmbientVolume, 50)
	s := StandardFocusSettings()
	s.FocusEndSound, s.BreakEndSound, s.AmbientSound, s.AmbientVolume = "harp", FocusSoundNone, "rain", 80
	expectEqual(t, DecodeFocusSettings(Some(s.JSON())), s)
	// What a later version might write is kept as it is (it plays the
	// default); a volume out of range takes the default or 100.
	odd := DecodeFocusSettings(Some(`{"focusEndSound":"gong","ambientVolume":0,"breakEndSound":3}`))
	expectEqual(t, odd.FocusEndSound, "gong")
	expectEqual(t, odd.BreakEndSound, "marimba")
	expectEqual(t, odd.AmbientVolume, 50)
	expectEqual(t, DecodeFocusSettings(Some(`{"ambientVolume":250}`)).AmbientVolume, 100)
	expectEqual(t, s.JSON(), `{"ambientSound":"rain","ambientVolume":80,"autoStartNext":false,"breakEndSound":"none",`+
		`"endSound":true,"focusEndSound":"harp","longBreakEvery":4,"longBreakMinutes":15,"pomodoroMinutes":25,"shortBreakMinutes":5}`)
}
