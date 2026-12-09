// Ported from apple/OpenTodoKit/Sources/OpenTodoData/ReminderActions.swift,
// which ports `app/lib/notify/reminder_actions.dart`: what the buttons on a
// reminder do. 完成 ticks the task off (a repeating one moves on to its next
// date); 稍后提醒 brings the reminder back after the snooze time set in 设置.
// Habits' and countdowns' notifications have no buttons: anything on one
// of them opens it (ReminderResponseFor), which is the UI's business.
// Snoozes are kept on this device only, in `key_values` (KeySnoozes: task
// id → epoch milliseconds).
//
// Also here, as in Swift: everything reminders are worked out from
// (ReminderSources), the reminders that calls for (reminderEvents), and a
// button press handled without a ReminderController (RunReminderAction).
//
// Go differences: Swift's `Date` is epoch milliseconds in Snoozes, and a
// time.Time for "now". Snoozes' read-modify-write is one transaction
// (Swift reads and writes in two).

package data

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// Snoozes are reminders put off with 稍后提醒: when each task's comes back.
type Snoozes struct {
	db *DB
}

// NewSnoozes returns the snoozes kept in db.
func NewSnoozes(db *DB) Snoozes { return Snoozes{db: db} }

// snoozesIn reads them inside a read or write. Damaged or missing: none.
func snoozesIn(ctx context.Context, tx Tx) (map[string]int64, error) {
	out := map[string]int64{}
	raw, err := Value(ctx, tx, KeySnoozes)
	if err != nil || !raw.OK {
		return out, err
	}
	pairs, ok := domain.FlatMapOpt(domain.ParseJSON(raw.V), domain.JSONValue.Pairs).Get()
	if !ok {
		return out, nil
	}
	for _, p := range pairs {
		if p.Value.Kind() == domain.JSONKindInt {
			out[p.Key] = p.Value.Int64Value().V
		}
	}
	return out, nil
}

// saveSnoozes stores them by task id; none deletes the key.
func saveSnoozes(ctx context.Context, tx Tx, snoozes map[string]int64) error {
	if len(snoozes) == 0 {
		return SetValue(ctx, tx, KeySnoozes, domain.None[string]())
	}
	pairs := make([]domain.JSONPair, 0, len(snoozes))
	for _, id := range slices.Sorted(maps.Keys(snoozes)) {
		pairs = append(pairs, domain.JSONField(id, domain.JSONInt64(snoozes[id])))
	}
	return SetValue(ctx, tx, KeySnoozes, domain.Some(domain.JSONFields(pairs...).Encoded()))
}

// Load returns every snooze, task id → epoch milliseconds. Damaged or
// missing: none (an error only when the database can't be read).
func (s Snoozes) Load(ctx context.Context) (out map[string]int64, err error) {
	err = s.db.Read(ctx, func(tx Tx) error {
		out, err = snoozesIn(ctx, tx)
		return err
	})
	return out, err
}

// update changes the stored snoozes in one write.
func (s Snoozes) update(ctx context.Context, change func(map[string]int64) bool) error {
	return s.db.Write(ctx, func(tx Tx) error {
		all, err := snoozesIn(ctx, tx)
		if err != nil {
			return err
		}
		if !change(all) {
			return nil
		}
		return saveSnoozes(ctx, tx, all)
	})
}

// Put brings the task's reminder back at at (epoch milliseconds).
func (s Snoozes) Put(ctx context.Context, taskID string, at int64) error {
	return s.update(ctx, func(all map[string]int64) bool {
		all[taskID] = at
		return true
	})
}

// Remove drops the task's snooze.
func (s Snoozes) Remove(ctx context.Context, taskID string) error {
	return s.update(ctx, func(all map[string]int64) bool {
		if _, ok := all[taskID]; !ok {
			return false
		}
		delete(all, taskID)
		return true
	})
}

// Upcoming returns the snoozes still to come (after now, epoch
// milliseconds); the ones that went off are dropped from the database.
func (s Snoozes) Upcoming(ctx context.Context, now int64) (map[string]int64, error) {
	all, err := s.Load(ctx)
	if err != nil {
		return nil, err
	}
	gone := func(_ string, at int64) bool { return at <= now }
	ahead := maps.Clone(all)
	maps.DeleteFunc(ahead, gone)
	if len(ahead) == len(all) {
		return ahead, nil
	}
	err = s.update(ctx, func(all map[string]int64) bool {
		n := len(all)
		maps.DeleteFunc(all, gone)
		ahead = maps.Clone(all)
		return len(all) != n
	})
	return ahead, err
}

// ApplyReminderAction carries out a button press: 完成 ticks the task off
// (unless it was finished or deleted elsewhere in the meantime) and drops
// its snooze; 稍后提醒 brings its reminder back snoozeMinutes after now.
// Opening a reminder is the app's business, not this.
func ApplyReminderAction(ctx context.Context, repo *TaskRepo, snoozes Snoozes, r ReminderResponse, now time.Time, snoozeMinutes int) error {
	switch r.Action {
	case ReminderActionDone:
		// It may have been finished or deleted elsewhere in the meantime.
		t, err := repo.GetTask(ctx, r.TaskID)
		if err != nil {
			return err
		}
		if t.OK && t.V.Status == domain.TaskStatusOpen && !t.V.TrashedAt.OK && !t.V.DeletedAt.OK {
			if _, err := repo.SetCompleted(ctx, t.V.ID, true); err != nil {
				return err
			}
		}
		return snoozes.Remove(ctx, r.TaskID)
	case ReminderActionSnooze:
		return snoozes.Put(ctx, r.TaskID, now.Add(time.Duration(snoozeMinutes)*time.Minute).UnixMilli())
	}
	return nil
}

// ReminderSources is everything reminders are worked out from: the tasks,
// and the efficiency module's habits (with their recent check-ins) and
// countdowns. Compare with Equal.
type ReminderSources struct {
	Tasks      []domain.Task
	Habits     []domain.Habit
	Checkins   []domain.HabitCheckin
	Countdowns []domain.Countdown
}

// Equal reports whether s and o hold the same rows in the same order.
func (s ReminderSources) Equal(o ReminderSources) bool {
	return slices.EqualFunc(s.Tasks, o.Tasks, domain.Task.Equal) &&
		slices.EqualFunc(s.Habits, o.Habits, domain.Habit.Equal) &&
		slices.Equal(s.Checkins, o.Checkins) &&
		slices.EqualFunc(s.Countdowns, o.Countdowns, domain.Countdown.Equal)
}

// readReminderSources reads them as stored, with the check-ins from since on
// (this week's are what decide whether a habit still needs reminding).
// Swift's `ReminderSources.fetch(_:since:)`; the efficiency tables are read
// directly until EfficiencyRepo is ported.
func readReminderSources(ctx context.Context, tx Tx, since domain.Day) (ReminderSources, error) {
	var s ReminderSources
	var err error
	if s.Tasks, err = TaskTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL"); err != nil {
		return s, err
	}
	if s.Habits, err = HabitTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL AND archived_at IS NULL"); err != nil {
		return s, err
	}
	if s.Checkins, err = HabitCheckinTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL AND day >= ?", since.Key()); err != nil {
		return s, err
	}
	s.Countdowns, err = CountdownTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL")
	return s, err
}

// inModulesOn returns the sources without the records of the modules that
// are off.
func (s ReminderSources) inModulesOn(settings AppSettings) ReminderSources {
	out := s
	if !settings.IsOn(domain.FeatureModuleHabits) {
		out.Habits, out.Checkins = nil, nil
	}
	if !settings.IsOn(domain.FeatureModuleCountdowns) {
		out.Countdowns = nil
	}
	return out
}

// reminderEvents returns the reminders everything calls for at now, the
// tasks' snoozes (task id → epoch milliseconds) included; none from a
// module that's off in settings. loc is the time zone of the wall-clock
// times.
func reminderEvents(sources ReminderSources, settings AppSettings, now time.Time, snoozed map[string]int64, loc *time.Location) []domain.ReminderEvent {
	sources = sources.inModulesOn(settings)
	local := domain.LocalDateTimeIn(now, loc)
	snoozedAt := make(map[string]domain.LocalDateTime, len(snoozed))
	for id, ms := range snoozed {
		snoozedAt[id] = domain.LocalDateTimeIn(time.UnixMilli(ms), loc)
	}
	events := domain.AllUpcomingReminders(sources.Tasks, sources.Habits, sources.Checkins, sources.Countdowns,
		local, domain.MaxScheduledReminders, snoozedAt)
	// The weekly review takes a place of its own in the budget.
	if settings.WeeklyReview {
		events = events[:min(len(events), domain.MaxScheduledReminders-1)]
		review := domain.WeeklyReviewReminder(local)
		at := slices.IndexFunc(events, func(e domain.ReminderEvent) bool { return e.At > review.At })
		if at < 0 {
			at = len(events)
		}
		events = slices.Insert(events, at, review)
	}
	return events
}

// taskReminderEvents is reminderEvents for tasks alone, with the default
// settings (Swift's `reminderEvents(_:now:snoozed:timeZone:)`).
func taskReminderEvents(tasks []domain.Task, now time.Time, snoozed map[string]int64, loc *time.Location) []domain.ReminderEvent {
	return reminderEvents(ReminderSources{Tasks: tasks}, NewAppSettings(), now, snoozed, loc)
}

// RunReminderAction handles a button press on its own, without a
// ReminderController (code that runs before the app's model is up, or in
// another process): the action, then the system's reminders brought in line
// (the task's later ones go when it's done; a snooze is handed over). loc
// nil is time.Local. Flutter's `runReminderActionAlone`.
func RunReminderAction(ctx context.Context, db *DB, backend ReminderBackend, r ReminderResponse, now time.Time, loc *time.Location) error {
	if loc == nil {
		loc = time.Local
	}
	settings, err := LoadAppSettings(ctx, db)
	if err != nil {
		return err
	}
	defaults := settings.Defaults
	snoozes := NewSnoozes(db)
	repo := NewTaskRepo(db, TaskRepoOptions{
		Now:      func() time.Time { return now },
		Defaults: func() domain.TaskDefaults { return defaults },
		Location: func() *time.Location { return loc },
	})
	if err := ApplyReminderAction(ctx, repo, snoozes, r, now, settings.SnoozeMinutes); err != nil {
		return err
	}
	since := domain.DayIn(now, loc).StartOfWeek()
	var sources ReminderSources
	err = db.Read(ctx, func(tx Tx) (err error) {
		sources, err = readReminderSources(ctx, tx, since)
		return err
	})
	if err != nil {
		return err
	}
	// The app may not have run since the update that added the switches
	// (it saves this itself when it does): don't drop what is in use.
	settings.AdoptModules(len(sources.Tasks) > 0, len(sources.Habits) > 0, len(sources.Countdowns) > 0)
	snoozed, err := snoozes.Upcoming(ctx, now.UnixMilli())
	if err != nil {
		return err
	}
	// Notifications are allowed: one of them was just pressed.
	scheduler := NewReminderScheduler(backend, domain.Some(true), func() *time.Location { return loc })
	return scheduler.Apply(ctx, reminderEvents(sources, settings, now, snoozed, loc), false)
}
