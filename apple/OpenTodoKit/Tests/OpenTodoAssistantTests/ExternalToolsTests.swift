import Foundation
import Synchronization
import Testing
import OpenTodoData
import OpenTodoDomain
@testable import OpenTodoAssistant

@Suite struct ExternalToolsTests {
    /// Calls the tool and returns its result, parsed.
    private func call(_ tools: ExternalTools, _ name: String, _ args: String = "{}", canWrite: Bool = false) async throws -> (JSONValue, isError: Bool) {
        let r = await tools.call(name, try #require(JSONValue(parsing: args)), canWrite: canWrite)
        return (try #require(JSONValue(parsing: r.text)), r.isError)
    }

    private func ids(_ rows: JSONValue?) -> [String] { (rows?.arrayValue ?? []).compactMap { $0["id"]?.stringValue } }

    private func tools(_ f: Fixture) -> ExternalTools { ExternalTools(repo: f.repo, clock: { [clock = f.clock] in clock.now }) }

    @Test func offered() {
        #expect(ExternalTool.all.map(\.name) == [
            "find_tasks", "get_task", "list_lists", "get_stats", "get_schedule", "plan_day", "list_habits_countdowns",
            "create_tasks", "update_tasks", "complete_tasks", "trash_tasks", "restore_tasks", "edit_subtasks", "manage_lists",
        ])
        for tool in ExternalTool.all {
            let text = tool.json.encoded()
            for word in ["短号", "scope", "propose", "delete\"", "建议卡片"] { #expect(!text.contains(word), "\(tool.name): \(word)") }
            #expect(JSONValue(parsing: tool.inputSchema)?["type"] == .string("object"))
            if let name = ToolName(rawValue: tool.name) { #expect(name.writes != tool.readOnly) }
        }
        #expect(ExternalTool.all[0].inputSchema.contains("\"offset\""))
    }

    @Test func notOffered() async throws {
        let f = try await Fixture(), x = tools(f)
        for name in ["navigate", "ask_user", "suggest_changes", "focus", "change_settings", "habit_checkin", "manage_habits_countdowns", "nope"] {
            #expect(try await call(x, name, canWrite: true).isError, "\(name)")
        }
        #expect(try await call(x, "plan_day", #"{"propose": "today"}"#, canWrite: true).isError)
        #expect(try await call(x, "plan_day").0["note"] == nil)
    }

    @Test func idsAreTheRowsOwn() async throws {
        let f = try await Fixture(), x = tools(f)
        let found = try await call(x, "find_tasks", #"{"list": ["L-work"], "limit": 4}"#).0
        let rest = try await call(x, "find_tasks", #"{"list": ["工作"], "limit": 4, "offset": 4}"#).0
        #expect(found["total"] == .int(6) && rest["total"] == .int(6) && ids(found["tasks"]).count == 4)
        #expect((ids(found["tasks"]) + ids(rest["tasks"])).sorted() == f.workTasks)
        let past = try await call(x, "find_tasks", #"{"offset": 9000000000}"#)
        #expect(!past.isError && ids(past.0["tasks"]).isEmpty)

        let one = try await call(x, "get_task", #"{"task": "T-milk"}"#).0
        #expect(one["id"] == .string(f.milk) && one["ref"] == nil)
        let ref = try await call(x, "get_task", #"{"task": "t1"}"#)
        #expect(ref.isError && !ref.0.encoded().contains("短号"))
    }

    @Test func listLists() async throws {
        let f = try await Fixture(), x = tools(f)
        let section = try await f.repo.addSection(f.work, "本周")
        let v = try await call(x, "list_lists").0
        #expect(ids(v["lists"]) == ["inbox", f.work, f.engineering, f.life])
        let work = v["lists"]?.arrayValue?[1]
        #expect(work?["open"] == .int(6) && ids(work?["sections"]) == [section])
        #expect(v["now"] == .string("2026-12-03 周四 10:01") && v["time_zone"] == .string("Asia/Shanghai"))
        #expect(v["tags"]?.encoded() == #"[{"name":"工作","open":6}]"#)
        // The clock is read at each call.
        f.clock.advance(minutes: 60)
        #expect(try await call(x, "list_lists").0["now"] == .string("2026-12-03 周四 11:01"))
    }

    @Test(arguments: [
        ("create_tasks", #"{"tasks": [{"title": "新的"}]}"#), ("update_tasks", #"{"updates": [{"task": "T-milk", "title": "x"}]}"#),
        ("complete_tasks", #"{"tasks": ["T-milk"]}"#), ("trash_tasks", #"{"tasks": ["T-milk"]}"#), ("restore_tasks", #"{"tasks": ["T-milk"]}"#),
        ("edit_subtasks", #"{"task": "T-milk", "add": ["x"]}"#), ("manage_lists", #"{"ops": [{"action": "create", "kind": "list", "name": "x"}]}"#),
    ])
    func readOnlyRefusesWrites(name: String, args: String) async throws {
        let f = try await Fixture()
        let before = try await f.db.readTaskData()
        let r = try await call(tools(f), name, args)
        #expect(r.isError && r.0["error"]?.stringValue?.contains("允许修改") == true)
        let after = try await f.db.readTaskData()
        #expect(after.tasks == before.tasks && after.lists == before.lists && after.checklistItems == before.checklistItems)
    }

    @Test func writes() async throws {
        let f = try await Fixture(), x = tools(f)
        let made = try await call(x, "create_tasks", #"{"tasks": [{"title": "订机票", "when": "明天下午3点", "list": "L-life", "subtasks": ["选座"]}]}"#, canWrite: true)
        let id = try #require(ids(made.0["done"]).first)
        let task = try await f.task(id)
        #expect(!made.isError && task.listId == f.life && task.dueDate == Day(2026, 12, 4) && task.dueTime == 15 * 60)

        // The id it answered with, and the subtask's, work in the next calls.
        let subtask = try #require(ids(try await call(x, "get_task", #"{"task": "\#(id)"}"#).0["subtasks"]).first)
        #expect(try await !call(x, "edit_subtasks", #"{"task": "\#(id)", "update": [{"subtask": "\#(subtask)", "done": true}]}"#, canWrite: true).isError)
        #expect(try await f.db.readTaskData().checklistItems.first { $0.id == subtask }?.done == true)
        #expect(try await !call(x, "trash_tasks", #"{"tasks": ["\#(id)"]}"#, canWrite: true).isError)
        #expect(try await f.task(id).trashedAt != nil)
        #expect(try await !call(x, "restore_tasks", #"{"tasks": ["\#(id)"]}"#, canWrite: true).isError)
        #expect(try await f.task(id).trashedAt == nil)
        let renamed = try await call(x, "manage_lists", #"{"ops": [{"action": "update", "kind": "list", "target": "L-eng", "name": "研发"}]}"#, canWrite: true)
        #expect(ids(renamed.0["done"]) == [f.engineering])
    }

    /// What the screens watch hears of a write.
    @Test func writesReachTheScreens() async throws {
        let f = try await Fixture()
        var seen = f.db.observeTaskData().values().makeAsyncIterator()
        _ = try await seen.next()
        _ = try await call(tools(f), "create_tasks", #"{"tasks": [{"title": "从外面来的"}]}"#, canWrite: true)
        while let data = try await seen.next() {
            if data.tasks.contains(where: { $0.title == "从外面来的" }) { return }
        }
        Issue.record("the observation ended")
    }

    /// Read and written back, long notes stay whole.
    @Test func notesAreWhole() async throws {
        let f = try await Fixture(), x = tools(f)
        let notes = String(repeating: "很长的备注。", count: 1000)
        #expect(try await !call(x, "update_tasks", #"{"updates": [{"task": "T-milk", "notes": "\#(notes)"}]}"#, canWrite: true).isError)
        #expect(try await call(x, "get_task", #"{"task": "T-milk"}"#).0["notes"] == .string(notes))
    }

    @Test func deletingIsRefused() async throws {
        let f = try await Fixture(), x = tools(f)
        _ = try await f.repo.addSection(f.work, "本周")
        for op in [#"{"action": "delete", "kind": "list", "target": "L-work"}"#, #"{"action": "delete", "kind": "section", "target": "本周"}"#,
                   #"{"action": "delete", "kind": "filter", "target": "没有"}"#] {
            // Not the op before it either.
            let r = try await call(x, "manage_lists", #"{"ops": [{"action": "create", "kind": "list", "name": "新"}, \#(op)]}"#, canWrite: true)
            #expect(r.isError && r.0["error"]?.stringValue?.contains("OpenTodo") == true)
        }
        let d = try await f.db.readTaskData()
        #expect(d.lists.count == 3 && d.sections.count == 1)
        for op in [WriteOp.deleteList(""), .deleteSection(""), .deleteFilter(""), .deleteHabit(""), .deleteCountdown(""), .setModule(.focus, true)] {
            #expect(!ExternalTools.mayRun(op))
        }
    }

    @Test func writesPerCall() async throws {
        let f = try await Fixture(), x = tools(f)
        func args(_ n: Int) -> String { #"{"tasks": [\#((0..<n).map { #"{"title": "第 \#($0) 个"}"# }.joined(separator: ","))]}"# }
        let before = try await f.tasks().count
        #expect(try await call(x, "create_tasks", args(ExternalTools.maxWrites + 1), canWrite: true).isError)
        #expect(try await f.tasks().count == before)
        #expect(try await !call(x, "create_tasks", args(ExternalTools.maxWrites), canWrite: true).isError)
        #expect(try await f.tasks().count == before + ExternalTools.maxWrites)
    }

    @Test func modulesAreReadEachTime() async throws {
        let f = try await Fixture(), x = tools(f)
        let off = try await call(x, "list_habits_countdowns", #"{"kind": "habits"}"#)
        #expect(off.isError && !off.0.encoded().contains("change_settings"))
        var s = AppSettings()
        s.setModule(.habits, true)
        try s.save(f.db)
        #expect(try await !call(x, "list_habits_countdowns", #"{"kind": "habits"}"#).isError)
    }

    /// Calls at the same time run one after another: each adds its own tag
    /// and none is lost.
    @Test func callsAtTheSameTime() async throws {
        let f = try await Fixture(), x = tools(f)
        await withTaskGroup(of: Bool.self) { group in
            for i in 0..<20 {
                group.addTask {
                    if i % 2 == 0 { return await x.call("find_tasks", .fields([]), canWrite: false).isError }
                    let args = JSONValue(parsing: #"{"updates": [{"task": "T-milk", "add_tags": ["n\#(i)"]}]}"#)!
                    return await x.call("update_tasks", args, canWrite: true).isError
                }
            }
            for await isError in group { #expect(!isError) }
        }
        #expect(try await f.task(f.milk).tags.count == 10)
    }

    /// An id an agent kept is the same task after the app restarts.
    @Test func idsOutliveARestart() async throws {
        let folder = FileManager.default.temporaryDirectory.appending(path: "ot-external-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: folder) }
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let path = folder.appending(path: "opentodo.sqlite")
        func open() throws -> ExternalTools { ExternalTools(repo: TaskRepo(try AppDatabase.open(at: path))) }
        let made = try await call(open(), "create_tasks", #"{"tasks": [{"title": "留着"}, {"title": "第二个"}]}"#, canWrite: true).0
        let id = try #require(ids(made["done"]).last)
        #expect(try await call(open(), "get_task", #"{"task": "\#(id)"}"#).0["title"] == .string("第二个"))
    }
}
