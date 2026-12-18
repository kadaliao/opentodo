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
// 今天 and 专注's words. Swift's 习惯 and 倒数日 widgets (habitsWidget,
// widgetCountdown) have no Android widget yet and aren't ported.

import (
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
