// Ported from apple/OpenTodoKit/Sources/OpenTodoData/EfficiencyRepo+Recorded.swift.
//
// The efficiency module's writes that remember what they changed, for the
// assistant's undo (task_repo_recorded.go explains the idea): each runs in
// one transaction (DB.Write), does what the plain write of EfficiencyRepo
// does, and returns a RowDiff with the habit, check-in and countdown rows
// before and after. TaskRepo.Restore puts them back field by field: a
// check-in the write made gets a tombstone again (as UndoCheckin would), one
// it took back is brought back (inserted again if sync has removed its
// tombstone), and a habit deleted with its check-ins comes back with them.
//
//	eff := repo.EfficiencyRepo()   // same clock and time zone as the TaskRepo
//	checkin, diff, err := eff.CheckInRecorded(ctx, habitID, today, domain.None[float64]())
//	report, err := repo.Restore(ctx, diff)   // the check-in is gone again
//
// Also a one-shot read of the module's live rows (DB.ReadEfficiencyData,
// or ReadEfficiencyData inside a transaction), for code that reads once
// instead of observing (the assistant's tools, the app's snapshot).
//
// Arguments: Swift's addHabitRecorded and addCountdownRecorded take the
// long argument lists of addHabit and addCountdown; here they take
// AddHabitArgs and AddCountdownArgs (whose Color Swift's recorded versions
// don't offer), and addCountdownRecorded's `pinned` is an argument of its
// own.

package data

import (
	"context"
	"slices"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// EfficiencyData is the efficiency module's live rows (not deleted), read
// at once.
type EfficiencyData struct {
	Habits        []domain.Habit
	Checkins      []domain.HabitCheckin
	FocusSessions []domain.FocusSession
	Countdowns    []domain.Countdown
}

// ReadEfficiencyData reads the efficiency module's live rows in one read
// transaction: habits and countdowns in their order, check-ins by day,
// focus sessions by start.
func (d *DB) ReadEfficiencyData(ctx context.Context) (out EfficiencyData, err error) {
	err = d.Read(ctx, func(tx Tx) error {
		out, err = ReadEfficiencyData(ctx, tx)
		return err
	})
	if err != nil {
		return EfficiencyData{}, err
	}
	return out, nil
}

// ReadEfficiencyData is DB.ReadEfficiencyData inside tx, so the app can read
// the tasks (ReadTaskData) and these in one transaction.
func ReadEfficiencyData(ctx context.Context, tx Tx) (e EfficiencyData, err error) {
	if e.Habits, err = HabitTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at"); err != nil {
		return EfficiencyData{}, err
	}
	if e.Checkins, err = HabitCheckinTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY day"); err != nil {
		return EfficiencyData{}, err
	}
	if e.FocusSessions, err = FocusSessionTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY started_at"); err != nil {
		return EfficiencyData{}, err
	}
	if e.Countdowns, err = CountdownTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY sort_order, created_at"); err != nil {
		return EfficiencyData{}, err
	}
	return e, nil
}

// EfficiencyRepo is the efficiency writes on the same database, with this
// repository's clock and time zone.
func (r *TaskRepo) EfficiencyRepo() *EfficiencyRepo {
	return NewEfficiencyRepo(r.db, EfficiencyRepoOptions{Now: r.clock, Location: r.location})
}

// HabitEdit is what to change about a habit (UpdateHabitRecorded); None
// leaves it.
type HabitEdit struct {
	Name domain.Opt[string]
	// Emoji Some(None) takes the icon away.
	Emoji     domain.Opt[domain.Opt[string]]
	GoalKind  domain.Opt[domain.HabitGoalKind]
	Goal      domain.Opt[float64]
	Step      domain.Opt[float64]
	Unit      domain.Opt[string]
	Frequency domain.Opt[domain.HabitFrequency]
	Section   domain.Opt[domain.HabitSection]
	Reminders domain.Opt[[]int]
	Archived  domain.Opt[bool]
}

// IsEmpty reports whether e changes nothing (Swift's `self == HabitEdit()`).
func (e HabitEdit) IsEmpty() bool {
	return !e.Name.OK && !e.Emoji.OK && !e.GoalKind.OK && !e.Goal.OK && !e.Step.OK && !e.Unit.OK &&
		!e.Frequency.OK && !e.Section.OK && !e.Reminders.OK && !e.Archived.OK
}

// CountdownEdit is what to change about a countdown
// (UpdateCountdownRecorded); None leaves it.
type CountdownEdit struct {
	Title   domain.Opt[string]
	Kind    domain.Opt[domain.CountdownKind]
	Date    domain.Opt[domain.Day]
	Lunar   domain.Opt[bool]
	Repeats domain.Opt[domain.CountdownRepeat]
	// Emoji Some(None) takes the icon away.
	Emoji       domain.Opt[domain.Opt[string]]
	ShowInToday domain.Opt[bool]
	Reminders   domain.Opt[[]int]
	Pinned      domain.Opt[bool]
}

// IsEmpty reports whether e changes nothing (Swift's
// `self == CountdownEdit()`).
func (e CountdownEdit) IsEmpty() bool {
	return !e.Title.OK && !e.Kind.OK && !e.Date.OK && !e.Lunar.OK && !e.Repeats.OK && !e.Emoji.OK &&
		!e.ShowInToday.OK && !e.Reminders.OK && !e.Pinned.OK
}

// recorded runs body between reading the rows first names and reading them
// all again, in one transaction.
func (r *EfficiencyRepo) recorded(ctx context.Context, first touchFunc, body func(w EfficiencyTx) (touched, error)) (RowDiff, error) {
	_, diff, err := recordedValue(ctx, r.db, first, func(tx Tx) (struct{}, touched, error) {
		made, err := body(r.In(ctx, tx))
		return struct{}{}, made, err
	})
	return diff, err
}

// MARK: Check-ins

// CheckInRecorded is CheckIn, recorded: a tap on day (a count adds amount;
// None: the step). None check-in when the habit is gone.
func (r *EfficiencyRepo) CheckInRecorded(ctx context.Context, habitID string, day domain.Day, amount domain.Opt[float64]) (domain.Opt[domain.HabitCheckin], RowDiff, error) {
	first := touching(touched{checkins: []string{domain.HabitCheckinID(habitID, day)}})
	return recordedValue(ctx, r.db, first, func(tx Tx) (domain.Opt[domain.HabitCheckin], touched, error) {
		c, err := r.In(ctx, tx).CheckIn(habitID, day, amount)
		return c, touched{}, err
	})
}

// SetCheckinValueRecorded is SetCheckinValue, recorded: the day's amount,
// done once it reaches the goal.
func (r *EfficiencyRepo) SetCheckinValueRecorded(ctx context.Context, habitID string, day domain.Day, value float64) (domain.Opt[domain.HabitCheckin], RowDiff, error) {
	first := touching(touched{checkins: []string{domain.HabitCheckinID(habitID, day)}})
	return recordedValue(ctx, r.db, first, func(tx Tx) (domain.Opt[domain.HabitCheckin], touched, error) {
		c, err := r.In(ctx, tx).SetCheckinValue(habitID, day, value)
		return c, touched{}, err
	})
}

// UndoCheckinRecorded is UndoCheckin, recorded: takes the day's check-in
// back.
func (r *EfficiencyRepo) UndoCheckinRecorded(ctx context.Context, habitID string, day domain.Day) (RowDiff, error) {
	first := touching(touched{checkins: []string{domain.HabitCheckinID(habitID, day)}})
	return r.recorded(ctx, first, func(w EfficiencyTx) (touched, error) {
		return touched{}, w.UndoCheckin(habitID, day)
	})
}

// MARK: Habits

// AddHabitRecorded adds a habit at the end of the list and returns its id.
func (r *EfficiencyRepo) AddHabitRecorded(ctx context.Context, a AddHabitArgs) (string, RowDiff, error) {
	h := r.makeHabit(a)
	diff, err := r.recorded(ctx, touching(touched{}), func(w EfficiencyTx) (touched, error) {
		return touched{habits: []string{h.ID}}, HabitTable.Insert(w.ctx, w.tx, h)
	})
	if err != nil {
		return "", RowDiff{}, err
	}
	return h.ID, diff, nil
}

// UpdateHabitRecorded changes a habit as e says.
func (r *EfficiencyRepo) UpdateHabitRecorded(ctx context.Context, id string, e HabitEdit) (RowDiff, error) {
	now := r.nowMs()
	return r.recorded(ctx, touching(touched{habits: []string{id}}), func(w EfficiencyTx) (touched, error) {
		return touched{}, w.UpdateHabit(id, func(h *domain.Habit) {
			if v, ok := e.Name.Get(); ok {
				h.Name = v
			}
			if v, ok := e.Emoji.Get(); ok {
				h.Emoji = v
			}
			if v, ok := e.GoalKind.Get(); ok {
				h.GoalKind = v
			}
			if v, ok := e.Goal.Get(); ok {
				h.Goal = v
			}
			if v, ok := e.Step.Get(); ok {
				h.Step = v
			}
			if v, ok := e.Unit.Get(); ok {
				h.Unit = v
			}
			if v, ok := e.Frequency.Get(); ok {
				h.Frequency = v
			}
			if v, ok := e.Section.Get(); ok {
				h.Section = v
			}
			if v, ok := e.Reminders.Get(); ok {
				h.Reminders = slices.Sorted(slices.Values(v))
			}
			if v, ok := e.Archived.Get(); ok && v != h.ArchivedAt.OK {
				h.ArchivedAt = domain.None[int64]()
				if v {
					h.ArchivedAt = domain.Some(now)
				}
			}
		})
	})
}

// DeleteHabitRecorded is DeleteHabit, recorded: the habit and its
// check-ins.
func (r *EfficiencyRepo) DeleteHabitRecorded(ctx context.Context, id string) (RowDiff, error) {
	return r.recorded(ctx, func(ctx context.Context, tx Tx) (touched, error) {
		checkins, err := queryStrings(ctx, tx, "SELECT id FROM habit_checkins WHERE habit_id = ?", id)
		return touched{habits: []string{id}, checkins: checkins}, err
	}, func(w EfficiencyTx) (touched, error) {
		return touched{}, w.DeleteHabit(id)
	})
}

// MARK: Countdowns

// AddCountdownRecorded adds a countdown at the end, pinned (置顶) if pinned,
// and returns its id.
func (r *EfficiencyRepo) AddCountdownRecorded(ctx context.Context, a AddCountdownArgs, pinned bool) (string, RowDiff, error) {
	c := r.makeCountdown(a)
	if pinned {
		c.PinnedAt = domain.Some(r.nowMs())
	}
	diff, err := r.recorded(ctx, touching(touched{}), func(w EfficiencyTx) (touched, error) {
		return touched{countdowns: []string{c.ID}}, CountdownTable.Insert(w.ctx, w.tx, c)
	})
	if err != nil {
		return "", RowDiff{}, err
	}
	return c.ID, diff, nil
}

// UpdateCountdownRecorded changes a countdown as e says.
func (r *EfficiencyRepo) UpdateCountdownRecorded(ctx context.Context, id string, e CountdownEdit) (RowDiff, error) {
	now := r.nowMs()
	return r.recorded(ctx, touching(touched{countdowns: []string{id}}), func(w EfficiencyTx) (touched, error) {
		return touched{}, w.UpdateCountdown(id, func(c *domain.Countdown) {
			if v, ok := e.Title.Get(); ok {
				c.Title = v
			}
			if v, ok := e.Kind.Get(); ok {
				c.Kind = v
			}
			if v, ok := e.Date.Get(); ok {
				c.Date = v
			}
			if v, ok := e.Lunar.Get(); ok {
				c.Lunar = v
			}
			if v, ok := e.Repeats.Get(); ok {
				c.Repeats = v
			}
			if v, ok := e.Emoji.Get(); ok {
				c.Emoji = v
			}
			if v, ok := e.ShowInToday.Get(); ok {
				c.ShowInToday = v
			}
			if v, ok := e.Reminders.Get(); ok {
				c.Reminders = slices.Sorted(slices.Values(v))
			}
			if v, ok := e.Pinned.Get(); ok && v != c.PinnedAt.OK {
				c.PinnedAt = domain.None[int64]()
				if v {
					c.PinnedAt = domain.Some(now)
				}
			}
		})
	})
}

// DeleteCountdownRecorded deletes a countdown, leaving a tombstone.
func (r *EfficiencyRepo) DeleteCountdownRecorded(ctx context.Context, id string) (RowDiff, error) {
	return r.recorded(ctx, touching(touched{countdowns: []string{id}}), func(w EfficiencyTx) (touched, error) {
		return touched{}, w.DeleteCountdown(id)
	})
}
