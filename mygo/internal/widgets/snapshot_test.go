package widgets

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// at14 is now (Thursday 26 November 2026, 14:20) in UTC.
var at14 = now.Time(time.UTC)

func ms(t domain.LocalDateTime) int64 { return t.Time(time.UTC).UnixMilli() }

func standard() domain.FocusTimer {
	return domain.NewFocusTimer(domain.StandardFocusSettings(), domain.FocusPomodoro)
}

func TestTodayEntries(t *testing.T) {
	tasks := []domain.Task{
		task("old", due(today-1), prio(domain.PriorityHigh)),
		task("soon", due(today), at(15*60), rule("FREQ=DAILY")),
		task("tomorrow", due(today+1)),
	}
	s := Make(Input{Tasks: tasks, Now: at14, Location: time.UTC, Timer: standard()})
	if s.Version != SnapshotVersion || s.At != at14.UnixMilli() {
		t.Fatalf("head %d %d", s.Version, s.At)
	}
	var froms []int64
	for _, e := range s.Today.Entries {
		froms = append(froms, e.From)
	}
	want := []int64{at14.UnixMilli(), ms(today.AtMinute(15 * 60)), ms((today + 1).AtMinute(0)),
		ms((today + 2).AtMinute(0)), ms((today + 3).AtMinute(0)), ms((today + 4).AtMinute(0))}
	if !slices.Equal(froms, want) {
		t.Fatalf("froms %v, want %v", froms, want)
	}
	first := s.Today.Entries[0]
	if first.Day != "11月26日 周四" || first.Total != 2 || first.Overdue != 1 {
		t.Fatalf("first %+v", first)
	}
	old, soon := first.Lines[0], first.Lines[1]
	if old.ID != "old" || old.Priority != 3 || old.Time != "昨天" || !old.Overdue || old.Open != "widget:task:old" || old.Check != "完成 old" {
		t.Errorf("old %+v", old)
	}
	if soon.Time != "下午3:00" || soon.Overdue || !soon.Repeats {
		t.Errorf("soon %+v", soon)
	}
	// At 15:00 it turns red.
	if l := s.Today.Entries[1].Lines[1]; !l.Overdue || s.Today.Entries[1].Overdue != 2 {
		t.Errorf("at 15:00 %+v", s.Today.Entries[1])
	}
	// Tomorrow: the day turns over, yesterday's is two days old.
	tm := s.Today.Entries[2]
	if tm.Day != "11月27日 周五" || tm.Total != 3 {
		t.Errorf("tomorrow %+v", tm)
	}
	if s.Today.More != "还有 %d 项" || s.Today.Open != ClickToday || s.Today.Add != ClickAdd {
		t.Errorf("words %+v", s.Today)
	}
}

func TestTodayEmptyHasLines(t *testing.T) {
	s := Make(Input{Now: at14, Location: time.UTC, Timer: standard()})
	b, _ := json.Marshal(s.Today.Entries[0])
	// Kotlin reads "lines" as an array, never null.
	if want := `"lines":[]`; !json.Valid(b) || !strings.Contains(string(b), want) {
		t.Fatalf("%s", b)
	}
}

func TestFocusIdle(t *testing.T) {
	s := Make(Input{Now: at14, Location: time.UTC, Timer: standard()})
	f := s.Focus
	if f.Anchor != s.At || f.DayEnds != ms((today+1).AtMinute(0)) || f.NextDay.Pomodoros != "今日番茄 0 个" {
		t.Fatalf("focus %+v", f)
	}
	v := f.View
	if v.Phase != PhaseIdle || v.Title != "番茄专注" || v.Clock != (FocusClock{Mode: ClockStill, Ms: 25 * 60_000}) {
		t.Fatalf("idle %+v", v)
	}
	if v.Button == nil || *v.Button != (FocusButton{Action: ActionStart, Title: "开始专注"}) || v.Next != nil {
		t.Fatalf("button %+v", v.Button)
	}
	if v.Pomodoros != "今日番茄 0 个" || v.Duration != "今日专注 0分钟" {
		t.Fatalf("sums %+v", v.FocusSums)
	}
	// Pressed: 25 minutes counting down, then a pomodoro more and 休息一下.
	a := v.After
	if a == nil || a.Phase != PhaseFocusing || a.Title != "专注中" || a.Clock != (FocusClock{Mode: ClockDown, Ms: 25 * 60_000}) {
		t.Fatalf("after %+v", a)
	}
	if a.Button.Action != ActionPause || a.Button.Title != "暂停" {
		t.Fatalf("after's button %+v", a.Button)
	}
	n := a.Next
	if n == nil || n.Phase != PhaseIdle || n.Title != "休息一下" || n.Button.Action != ActionStartBreak || n.Button.Title != "开始休息" {
		t.Fatalf("next %+v", n)
	}
	if n.Pomodoros != "今日番茄 1 个" || n.Duration != "今日专注 25分钟" || n.Clock != (FocusClock{Mode: ClockStill, Ms: 5 * 60_000}) {
		t.Fatalf("next's sums %+v %+v", n.FocusSums, n.Clock)
	}
	// Paused from there: it carries the clock on; resumed, it counts down again.
	p := a.After
	if p == nil || p.Phase != PhasePaused || !p.Clock.Carry || p.Clock.Mode != ClockStill || p.Button.Action != ActionResume || p.Button.Title != "继续" {
		t.Fatalf("paused %+v", p)
	}
	if p.After != nil {
		t.Fatalf("too deep %+v", p.After)
	}
}

func TestFocusRunning(t *testing.T) {
	tm := standard()
	start := at14.UnixMilli() - 10*60_000
	tm.Start(start, domain.Some("t1"), domain.None[string]())
	tasks := []domain.Task{task("t1", titled("写周报"))}
	s := Make(Input{Tasks: tasks, Now: at14, Location: time.UTC, Timer: tm})
	v := s.Focus.View
	if v.Phase != PhaseFocusing || v.Task != "写周报" || v.Clock != (FocusClock{Mode: ClockDown, Ms: 15 * 60_000}) {
		t.Fatalf("running %+v", v)
	}
	// Runs out in 15 minutes: idle, a break due.
	if v.Next == nil || v.Next.Phase != PhaseIdle || v.Next.Pomodoros != "今日番茄 1 个" || v.Next.Task != "写周报" {
		t.Fatalf("next %+v", v.Next)
	}
	// Pausing keeps what's left.
	if p := v.After; p.Phase != PhasePaused || !p.Clock.Carry || p.Clock.Ms != 15*60_000 || p.After.Phase != PhaseFocusing || !p.After.Clock.Carry {
		t.Fatalf("pause %+v", p)
	}
	if s.Same(Make(Input{Tasks: tasks, Now: at14.Add(time.Minute), Location: time.UTC, Timer: tm})) {
		t.Fatal("a running timer is never the same a minute later")
	}
}

func TestFocusAutoStartCycles(t *testing.T) {
	tm := standard()
	tm.Settings.AutoStartNext = true
	tm.Start(at14.UnixMilli(), domain.None[string](), domain.None[string]())
	v := Make(Input{Now: at14, Location: time.UTC, Timer: tm}).Focus.View
	var phases []string
	for x := &v; x != nil; x = x.Next {
		phases = append(phases, x.Phase+"/"+x.Title)
	}
	want := []string{"focusing/专注中", "resting/短休息", "focusing/专注中", "resting/短休息"}
	if !slices.Equal(phases, want) {
		t.Fatalf("phases %v", phases)
	}
	if v.Next.Button.Action != ActionSkipBreak || v.Next.Button.Title != "跳过休息" {
		t.Fatalf("break's button %+v", v.Next.Button)
	}
}

func TestFocusStopwatch(t *testing.T) {
	tm := domain.NewFocusTimer(domain.StandardFocusSettings(), domain.FocusStopwatch)
	idle := Make(Input{Now: at14, Location: time.UTC, Timer: tm}).Focus.View
	if idle.Title != "正计时" || idle.Clock != (FocusClock{Mode: ClockStill}) || idle.After.Clock != (FocusClock{Mode: ClockUp}) {
		t.Fatalf("idle %+v / %+v", idle, idle.After)
	}
	tm.Start(at14.UnixMilli()-90_000, domain.None[string](), domain.None[string]())
	v := Make(Input{Now: at14, Location: time.UTC, Timer: tm}).Focus.View
	if v.Clock != (FocusClock{Mode: ClockUp, Ms: 90_000}) || v.Next != nil {
		t.Fatalf("running %+v", v)
	}
	tm.Pause(at14.UnixMilli())
	p := Make(Input{Now: at14, Location: time.UTC, Timer: tm}).Focus.View
	if p.Clock != (FocusClock{Mode: ClockStill, Ms: 90_000}) || p.After.Clock != (FocusClock{Mode: ClockUp, Ms: 90_000, Carry: true}) {
		t.Fatalf("paused %+v / %+v", p.Clock, p.After.Clock)
	}
}

func TestFocusTodaySums(t *testing.T) {
	end := at14.UnixMilli() - 3600_000
	sessions := []domain.FocusSession{
		{ID: "a", StartedAt: end - 25*60_000, EndedAt: end, Duration: 25 * 60, Kind: domain.FocusPomodoro, Completed: true},
		{ID: "b", StartedAt: end - 3*86_400_000, EndedAt: end - 3*86_400_000 + 60_000, Duration: 60 * 60, Kind: domain.FocusStopwatch, Completed: true},
	}
	v := Make(Input{Now: at14, Location: time.UTC, Timer: standard(), Sessions: sessions}).Focus.View
	if v.Pomodoros != "今日番茄 1 个" || v.Duration != "今日专注 25分钟" {
		t.Fatalf("%+v", v.FocusSums)
	}
}

func TestSameWhileNothingRuns(t *testing.T) {
	tasks := []domain.Task{task("a", due(today))}
	a := Make(Input{Tasks: tasks, Now: at14, Location: time.UTC, Timer: standard()})
	b := Make(Input{Tasks: tasks, Now: at14.Add(time.Minute), Location: time.UTC, Timer: standard()})
	if !a.Same(b) {
		t.Fatal("idle and the same tasks: same")
	}
	c := Make(Input{Tasks: append(tasks, task("b", due(today))), Now: at14, Location: time.UTC, Timer: standard()})
	if a.Same(c) {
		t.Fatal("another task: not the same")
	}
}

func TestHabitsEntries(t *testing.T) {
	habits := []domain.Habit{
		habit("water", "喝水", count(8, "杯"), func(h *domain.Habit) {
			h.Emoji, h.Color = domain.Some("💧"), domain.Some[int64](0xFF3E8BFF)
		}),
		habit("read", "读书"),
		// Friday, tomorrow.
		habit("friday", "周五的事", func(h *domain.Habit) { h.Frequency = domain.HabitWeekdays(5) }),
	}
	checkins := []domain.HabitCheckin{
		checkin("water", today, 4, domain.CheckinPartial),
		checkin("read", today, 1, domain.CheckinDone),
	}
	s := Make(Input{Habits: habits, Checkins: checkins, Now: at14, Location: time.UTC, Timer: standard()}).Habits
	if s.Title != "习惯" || s.Empty != "今天没有要打卡的习惯" || s.Label != "已打卡" || s.Open != ClickHabits {
		t.Errorf("words %+v", s)
	}
	var froms []int64
	for _, e := range s.Entries {
		froms = append(froms, e.From)
	}
	want := []int64{at14.UnixMilli(), ms((today + 1).AtMinute(0)), ms((today + 2).AtMinute(0)), ms((today + 3).AtMinute(0)),
		ms((today + 4).AtMinute(0))}
	if !slices.Equal(froms, want) {
		t.Fatalf("froms %v, want %v", froms, want)
	}
	lines := map[string]HabitLine{}
	for _, l := range s.Entries[0].Lines {
		lines[l.Name] = l
	}
	if e := s.Entries[0]; e.Done != 1 || e.Due != 2 || len(lines) != 2 {
		t.Fatalf("today %+v", e)
	}
	if l := lines["喝水"]; l != (HabitLine{Name: "喝水", Icon: "💧", Color: 0xFF3E8BFF, Progress: 0.5, Amount: "4/8杯", State: "未完成"}) {
		t.Errorf("water %+v", l)
	}
	// Without an emoji, the name's first character, as Swift's.
	if l := lines["读书"]; l != (HabitLine{Name: "读书", Icon: "读", Progress: 1, Done: true, State: "已完成"}) {
		t.Errorf("read %+v", l)
	}
	// Tomorrow nothing is checked in yet, and Friday's is due.
	if e := s.Entries[1]; e.Done != 0 || e.Due != 3 || len(e.Lines) != 3 || e.Lines[0].Done {
		t.Errorf("tomorrow %+v", e)
	}
}

// countdownAt reads the snapshot as Kotlin does (EfficiencyWidgets.kt):
// what the widget shows on day.
func countdownAt(s CountdownsSnapshot, picked string, day domain.Day) (item CountdownItem, span CountdownSpan, days int, ok bool) {
	find := func(id string) (CountdownItem, bool) {
		for _, c := range s.Items {
			if c.ID == id {
				return c, true
			}
		}
		return CountdownItem{}, false
	}
	item, ok = find(picked)
	if !ok {
		id := ""
		for _, f := range s.First {
			if f.From <= day {
				id = f.ID
			}
		}
		if item, ok = find(id); !ok {
			return item, span, 0, false
		}
	}
	ok = false
	for _, x := range item.Spans {
		if x.From <= day {
			span, ok = x, true
		}
	}
	return item, span, span.Days + span.Step*span.From.DaysTo(day), ok
}

// The snapshot says of every day what the widget would work out on it.
func TestCountdownsOnLaterDays(t *testing.T) {
	cs := []domain.Countdown{
		countdown("trip", "旅行", domain.CountdownDays, today+10),
		countdown("exam", "考试", domain.CountdownDays, today+3),
		countdown("today", "今天", domain.CountdownDays, today),
		countdown("gone", "过了", domain.CountdownDays, today-5),
		countdown("wed", "结婚纪念日", domain.CountdownAnniversary, domain.NewDay(2020, 5, 20)),
		countdown("baby", "出生", domain.CountdownAnniversary, today+40),
		countdown("rent", "交房租", domain.CountdownDays, domain.NewDay(2026, 1, 31), repeating(domain.CountdownRepeatMonthly)),
		countdown("mum", "妈妈生日", domain.CountdownBirthday, domain.NewDay(1960, 11, 30), repeating(domain.CountdownRepeatYearly)),
		countdown("spring", "春节", domain.CountdownHoliday, domain.NewDay(2026, 2, 17), repeating(domain.CountdownRepeatYearly),
			func(c *domain.Countdown) { c.Lunar = true }),
	}
	deleted := countdown("deleted", "删掉的", domain.CountdownDays, today+1)
	deleted.DeletedAt = domain.Some[int64](1)
	cs = append(cs, deleted)
	s := Make(Input{Countdowns: cs, Now: at14, Location: time.UTC, Timer: standard()}).Countdowns
	if len(s.Items) != 9 || s.Items[0].ID != "today" || s.First[0] != (CountdownFirst{From: today, ID: "today"}) {
		t.Fatalf("items %+v first %+v", s.Items, s.First)
	}
	for d := today; d <= today+CountdownDays; d++ {
		for _, picked := range []string{"", "trip", "exam", "today", "gone", "wed", "baby", "rent", "mum", "spring", "deleted"} {
			want := CountdownWidget(cs, domain.Some(picked), d).V
			item, span, days, ok := countdownAt(s, picked, d)
			if !ok || item.ID != want.ID || days != want.Days || span.Lead != want.Lead() || span.Date != want.DateText {
				t.Fatalf("%v, picked %q: %s %s %d %s, want %+v", d, picked, item.ID, span.Lead, days, span.Date, want)
			}
		}
	}
}

func TestCountdownsWords(t *testing.T) {
	c := countdown("spring", "春节", domain.CountdownHoliday, today+72, func(c *domain.Countdown) {
		c.Emoji, c.Color = domain.Some("🧧"), domain.Some[int64](0xFFE5484D)
	})
	s := Make(Input{Countdowns: []domain.Countdown{c}, Now: at14, Location: time.UTC, Timer: standard()}).Countdowns
	if s.Empty != "还没有倒数日" || s.Unit != "天" || s.Open != ClickCountdowns {
		t.Errorf("words %+v", s)
	}
	if got := s.Items[0]; got.Title != "🧧 春节" || got.Color != 0xFFE5484D || len(got.Spans) != 3 {
		t.Errorf("item %+v", got)
	}
	b, _ := json.Marshal(s)
	if want := `{"from":"2026-11-26","days":72,"step":-1,"lead":"还有","date":"2027年2月6日 周六"}`; !strings.Contains(string(b), want) {
		t.Errorf("%s", b)
	}
	// Kotlin reads arrays, never null.
	b, _ = json.Marshal(Make(Input{Now: at14, Location: time.UTC, Timer: standard()}))
	if strings.Contains(string(b), "null") {
		t.Errorf("%s", b)
	}
}

func TestSameHabitsAndCountdowns(t *testing.T) {
	in := Input{Habits: []domain.Habit{habit("read", "读书")}, Countdowns: []domain.Countdown{countdown("exam", "考试", domain.CountdownDays, today+3)},
		Now: at14, Location: time.UTC, Timer: standard()}
	a := Make(in)
	later := in
	later.Now = at14.Add(time.Minute)
	if !a.Same(Make(later)) {
		t.Fatal("a minute later: same")
	}
	checked := later
	checked.Checkins = []domain.HabitCheckin{checkin("read", today, 1, domain.CheckinDone)}
	if a.Same(Make(checked)) {
		t.Fatal("checked in: not the same")
	}
	moved := later
	moved.Countdowns = []domain.Countdown{countdown("exam", "考试", domain.CountdownDays, today+4)}
	if a.Same(Make(moved)) {
		t.Fatal("another day: not the same")
	}
	tomorrow := in
	tomorrow.Now = at14.Add(24 * time.Hour)
	if a.Same(Make(tomorrow)) {
		t.Fatal("tomorrow: not the same")
	}
}

func TestActions(t *testing.T) {
	got := ParseActions(`{"actions":[{"seq":3,"action":"pause","at":30},{"seq":2,"action":"done","taskId":"t","at":20}]}`)
	if len(got) != 2 || got[0].Seq != 2 || got[0].TaskID != "t" || got[0].IsFocus() || !got[1].IsFocus() || LastSeq(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if ParseActions("nope") != nil || LastSeq(nil) != 0 {
		t.Fatal("bad JSON")
	}
	tm := standard()
	ApplyFocus(&tm, ActionStart, 1000)
	ApplyFocus(&tm, ActionPause, 61_000)
	if tm.Phase().Kind != domain.FocusPaused || tm.Banked() != 60_000 {
		t.Fatalf("%+v", tm)
	}
}

func TestClicks(t *testing.T) {
	for id, want := range map[string]Click{
		ClickToday: {Kind: "today"}, ClickAdd: {Kind: "add"}, ClickFocus: {Kind: "focus"},
		ClickHabits: {Kind: "habits"}, ClickCountdowns: {Kind: "countdowns"},
		ClickTask("01J:x"): {Kind: "task", TaskID: "01J:x"},
	} {
		if got, ok := ParseClick(id); !ok || got != want {
			t.Errorf("%s: %+v %v", id, got, ok)
		}
	}
	for _, id := range []string{"0/task/t1", "widget:", "widget:task:", "widget:else"} {
		if _, ok := ParseClick(id); ok {
			t.Errorf("%s read", id)
		}
	}
}
