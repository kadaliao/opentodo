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
