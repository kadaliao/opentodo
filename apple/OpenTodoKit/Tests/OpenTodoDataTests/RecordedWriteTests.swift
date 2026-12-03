// The recorded writes (`TaskRepo+Recorded.swift`) and putting them back:
// every write undone leaves the database as it was, field for field
// (`updatedAt` / `dirty` aside); later edits by the person survive; rows the
// sync engine removed come back.

import Foundation
import GRDB
import Testing
@testable import OpenTodoData

/// Every live row of the five tables, stamps blanked, for comparing.
private struct Live: Equatable, CustomStringConvertible {
    var tasks: [String: TodoTask] = [:]
    var lists: [String: TaskList] = [:]
    var sections: [String: ListSection] = [:]
    var filters: [String: TaskFilter] = [:]
    var checklist: [String: ChecklistItem] = [:]

    static func read(_ db: AppDatabase) async throws -> Live {
        try await db.writer.read { db in
            var l = Live()
            for var t in try TodoTask.fetchAll(db) where t.deletedAt == nil { t.updatedAt = 0; t.dirty = false; l.tasks[t.id] = t }
            for var t in try TaskList.fetchAll(db) where t.deletedAt == nil { t.updatedAt = 0; t.dirty = false; l.lists[t.id] = t }
            for var t in try ListSection.fetchAll(db) where t.deletedAt == nil { t.updatedAt = 0; t.dirty = false; l.sections[t.id] = t }
            for var t in try TaskFilter.fetchAll(db) where t.deletedAt == nil { t.updatedAt = 0; t.dirty = false; l.filters[t.id] = t }
            for var t in try ChecklistItem.fetchAll(db) where t.deletedAt == nil { t.updatedAt = 0; t.dirty = false; l.checklist[t.id] = t }
            return l
        }
    }

    var description: String { "\(tasks.count) tasks, \(lists.count) lists, \(sections.count) sections, \(filters.count) filters, \(checklist.count) subtasks" }
}

private struct World {
    let f: RepoFixture
    var repo: TaskRepo { f.repo }
    var db: AppDatabase { f.db }
    var clock: TestClock { f.clock }

    let work = "L-work"
    let s1 = "S-1", s2 = "S-2"
    let dated = "T-dated", daily = "T-daily", plain = "T-plain", trashed = "T-trashed"
    let item1 = "C-1", item2 = "C-2"
    let filter = "F-1"

    init() async throws {
        f = try RepoFixture()
        let repo = f.repo
        try await repo.addList("工作", emoji: "💼", id: work)
        try await repo.addSection(work, "进行中", id: s1)
        try await repo.addSection(work, "等待", id: s2)
        try await repo.addTask(id: dated, title: "写周报", listId: work, sectionId: s1, dueDate: Day(2026, 11, 16), dueTime: 900,
                               tags: ["工作"], priority: .medium, reminders: [0])
        try await repo.addTask(id: daily, title: "吃药", dueDate: Day(2026, 11, 15), dueTime: 480, reminders: [0], repeatRule: "FREQ=DAILY")
        try await repo.addTask(id: plain, title: "买牛奶")
        try await repo.addTask(id: trashed, title: "旧任务", listId: work)
        try await repo.trashTask(trashed)
        let clock = f.clock
        try await f.db.writer.write { db in
            let now = nowMilliseconds(clock.now)
            try ChecklistItem(id: "C-1", taskId: "T-daily", title: "早上", done: true, sortOrder: 1, createdAt: now, updatedAt: now).insert(db)
            try ChecklistItem(id: "C-2", taskId: "T-daily", title: "晚上", sortOrder: 2, createdAt: now, updatedAt: now).insert(db)
        }
        try await repo.addFilter("重要", #"{"match":"all","conditions":[{"field":"priority","values":["high"]}]}"#, id: filter)
        // Everything synced once, so `serverVersion` is something to keep.
        try await f.db.writer.write { db in
            for table in ["tasks", "task_lists", "list_sections", "task_filters", "checklist_items"] {
                try db.execute(sql: "UPDATE \(table) SET server_version = 7, dirty = 0")
            }
        }
        f.clock.advance(minutes: 5)
    }

    /// Runs `write`, undoes it, and checks the database is as it was.
    func roundTrip(_ name: String, sourceLocation: SourceLocation = #_sourceLocation,
                   _ write: (TaskRepo) async throws -> RowDiff) async throws {
        let before = try await Live.read(db)
        let diff = try await write(repo)
        #expect(!diff.isEmpty, "\(name): nothing recorded", sourceLocation: sourceLocation)
        #expect(try await Live.read(db) != before, "\(name): nothing changed", sourceLocation: sourceLocation)
        clock.advance(minutes: 1)
        let report = try await repo.restore(diff)
        #expect(report.isComplete, "\(name): \(report.message)", sourceLocation: sourceLocation)
        let after = try await Live.read(db)
        #expect(after == before, "\(name): not put back", sourceLocation: sourceLocation)
        if after != before {
            for (id, t) in after.tasks where before.tasks[id] != t {
                Issue.record("\(name): task \(id)\n  was \(String(describing: before.tasks[id]))\n  now \(t)", sourceLocation: sourceLocation)
            }
        }
    }
}

@Suite struct RecordedWriteTests {
    @Test("every recorded write is put back field for field")
    func roundTrips() async throws {
        let w = try await World()
        try await w.roundTrip("add") {
            try await $0.addTaskRecorded(NewTask(title: "开会", listId: w.work, sectionId: w.s2, dueDate: Day(2026, 11, 20),
                                                 dueTime: 600, tags: ["会议"], subtasks: ["订会议室", "发通知"])).diff
        }
        try await w.roundTrip("title and notes") { try await $0.editTaskRecorded(w.dated, TaskEdit(title: "写月报", content: "要附图")) }
        try await w.roundTrip("move date") { try await $0.editTaskRecorded(w.dated, TaskEdit(date: Day(2026, 11, 20))) }
        try await w.roundTrip("first date") { try await $0.editTaskRecorded(w.plain, TaskEdit(date: Day(2026, 11, 20), time: 900)) }
        try await w.roundTrip("time only") { try await $0.editTaskRecorded(w.dated, TaskEdit(time: .some(600))) }
        try await w.roundTrip("all day") { try await $0.editTaskRecorded(w.dated, TaskEdit(time: .some(nil))) }
        try await w.roundTrip("clear date") { try await $0.editTaskRecorded(w.daily, TaskEdit(date: .some(nil))) }
        try await w.roundTrip("span") { try await $0.editTaskRecorded(w.dated, TaskEdit(duration: .some(90))) }
        try await w.roundTrip("repeat") { try await $0.editTaskRecorded(w.dated, TaskEdit(repeatRule: .some("FREQ=WEEKLY"))) }
        try await w.roundTrip("stop repeating") { try await $0.editTaskRecorded(w.daily, TaskEdit(repeatRule: .some(nil))) }
        try await w.roundTrip("reminders") { try await $0.editTaskRecorded(w.dated, TaskEdit(reminders: [-30, -1440])) }
        try await w.roundTrip("priority") { try await $0.editTaskRecorded(w.dated, TaskEdit(priority: .high)) }
        try await w.roundTrip("tags") { try await $0.editTaskRecorded(w.dated, TaskEdit(addTags: ["急"], removeTags: ["工作"])) }
        try await w.roundTrip("list") { try await $0.editTaskRecorded(w.dated, TaskEdit(listId: inboxListId)) }
        try await w.roundTrip("section") { try await $0.editTaskRecorded(w.dated, TaskEdit(sectionId: .some(w.s2))) }
        try await w.roundTrip("pin") { try await $0.editTaskRecorded(w.dated, TaskEdit(pinned: true)) }
        try await w.roundTrip("complete") { try await $0.setCompletedRecorded(w.dated, true).diff }
        try await w.roundTrip("complete repeating") { try await $0.setCompletedRecorded(w.daily, true).diff }
        try await w.roundTrip("skip") { try await $0.skipOccurrenceRecorded(w.daily).diff }
        try await w.roundTrip("trash") { try await $0.trashTaskRecorded(w.dated) }
        try await w.roundTrip("restore from trash") { try await $0.restoreTaskRecorded(w.trashed) }
        try await w.roundTrip("add subtask") { try await $0.addChecklistItemRecorded(w.daily, "中午").diff }
        try await w.roundTrip("tick subtask") { try await $0.updateChecklistItemRecorded(w.item2, title: "睡前", done: true) }
        try await w.roundTrip("delete subtask") { try await $0.deleteChecklistItemRecorded(w.item1) }
        try await w.roundTrip("add list") { try await $0.addListRecorded("生活", emoji: "🏠").diff }
        try await w.roundTrip("rename list") { try await $0.updateListRecorded(w.work, name: "公司", emoji: .some(nil)) }
        try await w.roundTrip("delete list") { try await $0.deleteListRecorded(w.work) }
        try await w.roundTrip("add section") { try await $0.addSectionRecorded(w.work, "完成").diff }
        try await w.roundTrip("rename section") { try await $0.updateSectionRecorded(w.s1, name: "正在做") }
        try await w.roundTrip("delete section") { try await $0.deleteSectionRecorded(w.s1) }
        try await w.roundTrip("add filter") { try await $0.addFilterRecorded("今天", #"{"match":"all","conditions":[]}"#).diff }
        try await w.roundTrip("edit filter") { try await $0.updateFilterRecorded(w.filter, name: "很重要") }
        try await w.roundTrip("delete filter") { try await $0.deleteFilterRecorded(w.filter) }
    }

    @Test("side effects are in the diff")
    func sideEffects() async throws {
        let w = try await World()
        let deleteList = try await w.repo.deleteListRecorded(w.work)
        #expect(Set(deleteList.tasks.map { $0.after!.id }) == [w.dated])  // the trashed one was already in the trash
        #expect(deleteList.tasks[0].after?.listId == inboxListId && deleteList.tasks[0].after?.trashedAt != nil)
        #expect(Set(deleteList.sections.map { $0.after!.id }) == [w.s1, w.s2])
        _ = try await w.repo.restore(deleteList)

        let deleteSection = try await w.repo.deleteSectionRecorded(w.s1)
        #expect(deleteSection.task(w.dated)?.after?.sectionId == nil)

        let skip = try await w.repo.skipOccurrenceRecorded(w.daily)
        #expect(skip.next == Day(2026, 11, 16))
        #expect(skip.diff.checklist.map { $0.after!.id } == [w.item1])

        let clear = try await w.repo.editTaskRecorded(w.dated, TaskEdit(date: .some(nil)))
        #expect(clear.task(w.dated)?.before?.reminders == [0] && clear.task(w.dated)?.after?.reminders == [])

        let first = try await w.repo.editTaskRecorded(w.plain, TaskEdit(date: Day(2026, 11, 20), time: 900))
        #expect(first.task(w.plain)?.after?.reminders == [0])

        let done = try await w.repo.setCompletedRecorded(w.daily, true)
        #expect(done.completion != nil && done.diff.repeatCompletion == done.completion)
        #expect(done.diff.tasks.count == 2)
    }

    @Test("a new task gets the default reminders and falls back to 收集箱")
    func newTaskDefaults() async throws {
        let w = try await World()
        let (a, _) = try await w.repo.addTaskRecorded(NewTask(title: "a", dueDate: Day(2026, 11, 20), dueTime: 900))
        #expect(try await w.f.task(a).reminders == [0])
        let (b, _) = try await w.repo.addTaskRecorded(NewTask(title: "b", dueDate: Day(2026, 11, 20)))
        #expect(try await w.f.task(b).reminders == [])
        let (c, _) = try await w.repo.addTaskRecorded(NewTask(title: "c", listId: "nope", sectionId: w.s1))
        let tc = try await w.f.task(c)
        #expect(tc.listId == inboxListId && tc.sectionId == nil)
        let (d, _) = try await w.repo.addTaskRecorded(NewTask(title: "d", listId: w.work, sectionId: w.s1, reminders: [-30]))
        let td = try await w.f.task(d)
        #expect(td.sectionId == w.s1 && td.reminders == [])  // no date, no reminders
    }

    @Test("fields the person changed since are left alone")
    func laterEditsSurvive() async throws {
        let w = try await World()
        let diff = try await w.repo.editTaskRecorded(w.dated, TaskEdit(priority: .high, date: Day(2026, 11, 20)))
        w.clock.advance(minutes: 1)
        try await w.repo.setPriority(w.dated, .low)
        let report = try await w.repo.restore(diff)
        let t = try await w.f.task(w.dated)
        #expect(t.dueDate == Day(2026, 11, 16))
        #expect(t.priority == .low)
        #expect(report.skipped.map(\.fields) == [["优先级"]])
        #expect(report.message == "有 1 个任务之后改过，没有撤回。")
        #expect(t.dirty && t.updatedAt == w.clock.ms)
    }

    @Test("a task the write made and the person changed since stays")
    func createdThenEdited() async throws {
        let w = try await World()
        let (id, diff) = try await w.repo.addTaskRecorded(NewTask(title: "开会"))
        try await w.repo.setTitle(id, "开大会")
        let report = try await w.repo.restore(diff)
        #expect(try await w.f.task(id).deletedAt == nil)
        #expect(report.skipped.first?.fields == ["标题"])
    }

    @Test("rows the sync engine removed come back")
    func purgedTombstones() async throws {
        let w = try await World()
        let diff = try await w.repo.deleteListRecorded(w.work)
        // Synced, then the tombstones are removed.
        try await w.db.writer.write { db in
            try db.execute(sql: "UPDATE task_lists SET dirty = 0")
            try db.execute(sql: "UPDATE list_sections SET dirty = 0")
            try purgeSyncedTombstones(db)
        }
        #expect(try await w.db.writer.read { try TaskList.fetchOne($0, key: w.work) } == nil)
        let report = try await w.repo.restore(diff)
        #expect(report.reinserted == 3)
        let list = try #require(try await w.db.writer.read { try TaskList.fetchOne($0, key: w.work) })
        #expect(list.deletedAt == nil && list.serverVersion == 7 && list.dirty && list.name == "工作")
        let t = try await w.f.task(w.dated)
        #expect(t.listId == w.work && t.sectionId == w.s1 && t.trashedAt == nil)
    }

    @Test("undoing a deleted list brings its tasks back where they were")
    func deletedListUndone() async throws {
        let w = try await World()
        let diff = try await w.repo.deleteListRecorded(w.work)
        #expect(try await w.f.task(w.dated).trashedAt != nil)
        _ = try await w.repo.restore(diff)
        let t = try await w.f.task(w.dated)
        #expect(t.listId == w.work && t.sectionId == w.s1 && t.trashedAt == nil)
        #expect(try await w.f.sections().filter { $0.listId == w.work }.count == 2)
        // The task that was in the trash before stays there.
        #expect(try await w.f.task(w.trashed).trashedAt != nil)
    }

    @Test("a list the write made stays when it holds other tasks")
    func createdListKept() async throws {
        let w = try await World()
        let (list, diff) = try await w.repo.addListRecorded("生活")
        let (task, taskDiff) = try await w.repo.addTaskRecorded(NewTask(title: "买菜", listId: list))
        try await w.repo.addTask(title: "自己加的", listId: list)
        let report = try await w.repo.restore([diff, taskDiff])
        #expect(try await w.f.task(task).deletedAt != nil)
        #expect(report.keptLists.map(\.id) == [list])
        #expect(report.message.contains("清单“生活”里还有别的任务"))
        #expect(try await w.db.writer.read { try TaskList.fetchOne($0, key: list) }?.deletedAt == nil)

        // Without other tasks it goes.
        let (empty, emptyDiff) = try await w.repo.addListRecorded("空的")
        let (t2, t2Diff) = try await w.repo.addTaskRecorded(NewTask(title: "x", listId: empty))
        let r2 = try await w.repo.restore([emptyDiff, t2Diff])
        #expect(r2.isComplete)
        #expect(try await w.db.writer.read { try TaskList.fetchOne($0, key: empty) }?.deletedAt != nil)
        #expect(try await w.f.task(t2).deletedAt != nil)
    }

    @Test("a repeating task moved on since isn't undone")
    func repeatMovedOn() async throws {
        let w = try await World()
        let (_, diff) = try await w.repo.setCompletedRecorded(w.daily, true)
        try await w.repo.setCompleted(w.daily, true)  // the person finishes the next one too
        let report = try await w.repo.restore(diff)
        #expect(!report.isComplete)
        #expect(try await w.f.task(w.daily).dueDate == Day(2026, 11, 17))
    }
}
