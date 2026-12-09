// Ported from apple/OpenTodoKit/Sources/OpenTodoData/EfficiencyRepo.swift.
//
// Every write of the efficiency module (效率模块: habits, check-ins, focus
// sessions, countdowns), like TaskRepo: each stamps `updatedAt` with the
// clock and marks the row dirty, deletes leave tombstones for sync. Ids: new
// habits and countdowns get UUID v7; a check-in's id comes from its habit
// and day, a focus session's from its start (UUID v5, the domain's), so two
// devices recording the same thing offline end up with one row. Every write
// is one DB.Write, so DB.Subscribe hears of it once it is committed.
//
//	eff := data.NewEfficiencyRepo(db, data.EfficiencyRepoOptions{})
//	id, err := eff.AddHabit(ctx, data.AddHabitArgs{Name: "喝水", GoalKind: domain.HabitGoalCount, Goal: domain.Some(8.0), Unit: "杯"})
//	c, err := eff.CheckIn(ctx, id, today, domain.None[float64]())  // +1 杯
//	err = eff.SaveFocusSession(ctx, session)                         // from FocusTimer
//	err = eff.InsertAll(ctx, hs, cs, nil, nil)                       // many at once, one transaction
//
// Reads are the database's (Swift's `AppDatabase.observeHabits()` and the
// rest).
//
// The clock and the time zone (which turns the clock into today's date, a
// new habit's first day) are injected (EfficiencyRepoOptions), so tests fix
// them.
//
// Two levels, as in Swift and TaskRepo. Each exported EfficiencyRepo method
// is one write. The writes Swift makes on a `Database` (`stamp`,
// `tombstone`, `deleteHabit(db, …)`, `record(db, …)`, which
// EfficiencyRepo+Recorded.swift builds on) are EfficiencyTx methods, for
// putting several into one transaction:
//
//	err := db.Write(ctx, func(tx data.Tx) error {
//		w := eff.In(ctx, tx)
//		if _, err := w.CheckIn(habitID, day, domain.None[float64]()); err != nil {
//			return err
//		}
//		return w.DeleteCountdown(countdownID)
//	})
//
// Arguments. Swift's addHabit and addCountdown take long lists of defaulted
// arguments; here they are AddHabitArgs and AddCountdownArgs, whose zero
// values are Swift's defaults (Goal and Step, which default to 1, are Opts:
// None is 1). Swift's `update…(_ id:, _ change: (inout R) -> Void)` take a
// func that changes the record through a pointer.

package data

import (
	"context"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// syncStamp points at a record's id and sync fields, so that one function
// stamps any of the four kinds (Swift's Stamped and Synced protocols).
type syncStamp struct {
	id            string
	createdAt     *int64
	updatedAt     *int64
	deletedAt     *domain.Opt[int64]
	serverVersion *int64
	dirty         *bool
}

func habitStamp(h *domain.Habit) syncStamp {
	return syncStamp{h.ID, &h.CreatedAt, &h.UpdatedAt, &h.DeletedAt, &h.ServerVersion, &h.Dirty}
}

func checkinStamp(c *domain.HabitCheckin) syncStamp {
	return syncStamp{c.ID, &c.CreatedAt, &c.UpdatedAt, &c.DeletedAt, &c.ServerVersion, &c.Dirty}
}

func focusSessionStamp(s *domain.FocusSession) syncStamp {
	return syncStamp{s.ID, &s.CreatedAt, &s.UpdatedAt, &s.DeletedAt, &s.ServerVersion, &s.Dirty}
}

func countdownStamp(c *domain.Countdown) syncStamp {
	return syncStamp{c.ID, &c.CreatedAt, &c.UpdatedAt, &c.DeletedAt, &c.ServerVersion, &c.Dirty}
}

// EfficiencyRepoOptions are what NewEfficiencyRepo takes besides the
// database. The zero value of each field is Swift's default.
type EfficiencyRepoOptions struct {
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Location returns the time zone that turns the clock into today's date
	// (Swift's `timeZone`); nil is time.Local. As with TaskRepo, pass a
	// function to follow the system's zone while running.
	Location func() *time.Location
}

// EfficiencyRepo is the single entry point for every write to habits,
// check-ins, focus sessions and countdowns. It is safe for use from any
// goroutine (if its options' functions are).
type EfficiencyRepo struct {
	db       *DB
	clock    func() time.Time
	location func() *time.Location
}

// NewEfficiencyRepo returns the repository writing to db.
func NewEfficiencyRepo(db *DB, opts EfficiencyRepoOptions) *EfficiencyRepo {
	r := &EfficiencyRepo{db: db, clock: opts.Now, location: opts.Location}
	if r.clock == nil {
		r.clock = time.Now
	}
	if r.location == nil {
		r.location = func() *time.Location { return time.Local }
	}
	return r
}

// DB is the database the repository writes to (Swift's `database`).
func (r *EfficiencyRepo) DB() *DB { return r.db }

// Location is the time zone that turns the clock into today's date (Swift's
// `timeZone`).
func (r *EfficiencyRepo) Location() *time.Location { return r.location() }

// nowMs is the clock in epoch milliseconds (Swift's `now`).
func (r *EfficiencyRepo) nowMs() int64 { return r.clock().UnixMilli() }

// today is the clock's date in the repository's time zone.
func (r *EfficiencyRepo) today() domain.Day { return domain.DayIn(r.clock(), r.location()) }

// newID is a new record id (UUID v7) at the repository's clock.
func (r *EfficiencyRepo) newID() string { return NewID(r.clock()) }

// EfficiencyTx is the repository inside one transaction: the writes Swift's
// EfficiencyRepo makes on a `Database`. Get one with In, inside DB.Write,
// and don't keep it past the transaction.
type EfficiencyTx struct {
	r   *EfficiencyRepo
	ctx context.Context
	tx  Tx
}

// In returns the repository's writes inside the transaction tx.
func (r *EfficiencyRepo) In(ctx context.Context, tx Tx) EfficiencyTx {
	return EfficiencyTx{r: r, ctx: ctx, tx: tx}
}

// write runs fn in one transaction.
func (r *EfficiencyRepo) write(ctx context.Context, fn func(w EfficiencyTx) error) error {
	return r.db.Write(ctx, func(tx Tx) error { return fn(r.In(ctx, tx)) })
}

// stamp changes the row with this id with change, stamping it; nothing if
// there's none. Tombstones are changed too, as Swift's `fetchOne(db, key:)`
// finds them.
func stamp[R any](w EfficiencyTx, table *Table[R], fields func(*R) syncStamp, id string, change func(r *R)) error {
	got, err := table.Get(w.ctx, w.tx, id)
	if err != nil || !got.OK {
		return err
	}
	r := got.V
	change(&r)
	s := fields(&r)
	*s.updatedAt = w.r.nowMs()
	*s.dirty = true
	return table.Update(w.ctx, w.tx, r)
}

// tombstone deletes the row with this id, leaving a tombstone for sync.
func tombstone[R any](w EfficiencyTx, table *Table[R], fields func(*R) syncStamp, id string) error {
	now := w.r.nowMs()
	return stamp(w, table, fields, id, func(r *R) { *fields(r).deletedAt = domain.Some(now) })
}

// MARK: - Habits

// AddHabitArgs are AddHabit's arguments. The zero value of each field is
// Swift's default.
type AddHabitArgs struct {
	// ID is the new habit's id; None: a new UUID v7.
	ID    domain.Opt[string]
	Name  string
	Emoji domain.Opt[string]
	// Color is ARGB, as a list's.
	Color    domain.Opt[int64]
	GoalKind domain.HabitGoalKind
	// Goal is the amount a day needs for a count; None: 1.
	Goal domain.Opt[float64]
	// Step is what one tap adds for a count; None: 1.
	Step domain.Opt[float64]
	// Unit is the unit of Goal (杯, 公里).
	Unit string
	// Frequency's zero value is every day.
	Frequency domain.HabitFrequency
	// Reminders are minutes after midnight.
	Reminders []int
	// StartDate is the first day it counts from; None: today.
	StartDate domain.Opt[domain.Day]
	Section   domain.HabitSection
}

// AddHabit adds a habit at the end of the list and returns its id; it
// starts today unless told.
func (r *EfficiencyRepo) AddHabit(ctx context.Context, a AddHabitArgs) (string, error) {
	h := r.makeHabit(a)
	if err := r.db.Write(ctx, func(tx Tx) error { return HabitTable.Insert(ctx, tx, h) }); err != nil {
		return "", err
	}
	return h.ID, nil
}

// makeHabit is the row AddHabit inserts, not stored yet.
func (r *EfficiencyRepo) makeHabit(a AddHabitArgs) domain.Habit {
	now := r.nowMs()
	h := domain.NewHabit(a.ID.OrElse(r.newID))
	h.Name, h.Emoji, h.Color = a.Name, a.Emoji, a.Color
	h.GoalKind, h.Goal, h.Step, h.Unit = a.GoalKind, a.Goal.Or(1), a.Step.Or(1), a.Unit
	h.Frequency, h.Reminders = a.Frequency, a.Reminders
	h.StartDate = a.StartDate.OrElse(r.today)
	h.Section = a.Section
	h.SortOrder, h.CreatedAt, h.UpdatedAt = float64(now), now, now
	return h
}

// UpdateHabit edits a habit (name, goal, frequency, reminders, section…)
// with change, stamping it. Nothing happens if there is no such habit.
func (r *EfficiencyRepo) UpdateHabit(ctx context.Context, id string, change func(h *domain.Habit)) error {
	return r.write(ctx, func(w EfficiencyTx) error { return w.UpdateHabit(id, change) })
}

// UpdateHabit is EfficiencyRepo.UpdateHabit inside a transaction (Swift's
// `stamp(db, Habit.self, id, change)`).
func (w EfficiencyTx) UpdateHabit(id string, change func(h *domain.Habit)) error {
	return stamp(w, HabitTable, habitStamp, id, change)
}

// SetHabitArchived archives (归档) or brings back a habit; its history stays.
func (r *EfficiencyRepo) SetHabitArchived(ctx context.Context, id string, archived bool) error {
	now := r.nowMs()
	return r.UpdateHabit(ctx, id, func(h *domain.Habit) {
		h.ArchivedAt = domain.None[int64]()
		if archived {
			h.ArchivedAt = domain.Some(now)
		}
	})
}

// SetHabitOrders writes new order numbers from domain.PlanMove (dragging
// habits), in one transaction.
func (r *EfficiencyRepo) SetHabitOrders(ctx context.Context, orders map[string]float64) error {
	return r.write(ctx, func(w EfficiencyTx) error {
		for _, id := range sortedKeys(orders) {
			order := orders[id]
			if err := w.UpdateHabit(id, func(h *domain.Habit) { h.SortOrder = order }); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteHabit deletes the habit and its check-ins (tombstones for sync).
// Focus sessions on it keep their record.
func (r *EfficiencyRepo) DeleteHabit(ctx context.Context, id string) error {
	return r.write(ctx, func(w EfficiencyTx) error { return w.DeleteHabit(id) })
}

// DeleteHabit is EfficiencyRepo.DeleteHabit inside a transaction.
func (w EfficiencyTx) DeleteHabit(id string) error {
	now := w.r.nowMs()
	if err := stamp(w, HabitTable, habitStamp, id, func(h *domain.Habit) { h.DeletedAt = domain.Some(now) }); err != nil {
		return err
	}
	return exec(w.ctx, w.tx,
		"UPDATE habit_checkins SET deleted_at = ?, updated_at = ?, dirty = 1 WHERE habit_id = ? AND deleted_at IS NULL",
		now, now, id)
}

// MARK: Check-ins

// CheckIn is a tap on day: a single check-in is done; a count adds amount
// (None: the habit's step). Returns the day's check-in; None when the habit
// is gone.
func (r *EfficiencyRepo) CheckIn(ctx context.Context, habitID string, day domain.Day, amount domain.Opt[float64]) (domain.Opt[domain.HabitCheckin], error) {
	return r.record(ctx, func(w EfficiencyTx) (domain.Opt[domain.HabitCheckin], error) { return w.CheckIn(habitID, day, amount) })
}

// CheckIn is EfficiencyRepo.CheckIn inside a transaction.
func (w EfficiencyTx) CheckIn(habitID string, day domain.Day, amount domain.Opt[float64]) (domain.Opt[domain.HabitCheckin], error) {
	return w.record(habitID, day, func(h domain.Habit, existing domain.Opt[domain.HabitCheckin], now int64) domain.HabitCheckin {
		return domain.CheckIn(h, day, existing, amount, now)
	})
}

// SetCheckinValue sets the day's amount (typed in); done when it reaches
// the goal. Returns the day's check-in; None when the habit is gone.
func (r *EfficiencyRepo) SetCheckinValue(ctx context.Context, habitID string, day domain.Day, value float64) (domain.Opt[domain.HabitCheckin], error) {
	return r.record(ctx, func(w EfficiencyTx) (domain.Opt[domain.HabitCheckin], error) {
		return w.SetCheckinValue(habitID, day, value)
	})
}

// SetCheckinValue is EfficiencyRepo.SetCheckinValue inside a transaction.
func (w EfficiencyTx) SetCheckinValue(habitID string, day domain.Day, value float64) (domain.Opt[domain.HabitCheckin], error) {
	return w.record(habitID, day, func(h domain.Habit, existing domain.Opt[domain.HabitCheckin], now int64) domain.HabitCheckin {
		return domain.SetCheckinValue(h, day, existing, value, now)
	})
}

// AbandonDay gives up on the day (放弃). Returns the day's check-in; None
// when the habit is gone.
func (r *EfficiencyRepo) AbandonDay(ctx context.Context, habitID string, day domain.Day) (domain.Opt[domain.HabitCheckin], error) {
	return r.record(ctx, func(w EfficiencyTx) (domain.Opt[domain.HabitCheckin], error) { return w.AbandonDay(habitID, day) })
}

// AbandonDay is EfficiencyRepo.AbandonDay inside a transaction.
func (w EfficiencyTx) AbandonDay(habitID string, day domain.Day) (domain.Opt[domain.HabitCheckin], error) {
	return w.record(habitID, day, func(h domain.Habit, existing domain.Opt[domain.HabitCheckin], now int64) domain.HabitCheckin {
		return domain.AbandonDay(h, day, existing, now)
	})
}

// UndoCheckin takes the day's check-in back (取消): a tombstone under the
// same id, which a later check-in brings back.
func (r *EfficiencyRepo) UndoCheckin(ctx context.Context, habitID string, day domain.Day) error {
	return r.write(ctx, func(w EfficiencyTx) error { return w.UndoCheckin(habitID, day) })
}

// UndoCheckin is EfficiencyRepo.UndoCheckin inside a transaction.
func (w EfficiencyTx) UndoCheckin(habitID string, day domain.Day) error {
	return tombstone(w, HabitCheckinTable, checkinStamp, domain.HabitCheckinID(habitID, day))
}

// record runs one of the check-in writes in its own transaction.
func (r *EfficiencyRepo) record(ctx context.Context, fn func(w EfficiencyTx) (domain.Opt[domain.HabitCheckin], error)) (domain.Opt[domain.HabitCheckin], error) {
	var out domain.Opt[domain.HabitCheckin]
	err := r.write(ctx, func(w EfficiencyTx) error {
		var err error
		out, err = fn(w)
		return err
	})
	if err != nil {
		return domain.None[domain.HabitCheckin](), err
	}
	return out, nil
}

// record writes the day's check-in that makeCheckin gives (from the habit,
// the day's row if there is one, tombstones included, and now); None when
// the habit is gone.
func (w EfficiencyTx) record(habitID string, day domain.Day,
	makeCheckin func(h domain.Habit, existing domain.Opt[domain.HabitCheckin], now int64) domain.HabitCheckin,
) (domain.Opt[domain.HabitCheckin], error) {
	none := domain.None[domain.HabitCheckin]()
	habit, err := HabitTable.Get(w.ctx, w.tx, habitID)
	if err != nil || !habit.OK || habit.V.DeletedAt.OK {
		return none, err
	}
	existing, err := HabitCheckinTable.Get(w.ctx, w.tx, domain.HabitCheckinID(habitID, day))
	if err != nil {
		return none, err
	}
	c := makeCheckin(habit.V, existing, w.r.nowMs())
	c.Dirty = true
	if err := HabitCheckinTable.Upsert(w.ctx, w.tx, c); err != nil {
		return none, err
	}
	return domain.Some(c), nil
}

// MARK: - Focus sessions

// SaveFocusSession stores a session the timer produced (or one typed in).
// Its id comes from its start, so saving the same run twice keeps one row
// (the first save's createdAt); a deleted one comes back.
func (r *EfficiencyRepo) SaveFocusSession(ctx context.Context, session domain.FocusSession) error {
	now := r.nowMs()
	return r.db.Write(ctx, func(tx Tx) error {
		s := session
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

// UpdateFocusSession edits a session (its note, task, length) with change,
// stamping it. Nothing happens if there is no such session.
func (r *EfficiencyRepo) UpdateFocusSession(ctx context.Context, id string, change func(s *domain.FocusSession)) error {
	return r.write(ctx, func(w EfficiencyTx) error { return w.UpdateFocusSession(id, change) })
}

// UpdateFocusSession is EfficiencyRepo.UpdateFocusSession inside a
// transaction.
func (w EfficiencyTx) UpdateFocusSession(id string, change func(s *domain.FocusSession)) error {
	return stamp(w, FocusSessionTable, focusSessionStamp, id, change)
}

// DeleteFocusSession deletes the session, leaving a tombstone.
func (r *EfficiencyRepo) DeleteFocusSession(ctx context.Context, id string) error {
	return r.write(ctx, func(w EfficiencyTx) error { return w.DeleteFocusSession(id) })
}

// DeleteFocusSession is EfficiencyRepo.DeleteFocusSession inside a
// transaction.
func (w EfficiencyTx) DeleteFocusSession(id string) error {
	return tombstone(w, FocusSessionTable, focusSessionStamp, id)
}

// MARK: - Countdowns

// AddCountdownArgs are AddCountdown's arguments. The zero value of each
// field is Swift's default.
type AddCountdownArgs struct {
	// ID is the new countdown's id; None: a new UUID v7.
	ID    domain.Opt[string]
	Title string
	Kind  domain.CountdownKind
	// Date is the event's date (Gregorian, even for a lunar one).
	Date    domain.Day
	Lunar   bool
	Repeats domain.CountdownRepeat
	Emoji   domain.Opt[string]
	// Color is ARGB, as a list's.
	Color       domain.Opt[int64]
	ShowInToday bool
	// Reminders are minutes from the midnight that starts the day (see
	// domain.CountdownReminder).
	Reminders []int
}

// AddCountdown adds a countdown at the end and returns its id.
func (r *EfficiencyRepo) AddCountdown(ctx context.Context, a AddCountdownArgs) (string, error) {
	c := r.makeCountdown(a)
	if err := r.db.Write(ctx, func(tx Tx) error { return CountdownTable.Insert(ctx, tx, c) }); err != nil {
		return "", err
	}
	return c.ID, nil
}

// makeCountdown is the row AddCountdown inserts, not stored yet.
func (r *EfficiencyRepo) makeCountdown(a AddCountdownArgs) domain.Countdown {
	now := r.nowMs()
	c := domain.NewCountdown(a.ID.OrElse(r.newID))
	c.Title, c.Kind, c.Date, c.Lunar, c.Repeats = a.Title, a.Kind, a.Date, a.Lunar, a.Repeats
	c.Emoji, c.Color, c.ShowInToday, c.Reminders = a.Emoji, a.Color, a.ShowInToday, a.Reminders
	c.SortOrder, c.CreatedAt, c.UpdatedAt = float64(now), now, now
	return c
}

// UpdateCountdown edits a countdown with change, stamping it. Nothing
// happens if there is no such countdown.
func (r *EfficiencyRepo) UpdateCountdown(ctx context.Context, id string, change func(c *domain.Countdown)) error {
	return r.write(ctx, func(w EfficiencyTx) error { return w.UpdateCountdown(id, change) })
}

// UpdateCountdown is EfficiencyRepo.UpdateCountdown inside a transaction.
func (w EfficiencyTx) UpdateCountdown(id string, change func(c *domain.Countdown)) error {
	return stamp(w, CountdownTable, countdownStamp, id, change)
}

// SetCountdownPinned pins (置顶) or unpins the countdown.
func (r *EfficiencyRepo) SetCountdownPinned(ctx context.Context, id string, pinned bool) error {
	now := r.nowMs()
	return r.UpdateCountdown(ctx, id, func(c *domain.Countdown) {
		c.PinnedAt = domain.None[int64]()
		if pinned {
			c.PinnedAt = domain.Some(now)
		}
	})
}

// DeleteCountdown deletes the countdown, leaving a tombstone.
func (r *EfficiencyRepo) DeleteCountdown(ctx context.Context, id string) error {
	return r.write(ctx, func(w EfficiencyTx) error { return w.DeleteCountdown(id) })
}

// DeleteCountdown is EfficiencyRepo.DeleteCountdown inside a transaction.
func (w EfficiencyTx) DeleteCountdown(id string) error {
	return tombstone(w, CountdownTable, countdownStamp, id)
}

// MARK: - Many at once

// InsertAll writes whole records as they are, all in one transaction (an
// import, the demo data): each stamped like every other write (updatedAt
// now, dirty, not deleted, createdAt now when it has none), replacing a row
// with the same id (keeping its createdAt and serverVersion). Nothing is
// worked out on the way: a check-in's status, archive and pin times, order
// numbers are taken as given. Any of the slices may be nil.
func (r *EfficiencyRepo) InsertAll(ctx context.Context, habits []domain.Habit, checkins []domain.HabitCheckin,
	focusSessions []domain.FocusSession, countdowns []domain.Countdown,
) error {
	now := r.nowMs()
	return r.db.Write(ctx, func(tx Tx) error {
		if err := put(ctx, tx, HabitTable, habitStamp, habits, now); err != nil {
			return err
		}
		if err := put(ctx, tx, HabitCheckinTable, checkinStamp, checkins, now); err != nil {
			return err
		}
		if err := put(ctx, tx, FocusSessionTable, focusSessionStamp, focusSessions, now); err != nil {
			return err
		}
		return put(ctx, tx, CountdownTable, countdownStamp, countdowns, now)
	})
}

// put is InsertAll for one table.
func put[R any](ctx context.Context, tx Tx, table *Table[R], fields func(*R) syncStamp, records []R, now int64) error {
	for _, r := range records {
		s := fields(&r)
		existing, err := table.Get(ctx, tx, s.id)
		if err != nil {
			return err
		}
		if existing.OK {
			e := fields(&existing.V)
			*s.createdAt, *s.serverVersion = *e.createdAt, *e.serverVersion
		} else if *s.createdAt == 0 {
			*s.createdAt = now
		}
		*s.updatedAt = now
		*s.deletedAt = domain.None[int64]()
		*s.dirty = true
		if err := table.Upsert(ctx, tx, r); err != nil {
			return err
		}
	}
	return nil
}
