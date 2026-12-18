package widgets

// The snapshot Go hands Kotlin (homescreen.Widgets.Publish): everything the
// two widgets draw until the next one, with every text written here, so
// Kotlin only lays it out. As WidgetKit's timelines, it covers what changes
// by itself while no Go runs: 今天 has an entry for each moment a task turns
// due and for the next midnights; 专注's view says what follows when its
// countdown runs out (Next) and what a press of its button shows (After),
// worked out with the domain's FocusTimer, so the widget keeps going after
// the app is gone. Kotlin picks the entry or the view for the time it
// draws at and wakes itself for the next.

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// SnapshotVersion is the snapshot's format; Kotlin ignores one it doesn't
// know.
const SnapshotVersion = 1

// TodayLimit is how many task lines a 今天 entry carries: the most the
// largest widget shows (Swift's large widget).
const TodayLimit = 10

// MoreDays are the midnights after the next one that 今天 has entries for,
// so a widget left alone for a few days still turns over.
const MoreDays = 3

// Snapshot is what the widgets show, as of At.
type Snapshot struct {
	Version int           `json:"v"`
	At      int64         `json:"at"`
	Today   TodaySnapshot `json:"today"`
	Focus   FocusSnapshot `json:"focus"`
}

// TodaySnapshot is the 今天 widget's.
type TodaySnapshot struct {
	Title string `json:"title"`
	// Empty is said when there's nothing left today.
	Empty string `json:"empty"`
	// More is 还有 %d 项, with the count of what doesn't fit.
	More string `json:"more"`
	// AddLabel is the + button's accessibility label.
	AddLabel string `json:"addLabel"`
	// Open and Add are what a click on the title and on + open
	// (ClickID).
	Open    string       `json:"open"`
	Add     string       `json:"add"`
	Entries []TodayEntry `json:"entries"`
}

// TodayEntry is 今天 from a moment on (epoch ms) until the next entry's.
type TodayEntry struct {
	From int64 `json:"from"`
	// Day is 11月26日 周四.
	Day     string      `json:"day"`
	Total   int         `json:"total"`
	Overdue int         `json:"overdue"`
	Lines   []TodayLine `json:"lines"`
}

// TodayLine is a task's line.
type TodayLine struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Priority is 0 (none) to 3 (high), domain.Priority's numbers.
	Priority int    `json:"priority"`
	Time     string `json:"time,omitempty"`
	Overdue  bool   `json:"overdue,omitempty"`
	Repeats  bool   `json:"repeats,omitempty"`
	// Open is what a click on the line opens (ClickID); Check the circle's
	// accessibility label.
	Open  string `json:"open"`
	Check string `json:"check"`
}

// FocusSnapshot is the 专注 widget's.
type FocusSnapshot struct {
	Title string `json:"title"`
	Open  string `json:"open"`
	// Anchor is when View starts (epoch ms): its clock reads Clock.Ms then.
	Anchor int64     `json:"anchor"`
	View   FocusView `json:"view"`
	// DayEnds is the next midnight (epoch ms), after which a view that
	// started before it says NextDay's sums (nothing yet that day).
	DayEnds int64     `json:"dayEnds"`
	NextDay FocusSums `json:"nextDay"`
}

// FocusSums are today's sums, in words.
type FocusSums struct {
	// Pomodoros is 今日番茄 3 个; Duration 今日专注 1小时25分钟.
	Pomodoros string `json:"pomodoros"`
	Duration  string `json:"duration"`
}

// Clock modes.
const (
	// ClockDown counts down from Ms to zero, when Next follows.
	ClockDown = "down"
	// ClockUp counts up from Ms.
	ClockUp = "up"
	// ClockStill shows Ms and stays.
	ClockStill = "still"
)

// FocusClock is the big clock, from its view's start.
type FocusClock struct {
	Mode string `json:"mode"`
	// Ms is what it reads at the view's start, milliseconds.
	Ms int64 `json:"ms"`
	// Carry: it goes on from what the clock read when the button was
	// pressed (a pause, a resume), not from Ms.
	Carry bool `json:"carry,omitempty"`
}

// FocusButton is the widget's one button: an Action of actions.go and its
// title.
type FocusButton struct {
	Action string `json:"action"`
	Title  string `json:"title"`
}

// FocusView is what the 专注 widget shows from a moment on.
type FocusView struct {
	// Phase is idle, focusing, paused or resting.
	Phase string `json:"phase"`
	// Title is 番茄专注 / 正计时 / 专注中 / 已暂停 / 短休息 / 长休息 / 休息一下.
	Title string     `json:"title"`
	Clock FocusClock `json:"clock"`
	// Task is the title of the task focused on, "" for none.
	Task string `json:"task,omitempty"`
	FocusSums
	Button *FocusButton `json:"button,omitempty"`
	// After is what shows from a press of Button on, where Kotlin draws it
	// before Go has carried the press out (or while no Go runs); nil past
	// the depth worked out.
	After *FocusView `json:"after,omitempty"`
	// Next is what shows once a ClockDown clock runs out, from then on.
	Next *FocusView `json:"next,omitempty"`
}

// Phases.
const (
	PhaseIdle     = "idle"
	PhaseFocusing = "focusing"
	PhasePaused   = "paused"
	PhaseResting  = "resting"
)

// How far ahead the focus views go: runs out one after another (a timer
// on AutoStartNext cycles), and presses one after another (pause, then
// resume).
const (
	focusNextDepth  = 3
	focusAfterDepth = 2
)

// Input is what a snapshot is made of.
type Input struct {
	Tasks []domain.Task
	Lists []domain.TaskList
	// Timer is the focus timer; Sessions the focus records (today's sums,
	// the pomodoros a view's timer finishes are added).
	Timer    domain.FocusTimer
	Sessions []domain.FocusSession
	// Now is the moment it's made for; Location the time zone of the days.
	Now      time.Time
	Location *time.Location
}

// Make returns the snapshot of in.
func Make(in Input) Snapshot {
	loc := in.Location
	if loc == nil {
		loc = time.Local
	}
	at := in.Now.UnixMilli()
	return Snapshot{Version: SnapshotVersion, At: at, Today: makeToday(in, loc), Focus: makeFocus(in, at, loc)}
}

// JSON is the snapshot as Publish takes it.
func (s Snapshot) JSON() string {
	b, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(b)
}

// Same reports whether s and o show the same thing, though made at
// different moments: what Publish needn't be called for again.
func (s Snapshot) Same(o Snapshot) bool {
	if s.At == o.At {
		return s.JSON() == o.JSON()
	}
	// The focus views are relative to the moment they were made at: the
	// same only if nothing runs.
	a, b := s, o
	a.At, b.At = 0, 0
	a.Focus.Anchor, b.Focus.Anchor = 0, 0
	if s.Focus.View.Clock.Mode != ClockStill || o.Focus.View.Clock.Mode != ClockStill {
		return false
	}
	// 今天's first entry is "from now on": its moment doesn't matter.
	if len(a.Today.Entries) > 0 && len(b.Today.Entries) > 0 {
		a.Today.Entries = append([]TodayEntry{}, a.Today.Entries...)
		b.Today.Entries = append([]TodayEntry{}, b.Today.Entries...)
		a.Today.Entries[0].From, b.Today.Entries[0].From = 0, 0
	}
	return a.JSON() == b.JSON()
}

// MARK: - 今天

func makeToday(in Input, loc *time.Location) TodaySnapshot {
	now := domain.LocalDateTimeIn(in.Now, loc)
	s := TodaySnapshot{Title: "今天", Empty: "今天没有任务了", More: "还有 %d 项", AddLabel: "添加任务",
		Open: ClickToday, Add: ClickAdd}
	times := append([]domain.LocalDateTime{now}, WidgetRefreshTimes(in.Tasks, now, RefreshLimit)...)
	// The midnights after the next one.
	last := times[len(times)-1]
	for i := 2; i <= 1+MoreDays; i++ {
		if m := now.Day().AddDays(i).AtMinute(0); m > last {
			times = append(times, m)
		}
	}
	for i, t := range times {
		from := in.Now.UnixMilli()
		if i > 0 {
			from = t.Time(loc).UnixMilli()
		}
		w := TodayWidget(in.Tasks, in.Lists, t, TodayLimit, loc)
		e := TodayEntry{From: from, Day: DayTitle(w.Today), Total: w.Total, Overdue: w.Overdue, Lines: []TodayLine{}}
		for _, x := range w.Tasks {
			e.Lines = append(e.Lines, TodayLine{
				ID: x.ID, Title: x.Title, Priority: int(x.Priority), Time: x.TimeText.Or(""), Overdue: x.Overdue,
				Repeats: x.Repeats, Open: ClickTask(x.ID), Check: "完成 " + x.Title,
			})
		}
		s.Entries = append(s.Entries, e)
	}
	return s
}

// MARK: - 专注

func makeFocus(in Input, at int64, loc *time.Location) FocusSnapshot {
	titles := map[string]string{}
	for _, t := range in.Tasks {
		if t.DeletedAt.OK {
			continue
		}
		title := t.Title
		if strings.TrimSpace(title) == "" {
			title = "无标题"
		}
		titles[t.ID] = title
	}
	f := focusMaker{titles: titles, loc: loc}
	day := domain.DayIn(time.UnixMilli(at), loc)
	return FocusSnapshot{
		Title: "专注", Open: ClickFocus, Anchor: at,
		View:    f.view(in.Timer, at, in.Sessions, focusNextDepth, focusAfterDepth),
		DayEnds: day.AddDays(1).Start(loc).UnixMilli(),
		NextDay: focusSums(nil, day.AddDays(1), loc),
	}
}

type focusMaker struct {
	titles map[string]string
	loc    *time.Location
}

// view is the timer's view from ref on: what follows a countdown running
// out and a press of the button, next and after levels deep.
func (f focusMaker) view(t domain.FocusTimer, ref int64, sessions []domain.FocusSession, next, after int) FocusView {
	v := FocusView{Phase: focusPhase(t), Title: FocusPhaseTitle(t), Clock: focusClock(t, ref)}
	if id, ok := t.TaskID.Get(); ok {
		v.Task = f.titles[id]
	}
	v.FocusSums = focusSums(sessions, domain.DayIn(time.UnixMilli(ref), f.loc), f.loc)
	if action := FocusButtonAction(t); action != "" {
		v.Button = &FocusButton{Action: action, Title: FocusActionTitle(action)}
		if after > 0 {
			x := t
			recorded := ApplyFocus(&x, action, ref)
			a := f.view(x, ref, appendSession(sessions, recorded), next, after-1)
			// A pause or a resume goes on from where the clock was.
			a.Clock.Carry = action == ActionPause || action == ActionResume
			v.After = &a
		}
	}
	if v.Clock.Mode == ClockDown && next > 0 {
		end := ref + v.Clock.Ms
		x := t
		recorded := x.Tick(end)
		n := f.view(x, end, append(append([]domain.FocusSession{}, sessions...), recorded...), next-1, after)
		v.Next = &n
	}
	return v
}

func appendSession(sessions []domain.FocusSession, s domain.Opt[domain.FocusSession]) []domain.FocusSession {
	if !s.OK {
		return sessions
	}
	return append(append([]domain.FocusSession{}, sessions...), s.V)
}

func focusPhase(t domain.FocusTimer) string {
	switch t.Phase().Kind {
	case domain.FocusFocusing:
		return PhaseFocusing
	case domain.FocusPaused:
		return PhasePaused
	case domain.FocusResting:
		return PhaseResting
	}
	return PhaseIdle
}

// focusClock is the clock at ref: what's left of a pomodoro or a break,
// what a stopwatch has counted, the length of what's next while idle.
func focusClock(t domain.FocusTimer, ref int64) FocusClock {
	length, hasLength := t.Length().Get()
	switch t.Phase().Kind {
	case domain.FocusIdle:
		return FocusClock{Mode: ClockStill, Ms: int64(length) * 1000}
	case domain.FocusPaused:
		if hasLength {
			return FocusClock{Mode: ClockStill, Ms: max(int64(length)*1000-t.Banked(), 0)}
		}
		return FocusClock{Mode: ClockStill, Ms: t.Banked()}
	}
	if end, ok := t.EndsAt(ref).Get(); ok {
		return FocusClock{Mode: ClockDown, Ms: max(end-ref, 0)}
	}
	return FocusClock{Mode: ClockUp, Ms: t.Banked() + max(ref-t.RunningSince().Or(ref), 0)}
}

func focusSums(sessions []domain.FocusSession, day domain.Day, loc *time.Location) FocusSums {
	sum := domain.FocusSummaryOn(sessions, day, loc)
	return FocusSums{Pomodoros: "今日番茄 " + strconv.Itoa(sum.Pomodoros) + " 个", Duration: "今日专注 " + FocusDurationText(sum.Seconds)}
}

// FocusPhaseTitle is over the clock: 番茄专注 / 正计时 / 专注中 / 已暂停 /
// 短休息 / 长休息 / 休息一下 (as the 专注 screen's, internal/app).
func FocusPhaseTitle(t domain.FocusTimer) string {
	switch t.Phase().Kind {
	case domain.FocusIdle:
		if t.UpNext().IsBreak() {
			return "休息一下"
		}
		if t.Mode == domain.FocusStopwatch {
			return "正计时"
		}
		return "番茄专注"
	case domain.FocusFocusing:
		return "专注中"
	case domain.FocusPaused:
		return "已暂停"
	}
	if t.Phase().Break == domain.FocusStepLongBreak {
		return "长休息"
	}
	return "短休息"
}

// FocusButtonAction is the widget's button for the timer: the 专注
// screen's main one (开始专注, 开始休息, 暂停, 继续, 跳过休息).
func FocusButtonAction(t domain.FocusTimer) string {
	switch t.Phase().Kind {
	case domain.FocusIdle:
		if t.UpNext().IsBreak() {
			return ActionStartBreak
		}
		return ActionStart
	case domain.FocusFocusing:
		return ActionPause
	case domain.FocusPaused:
		return ActionResume
	}
	return ActionSkipBreak
}

// FocusActionTitle is a button's title, as the 专注 screen's.
func FocusActionTitle(action string) string {
	switch action {
	case ActionStart:
		return "开始专注"
	case ActionStartBreak:
		return "开始休息"
	case ActionPause:
		return "暂停"
	case ActionResume:
		return "继续"
	case ActionSkipBreak:
		return "跳过休息"
	}
	return ""
}
