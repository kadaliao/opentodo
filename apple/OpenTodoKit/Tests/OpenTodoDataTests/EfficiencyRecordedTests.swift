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
