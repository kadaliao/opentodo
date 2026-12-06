// Offline eval: the cases in `cases.json` against a real model, through the
// whole assistant (prompt, tools, executor, database). It costs money, so it
// only runs when asked (`apple/scripts/ai-eval.sh`):
//
//     OT_AI_EVAL=1 OT_AI_BASE_URL=https://api.deepseek.com/v1 OT_AI_KEY=… OT_AI_MODEL=deepseek-flash \
//         swift test --filter EvalTests
//
// Optional: OT_AI_SMART_MODEL (default: OT_AI_MODEL), OT_AI_TIER=smart,
// OT_AI_EXTRA (JSON merged into each request), OT_AI_EVAL_CASES=id,id
// (only these), OT_AI_EVAL_REPORT=path (a JSON report), OT_AI_EVAL_MIN=0.8
// (fail below this pass rate). Without the variables it's skipped; the
// cases are still checked for shape every run.
//
// A case: `prompt`; optional `setup` (more lists / tasks / filters on top of
// `base`), `open` (a task title), `selected` (titles), `view` ("today",
// "list:工作"), `answers` (replies to ask_user, in order; then the first
// option), `confirm` ("all" by default, or "none"), `tier`, `modules` (the
// modules on; default ["focus"], as a new install), `apply_suggestions`
// (after the turn, take every suggestion card as is; `no_changes` still
// means the turn itself wrote nothing). A world may also have `habits`
// ({name, goal, unit, frequency, checked_today, value_today}) and
// `countdowns` ({title, date, type}). `expect` is a list of assertions on
// the final state:
//
//   { "task": "写周报" | "contains": "周报",          a task by exact title / part of it, with any of:
//     "date": "2026-12-07" | "2026-12-07~2026-12-13" | null, "time": "15:00" | null,
//     "duration": 120, "list": "工作" | "收集箱", "section": "下周", "tags_include": [], "tags_exclude": [],
//     "priority": "high", "status": "open" | "done", "trashed": false, "repeat_contains": "BYDAY=FR",
//     "reminders": [-60], "subtasks": ["…"] (titles, any order), "subtasks_done": [], "subtask_count": 3,
//     "count": 1 }                                      — at least one match (exactly `count` if given);
//                                                         trashed tasks only count when "trashed" is given
//   { "list": "装修", "exists": true, "emoji": "💪" }
//   { "section": "下周", "in": "工作" }
//   { "filter": "工作高优" }
//   { "asked": true | false }                           — the model did / didn't use ask_user
//   { "no_changes": true }                               — nothing was written
//   { "navigated": "工作" }                              — it opened that list
//   { "habit": "跑步", "exists": true, "checked": true, "value": 3, "archived": false,
//     "frequency": "每周一、三、五", "goal": 20 }       — a habit by name (or part of it); checked / value: today
//   { "countdown": "考试", "exists": true, "date": "2027-01-20", "type": "birthday", "lunar": true }
//   { "suggested": true }                                — a suggestion card was shown (every item with a reason
//                                                          when "reasons": true)
//   { "focus_started": true, "focus_task": "写周报" }    — focus was started (on that task)
//   { "module": "habits", "on": true }                   — the module was turned on / off through the bridge
//   { "confirmed": true | false }                        — the app asked the person to confirm something
//   { "tools_used": ["get_stats"] }                      — these tools were called (others may be too)
//   { "reply_contains": ["生活"] }                       — the last reply mentions one of these
//   { "reply_max": 60 }                                  — the last reply is at most this many characters
//                                                          (whitespace not counted); a case without one
//                                                          gets `Eval.defaultReplyMax`: answers are a line
//   { "task": …, "subtasks_min": 3 }                     — (with a task) at least this many subtasks

import Foundation
import Synchronization
import Testing
@testable import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

// MARK: - The file

struct EvalFile: Decodable {
    var version: Int
    var now: String
    var base: EvalWorld
    var cases: [EvalCase]
}

struct EvalWorld: Decodable {
    var lists: [EvalList]?
    var tasks: [EvalTask]?
    var filters: [EvalFilter]?
    var habits: [EvalHabit]?
    var countdowns: [EvalCountdown]?
}

struct EvalHabit: Decodable {
    var name: String
    var goal: Double?
    var unit: String?
    var frequency: String?
    var checkedToday: Bool?
    var valueToday: Double?
}

struct EvalCountdown: Decodable {
    var title: String
    var date: String
    var type: String?
}

struct EvalList: Decodable {
    var name: String
    var emoji: String?
    var sections: [String]?
}

struct EvalTask: Decodable {
    var title: String
    var list: String?
    var section: String?
    var date: String?
    var time: String?
    var duration: Int?
    var tags: [String]?
    var priority: String?
    var `repeat`: String?
    var reminders: [Int]?
    var status: String?
    var trashed: Bool?
    var subtasks: [String]?
    var subtasksDone: [String]?
}

struct EvalFilter: Decodable {
    var name: String
    /// Filled from the raw JSON after decoding.
    var rule: JSONValue = .null

    enum CodingKeys: String, CodingKey { case name }
}

struct EvalCase: Decodable {
    var id: String
    var tags: [String]?
    var prompt: String
    var setup: EvalWorld?
    var open: String?
    var selected: [String]?
    var view: String?
    var answers: [String]?
    var confirm: String?
    var tier: String?
    var modules: [String]?
    var applySuggestions: Bool?
    /// Filled from the raw JSON after decoding.
    var expect: [JSONValue] = []

    enum CodingKeys: String, CodingKey { case id, tags, prompt, setup, open, selected, view, answers, confirm, tier, modules, applySuggestions }

    var featureModules: [FeatureModule] { (modules ?? ["focus"]).compactMap(FeatureModule.init(rawValue:)) }
}

enum Eval {
    static let timeZone = TimeZone(identifier: "Asia/Shanghai")!
    /// A reply longer than this fails, unless the case sets its own `reply_max`.
    static let defaultReplyMax = 40

    /// How much there is to read: characters, whitespace not counted.
    static func replyLength(_ text: String) -> Int { text.filter { !$0.isWhitespace }.count }

    static func load() throws -> EvalFile {
        let url = try #require(Bundle.module.url(forResource: "cases", withExtension: "json"))
        let data = try Data(contentsOf: url)
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        var file = try decoder.decode(EvalFile.self, from: data)
        // Assertions and filter rules stay JSON (key order kept).
        let raw = try #require(JSONValue(parsing: data))
        func rules(_ world: inout EvalWorld, _ json: JSONValue?) {
            for i in world.filters?.indices ?? (0..<0) {
                world.filters![i].rule = json?["filters"]?.arrayValue?[i]["rule"] ?? .null
            }
        }
        rules(&file.base, raw["base"])
        let cases = raw["cases"]?.arrayValue ?? []
        for i in file.cases.indices {
            file.cases[i].expect = cases[i]["expect"]?.arrayValue ?? []
            if file.cases[i].setup != nil { rules(&file.cases[i].setup!, cases[i]["setup"]) }
        }
        return file
    }

    static func now(_ file: EvalFile) throws -> LocalDateTime {
        let parts = file.now.split(separator: "T")
        let day = try #require(Day(String(parts[0])))
        let minute = try #require(parseClock(String(parts[1])))
        return LocalDateTime(day, minute: minute)
    }

    static func countdownKind(_ s: String?) throws -> CountdownKind {
        switch s {
        case nil, "countdown": .countdown
        case "anniversary": .anniversary
        case "birthday": .birthday
        case "holiday": .holiday
        default: throw EvalError("bad countdown type \(s!)")
        }
    }

    static func priority(_ s: String?) -> Priority {
        switch s {
        case "high": .high
        case "medium": .medium
        case "low": .low
        default: .none
        }
    }

    static let assertionKeys: Set<String> = [
        "task", "contains", "date", "time", "duration", "list", "section", "tags_include", "tags_exclude", "priority", "status",
        "trashed", "repeat_contains", "reminders", "subtasks", "subtasks_done", "subtask_count", "count", "exists", "emoji", "in",
        "filter", "asked", "no_changes", "navigated",
        "habit", "checked", "value", "archived", "frequency", "goal", "countdown", "type", "lunar", "suggested", "reasons",
        "focus_started", "focus_task", "module", "on", "confirmed", "tools_used", "reply_contains", "reply_max", "subtasks_min",
    ]
}

// MARK: - A world from the file

/// A database seeded with `base` + a case's `setup`; names to ids.
struct EvalDatabase {
    let db: AppDatabase
    let repo: TaskRepo
    let now: Date
    var lists: [String: String] = ["收集箱": inboxListId]
    var tasks: [String: String] = [:]

    init(_ worlds: [EvalWorld], now: LocalDateTime) async throws {
        db = try AppDatabase.inMemory()
        let date = now.date(in: Eval.timeZone)
        self.now = date
        repo = TaskRepo(db, clock: { date }, timeZone: Eval.timeZone)
        var sections: [String: String] = [:]
        for w in worlds {
            for l in w.lists ?? [] {
                let id = try await repo.addList(l.name, emoji: l.emoji)
                lists[l.name] = id
                for s in l.sections ?? [] { sections["\(l.name)/\(s)"] = try await repo.addSection(id, s) }
            }
            for f in w.filters ?? [] {
                var rule = f.rule
                // List conditions name lists; stored rules hold ids.
                if case .array(let conditions)? = rule["conditions"] {
                    rule = .fields([("match", rule["match"] ?? .string("all")), ("conditions", .array(conditions.map { c in
                        guard c["field"]?.stringValue == "list" else { return c }
                        let ids = (c["values"]?.arrayValue ?? []).compactMap { $0.stringValue.flatMap { lists[$0] } }.map(JSONValue.string)
                        return .fields([("field", .string("list")), ("values", .array(ids))])
                    }))])
                }
                _ = try await repo.addFilter(f.name, rule.encoded())
            }
            for t in w.tasks ?? [] {
                let list = try #require(lists[t.list ?? "收集箱"], "no list \(t.list ?? "")")
                let id = try await repo.addTask(
                    title: t.title, listId: list, sectionId: t.section.flatMap { sections["\(t.list ?? "收集箱")/\($0)"] },
                    dueDate: try t.date.map { try #require(Day($0), "bad date \($0)") },
                    dueTime: try t.time.map { try #require(parseClock($0), "bad time \($0)") }, duration: t.duration,
                    tags: t.tags ?? [], priority: Eval.priority(t.priority), reminders: t.reminders ?? [], repeatRule: t.repeat
                )
                tasks[t.title] = id
                for s in t.subtasks ?? [] {
                    let item = try await repo.addChecklistItem(id, s)
                    if t.subtasksDone?.contains(s) == true { try await repo.updateChecklistItem(item, done: true) }
                }
                if t.status == "done" { _ = try await repo.setCompleted(id, true) }
                if t.trashed == true { try await repo.trashTask(id) }
            }
            let eff = repo.efficiencyRepo()
            for h in w.habits ?? [] {
                let id = try await eff.addHabit(
                    name: h.name, goalKind: h.goal == nil ? .once : .count, goal: h.goal ?? 1, unit: h.unit ?? "",
                    frequency: try h.frequency.map { try #require(parseHabitFrequency($0), "bad frequency \($0)") } ?? .daily,
                    startDate: now.day - 30)
                if h.checkedToday == true { try await eff.checkIn(id, on: now.day) }
                if let v = h.valueToday { try await eff.setCheckinValue(id, on: now.day, value: v) }
            }
            for c in w.countdowns ?? [] {
                _ = try await eff.addCountdown(title: c.title, kind: try Eval.countdownKind(c.type), date: try #require(Day(c.date), "bad date \(c.date)"),
                                               repeats: c.type == nil || c.type == "countdown" ? .none : .yearly)
            }
        }
    }

    func context(_ c: EvalCase, now: LocalDateTime) async throws -> AssistantContext {
        var view: ViewRef?
        if let v = c.view {
            if v.hasPrefix("list:") {
                view = .list(try #require(lists[String(v.dropFirst(5))], "no list in view \(v)"))
            } else {
                view = .smart(try #require(SmartKind(rawValue: v), "bad view \(v)"))
            }
        }
        return AssistantContext(
            data: try await db.readTaskData(), now: now, timeZone: Eval.timeZone, view: view,
            openTaskId: try c.open.map { try #require(tasks[$0], "no task \($0)") },
            selectedTaskIds: try (c.selected ?? []).map { try #require(tasks[$0], "no task \($0)") }, modules: c.featureModules
        )
    }
}

// MARK: - Checking

struct EvalError: Error, CustomStringConvertible {
    var description: String
    init(_ d: String) { description = d }
}

/// What a run left behind, for the assertions.
struct EvalOutcome {
    var data: TaskData
    var asked: Bool
    var changed: Bool
    var navigated: [NavigationTarget]
    var efficiency = EfficiencyData()
    var today = Day(2026, 12, 3)
    /// The suggestion cards' items.
    var suggestions: [SuggestionItem] = []
    var focus: [FocusRequest] = []
    var modules: [FeatureModule: Bool] = [:]
    var confirmed = false
    var tools: [String] = []
    var reply = ""
}

/// The failures of `assertion` (empty: it holds).
func evalCheck(_ a: JSONValue, _ o: EvalOutcome) -> [String] {
    let data = o.data
    let lists = data.lists.filter { $0.deletedAt == nil }
    func listName(_ id: String) -> String { id == inboxListId ? "收集箱" : lists.first { $0.id == id }?.name ?? id }

    if let asked = a["asked"]?.boolValue {
        return asked == o.asked ? [] : [asked ? "没有追问" : "不该追问却追问了"]
    }
    if a["no_changes"]?.boolValue == true {
        return o.changed ? ["不该改动却改了"] : []
    }
    if let s = a["suggested"]?.boolValue {
        if s != !o.suggestions.isEmpty { return [s ? "没有给建议卡片" : "不该给建议却给了"] }
        if a["reasons"]?.boolValue == true, o.suggestions.contains(where: { ($0.reason ?? "").isEmpty }) { return ["有建议没写理由"] }
        return []
    }
    if let started = a["focus_started"]?.boolValue {
        if started != !o.focus.isEmpty { return [started ? "没有开始专注" : "不该开始专注"] }
        if let t = a["focus_task"]?.stringValue, !o.focus.contains(where: { $0.taskTitle == t }) {
            return ["专注没有关联“\(t)”（关联了 \(o.focus.map { $0.taskTitle ?? "无" })）"]
        }
        return []
    }
    if let m = a["module"]?.stringValue {
        let want = a["on"]?.boolValue ?? true
        let have = FeatureModule(rawValue: m).flatMap { o.modules[$0] }
        return have == want ? [] : ["模块 \(m) 没有\(want ? "打开" : "关闭")"]
    }
    if let c = a["confirmed"]?.boolValue {
        return c == o.confirmed ? [] : [c ? "没有让用户确认" : "不该让用户确认"]
    }
    if let tools = a["tools_used"]?.arrayValue?.compactMap(\.stringValue) {
        let missing = tools.filter { !o.tools.contains($0) }
        return missing.isEmpty ? [] : ["没有调 \(missing.joined(separator: "、"))（调了 \(o.tools.joined(separator: "、"))）"]
    }
    if let words = a["reply_contains"]?.arrayValue?.compactMap(\.stringValue) {
        return words.contains(where: o.reply.contains) ? [] : ["回答里没有 \(words.joined(separator: " / "))：\(o.reply.prefix(80))"]
    }
    if let max = a["reply_max"]?.intValue {
        let n = Eval.replyLength(o.reply)
        return n <= max ? [] : ["回答 \(n) 字，超过 \(max)：\(o.reply.prefix(80))"]
    }
    if let name = a["habit"]?.stringValue {
        let pool = o.efficiency.habits
        let found = pool.first { $0.name == name } ?? pool.first { $0.name.contains(name) }
        let want = a["exists"]?.boolValue ?? true
        guard let h = found else { return want ? ["没有习惯“\(name)”"] : [] }
        if !want { return ["习惯“\(name)”还在"] }
        let c = o.efficiency.checkins.first { $0.habitId == h.id && $0.day == o.today }
        if let ch = a["checked"]?.boolValue, (c?.isDone ?? false) != ch { return [ch ? "“\(h.name)”今天没打卡" : "“\(h.name)”今天还是打了卡"] }
        if let v = a["value"]?.doubleValue, c?.value != v { return ["“\(h.name)”今天是 \(c?.value ?? 0)，应为 \(v)"] }
        if let ar = a["archived"]?.boolValue, (h.archivedAt != nil) != ar { return [ar ? "“\(h.name)”没归档" : "“\(h.name)”归档了"] }
        if let f = a["frequency"]?.stringValue, describeHabitFrequency(h.frequency) != f {
            return ["“\(h.name)”是\(describeHabitFrequency(h.frequency))，应为\(f)"]
        }
        if let g = a["goal"]?.doubleValue, h.goal != g { return ["“\(h.name)”的目标是 \(h.goal)，应为 \(g)"] }
        return []
    }
    if let title = a["countdown"]?.stringValue {
        let pool = o.efficiency.countdowns
        let found = pool.first { $0.title == title } ?? pool.first { $0.title.contains(title) }
        let want = a["exists"]?.boolValue ?? true
        guard let c = found else { return want ? ["没有倒数日“\(title)”"] : [] }
        if !want { return ["倒数日“\(title)”还在"] }
        if let d = a["date"]?.stringValue, c.date.key != d { return ["“\(c.title)”的日期是 \(c.date.key)，应为 \(d)"] }
        if let t = a["type"]?.stringValue, (try? Eval.countdownKind(t)) != c.kind { return ["“\(c.title)”是\(c.kind.name)，不是 \(t)"] }
        if let l = a["lunar"]?.boolValue, c.lunar != l { return ["“\(c.title)”" + (l ? "不是农历" : "是农历")] }
        return []
    }
    if let name = a["navigated"]?.stringValue {
        let ids = Set(lists.filter { $0.name == name }.map(\.id))
        let ok = o.navigated.contains { if case .view(.list(let id)) = $0 { ids.contains(id) } else { false } }
        return ok ? [] : ["没有打开清单“\(name)”（打开了 \(o.navigated)）"]
    }
    if let name = a["filter"]?.stringValue {
        let exists = data.filters.contains { $0.name == name && $0.deletedAt == nil }
        return exists == (a["exists"]?.boolValue ?? true) ? [] : ["过滤器“\(name)”" + (exists ? "还在" : "不存在")]
    }
    if let name = a["section"]?.stringValue, a["task"] == nil, a["contains"] == nil {
        let found = data.sections.contains { s in
            s.name == name && s.deletedAt == nil && (a["in"]?.stringValue.map { listName(s.listId) == $0 } ?? true)
        }
        return found == (a["exists"]?.boolValue ?? true) ? [] : ["分组“\(name)”" + (found ? "还在" : "不存在")]
    }
    if let name = a["list"]?.stringValue, a["task"] == nil, a["contains"] == nil {
        let list = lists.first { $0.name == name }
        if (list != nil) != (a["exists"]?.boolValue ?? true) { return ["清单“\(name)”" + (list != nil ? "还在" : "不存在")] }
        if let emoji = a["emoji"]?.stringValue, list?.emoji != emoji { return ["清单“\(name)”的图标是 \(list?.emoji ?? "无")"] }
        return []
    }

    // A task assertion.
    let exact = a["task"]?.stringValue, part = a["contains"]?.stringValue
    guard exact != nil || part != nil else { return ["断言看不懂：\(a.encoded())"] }
    let sections = Dictionary(data.sections.map { ($0.id, $0.name) }, uniquingKeysWith: { x, _ in x })
    var candidates = data.tasks.filter { t in
        t.deletedAt == nil && (exact.map { t.title == $0 } ?? true) && (part.map { t.title.contains($0) } ?? true)
    }
    if a["trashed"] == nil { candidates = candidates.filter { $0.trashedAt == nil } }
    let name = exact ?? "含“\(part!)”的"

    /// Why `t` doesn't fit (nil: it does).
    func misfit(_ t: TodoTask) -> String? {
        let items = data.checklistItems.filter { $0.taskId == t.id && $0.deletedAt == nil }
        if let d = a["date"] {
            let key = t.dueDate?.key
            if d == .null {
                if key != nil { return "日期是 \(key!)，应为空" }
            } else if let s = d.stringValue {
                let bounds = s.split(separator: "~").map(String.init)
                let ok = key.map { k in bounds.count == 2 ? (k >= bounds[0] && k <= bounds[1]) : k == s } ?? false
                if !ok { return "日期是 \(key ?? "空")，应为 \(s)" }
            }
        }
        if let tm = a["time"] {
            let have = t.dueTime.map { String(format: "%02d:%02d", $0 / 60, $0 % 60) }
            if have != tm.stringValue { return "时间是 \(have ?? "空")，应为 \(tm.stringValue ?? "空")" }
        }
        if let d = a["duration"]?.intValue, t.duration != d { return "时长是 \(t.duration.map(String.init) ?? "空")，应为 \(d)" }
        if let l = a["list"]?.stringValue, listName(t.listId) != l { return "在清单“\(listName(t.listId))”，应在“\(l)”" }
        if let s = a["section"]?.stringValue, t.sectionId.flatMap({ sections[$0] }) != s { return "分组不是“\(s)”" }
        let tags = Set(t.tags.map { $0.lowercased() })
        for tag in a["tags_include"]?.arrayValue ?? [] where !tags.contains(tag.stringValue?.lowercased() ?? "") {
            return "标签 \(t.tags) 里没有 \(tag.stringValue ?? "")"
        }
        for tag in a["tags_exclude"]?.arrayValue ?? [] where tags.contains(tag.stringValue?.lowercased() ?? "") {
            return "标签里不该有 \(tag.stringValue ?? "")"
        }
        if let p = a["priority"]?.stringValue, priorityKey(t.priority) != p { return "优先级是 \(priorityKey(t.priority))，应为 \(p)" }
        if let s = a["status"]?.stringValue {
            let have = t.status == .open ? "open" : "done"
            if have != s { return "状态是 \(have)，应为 \(s)" }
        }
        if let tr = a["trashed"]?.boolValue, (t.trashedAt != nil) != tr { return tr ? "没进垃圾桶" : "在垃圾桶里" }
        if let r = a["repeat_contains"]?.stringValue, !(t.repeatRule ?? "").contains(r) { return "重复是 \(t.repeatRule ?? "空")，应含 \(r)" }
        if let r = a["reminders"]?.arrayValue?.compactMap(\.intValue), t.reminders.sorted() != r.sorted() { return "提醒是 \(t.reminders)，应为 \(r)" }
        if let s = a["subtasks"]?.arrayValue?.compactMap(\.stringValue), Set(items.map(\.title)) != Set(s) {
            return "子任务是 \(items.map(\.title))，应为 \(s)"
        }
        for s in a["subtasks_done"]?.arrayValue?.compactMap(\.stringValue) ?? [] where items.first(where: { $0.title == s })?.done != true {
            return "子任务“\(s)”没勾上"
        }
        if let n = a["subtask_count"]?.intValue, items.count != n { return "有 \(items.count) 个子任务，应为 \(n)" }
        if let n = a["subtasks_min"]?.intValue, items.count < n { return "只有 \(items.count) 个子任务，应至少 \(n)" }
        return nil
    }

    let fits = candidates.filter { misfit($0) == nil }
    if let count = a["count"]?.intValue {
        return fits.count == count ? [] : ["符合条件的“\(name)”有 \(fits.count) 个，应为 \(count)"]
    }
    if !fits.isEmpty { return [] }
    if candidates.isEmpty { return ["没有任务“\(name)”"] }
    return ["任务“\(name)”：" + candidates.compactMap(misfit).joined(separator: "；")]
}

// MARK: - Tests

@Suite struct EvalTests {
    @Test("cases.json: well formed, every world seeds, every assertion is known")
    func wellFormed() async throws {
        let file = try Eval.load()
        let now = try Eval.now(file)
        #expect(file.cases.count >= 40)
        #expect(Set(file.cases.map(\.id)).count == file.cases.count, "duplicate ids")
        for c in file.cases {
            let world = try await EvalDatabase([file.base] + (c.setup.map { [$0] } ?? []), now: now)
            _ = try await world.context(c, now: now)
            #expect(!c.expect.isEmpty, "\(c.id) has no assertions")
            #expect(c.confirm == nil || ["all", "none"].contains(c.confirm!), "\(c.id) confirm")
            #expect(c.tier == nil || LLMTier(rawValue: c.tier!) != nil, "\(c.id) tier")
            #expect(c.featureModules.count == (c.modules ?? ["focus"]).count, "\(c.id) modules")
            for a in c.expect {
                let keys = Set(a.object?.keys ?? [])
                #expect(!keys.isEmpty && keys.isSubset(of: Eval.assertionKeys), "\(c.id): unknown keys \(keys.subtracting(Eval.assertionKeys))")
            }
        }
    }

    @Test("the checker")
    func checker() async throws {
        let file = try Eval.load()
        let world = try await EvalDatabase([file.base], now: try Eval.now(file))
        try await world.repo.updateTask(try #require(world.tasks["写周报"])) { $0.dueDate = Day(2026, 12, 7); $0.tags.append("Q4") }
        let o = EvalOutcome(data: try await world.db.readTaskData(), asked: false, changed: true, navigated: [])
        func check(_ text: String) -> [String] { evalCheck(JSONValue(parsing: text)!, o) }
        #expect(check(#"{"task":"写周报","date":"2026-12-07","tags_include":["q4","工作"],"list":"工作"}"#) == [])
        #expect(check(#"{"task":"写周报","date":"2026-12-07~2026-12-13"}"#) == [])
        #expect(check(#"{"task":"写周报","date":"2026-12-08"}"#) == ["任务“写周报”：日期是 2026-12-07，应为 2026-12-08"])
        #expect(check(#"{"contains":"周报","count":1}"#) == [])
        #expect(check(#"{"task":"整理文档","date":null}"#) == [])
        #expect(check(#"{"task":"打扫卫生"}"#) == ["没有任务“打扫卫生”"])
        #expect(check(#"{"task":"打扫卫生","trashed":true}"#) == [])
        #expect(check(#"{"task":"项目方案","subtasks":["写初稿","调研"],"subtask_count":2}"#) == [])
        #expect(check(#"{"task":"吃药","repeat_contains":"DAILY","time":"09:00","reminders":[0]}"#) == [])
        #expect(check(#"{"task":"取快递","status":"done"}"#) == [])
        #expect(check(#"{"list":"学习"}"#) == [] && check(#"{"list":"装修","exists":false}"#) == [])
        #expect(check(#"{"section":"进行中","in":"工作"}"#) == [] && check(#"{"filter":"重要"}"#) == [])
        #expect(check(#"{"no_changes":true}"#) == ["不该改动却改了"])
        #expect(check(#"{"asked":true}"#) == ["没有追问"])
    }

    @Test("the checker: habits, countdowns, suggestions, focus, modules, tools, reply")
    func checkerEfficiency() async throws {
        let file = try Eval.load()
        let now = try Eval.now(file)
        let setup = try #require(JSONValue(parsing: #"""
        {"habits":[{"name":"跑步","checked_today":true},{"name":"喝水","goal":8,"unit":"杯","value_today":3,"frequency":"每周一三五"}],
         "countdowns":[{"title":"妈妈生日","date":"1965-04-12","type":"birthday"}]}
        """#))
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        let world = try await EvalDatabase([file.base, try decoder.decode(EvalWorld.self, from: setup.encodedData)], now: now)
        let o = EvalOutcome(
            data: try await world.db.readTaskData(), asked: false, changed: false, navigated: [],
            efficiency: try await world.db.readEfficiencyData(), today: now.day,
            suggestions: [SuggestionItem(id: 0, summary: "写周报改到今天", reason: "明天到期")],
            focus: [FocusRequest(taskId: "x", taskTitle: "写周报")], modules: [.habits: true], confirmed: true,
            tools: ["plan_day", "suggest_changes"], reply: "生活清单拖得最多")
        func check(_ text: String) -> [String] { evalCheck(JSONValue(parsing: text)!, o) }
        #expect(check(#"{"habit":"跑步","checked":true}"#) == [])
        #expect(check(#"{"habit":"喝水","checked":false,"value":3,"goal":8,"frequency":"每周一、三、五"}"#) == [])
        #expect(check(#"{"habit":"跑","checked":false}"#) == ["“跑步”今天还是打了卡"])
        #expect(check(#"{"habit":"读书","exists":false}"#) == [] && check(#"{"habit":"读书"}"#) == ["没有习惯“读书”"])
        #expect(check(#"{"countdown":"生日","type":"birthday","date":"1965-04-12","lunar":false}"#) == [])
        #expect(check(#"{"suggested":true,"reasons":true}"#) == [])
        #expect(check(#"{"focus_started":true,"focus_task":"写周报"}"#) == [])
        #expect(check(#"{"module":"habits","on":true}"#) == [] && check(#"{"module":"countdowns"}"#) == ["模块 countdowns 没有打开"])
        #expect(check(#"{"confirmed":true}"#) == [])
        #expect(check(#"{"tools_used":["plan_day"]}"#) == [])
        #expect(check(#"{"tools_used":["get_stats"]}"#) == ["没有调 get_stats（调了 plan_day、suggest_changes）"])
        #expect(check(#"{"reply_contains":["工作","生活"]}"#) == [])
        #expect(check(#"{"reply_max":8}"#) == [] && check(#"{"reply_max":7}"#) == ["回答 8 字，超过 7：生活清单拖得最多"])
        #expect(Eval.replyLength("明天 2 件：\n写周报") == 8)
        #expect(check(#"{"task":"项目方案","subtasks_min":2}"#) == [] && check(#"{"task":"项目方案","subtasks_min":3}"#) != [])
    }

    @Test("live: the cases against a real model", .enabled(if: EvalSettings.current != nil))
    func live() async throws {
        let settings = try #require(EvalSettings.current)
        let file = try Eval.load()
        let now = try Eval.now(file)
        let client = OpenAICompatibleClient(
            endpoint: settings.serverToken.map { .server(url: settings.baseURL, token: $0) }
                ?? .custom(baseURL: settings.baseURL, key: settings.key, fastModel: settings.model, smartModel: settings.smartModel,
                           fastExtra: settings.extra, smartExtra: settings.extra),
            timeout: 120
        )
        let cases = file.cases.filter { settings.only.isEmpty || settings.only.contains($0.id) }
        var report: [JSONValue] = []
        var passed = 0
        var lengths: [(id: String, chars: Int)] = []
        let started = Date()
        for c in cases {
            let world = try await EvalDatabase([file.base] + (c.setup.map { [$0] } ?? []), now: now)
            let bridge = await FullBridge()
            let session = AssistantSession(client: client, repo: world.repo, bridge: bridge, clock: { [now = world.now] in now })
            let answers = Mutex(c.answers ?? [])
            let asked = Mutex(false)
            let confirmed = Mutex(false)
            let confirmAll = c.confirm != "none"
            let tier = c.tier.flatMap(LLMTier.init(rawValue:)) ?? settings.tier
            let caseStarted = Date()
            let events = await run(session, c.prompt, try await world.context(c, now: now), tier: tier) { e in
                switch e {
                case .needsConfirmation(let r):
                    confirmed.withLock { $0 = true }
                    if confirmAll { await session.confirm(id: r.id, accepted: Set(r.items.map(\.id))) } else { await session.decline(id: r.id) }
                case .question(let q):
                    asked.withLock { $0 = true }
                    let reply = answers.withLock { $0.isEmpty ? nil : $0.removeFirst() } ?? q.options.first ?? "你看着办"
                    await session.answer(id: q.id, text: reply)
                default: break
                }
            }
            let seconds = (Date().timeIntervalSince(caseStarted) * 10).rounded() / 10
            let cards = events.compactMap { if case .suggestion(let s) = $0 { s } else { nil } }
            var applied: [RecordedChange] = []
            if c.applySuggestions == true {
                for card in cards {
                    let r = try await session.apply(suggestion: card.id, accepted: Set(card.items.map(\.id)))
                    applied += r?.changeSet.changes ?? []
                }
            }
            let outcome = EvalOutcome(
                data: try await world.db.readTaskData(), asked: asked.withLock { $0 }, changed: !events.changes.isEmpty,
                navigated: await bridge.opened, efficiency: try await world.db.readEfficiencyData(), today: now.day,
                suggestions: cards.flatMap(\.items), focus: await bridge.focus, modules: await bridge.modules,
                confirmed: confirmed.withLock { $0 }, tools: events.finishedSteps.map(\.tool), reply: events.result?.text ?? "")
            let lengthCap: [JSONValue] = c.expect.contains { $0["reply_max"] != nil } ? [] : [.fields([("reply_max", .int(Eval.defaultReplyMax))])]
            let failures = (c.expect + lengthCap).flatMap { evalCheck($0, outcome) } + (events.result?.error.map { ["出错：\($0.message)"] } ?? [])
            lengths.append((c.id, Eval.replyLength(outcome.reply)))
            if failures.isEmpty { passed += 1 }
            print((failures.isEmpty ? "✓ " : "✗ ") + c.id + " \(seconds) 秒" + (failures.isEmpty ? "" : "\n    " + failures.joined(separator: "\n    ")))
            report.append(.fields([
                ("id", .string(c.id)), ("passed", .bool(failures.isEmpty)), ("seconds", .double(seconds)), ("failures", .array(failures.map(JSONValue.string))),
                ("steps", .array(events.finishedSteps.map { .string($0.label) })), ("reply", .string(events.result?.text ?? "")), ("reply_chars", .int(Eval.replyLength(outcome.reply))),
                ("changes", .array((events.changes + applied).map { .string("\($0.title)：\($0.marks.joined(separator: "；"))") })),
                ("suggestions", .array(cards.flatMap(\.items).map { .string($0.summary + ($0.reason.map { "（\($0)）" } ?? "")) })),
            ]))
        }
        let rate = cases.isEmpty ? 0 : Double(passed) / Double(cases.count)
        let summary = String(format: "评测：%d/%d 通过（%.0f%%），模型 %@，提示版本 %@，用时 %.0f 秒",
                             passed, cases.count, rate * 100, settings.model, AssistantPrompt.version, Date().timeIntervalSince(started))
        print(summary)
        if let longest = lengths.max(by: { $0.chars < $1.chars }) {
            let total = lengths.map(\.chars).reduce(0, +)
            print(String(format: "评测：回答平均 %.0f 字，共 %d 字，最长 %d 字（%@）",
                         Double(total) / Double(lengths.count), total, longest.chars, longest.id))
        }
        if let path = settings.reportPath {
            let doc = JSONValue.fields([
                ("model", .string(settings.model)), ("prompt", .string(AssistantPrompt.version)), ("passed", .int(passed)),
                ("total", .int(cases.count)), ("cases", .array(report)),
            ])
            try Data(doc.encoded().utf8).write(to: URL(fileURLWithPath: path))
        }
        if let min = settings.minRate { #expect(rate >= min, "\(summary)，低于 \(min)") }
    }
}

/// The eval's settings from the environment; nil unless all are set.
struct EvalSettings: Sendable {
    var baseURL: String
    var key: String
    var model: String
    var smartModel: String
    var tier: LLMTier
    var extra: JSONObject
    var only: Set<String>
    var reportPath: String?
    var minRate: Double?
    /// Through an OpenTodo server (`OT_AI_BASE_URL` is its address) with a
    /// session token: the app's own path, quota and all.
    var serverToken: String?

    static var current: EvalSettings? {
        let env = ProcessInfo.processInfo.environment
        func value(_ name: String) -> String? { env[name].flatMap { $0.isEmpty ? nil : $0 } }
        guard value("OT_AI_EVAL") == "1", let base = value("OT_AI_BASE_URL") else { return nil }
        let token = value("OT_AI_SERVER_TOKEN")
        guard token != nil || (value("OT_AI_KEY") != nil && value("OT_AI_MODEL") != nil) else { return nil }
        let model = token == nil ? value("OT_AI_MODEL")! : "服务器 \(base)"
        return EvalSettings(
            baseURL: base, key: value("OT_AI_KEY") ?? "", model: model, smartModel: value("OT_AI_SMART_MODEL") ?? model,
            tier: value("OT_AI_TIER").flatMap(LLMTier.init(rawValue:)) ?? .fast,
            extra: value("OT_AI_EXTRA").flatMap { JSONValue(parsing: $0)?.object } ?? JSONObject(),
            only: Set((value("OT_AI_EVAL_CASES") ?? "").split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }),
            reportPath: value("OT_AI_EVAL_REPORT"), minRate: value("OT_AI_EVAL_MIN").flatMap(Double.init),
            serverToken: token
        )
    }
}
