// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Reminders.swift.
//
// When a task's reminders go off, and what they are called. Ported from
// `app/lib/domain/reminders.dart`.
//
// A reminder is stored as minutes relative to the task's due moment: its
// due time, or the midnight that starts its day for an all-day task.
// Negative means before, as in iCalendar's TRIGGER, so 0 is 准时, -30 is
// 提前30分钟, and for an all-day task 540 is 当天 09:00 and -900 is
// 提前1天 09:00. Like task dates, reminders float with the device's clock:
// everything here is LocalDateTime; the scheduler turns it into a
// `time.Time`.
//
// Swift's defaulted parameters are explicit here:
//
//	reminderTime(day, nil, 540)                 ReminderTime(day, None[int](), 540)
//	reminderLabel(o, allDay: true)              ReminderLabel(o, true)
//	upcomingReminders(tasks, now)               UpcomingReminders(tasks, now, MaxScheduledReminders, nil)
//	ReminderEvent(taskId:at:title:body:)        NewReminderEvent(id, at, title, body)  // Kind is task
//	event.id(in: tz), notificationId(id, at, in: tz)  event.ID(loc), NotificationID(id, at, loc)

package domain

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// TimedReminderPresets are offered for a task with a time: 准时, 提前5分钟,
// 30分钟, 1小时, 1天.
var TimedReminderPresets = [...]int{0, -5, -30, -60, -1440}

// AllDayReminderPresets are offered for an all-day task: 当天 / 提前1天 /
// 提前2天 / 提前1周, at 09:00.
var AllDayReminderPresets = [...]int{540, -900, -2340, -9540}

// ReminderTime returns the moment a reminder goes off, in wall-clock time.
// Wall-clock arithmetic, so 提前1天 stays at the same time across DST.
func ReminderTime(dueDate Day, dueTime Opt[int], offset int) LocalDateTime {
	return dueDate.AtMinute(dueTime.Or(0) + offset)
}

func spanWords(minutes int) string {
	if minutes%10080 == 0 {
		return strconv.Itoa(minutes/10080) + "周"
	}
	d, h, m := minutes/1440, minutes%1440/60, minutes%60
	s := ""
	if d > 0 {
		s += strconv.Itoa(d) + "天"
	}
	if h > 0 {
		s += strconv.Itoa(h) + "小时"
	}
	if m > 0 {
		s += strconv.Itoa(m) + "分钟"
	}
	return s
}

func reminderClock(minuteOfDay int) string {
	return pad(minuteOfDay/60, 2) + ":" + pad(minuteOfDay%60, 2)
}

// ReminderLabel returns 准时 / 提前30分钟 / 提前1天 for a timed task; 当天
// 09:00 / 提前1天 09:00 for an all-day one.
func ReminderLabel(offset int, allDay bool) string {
	if allDay {
		days := floorDiv(offset, 1440)
		at := reminderClock(offset - days*1440)
		if days == 0 {
			return "当天 " + at
		}
		if days < 0 {
			return "提前" + spanWords(-days*1440) + " " + at
		}
		return strconv.Itoa(days) + "天后 " + at
	}
	if offset == 0 {
		return "准时"
	}
	if offset < 0 {
		return "提前" + spanWords(-offset)
	}
	return "延后" + spanWords(offset)
}

// SortedReminders returns the reminders in the order they go off, each
// once.
func SortedReminders(offsets []int) []int {
	out := slices.Clone(offsets)
	slices.Sort(out)
	return slices.Compact(out)
}

// RemindersSummary returns the reminders, in words, for the detail view.
func RemindersSummary(offsets []int, allDay bool) string {
	sorted := SortedReminders(offsets)
	labels := make([]string, len(sorted))
	for i, o := range sorted {
		labels[i] = ReminderLabel(o, allDay)
	}
	return strings.Join(labels, "、")
}

// ReminderKind is what a reminder is about. Tasks are the Flutter
// version's; habits and countdowns are the efficiency module's (see
// EfficiencyReminders.swift). Its value is Swift's raw value.
type ReminderKind string

const (
	ReminderKindTask      ReminderKind = "task"
	ReminderKindHabit     ReminderKind = "habit"
	ReminderKindCountdown ReminderKind = "countdown"
	// ReminderKindReview is the weekly review (设置 → AI 助手 → 周日晚上的回顾提醒):
	// opens 回顾.
	ReminderKindReview ReminderKind = "review"
)

// AllReminderKinds returns every kind, in order (Swift's `allCases`).
func AllReminderKinds() []ReminderKind {
	return []ReminderKind{ReminderKindTask, ReminderKindHabit, ReminderKindCountdown, ReminderKindReview}
}

// WeeklyReviewID is the id of the weekly review's notification
// (ReminderEvent.TaskID).
const WeeklyReviewID = "weekly"

// WeeklyReviewReminder returns Sunday, 20:00: “上周回顾已经准备好”, the next
// one after now.
func WeeklyReviewReminder(now LocalDateTime) ReminderEvent {
	sunday := now.Day().StartOfWeek() + 6
	if sunday.AtMinute(20*60) <= now {
		sunday += 7
	}
	return ReminderEvent{
		TaskID: WeeklyReviewID, At: sunday.AtMinute(20 * 60),
		Title: "上周回顾已经准备好", Body: "这一周完成了多少、还拖着哪些，点开看看", Kind: ReminderKindReview,
	}
}

// ReminderEvent is a reminder to hand to the system. Comparable with `==`.
//
// Kind's Swift default is task, which is not Go's zero value: build one
// with NewReminderEvent, or set Kind.
type ReminderEvent struct {
	// TaskID is the id of the task, or of the habit or countdown for those
	// kinds.
	TaskID string
	At     LocalDateTime
	Title  string
	Body   string
	Kind   ReminderKind
}

// NewReminderEvent returns a task's reminder (Kind is ReminderKindTask).
func NewReminderEvent(taskID string, at LocalDateTime, title, body string) ReminderEvent {
	return ReminderEvent{TaskID: taskID, At: at, Title: title, Body: body, Kind: ReminderKindTask}
}

// ID returns the notification's id: stable for the same task and minute,
// so rescheduling the same reminder leaves the system's copy alone. Same
// number the Dart version gave, so pending notifications it left can be
// matched. Habits and countdowns hash `habit:<id>` / `countdown:<id>`, so
// they never take a task's number. loc is the time zone `At` is in
// (Swift's default: the device's).
func (e ReminderEvent) ID(loc *time.Location) int {
	key := e.TaskID
	if e.Kind != ReminderKindTask {
		key = string(e.Kind) + ":" + e.TaskID
	}
	return NotificationID(key, e.At, loc)
}

// String describes the event, for debugging (Swift's description).
func (e ReminderEvent) String() string {
	kind := ""
	if e.Kind != ReminderKindTask {
		kind = string(e.Kind) + " "
	}
	return "ReminderEvent(" + kind + e.TaskID + " @ " + e.At.String() + ": " + e.Title + " / " + e.Body + ")"
}

// NotificationID is FNV-1a over the task id and the minute (since the Unix
// epoch, of at as an instant in loc), over UTF-16 units, cut to 31 bits
// (Android wants a positive 32-bit int, so it fits int on 32-bit platforms
// too). The same function as the Dart version, which used the local
// `DateTime`'s `millisecondsSinceEpoch ~/ 60000`.
func NotificationID(taskID string, at LocalDateTime, loc *time.Location) int {
	ms := at.Time(loc).UnixMilli()
	var h uint32 = 0x811c_9dc5
	for _, c := range utf16.Encode([]rune(taskID + "@" + strconv.FormatInt(ms/60000, 10))) {
		h ^= uint32(c)
		h *= 0x0100_0193
	}
	return int(h & 0x7fff_ffff)
}

// MaxScheduledReminders is how many reminders are handed over at once: the
// system keeps only so many pending notifications (iOS and macOS: 64), so
// only the soonest are; the rest follow as these fire and the app
// reschedules.
const MaxScheduledReminders = 48

// UpcomingReminders returns the reminders still to come for open tasks,
// soonest first (ties in the order of tasks), at most limit, with the ones
// put off with 稍后提醒 (snoozed: task id → when it comes back; may be nil).
func UpcomingReminders(tasks []Task, now LocalDateTime, limit int, snoozed map[string]LocalDateTime) []ReminderEvent {
	var out []ReminderEvent
	event := func(t Task, at LocalDateTime) ReminderEvent {
		title := foundationTrimmed(t.Title)
		if title == "" {
			title = "无标题"
		}
		return NewReminderEvent(t.ID, at, title, reminderBody(t, at.Day()))
	}
	for _, t := range tasks {
		due, ok := t.DueDate.Get()
		if !ok {
			continue
		}
		if t.Status != TaskStatusOpen || t.TrashedAt.OK || t.DeletedAt.OK {
			continue
		}
		seen := map[int]bool{}
		for _, offset := range t.Reminders {
			if seen[offset] {
				continue
			}
			seen[offset] = true
			if at := ReminderTime(due, t.DueTime, offset); at > now {
				out = append(out, event(t, at))
			}
		}
		if snooze, ok := snoozed[t.ID]; ok && snooze > now {
			out = append(out, event(t, snooze))
		}
	}
	// Stable, as Swift's sort is.
	slices.SortStableFunc(out, func(a, b ReminderEvent) int {
		switch {
		case a.At < b.At:
			return -1
		case a.At > b.At:
			return 1
		}
		return 0
	})
	return out[:min(limit, len(out))]
}

// reminderBody returns 今天, 下午3:00 · 带上电脑: worded for the day the
// reminder shows up.
func reminderBody(t Task, onDay Day) string {
	when := FullDueLabel(t.DueDate.V, t.DueTime, onDay, t.Duration)
	note := foundationTrimmed(reminderFirstLine(foundationTrimmed(t.Content)))
	if note == "" {
		return when
	}
	// 60 characters (Dart counted UTF-16 units, which could cut an emoji in half).
	if characterCount(note) > 60 {
		note = characterPrefix(note, 60) + "…"
	}
	return when + " · " + note
}

// reminderFirstLine returns s up to its first line break, as Swift's
// `split(separator: "\n")` finds it: by Character, so the "\n" of a
// "\r\n" (one Character) doesn't count.
func reminderFirstLine(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			return s[:i]
		}
	}
	return s
}
