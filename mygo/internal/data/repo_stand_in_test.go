// Test-only stand-ins for the EfficiencyRepo writes the sync tests make
// (apple/OpenTodoKit/Sources/OpenTodoData/EfficiencyRepo.swift, not ported
// yet). Each one writes the rows the Swift method writes, with the device's
// clock, so the sync tests check how real rows travel. The task writes go
// through the real TaskRepo (task_repo.go).

package data

import (
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func (d *device) nowMs() int64                          { return d.now.UnixMilli() }
func (d *device) today() domain.Day                     { return domain.DayIn(d.now, d.now.Location()) }
func (d *device) newID() string                         { return NewID(d.now) }
func (d *device) do(t *testing.T, fn func(tx Tx) error) { t.Helper(); write(t, d.db, fn) }

// MARK: - EfficiencyRepo

// addHabit is EfficiencyRepo.addHabit with a name, goal and unit; it starts
// today.
func (d *device) addHabit(t *testing.T, name string, goalKind domain.HabitGoalKind, goal float64, unit string) string {
	t.Helper()
	now := d.nowMs()
	h := domain.NewHabit(d.newID())
	h.Name, h.GoalKind, h.Goal, h.Unit = name, goalKind, goal, unit
	h.StartDate = d.today()
	h.SortOrder, h.CreatedAt, h.UpdatedAt = float64(now), now, now
	insert(t, d.db, HabitTable, h)
	return h.ID
}

// checkIn is EfficiencyRepo.checkIn (with the domain's checkIn): a single
// check-in is done; a count adds amount, or the habit's step.
func (d *device) checkIn(t *testing.T, habitID string, day domain.Day, amount domain.Opt[float64]) {
	t.Helper()
	d.do(t, func(tx Tx) error {
		habit, err := HabitTable.Get(ctx, tx, habitID)
		if err != nil || !habit.OK || habit.V.DeletedAt.OK {
			return err
		}
		h := habit.V
		existing, err := HabitCheckinTable.Get(ctx, tx, domain.HabitCheckinID(habitID, day))
		if err != nil {
			return err
		}
		now := d.nowMs()
		var c domain.HabitCheckin
		live := existing.OK && !existing.V.DeletedAt.OK
		if live {
			c = existing.V
			c.UpdatedAt = now
		} else {
			// A fresh row, or a tombstone brought back: same id.
			c = domain.NewHabitCheckin(habitID, day)
			c.CreatedAt, c.UpdatedAt = now, now
			if existing.OK {
				c.CreatedAt, c.ServerVersion = existing.V.CreatedAt, existing.V.ServerVersion
			}
		}
		value := 1.0
		if h.GoalKind != domain.HabitGoalOnce {
			value = amount.Or(h.Step)
			if live {
				value += existing.V.Value
			}
		}
		target := 1.0
		if h.GoalKind == domain.HabitGoalCount {
			target = max(h.Goal, 0)
		}
		c.Value = value
		c.Status = domain.CheckinPartial
		if value > 0 && value >= target {
			c.Status = domain.CheckinDone
		}
		c.Dirty = true
		return HabitCheckinTable.Upsert(ctx, tx, c)
	})
}

// saveFocusSession is EfficiencyRepo.saveFocusSession.
func (d *device) saveFocusSession(t *testing.T, s domain.FocusSession) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		existing, err := FocusSessionTable.Get(ctx, tx, s.ID)
		if err != nil {
			return err
		}
		if existing.OK {
			s.CreatedAt, s.ServerVersion = existing.V.CreatedAt, existing.V.ServerVersion
		} else if s.CreatedAt == 0 {
			s.CreatedAt = now
		}
		s.UpdatedAt = now
		s.DeletedAt = domain.None[int64]()
		s.Dirty = true
		return FocusSessionTable.Upsert(ctx, tx, s)
	})
}

// addCountdown is EfficiencyRepo.addCountdown with a title, kind, date and
// repeat.
func (d *device) addCountdown(t *testing.T, title string, kind domain.CountdownKind, date domain.Day, repeats domain.CountdownRepeat) string {
	t.Helper()
	now := d.nowMs()
	c := domain.NewCountdown(d.newID())
	c.Title, c.Kind, c.Date, c.Repeats = title, kind, date, repeats
	c.SortOrder, c.CreatedAt, c.UpdatedAt = float64(now), now, now
	insert(t, d.db, CountdownTable, c)
	return c.ID
}

func (d *device) setCountdownPinned(t *testing.T, id string, pinned bool) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		c, err := CountdownTable.Get(ctx, tx, id)
		if err != nil || !c.OK {
			return err
		}
		c.V.PinnedAt = domain.None[int64]()
		if pinned {
			c.V.PinnedAt = domain.Some(now)
		}
		c.V.UpdatedAt, c.V.Dirty = now, true
		return CountdownTable.Update(ctx, tx, c.V)
	})
}

// deleteHabit is EfficiencyRepo.deleteHabit: the habit and its check-ins.
func (d *device) deleteHabit(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		if err := exec(ctx, tx, "UPDATE habits SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id); err != nil {
			return err
		}
		return exec(ctx, tx, "UPDATE habit_checkins SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE habit_id = ? AND deleted_at IS NULL", now, now, id)
	})
}

func (d *device) deleteFocusSession(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		return exec(ctx, tx, "UPDATE focus_sessions SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id)
	})
}

func (d *device) deleteCountdown(t *testing.T, id string) {
	t.Helper()
	now := d.nowMs()
	d.do(t, func(tx Tx) error {
		return exec(ctx, tx, "UPDATE countdowns SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE id = ?", now, now, id)
	})
}
