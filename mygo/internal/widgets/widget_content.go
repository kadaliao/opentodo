// Package widgets is what Android's home-screen widgets show and do
// (docs/mygo.md, "Android 桌面小组件"): the content, worked out from plain
// values as Swift's widgets work theirs out (widget_content.go, ported
// from OpenTodoSystem/WidgetContent.swift), the snapshot handed to Kotlin
// with every text already written (snapshot.go), and the buttons pressed
// on a widget as Kotlin queued them (actions.go). It doesn't reference
// MyGo: the Kotlin and its Go interface are the native module in
// internal/widgets/homescreen, the app's side in internal/app/widgets.go.
package widgets

// Ported from apple/OpenTodoKit/Sources/OpenTodoSystem/WidgetContent.swift:
// 今天, 习惯, 倒数日 and 专注's words. WidgetStore isn't: Android's widgets
// don't read the database, they draw the snapshot (snapshot.go).

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - 今天

// Task is one task line of the today widget (Swift's WidgetTask).
type Task struct {
	ID       string
	Title    string
	Priority domain.Priority
	// TimeText is 下午3:00 / 上午10:00-11:00 for today's, 昨天 / 11月20日
	// for an overdue day; None for one due today without a time.
	TimeText domain.Opt[string]
	Overdue  bool
	Repeats  bool
	// ListName is the list's name, for the bigger sizes ("收集箱" for the
	// inbox).
	ListName string
}

// Today is the today widget's content (Swift's TodayWidget).
type Today struct {
	// Tasks are the first few, in the order the 今天 view lists them.
	Tasks []Task
	// Total is how many open tasks 今天 has in all (for 还有 N 项).
	Total int
	// Overdue is how many of them are overdue.
	Overdue int
	Today   domain.Day
}

// More is 还有 N 项 under a full widget.
func (w Today) More() int { return w.Total - len(w.Tasks) }

// TodayWidget returns the 今天 view's open tasks — overdue ones and those
// due today, spans that have started included — in the view's own order
// (已过期 first, then by time), the first limit of them as widget lines.
// loc is BuildSections' (the days 已完成 lists under; it changes nothing
// here but must not be nil).
func TodayWidget(tasks []domain.Task, lists []domain.TaskList, now domain.LocalDateTime, limit int, loc *time.Location) Today {
	byID := make(map[string]domain.TaskList, len(lists))
	for _, l := range lists {
		if _, ok := byID[l.ID]; !ok {
			byID[l.ID] = l
		}
	}
	var open []domain.Task
	for _, s := range domain.BuildSections(domain.SmartView(domain.SmartKindToday), tasks, byID, now, domain.ViewOptions{}, loc) {
		if s.Finished {
			continue
		}
		for _, t := range s.Tasks {
			if domain.IsOpen(t) {
				open = append(open, t)
			}
		}
	}
	w := Today{Total: len(open), Today: now.Day()}
	for i, t := range open {
		if domain.IsOverdue(t, now) {
			w.Overdue++
		}
		if i >= max(limit, 0) {
			continue
		}
		title := t.Title
		if title == "" {
			title = "无标题"
		}
		w.Tasks = append(w.Tasks, Task{
			ID: t.ID, Title: title, Priority: t.Priority, TimeText: WidgetTimeText(t, now),
			Overdue: domain.IsOverdue(t, now), Repeats: t.RepeatRule.OK, ListName: domain.ListName(t.ListID, byID),
		})
	}
	return w
}

// WidgetTimeText is the time beside a line: the day for one from an earlier
// day (with its time), the time or span for today's, nothing for today's
// all-day ones.
func WidgetTimeText(t domain.Task, now domain.LocalDateTime) domain.Opt[string] {
	due, ok := t.DueDate.Get()
	if !ok {
		return domain.None[string]()
	}
	if due < now.Day() && domain.LastDueDay(t) < now.Day() {
		return domain.Some(domain.DueLabel(due, t.DueTime, now.Day(), domain.None[int]()))
	}
	tm, ok := t.DueTime.Get()
	if !ok {
		return domain.None[string]()
	}
	if d, ok := t.Duration.Get(); ok && d > 0 {
		return domain.Some(domain.TimeRangeLabel(tm, tm+d))
	}
	return domain.Some(domain.TimeLabel(tm))
}

// RefreshLimit is WidgetRefreshTimes' limit by default (WidgetKit wants a
// short timeline).
const RefreshLimit = 24

// WidgetRefreshTimes returns when the today widget changes by itself, after
// now: the moments today's timed tasks become due (a span: when it ends) —
// they turn red — and the next midnight, when the day turns over. Earliest
// first, each once, at most limit.
func WidgetRefreshTimes(tasks []domain.Task, now domain.LocalDateTime, limit int) []domain.LocalDateTime {
	times := map[domain.LocalDateTime]bool{now.Day().AddDays(1).AtMinute(0): true}
	for _, t := range tasks {
		if !domain.IsOpen(t) {
			continue
		}
		due, ok := t.DueDate.Get()
		tm, ok2 := t.DueTime.Get()
		if !ok || !ok2 {
			continue
		}
		moment := domain.SpanEnd(due, t.DueTime, t.Duration).Or(due.AtMinute(tm))
		if now < moment && moment.Day() <= now.Day().AddDays(1) {
			times[moment] = true
		}
	}
	out := make([]domain.LocalDateTime, 0, len(times))
	for t := range times {
		out = append(out, t)
	}
	slices.Sort(out)
	return out[:min(len(out), max(limit, 0))]
}

// MARK: - 习惯

// Habit is one line of the 习惯 widget (Swift's WidgetHabit).
type Habit struct {
	ID    string
	Name  string
	Emoji domain.Opt[string]
	// Color is ARGB, as stored.
	Color domain.Opt[int64]
	// Progress is 0…1: done is 1, a count partway is its share.
	Progress float64
	Done     bool
	// AmountText is 3/8杯 for a count; None for a single check-in.
	AmountText domain.Opt[string]
}

// Habits is the 习惯 widget's content (Swift's HabitsWidget).
type Habits struct {
	Habits []Habit
	Done   int
	Due    int
}

// HabitsWidget returns today's habits as the check-in page lists them (by
// section), each with how far along today is.
func HabitsWidget(habits []domain.Habit, checkins []domain.HabitCheckin, today domain.Day) Habits {
	byHabit := map[string]domain.HabitCheckin{}
	for _, c := range checkins {
		if c.Day != today || c.DeletedAt.OK {
			continue
		}
		if _, ok := byHabit[c.HabitID]; !ok {
			byHabit[c.HabitID] = c
		}
	}
	var w Habits
	for _, g := range domain.TodayHabits(habits, checkins, today) {
		for _, h := range g.Habits {
			checkin := domain.None[domain.HabitCheckin]()
			c, ok := byHabit[h.ID]
			if ok {
				checkin = domain.Some(c)
			}
			line := Habit{ID: h.ID, Name: h.Name, Emoji: h.Emoji, Color: h.Color}
			switch st := domain.DayState(h, today, checkin, today); st.Kind {
			case domain.HabitDayDone:
				line.Progress, line.Done = 1, true
			case domain.HabitDayPartial:
				line.Progress = st.Fraction
			}
			if h.GoalKind == domain.HabitGoalCount {
				line.AmountText = domain.Some(trimmed(c.Value) + "/" + trimmed(h.Goal) + h.Unit)
			}
			w.Habits = append(w.Habits, line)
		}
	}
	w.Done, w.Due = domain.DayCompletion(habits, checkins, today)
	return w
}

// trimmed is an amount with at most one decimal: 8, 2.5.
func trimmed(x float64) string {
	if x == math.Round(x) {
		return strconv.FormatFloat(x, 'f', 0, 64)
	}
	return strconv.FormatFloat(x, 'f', 1, 64)
}

// MARK: - 倒数日

// Countdown is what the 倒数日 widget shows (Swift's WidgetCountdown).
type Countdown struct {
	ID    string
	Title string
	Emoji domain.Opt[string]
	Color domain.Opt[int64]
	// Days is the big number.
	Days int
	// Past: 已经 rather than 还有.
	Past bool
	// DateText is 2027年2月6日 周六 (and the lunar date for a lunar one).
	DateText string
}

// Lead is 还有 / 就是 (the day itself) / 已经.
func (c Countdown) Lead() string {
	if c.Past {
		return "已经"
	}
	if c.Days == 0 {
		return "就是"
	}
	return "还有"
}

// CountdownWidget returns the countdown a widget shows: the one picked (if
// it still exists), else the first of the countdowns page (pinned, then the
// nearest). Swift's widgetCountdown.
func CountdownWidget(countdowns []domain.Countdown, picked domain.Opt[string], today domain.Day) domain.Opt[Countdown] {
	sorted := domain.SortCountdowns(countdowns, today)
	if len(sorted) == 0 {
		return domain.None[Countdown]()
	}
	i := slices.IndexFunc(sorted, func(c domain.Countdown) bool { return domain.Some(c.ID) == picked })
	return countdownOn(sorted[max(i, 0)], today)
}

// countdownOn is what a widget shows of c on a day.
func countdownOn(c domain.Countdown, today domain.Day) domain.Opt[Countdown] {
	return domain.MapOpt(domain.CountdownStatusOn(c, today), func(s domain.CountdownStatus) Countdown {
		y, m, d := s.Target.Parts()
		date := strconv.Itoa(y) + "年" + strconv.Itoa(m) + "月" + strconv.Itoa(d) + "日 " + domain.WeekdayName(s.Target)
		if l, ok := domain.ToLunar(s.Target).Get(); ok && c.Lunar {
			date += " · 农历" + domain.LunarMonthName(l.Month, l.Leap) + domain.LunarDayName(l.Day)
		}
		return Countdown{ID: c.ID, Title: c.Title, Emoji: c.Emoji, Color: c.Color, Days: s.Days, Past: s.Past, DateText: date}
	})
}

// MARK: - 专注

// FocusDurationText is 1小时25分钟 / 25分钟 / 0分钟: today's focus time in
// words.
func FocusDurationText(seconds int) string {
	minutes := max(seconds, 0) / 60
	h, m := minutes/60, minutes%60
	if h > 0 {
		if m > 0 {
			return strconv.Itoa(h) + "小时" + strconv.Itoa(m) + "分钟"
		}
		return strconv.Itoa(h) + "小时"
	}
	return strconv.Itoa(m) + "分钟"
}

// DayTitle is 11月26日 周四 (Swift's WidgetLook.dayTitle).
func DayTitle(d domain.Day) string {
	return strconv.Itoa(d.Month()) + "月" + strconv.Itoa(d.Day()) + "日 " + domain.WeekdayName(d)
}
