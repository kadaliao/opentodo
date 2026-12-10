// The efficiency module's recorded writes (`EfficiencyRepo+Recorded.swift`)
// and putting them back with `TaskRepo.restore`: a check-in undone is gone
// again, a check-in taken back comes back (even after sync removed its
// tombstone), a deleted habit returns with its check-ins, later edits
// survive.

import Foundation
import GRDB
import Testing
@testable import OpenTodoData

@Suite struct EfficiencyRecordedTests {
    let day = Day(2026, 11, 16)

    func live(_ db: AppDatabase) async throws -> EfficiencyData { try await db.readEfficiencyData() }

    @Test("checking in, then undoing it: the check-in is gone")
    func checkInUndo() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let habit = try await eff.addHabit(name: "跑步")
        let (c, diff) = try await eff.checkInRecorded(habit, on: day)
        #expect(c?.status == .done)
        #expect(diff.checkins.count == 1 && diff.checkins[0].isCreated)
        #expect(try await live(f.db).checkins.count == 1)

        let report = try await f.repo.restore(diff)
        #expect(report.restored == 1 && report.isComplete)
        #expect(try await live(f.db).checkins.isEmpty)
        // A check-in on a habit that's gone writes nothing.
        try await eff.deleteHabit(habit)
        let (none, empty) = try await eff.checkInRecorded(habit, on: day)
        #expect(none == nil && empty.isEmpty)
    }

    @Test("a count habit: +1 then undo goes back to the earlier amount")
    func countUndo() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let habit = try await eff.addHabit(name: "喝水", goalKind: .count, goal: 8, unit: "杯")
        try await eff.setCheckinValue(habit, on: day, value: 3)
        let (c, diff) = try await eff.checkInRecorded(habit, on: day, amount: 2)
        #expect(c?.value == 5 && c?.status == .partial)
        _ = try await f.repo.restore(diff)
        #expect(try await live(f.db).checkins.first?.value == 3)
    }

    @Test("taking a check-in back, then undoing: it returns, even after sync removed the tombstone")
    func takeBackUndo() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let habit = try await eff.addHabit(name: "跑步")
        try await eff.checkIn(habit, on: day)
        let before = try #require(try await live(f.db).checkins.first)

        let diff = try await eff.undoCheckinRecorded(habit, on: day)
        #expect(try await live(f.db).checkins.isEmpty)
        _ = try await f.repo.restore(diff)
        let back = try #require(try await live(f.db).checkins.first)
        #expect(back.id == before.id && back.status == .done && back.value == 1)

        // Again, but the tombstone was synced and purged meanwhile.
        let again = try await eff.undoCheckinRecorded(habit, on: day)
        try await f.db.writer.write { db in
            try db.execute(sql: "UPDATE habit_checkins SET dirty = 0")
            try purgeSyncedTombstones(db)
        }
        let report = try await f.repo.restore(again)
        #expect(report.reinserted == 1)
        #expect(try await live(f.db).checkins.first?.status == .done)
    }

    @Test("habits: made, edited, deleted with check-ins; each undone")
    func habits() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let (id, made) = try await eff.addHabitRecorded(name: "冥想", frequency: .weekdays([1, 3, 5]), section: .morning)
        #expect(made.habit(id)?.isCreated == true)
        let edit = try await eff.updateHabitRecorded(id, HabitEdit(name: "早上冥想", goalKind: .count, goal: 10, unit: "分钟"))
        #expect(edit.habit(id)?.after?.name == "早上冥想" && edit.habit(id)?.before?.name == "冥想")
        try await eff.checkIn(id, on: day)
        try await eff.checkIn(id, on: day + 2)

        let gone = try await eff.deleteHabitRecorded(id)
        #expect(gone.habits.count == 1 && gone.checkins.count == 2)
        var now = try await live(f.db)
        #expect(now.habits.isEmpty && now.checkins.isEmpty)
        _ = try await f.repo.restore(gone)
        now = try await live(f.db)
        #expect(now.habits.count == 1 && now.checkins.count == 2)

        _ = try await f.repo.restore(edit)
        #expect(try await live(f.db).habits.first?.name == "冥想")
        // Archiving is an edit too.
        let archived = try await eff.updateHabitRecorded(id, HabitEdit(archived: true))
        #expect(try await live(f.db).habits.first?.archivedAt != nil)
        _ = try await f.repo.restore(archived)
        #expect(try await live(f.db).habits.first?.archivedAt == nil)

        // Made by the write and changed since: it stays, reported.
        try await eff.updateHabit(id) { $0.unit = "次" }
        let report = try await f.repo.restore(made)
        #expect(report.skipped.first?.kind == .habit)
        #expect(try await live(f.db).habits.count == 1)
    }

    @Test("countdowns: made, edited, deleted; each undone; a later edit survives")
    func countdowns() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let (id, made) = try await eff.addCountdownRecorded(title: "春节", kind: .holiday, date: Day(2027, 2, 6), repeats: .yearly)
        #expect(made.countdown(id)?.isCreated == true)
        let edit = try await eff.updateCountdownRecorded(id, CountdownEdit(title: "过年", showInToday: true, pinned: true))
        #expect(try await live(f.db).countdowns.first?.pinnedAt != nil)
        // The person changes the date afterwards: undoing the edit keeps it.
        try await eff.updateCountdown(id) { $0.date = Day(2027, 2, 7) }
        _ = try await f.repo.restore(edit)
        let c = try #require(try await live(f.db).countdowns.first)
        #expect(c.title == "春节" && !c.showInToday && c.pinnedAt == nil && c.date == Day(2027, 2, 7))

        let gone = try await eff.deleteCountdownRecorded(id)
        #expect(try await live(f.db).countdowns.isEmpty)
        _ = try await f.repo.restore(gone)
        #expect(try await live(f.db).countdowns.count == 1)
        // Undoing the creation (after the date edit) leaves it, reported.
        let report = try await f.repo.restore(made)
        #expect(!report.isComplete)
    }

    @Test("tasks and efficiency rows in one undo")
    func mixed() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let habit = try await eff.addHabit(name: "跑步")
        let (_, task) = try await f.repo.addTaskRecorded(NewTask(title: "买跑鞋"))
        let (_, checkin) = try await eff.checkInRecorded(habit, on: day)
        let report = try await f.repo.restore([task, checkin])
        #expect(report.restored == 2)
        #expect(try await f.tasks().isEmpty)
        #expect(try await live(f.db).checkins.isEmpty)
    }
}

/// A check-in taken back (recorded), its tombstone synced and purged, the
/// same day checked in again (recorded: the id is the habit and the day, so
/// the row is made anew), then undone. Each write a few minutes after the
/// last, as in the app, so the tombstones' times differ.
@Suite struct CheckinPurgedTombstoneTests {
    let day = Day(2026, 11, 16)

    func live(_ db: AppDatabase) async throws -> [HabitCheckin] { try await db.readEfficiencyData().checkins }

    /// What the server has, and its tombstones dropped here
    /// (`purgeSyncedTombstones` after a sync).
    func syncAndPurge(_ f: RepoFixture) async throws {
        try await f.db.writer.write { db in
            for table in SyncedTable.allCases { try db.execute(sql: "UPDATE \(table.rawValue) SET dirty = 0") }
            try purgeSyncedTombstones(db)
        }
    }

    /// A count habit at 3 of 8 cups; takeBack and checkIn are the two
    /// recorded writes, `purge` whether sync purged the tombstone between them.
    func sequence(purge: Bool) async throws -> (RepoFixture, takeBack: RowDiff, checkIn: RowDiff) {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let habit = try await eff.addHabit(name: "喝水", goalKind: .count, goal: 8, unit: "杯")
        try await eff.setCheckinValue(habit, on: day, value: 3)
        f.clock.advance(minutes: 5)
        let takeBack = try await eff.undoCheckinRecorded(habit, on: day)
        f.clock.advance(minutes: 5)
        if purge { try await syncAndPurge(f) }
        f.clock.advance(minutes: 5)
        let (c, checkIn) = try await eff.checkInRecorded(habit, on: day)
        #expect(c?.value == 1)
        #expect(checkIn.checkins.first?.isCreated == purge)
        f.clock.advance(minutes: 5)
        return (f, takeBack, checkIn)
    }

    func expectAsBefore(_ f: RepoFixture) async throws {
        let c = try #require(try await live(f.db).first)
        #expect(c.value == 3 && c.status == .partial)
        #expect(c.createdAt == TestClock().ms)
        #expect(c.dirty && c.updatedAt == f.clock.ms)
    }

    @Test("undoing both in one go: checked in again, at the amount it had, with no message", arguments: [true, false])
    func undoBoth(purge: Bool) async throws {
        let (f, takeBack, checkIn) = try await sequence(purge: purge)
        let report = try await f.repo.restore([takeBack, checkIn])
        #expect(report.isComplete && report.message == "", "\(report)")
        try await expectAsBefore(f)
    }

    @Test("undoing them one at a time, newest first: the same", arguments: [true, false])
    func oneAtATime(purge: Bool) async throws {
        let (f, takeBack, checkIn) = try await sequence(purge: purge)
        let first = try await f.repo.restore(checkIn)
        #expect(first.isComplete && first.restored == 1)
        #expect(try await live(f.db).isEmpty)
        f.clock.advance(minutes: 5)
        let second = try await f.repo.restore(takeBack)
        #expect(second.isComplete && second.message == "", "\(second)")
        try await expectAsBefore(f)
    }

    @Test("taken back twice (the second stamps the tombstone again), purged, checked in again: undoing all three")
    func takenBackTwice() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let habit = try await eff.addHabit(name: "喝水", goalKind: .count, goal: 8, unit: "杯")
        try await eff.setCheckinValue(habit, on: day, value: 3)
        f.clock.advance(minutes: 5)
        let first = try await eff.undoCheckinRecorded(habit, on: day)
        f.clock.advance(minutes: 5)
        let second = try await eff.undoCheckinRecorded(habit, on: day)
        #expect(second.checkins.first?.before?.deletedAt != nil)
        f.clock.advance(minutes: 5)
        try await syncAndPurge(f)
        f.clock.advance(minutes: 5)
        let (_, again) = try await eff.checkInRecorded(habit, on: day)
        f.clock.advance(minutes: 5)
        let report = try await f.repo.restore([first, second, again])
        #expect(report.isComplete && report.message == "", "\(report)")
        try await expectAsBefore(f)
    }

    @Test("one at a time with a sync in between, which purges the undo's tombstone too")
    func oneAtATimeSyncedBetween() async throws {
        let (f, takeBack, checkIn) = try await sequence(purge: true)
        _ = try await f.repo.restore(checkIn)
        try await syncAndPurge(f)
        f.clock.advance(minutes: 5)
        let second = try await f.repo.restore(takeBack)
        #expect(second.isComplete && second.reinserted == 1)
        try await expectAsBefore(f)
    }

    @Test("undoing only the newer: taken back, as the first write left it", arguments: [true, false])
    func onlyTheNewer(purge: Bool) async throws {
        let (f, _, checkIn) = try await sequence(purge: purge)
        let report = try await f.repo.restore(checkIn)
        #expect(report.isComplete && report.restored == 1)
        #expect(try await live(f.db).isEmpty)
    }

    @Test("the check-in made again still stands: undoing the take-back leaves it, complete", arguments: [true, false])
    func onlyTheOlder(purge: Bool) async throws {
        let (f, takeBack, _) = try await sequence(purge: purge)
        let report = try await f.repo.restore(takeBack)
        #expect(report.isComplete)
        #expect(try await live(f.db).first?.value == 1)
    }

    @Test("taken back again by hand after it was made anew: brought back, as when that tombstone is purged too")
    func takenBackByHandAfterPurge() async throws {
        let (f, takeBack, _) = try await sequence(purge: true)
        let eff = f.repo.efficiencyRepo()
        try await eff.undoCheckin(try #require(try await f.db.readEfficiencyData().habits.first).id, on: day)
        f.clock.advance(minutes: 5)
        let report = try await f.repo.restore(takeBack)
        #expect(report.isComplete && report.restored == 1)
        try await expectAsBefore(f)
    }

    @Test("still protected: checked in and taken back by hand with no purge, the take-back is not undone")
    func changedByHandWithoutPurge() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let habit = try await eff.addHabit(name: "跑步")
        try await eff.checkIn(habit, on: day)
        f.clock.advance(minutes: 5)
        let takeBack = try await eff.undoCheckinRecorded(habit, on: day)
        f.clock.advance(minutes: 5)
        try await eff.checkIn(habit, on: day)
        f.clock.advance(minutes: 5)
        try await eff.undoCheckin(habit, on: day)
        f.clock.advance(minutes: 5)
        let report = try await f.repo.restore(takeBack)
        #expect(report.message == "有 1 项之后改过，没有撤回。")
        #expect(try await live(f.db).isEmpty)
    }

    @Test("habits and countdowns deleted, purged: undo puts them back (their ids are never made again)")
    func habitAndCountdownPurged() async throws {
        let f = try RepoFixture()
        let eff = f.repo.efficiencyRepo()
        let habit = try await eff.addHabit(name: "跑步")
        try await eff.checkIn(habit, on: day)
        let countdown = try await eff.addCountdown(title: "春节", date: Day(2027, 2, 6))
        f.clock.advance(minutes: 5)
        let goneHabit = try await eff.deleteHabitRecorded(habit)
        let goneCountdown = try await eff.deleteCountdownRecorded(countdown)
        f.clock.advance(minutes: 5)
        try await syncAndPurge(f)
        f.clock.advance(minutes: 5)
        let report = try await f.repo.restore([goneHabit, goneCountdown])
        #expect(report.isComplete && report.reinserted == 3)
        let now = try await f.db.readEfficiencyData()
        #expect(now.habits.count == 1 && now.checkins.count == 1 && now.countdowns.count == 1)
    }
}
