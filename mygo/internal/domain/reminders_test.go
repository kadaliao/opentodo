// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/RemindersTests.swift
// (itself ported from app/test/reminders_test.dart, case for case).

package domain

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// reminderTaskOpts are the Swift test's task(…) arguments after the title.
type reminderTaskOpts struct {
	due       string // "" for none
	time      Opt[int]
	status    TaskStatus
	trashedAt Opt[int64]
	reminders []int
	content   string
}

// reminderTask is like `task` in app/test/views_test.dart: the title
// doubles as the id.
func reminderTask(title string, o reminderTaskOpts) Task {
	t := NewTask(title)
	t.Title = title
	t.Content = o.content
	if o.due != "" {
		t.DueDate = Some(MustParseDay(o.due))
	}
	t.DueTime = o.time
	t.Status = o.status
	t.Reminders = o.reminders
	t.TrashedAt = o.trashedAt
	return t
}

var remindersDay16 = NewDay(2026, 11, 16)

// RemindersTests.whenItGoesOff: "when a reminder goes off"
func TestRemindersWhenItGoesOff(t *testing.T) {
	expectEqual(t, ReminderTime(remindersDay16, Some(900), 0), NewLocalDateTime(2026, 11, 16, 15, 0))
	expectEqual(t, ReminderTime(remindersDay16, Some(900), -30), NewLocalDateTime(2026, 11, 16, 14, 30))
	expectEqual(t, ReminderTime(remindersDay16, Some(900), -1440), NewLocalDateTime(2026, 11, 15, 15, 0))
	// All day: from the start of the day.
	expectEqual(t, ReminderTime(remindersDay16, None[int](), 540), NewLocalDateTime(2026, 11, 16, 9, 0))
	expectEqual(t, ReminderTime(remindersDay16, None[int](), -900), NewLocalDateTime(2026, 11, 15, 9, 0))
	expectEqual(t, ReminderTime(remindersDay16, None[int](), -9540), NewLocalDateTime(2026, 11, 9, 9, 0))
}

// RemindersTests.labels: "labels"
func TestRemindersLabels(t *testing.T) {
	timed := func(o int) string { return ReminderLabel(o, false) }
	allDay := func(o int) string { return ReminderLabel(o, true) }
	var labels []string
	for _, o := range TimedReminderPresets {
		labels = append(labels, timed(o))
	}
	expectTrue(t, slices.Equal(labels, []string{"准时", "提前5分钟", "提前30分钟", "提前1小时", "提前1天"}), "timed presets")
	expectEqual(t, timed(-90), "提前1小时30分钟")
	expectEqual(t, timed(-10080), "提前1周")
	expectEqual(t, timed(-2880-120), "提前2天2小时")
	labels = nil
	for _, o := range AllDayReminderPresets {
		labels = append(labels, allDay(o))
	}
	expectTrue(t, slices.Equal(labels, []string{"当天 09:00", "提前1天 09:00", "提前2天 09:00", "提前1周 09:00"}), "all-day presets")
	expectEqual(t, allDay(-1440+20*60+30), "提前1天 20:30")
	expectEqual(t, RemindersSummary([]int{-30, 0, -30}, false), "提前30分钟、准时")
}

// RemindersTests.notificationIds: "notification ids are stable per task and minute"
func TestRemindersNotificationIDs(t *testing.T) {
	tz := mustLocation(t, "Asia/Shanghai")
	at := NewLocalDateTime(2026, 11, 16, 15, 0)
	// A moment 30 seconds later is the same minute.
	later := LocalDateTimeIn(at.Time(tz).Add(30*time.Second), tz)
	expectEqual(t, NotificationID("a", at, tz), NotificationID("a", later, tz))
	expectTrue(t, NotificationID("a", at, tz) != NotificationID("b", at, tz), "another task, another id")
	expectTrue(t, NotificationID("a", at, tz) != NotificationID("a", at+1, tz), "another minute, another id")
	id := NotificationID("a", at, tz)
	expectTrue(t, id >= 0 && id <= 0x7fff_ffff, "31 bits")
	// The Dart version's number for the same task and minute
	// (FNV-1a of "a@29913540", 15:00 China time in epoch minutes).
	expectEqual(t, NotificationID("a", at, tz), remindersFNV1a31("a@29913540"))
	expectEqual(t, NewReminderEvent("a", at, "", "").ID(tz), NotificationID("a", at, tz))
}

// RemindersTests.notificationIdsMatchDart: "notification ids match the Flutter version's numbers"
// (parameterized). Printed by the Dart
// `notificationId(taskId, DateTime.fromMillisecondsSinceEpoch(ms))`, so the
// Flutter version's pending notifications are found by id.
func TestRemindersNotificationIDsMatchDart(t *testing.T) {
	for _, c := range []struct {
		taskID   string
		ms       int64
		expected int
	}{
		{"task-1", 1_795_000_000_000, 1_809_615_429},
		{"0193a1b2-0000-7000-8000-000000000000", 1_764_140_400_000, 1_484_228_159},
		{"中文😀", 1_800_000_060_000, 488_086_208},
	} {
		t.Run(c.taskID+"@"+strconv.FormatInt(c.ms, 10), func(t *testing.T) {
			for _, zone := range []string{"Asia/Shanghai", "America/New_York", "UTC"} {
				tz := mustLocation(t, zone)
				at := LocalDateTimeIn(time.UnixMilli(c.ms), tz)
				if got := NotificationID(c.taskID, at, tz); got != c.expected {
					t.Errorf("%s: got %d, want %d", zone, got, c.expected)
				}
			}
		})
	}
}

// RemindersTests.upcoming: "upcoming reminders: open tasks with reminders still to come, soonest first"
func TestRemindersUpcoming(t *testing.T) {
	now := NewLocalDateTime(2026, 11, 15, 10, 0)
	events := UpcomingReminders([]Task{
		reminderTask("开会", reminderTaskOpts{due: "2026-11-15", time: Some(15 * 60), reminders: []int{0, -30}, content: "带上电脑\n第二行"}),
		reminderTask("交房租", reminderTaskOpts{due: "2026-11-16", reminders: []int{-900, 540}}),
		reminderTask("没提醒", reminderTaskOpts{due: "2026-11-15", time: Some(16 * 60)}),
		reminderTask("过去了", reminderTaskOpts{due: "2026-11-15", time: Some(9 * 60), reminders: []int{0}}),
		reminderTask("做完了", reminderTaskOpts{due: "2026-11-15", time: Some(15 * 60), status: TaskStatusDone, reminders: []int{0}}),
		reminderTask("删了", reminderTaskOpts{due: "2026-11-15", time: Some(15 * 60), trashedAt: Some[int64](1), reminders: []int{0}}),
	}, now, MaxScheduledReminders, nil)
	var got []string
	for _, e := range events {
		got = append(got, e.Title+" "+e.At.String())
	}
	expectTrue(t, slices.Equal(got, []string{
		"开会 2026-11-15T14:30",
		"开会 2026-11-15T15:00",
		// Its 提前1天 09:00 (today, 9:00) has already gone by.
		"交房租 2026-11-16T09:00",
	}), "events "+strings.Join(got, ", "))
	if len(events) == 0 {
		t.Fatal("no events")
	}
	expectEqual(t, events[0].Body, "今天, 下午3:00 · 带上电脑")
	expectEqual(t, events[len(events)-1].Body, "今天")
}

// RemindersTests.wordedForTheDay: "upcoming reminders: worded for the day it shows up"
func TestRemindersWordedForTheDay(t *testing.T) {
	now := NewLocalDateTime(2026, 11, 15, 10, 0)
	events := UpcomingReminders([]Task{
		reminderTask("开会", reminderTaskOpts{due: "2026-11-17", time: Some(15 * 60), reminders: []int{-1440}}),
	}, now, MaxScheduledReminders, nil)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	expectEqual(t, events[0].At, NewLocalDateTime(2026, 11, 16, 15, 0))
	expectEqual(t, events[0].Body, "明天, 下午3:00")
}

// RemindersTests.onlyTheSoonest: "upcoming reminders: only the soonest are kept"
func TestRemindersOnlyTheSoonest(t *testing.T) {
	now := NewLocalDateTime(2026, 11, 15, 10, 0)
	var tasks []Task
	for i := range 60 {
		tasks = append(tasks, reminderTask("t"+strconv.Itoa(i), reminderTaskOpts{due: "2026-11-16", time: Some(i), reminders: []int{0}}))
	}
	events := UpcomingReminders(tasks, now, MaxScheduledReminders, nil)
	expectEqual(t, len(events), MaxScheduledReminders)
	lastTitle := "t" + strconv.Itoa(MaxScheduledReminders-1)
	expectEqual(t, events[len(events)-1].Title, lastTitle)
}

// RemindersTests.snoozed: "upcoming reminders: snoozed ones come back"
func TestRemindersSnoozed(t *testing.T) {
	now := NewLocalDateTime(2026, 11, 15, 10, 0)
	events := UpcomingReminders(
		[]Task{reminderTask("开会", reminderTaskOpts{due: "2026-11-15", time: Some(9 * 60), reminders: []int{0}})}, now, MaxScheduledReminders,
		map[string]LocalDateTime{"开会": NewLocalDateTime(2026, 11, 15, 10, 10), "别的": NewLocalDateTime(2026, 11, 15, 11, 0)},
	)
	var at []LocalDateTime
	for _, e := range events {
		at = append(at, e.At)
	}
	expectTrue(t, slices.Equal(at, []LocalDateTime{NewLocalDateTime(2026, 11, 15, 10, 10)}), "only the snoozed one")
}

func remindersFNV1a31(s string) int {
	var h uint32 = 0x811c_9dc5
	for _, c := range utf16.Encode([]rune(s)) {
		h ^= uint32(c)
		h *= 0x0100_0193
	}
	return int(h & 0x7fff_ffff)
}
