// Ported from apple/OpenTodoKit/Tests/OpenTodoDataTests/EfficiencyRecordedTests.swift,
// every case (6, and the 9 of CheckinPurgedTombstoneTests, the plain
// Swift cases with `arguments: [true, false]` as two subtests): the
// efficiency module's recorded writes
// (efficiency_repo_recorded.go) and putting them back with TaskRepo.Restore:
// a check-in undone is gone again, a check-in taken back comes back (even
// after sync removed its tombstone), a deleted habit returns with its
// check-ins, later edits survive.

package data

import (
	"fmt"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// effLive is `db.readEfficiencyData()`.
func effLive(t *testing.T, db *DB) EfficiencyData {
	t.Helper()
	d, err := db.ReadEfficiencyData(ctx)
	must(t, err)
	return d
}

// firstOf is `try #require(rows.first)`.
func firstOf[R any](t *testing.T, rows []R) R {
	t.Helper()
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	return rows[0]
}

// EfficiencyRecordedTests: "checking in, then undoing it: the check-in is gone"
func TestEfficiencyRecordedCheckInUndo(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "跑步"})
	c, diff, err := eff.CheckInRecorded(ctx, habit, d1116, domain.None[float64]())
	must(t, err)
	expectTrue(t, c.OK && c.V.Status == domain.CheckinDone, "done")
	expectTrue(t, len(diff.Checkins) == 1 && diff.Checkins[0].IsCreated(), "one check-in, made by the write")
	expectEqual(t, len(effLive(t, f.db).Checkins), 1)

	report, err := f.repo.Restore(ctx, diff)
	must(t, err)
	expectTrue(t, report.Restored == 1 && report.IsComplete(), "one row put back, complete")
	expectEqual(t, len(effLive(t, f.db).Checkins), 0)
	// A check-in on a habit that's gone writes nothing.
	must(t, eff.DeleteHabit(ctx, habit))
	none, empty, err := eff.CheckInRecorded(ctx, habit, d1116, domain.None[float64]())
	must(t, err)
	expectTrue(t, !none.OK && empty.IsEmpty(), "no check-in, nothing recorded")
}

// EfficiencyRecordedTests: "a count habit: +1 then undo goes back to the earlier amount"
func TestEfficiencyRecordedCountUndo(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "喝水", GoalKind: domain.HabitGoalCount, Goal: some(8.0), Unit: "杯"})
	_, err := eff.SetCheckinValue(ctx, habit, d1116, 3)
	must(t, err)
	c, diff, err := eff.CheckInRecorded(ctx, habit, d1116, some(2.0))
	must(t, err)
	expectTrue(t, c.OK && c.V.Value == 5 && c.V.Status == domain.CheckinPartial, "5 of 8: partial")
	_, err = f.repo.Restore(ctx, diff)
	must(t, err)
	checkins := effLive(t, f.db).Checkins
	expectTrue(t, len(checkins) > 0 && checkins[0].Value == 3, "back to 3")
}

// EfficiencyRecordedTests: "taking a check-in back, then undoing: it returns, even after sync removed the tombstone"
func TestEfficiencyRecordedTakeBackUndo(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "跑步"})
	checkIn(t, eff, habit, d1116, domain.None[float64]())
	live := effLive(t, f.db).Checkins
	if len(live) == 0 {
		t.Fatal("no check-in")
	}
	before := live[0]

	diff, err := eff.UndoCheckinRecorded(ctx, habit, d1116)
	must(t, err)
	expectEqual(t, len(effLive(t, f.db).Checkins), 0)
	_, err = f.repo.Restore(ctx, diff)
	must(t, err)
	live = effLive(t, f.db).Checkins
	if len(live) == 0 {
		t.Fatal("the check-in didn't come back")
	}
	back := live[0]
	expectTrue(t, back.ID == before.ID && back.Status == domain.CheckinDone && back.Value == 1, "the same check-in, done")

	// Again, but the tombstone was synced and purged meanwhile.
	again, err := eff.UndoCheckinRecorded(ctx, habit, d1116)
	must(t, err)
	write(t, f.db, func(tx Tx) error {
		if err := exec(ctx, tx, "UPDATE habit_checkins SET dirty = 0"); err != nil {
			return err
		}
		return purgeSyncedTombstones(ctx, tx)
	})
	report, err := f.repo.Restore(ctx, again)
	must(t, err)
	expectEqual(t, report.Reinserted, 1)
	live = effLive(t, f.db).Checkins
	expectTrue(t, len(live) > 0 && live[0].Status == domain.CheckinDone, "back, done")
}

// EfficiencyRecordedTests: "habits: made, edited, deleted with check-ins; each undone"
func TestEfficiencyRecordedHabits(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	id, made, err := eff.AddHabitRecorded(ctx, AddHabitArgs{Name: "冥想", Frequency: domain.HabitWeekdays(1, 3, 5),
		Section: domain.HabitMorning})
	must(t, err)
	expectTrue(t, requireChange(t, made.Habit(id)).IsCreated(), "made by the write")
	edit, err := eff.UpdateHabitRecorded(ctx, id, HabitEdit{Name: some("早上冥想"), GoalKind: some(domain.HabitGoalCount),
		Goal: some(10.0), Unit: some("分钟")})
	must(t, err)
	c := requireChange(t, edit.Habit(id))
	expectTrue(t, c.After.V.Name == "早上冥想" && c.Before.V.Name == "冥想", "before and after")
	checkIn(t, eff, id, d1116, domain.None[float64]())
	checkIn(t, eff, id, d1116+2, domain.None[float64]())

	gone, err := eff.DeleteHabitRecorded(ctx, id)
	must(t, err)
	expectTrue(t, len(gone.Habits) == 1 && len(gone.Checkins) == 2, "the habit and its two check-ins")
	now := effLive(t, f.db)
	expectTrue(t, len(now.Habits) == 0 && len(now.Checkins) == 0, "all gone")
	_, err = f.repo.Restore(ctx, gone)
	must(t, err)
	now = effLive(t, f.db)
	expectTrue(t, len(now.Habits) == 1 && len(now.Checkins) == 2, "all back")

	_, err = f.repo.Restore(ctx, edit)
	must(t, err)
	expectEqual(t, firstOf(t, effLive(t, f.db).Habits).Name, "冥想")
	// Archiving is an edit too.
	archived, err := eff.UpdateHabitRecorded(ctx, id, HabitEdit{Archived: some(true)})
	must(t, err)
	expectTrue(t, firstOf(t, effLive(t, f.db).Habits).ArchivedAt.OK, "archived")
	_, err = f.repo.Restore(ctx, archived)
	must(t, err)
	expectEqual(t, firstOf(t, effLive(t, f.db).Habits).ArchivedAt, domain.None[int64]())

	// Made by the write and changed since: it stays, reported.
	must(t, eff.UpdateHabit(ctx, id, func(h *domain.Habit) { h.Unit = "次" }))
	report, err := f.repo.Restore(ctx, made)
	must(t, err)
	expectTrue(t, len(report.Skipped) > 0 && report.Skipped[0].Kind == SkippedHabit, "the habit is skipped")
	expectEqual(t, len(effLive(t, f.db).Habits), 1)
}

// EfficiencyRecordedTests: "countdowns: made, edited, deleted; each undone; a later edit survives"
func TestEfficiencyRecordedCountdowns(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	id, made, err := eff.AddCountdownRecorded(ctx, AddCountdownArgs{Title: "春节", Kind: domain.CountdownHoliday,
		Date: domain.NewDay(2027, 2, 6), Repeats: domain.CountdownRepeatYearly}, false)
	must(t, err)
	expectTrue(t, requireChange(t, made.Countdown(id)).IsCreated(), "made by the write")
	edit, err := eff.UpdateCountdownRecorded(ctx, id, CountdownEdit{Title: some("过年"), ShowInToday: some(true), Pinned: some(true)})
	must(t, err)
	expectTrue(t, firstOf(t, effLive(t, f.db).Countdowns).PinnedAt.OK, "pinned")
	// The person changes the date afterwards: undoing the edit keeps it.
	must(t, eff.UpdateCountdown(ctx, id, func(c *domain.Countdown) { c.Date = domain.NewDay(2027, 2, 7) }))
	_, err = f.repo.Restore(ctx, edit)
	must(t, err)
	c := firstOf(t, effLive(t, f.db).Countdowns)
	expectTrue(t, c.Title == "春节" && !c.ShowInToday && !c.PinnedAt.OK && c.Date == domain.NewDay(2027, 2, 7),
		"the edit undone, the later date kept")

	gone, err := eff.DeleteCountdownRecorded(ctx, id)
	must(t, err)
	expectEqual(t, len(effLive(t, f.db).Countdowns), 0)
	_, err = f.repo.Restore(ctx, gone)
	must(t, err)
	expectEqual(t, len(effLive(t, f.db).Countdowns), 1)
	// Undoing the creation (after the date edit) leaves it, reported.
	report, err := f.repo.Restore(ctx, made)
	must(t, err)
	expectTrue(t, !report.IsComplete(), "not complete")
}

// EfficiencyRecordedTests: "tasks and efficiency rows in one undo"
func TestEfficiencyRecordedMixed(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "跑步"})
	_, task, err := f.repo.AddTaskRecorded(ctx, NewTask{Title: "买跑鞋"}, noID())
	must(t, err)
	_, checkin, err := eff.CheckInRecorded(ctx, habit, d1116, domain.None[float64]())
	must(t, err)
	report, err := f.repo.Restore(ctx, task, checkin)
	must(t, err)
	expectEqual(t, report.Restored, 2)
	expectEqual(t, len(f.tasks(t)), 0)
	expectEqual(t, len(effLive(t, f.db).Checkins), 0)
}

// MARK: - CheckinPurgedTombstoneTests

// A check-in taken back (recorded), its tombstone synced and purged, the
// same day checked in again (recorded: the id is the habit and the day, so
// the row is made anew), then undone. Each write a few minutes after the
// last, as in the app, so the tombstones' times differ.

// syncAndPurge is what the server has, and its tombstones dropped here
// (purgeSyncedTombstones after a sync).
func syncAndPurge(t *testing.T, db *DB) {
	t.Helper()
	write(t, db, func(tx Tx) error {
		for _, table := range allSyncedTables {
			if err := exec(ctx, tx, "UPDATE "+string(table)+" SET dirty = 0"); err != nil {
				return err
			}
		}
		return purgeSyncedTombstones(ctx, tx)
	})
}

// purgedSequence is Swift's `sequence(purge:)`: a count habit at 3 of 8
// cups; takeBack and checkIn are the two recorded writes, purge whether
// sync purged the tombstone between them.
func purgedSequence(t *testing.T, purge bool) (f repoFixture, takeBack, checkIn RowDiff) {
	t.Helper()
	f = newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "喝水", GoalKind: domain.HabitGoalCount, Goal: some(8.0), Unit: "杯"})
	_, err := eff.SetCheckinValue(ctx, habit, d1116, 3)
	must(t, err)
	f.clock.advance(5 * time.Minute)
	takeBack, err = eff.UndoCheckinRecorded(ctx, habit, d1116)
	must(t, err)
	f.clock.advance(5 * time.Minute)
	if purge {
		syncAndPurge(t, f.db)
	}
	f.clock.advance(5 * time.Minute)
	c, checkIn, err := eff.CheckInRecorded(ctx, habit, d1116, domain.None[float64]())
	must(t, err)
	expectTrue(t, c.OK && c.V.Value == 1, "checked in again: 1")
	expectEqual(t, len(checkIn.Checkins) == 1 && checkIn.Checkins[0].IsCreated(), purge)
	f.clock.advance(5 * time.Minute)
	return f, takeBack, checkIn
}

// expectAsBefore is Swift's helper: the check-in at 3 of 8 again, stamped.
func expectAsBefore(t *testing.T, f repoFixture) {
	t.Helper()
	c := firstOf(t, effLive(t, f.db).Checkins)
	expectTrue(t, c.Value == 3 && c.Status == domain.CheckinPartial, "3 of 8 again")
	expectEqual(t, c.CreatedAt, testStart().UnixMilli())
	expectTrue(t, c.Dirty && c.UpdatedAt == f.clock.ms(), "stamped and dirty")
}

// withAndWithoutPurge runs fn as two subtests, Swift's `arguments: [true, false]`.
func withAndWithoutPurge(t *testing.T, fn func(t *testing.T, purge bool)) {
	t.Run("purged", func(t *testing.T) { fn(t, true) })
	t.Run("not purged", func(t *testing.T) { fn(t, false) })
}

// CheckinPurgedTombstoneTests: "undoing both in one go: checked in again, at the amount it had, with no message"
func TestCheckinPurgedTombstoneUndoBoth(t *testing.T) {
	withAndWithoutPurge(t, func(t *testing.T, purge bool) {
		f, takeBack, checkIn := purgedSequence(t, purge)
		report, err := f.repo.Restore(ctx, takeBack, checkIn)
		must(t, err)
		expectTrue(t, report.IsComplete() && report.Message() == "", fmt.Sprintf("complete, no message: %+v", report))
		expectAsBefore(t, f)
	})
}

// CheckinPurgedTombstoneTests: "undoing them one at a time, newest first: the same"
func TestCheckinPurgedTombstoneOneAtATime(t *testing.T) {
	withAndWithoutPurge(t, func(t *testing.T, purge bool) {
		f, takeBack, checkIn := purgedSequence(t, purge)
		first, err := f.repo.Restore(ctx, checkIn)
		must(t, err)
		expectTrue(t, first.IsComplete() && first.Restored == 1, "the check-in undone")
		expectEqual(t, len(effLive(t, f.db).Checkins), 0)
		f.clock.advance(5 * time.Minute)
		second, err := f.repo.Restore(ctx, takeBack)
		must(t, err)
		expectTrue(t, second.IsComplete() && second.Message() == "", fmt.Sprintf("complete, no message: %+v", second))
		expectAsBefore(t, f)
	})
}

// CheckinPurgedTombstoneTests: "taken back twice (the second stamps the tombstone again), purged, checked in again: undoing all three"
func TestCheckinPurgedTombstoneTakenBackTwice(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "喝水", GoalKind: domain.HabitGoalCount, Goal: some(8.0), Unit: "杯"})
	_, err := eff.SetCheckinValue(ctx, habit, d1116, 3)
	must(t, err)
	f.clock.advance(5 * time.Minute)
	first, err := eff.UndoCheckinRecorded(ctx, habit, d1116)
	must(t, err)
	f.clock.advance(5 * time.Minute)
	second, err := eff.UndoCheckinRecorded(ctx, habit, d1116)
	must(t, err)
	expectTrue(t, len(second.Checkins) == 1 && second.Checkins[0].Before.V.DeletedAt.OK, "the second one changes a tombstone")
	f.clock.advance(5 * time.Minute)
	syncAndPurge(t, f.db)
	f.clock.advance(5 * time.Minute)
	_, again, err := eff.CheckInRecorded(ctx, habit, d1116, domain.None[float64]())
	must(t, err)
	f.clock.advance(5 * time.Minute)
	report, err := f.repo.Restore(ctx, first, second, again)
	must(t, err)
	expectTrue(t, report.IsComplete() && report.Message() == "", fmt.Sprintf("complete, no message: %+v", report))
	expectAsBefore(t, f)
}

// CheckinPurgedTombstoneTests: "one at a time with a sync in between, which purges the undo's tombstone too"
func TestCheckinPurgedTombstoneOneAtATimeSyncedBetween(t *testing.T) {
	f, takeBack, checkIn := purgedSequence(t, true)
	_, err := f.repo.Restore(ctx, checkIn)
	must(t, err)
	syncAndPurge(t, f.db)
	f.clock.advance(5 * time.Minute)
	second, err := f.repo.Restore(ctx, takeBack)
	must(t, err)
	expectTrue(t, second.IsComplete() && second.Reinserted == 1, "inserted again, complete")
	expectAsBefore(t, f)
}

// CheckinPurgedTombstoneTests: "undoing only the newer: taken back, as the first write left it"
func TestCheckinPurgedTombstoneOnlyTheNewer(t *testing.T) {
	withAndWithoutPurge(t, func(t *testing.T, purge bool) {
		f, _, checkIn := purgedSequence(t, purge)
		report, err := f.repo.Restore(ctx, checkIn)
		must(t, err)
		expectTrue(t, report.IsComplete() && report.Restored == 1, "the check-in undone")
		expectEqual(t, len(effLive(t, f.db).Checkins), 0)
	})
}

// CheckinPurgedTombstoneTests: "the check-in made again still stands: undoing the take-back leaves it, complete"
func TestCheckinPurgedTombstoneOnlyTheOlder(t *testing.T) {
	withAndWithoutPurge(t, func(t *testing.T, purge bool) {
		f, takeBack, _ := purgedSequence(t, purge)
		report, err := f.repo.Restore(ctx, takeBack)
		must(t, err)
		expectTrue(t, report.IsComplete(), "complete")
		expectEqual(t, firstOf(t, effLive(t, f.db).Checkins).Value, 1.0)
	})
}

// CheckinPurgedTombstoneTests: "taken back again by hand after it was made anew: brought back, as when that tombstone is purged too"
func TestCheckinPurgedTombstoneTakenBackByHand(t *testing.T) {
	f, takeBack, _ := purgedSequence(t, true)
	eff := f.repo.EfficiencyRepo()
	must(t, eff.UndoCheckin(ctx, firstOf(t, effLive(t, f.db).Habits).ID, d1116))
	f.clock.advance(5 * time.Minute)
	report, err := f.repo.Restore(ctx, takeBack)
	must(t, err)
	expectTrue(t, report.IsComplete() && report.Restored == 1, "brought back, complete")
	expectAsBefore(t, f)
}

// CheckinPurgedTombstoneTests: "still protected: checked in and taken back by hand with no purge, the take-back is not undone"
func TestCheckinPurgedTombstoneStillProtected(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "跑步"})
	checkIn(t, eff, habit, d1116, domain.None[float64]())
	f.clock.advance(5 * time.Minute)
	takeBack, err := eff.UndoCheckinRecorded(ctx, habit, d1116)
	must(t, err)
	f.clock.advance(5 * time.Minute)
	checkIn(t, eff, habit, d1116, domain.None[float64]())
	f.clock.advance(5 * time.Minute)
	must(t, eff.UndoCheckin(ctx, habit, d1116))
	f.clock.advance(5 * time.Minute)
	report, err := f.repo.Restore(ctx, takeBack)
	must(t, err)
	expectEqual(t, report.Message(), "有 1 项之后改过，没有撤回。")
	expectEqual(t, len(effLive(t, f.db).Checkins), 0)
}

// CheckinPurgedTombstoneTests: "habits and countdowns deleted, purged: undo puts them back (their ids are never made again)"
func TestCheckinPurgedTombstoneHabitAndCountdown(t *testing.T) {
	f := newRepoFixture(t, nil, nil)
	eff := f.repo.EfficiencyRepo()
	habit := addHabit(t, eff, AddHabitArgs{Name: "跑步"})
	checkIn(t, eff, habit, d1116, domain.None[float64]())
	countdown := addCountdown(t, eff, AddCountdownArgs{Title: "春节", Date: domain.NewDay(2027, 2, 6)})
	f.clock.advance(5 * time.Minute)
	goneHabit, err := eff.DeleteHabitRecorded(ctx, habit)
	must(t, err)
	goneCountdown, err := eff.DeleteCountdownRecorded(ctx, countdown)
	must(t, err)
	f.clock.advance(5 * time.Minute)
	syncAndPurge(t, f.db)
	f.clock.advance(5 * time.Minute)
	report, err := f.repo.Restore(ctx, goneHabit, goneCountdown)
	must(t, err)
	expectTrue(t, report.IsComplete() && report.Reinserted == 3, fmt.Sprintf("three rows inserted again: %+v", report))
	now := effLive(t, f.db)
	expectTrue(t, len(now.Habits) == 1 && len(now.Checkins) == 1 && len(now.Countdowns) == 1, "all back")
}
