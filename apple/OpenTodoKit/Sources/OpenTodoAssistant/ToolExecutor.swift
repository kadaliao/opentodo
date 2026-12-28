// Runs the model's tool calls. Arguments are checked here: a bad argument
// is an error text for the model (it reads it and tries again), never a
// thrown error. Writes go through the recorded writes of `TaskRepo`
// (`TaskRepo+Recorded.swift`), so each comes back with a `RowDiff` for the
// result card and undo. What is returned to the model is short: refs,
// titles, what changed.
//
// A call goes in two steps, so the agent loop can stop in between:
//
//     switch await executor.plan(call) {
//     case .done(let outcome): …                       // reads, navigation, errors
//     case .write(let batch): …                        // maybe confirm first (batch.needsConfirmation)
//         let outcome = await executor.run(batch, accepted: nil, firstChangeId: 0)
//     case .ask(…), .suggest(…): …
//     }
//
// Things that have to happen on the main actor through the app's screens
// (opening a view, starting focus, changing settings) go through
// `UIBridge`; without one (Siri), or with a bridge that doesn't do that
// yet, the tool says it can't be done here.
//
// Statistics and planning (get_stats, get_schedule, plan_day) are in
// `ToolExecutor+Insights.swift`; habits, countdowns, focus and settings in
// `ToolExecutor+Efficiency.swift`.
//
// Not Sendable: it belongs to one `AssistantSession` and runs on its actor.

import Foundation
import OpenTodoData
import OpenTodoDomain
import OpenTodoSystem

// MARK: - The bridge to the screens

/// Where `navigate` goes.
public enum NavigationTarget: Sendable, Hashable {
    case view(ViewRef)
    case task(String)
    /// `mode`: day, threeDays, week, month, agenda; nil keeps the current.
    case calendar(day: Day?, mode: String?)
    /// 回顾: the week's or month's numbers and charts.
    case review
}

/// How the `focus` tool wants a focus started.
public struct FocusRequest: Sendable, Hashable {
    /// The task to focus on (nil: none).
    public var taskId: String?
    /// Its title, for the card.
    public var taskTitle: String?
    /// The pomodoro's length; nil: the person's setting.
    public var minutes: Int?
    /// Count up (正计时) instead of a pomodoro.
    public var stopwatch: Bool

    public init(taskId: String? = nil, taskTitle: String? = nil, minutes: Int? = nil, stopwatch: Bool = false) {
        self.taskId = taskId
        self.taskTitle = taskTitle
        self.minutes = minutes
        self.stopwatch = stopwatch
    }
}

/// What the app's screens do for the assistant, on the main actor. The UI
/// model implements it; Siri has none. Each returns nil when it worked,
/// otherwise why not, in words (the model reads it).
///
/// Only `navigate` must be written: the others have default
/// implementations that say it can't be done here, so a bridge that
/// doesn't do focus or settings yet still compiles and the tools answer
/// “这里做不了”.
@MainActor
public protocol UIBridge: AnyObject, Sendable {
    /// Opens `target`.
    func navigate(to target: NavigationTarget) -> String?
    /// Starts focusing (`EfficiencyModel`'s timer), on `request.taskId`
    /// when given; already focusing: change what it's on, or say why not.
    func startFocus(_ request: FocusRequest) -> String?
    /// Stops the running focus (recording it as the 停止 button does).
    func stopFocus() -> String?
    /// Turns a module on or off (`LocalSettings.setModule`, then what the
    /// settings screen does after it). Refuse turning 专注 off while a
    /// focus runs.
    func setModule(_ module: FeatureModule, on: Bool) -> String?
    /// Saves new task defaults (`LocalSettings.setDefaults`).
    func setTaskDefaults(_ defaults: TaskDefaults) -> String?
}

@MainActor
extension UIBridge {
    public func startFocus(_ request: FocusRequest) -> String? { UIBridgeDefaults.unavailable }
    public func stopFocus() -> String? { UIBridgeDefaults.unavailable }
    public func setModule(_ module: FeatureModule, on: Bool) -> String? { UIBridgeDefaults.unavailable }
    public func setTaskDefaults(_ defaults: TaskDefaults) -> String? { UIBridgeDefaults.unavailable }
}

public enum UIBridgeDefaults {
    /// What a bridge method not written yet answers.
    public static let unavailable = "这里做不了：应用的这个部分还没接上助手"
}

// MARK: - Plans and outcomes

/// What a tool call came to.
struct ToolOutcome: Sendable {
    /// The tool message for the model (JSON text).
    var content: String
    var isError = false
    /// The step's label when it's done: 查找 · 本周 #工作（12）.
    var label: String
    var changes: [RecordedChange] = []
}

/// One write of a batch, ready to run.
struct WriteItem: Sendable {
    var index: Int
    /// For the confirmation card: the task (list …) and what will happen.
    var title: String
    var summary: String
    var targetId: String?
    var op: WriteOp
}

enum WriteOp: Sendable {
    case create(NewTask)
    case edit(String, TaskEdit)
    case complete(String, Bool)
    case skip(String)
    case trash(String)
    case restore(String)
    case addSubtask(task: String, title: String)
    case editSubtask(id: String, task: String, title: String?, done: Bool?)
    case removeSubtask(id: String, task: String)
    case addList(name: String, emoji: String?)
    case updateList(String, name: String?, emoji: String?)
    case deleteList(String)
    /// The list as the model named it: it may be made earlier in the batch.
    case addSection(list: String, name: String)
    case updateSection(String, name: String)
    case deleteSection(String)
    case addFilter(name: String, rule: JSONValue)
    case updateFilter(String, name: String?, rule: JSONValue?)
    case deleteFilter(String)
    // The efficiency module.
    /// A tap (a count habit adds `amount`, default its step).
    case checkIn(habit: String, day: Day, amount: Double?)
    case setCheckin(habit: String, day: Day, value: Double)
    case undoCheckin(habit: String, day: Day)
    case addHabit(HabitDraft)
    case editHabit(String, HabitEdit)
    case deleteHabit(String)
    case addCountdown(CountdownDraft)
    case editCountdown(String, CountdownEdit)
    case deleteCountdown(String)
    // Settings, through the bridge; nothing to undo.
    case setModule(FeatureModule, Bool)
    case setDefaults(TaskDefaults)
}

/// A habit to make (`manage_habits_countdowns`).
struct HabitDraft: Sendable, Hashable {
    var name: String
    var emoji: String?
    var goalKind: HabitGoalKind = .once
    var goal: Double = 1
    var step: Double = 1
    var unit = ""
    var frequency: HabitFrequency = .daily
    var section: HabitSection = .anytime
    var reminders: [Int] = []
}

/// A countdown to make.
struct CountdownDraft: Sendable, Hashable {
    var title: String
    var kind: CountdownKind = .countdown
    var date: Day
    var lunar = false
    var repeats: CountdownRepeat = .none
    var emoji: String?
    var showInToday = false
    var pinned = false
}

struct WriteBatch: Sendable {
    var tool: ToolName
    /// 修改 · 8 个任务.
    var label: String
    var items: [WriteItem]
    /// Items that couldn't be read, as error objects for the model.
    var errors: [JSONValue]
    var needsConfirmation: Bool
}

enum ToolPlan: Sendable {
    case done(ToolOutcome)
    case write(WriteBatch)
    case ask(question: String, options: [String])
    /// `note`: what the model is told besides that the card is shown.
    case suggest(title: String, items: [SuggestionDraft], note: String? = nil)
}

/// A suggestion before it's shown: a write tool call kept for later.
struct SuggestionDraft: Sendable {
    var summary: String
    var reason: String?
    var call: LLMToolCall
}

/// Something wrong with the arguments, for the model.
struct ToolError: Error, Sendable {
    var message: String
    var candidates: [JSONValue] = []

    init(_ message: String, candidates: [JSONValue] = []) {
        self.message = message
        self.candidates = candidates
    }

    var json: JSONValue {
        var f: [(String, JSONValue)] = [("error", .string(message))]
        if !candidates.isEmpty { f.append(("candidates", .array(candidates))) }
        return .fields(f)
    }
}

// MARK: - The executor

final class ToolExecutor {
    let repo: TaskRepo
    let efficiency: EfficiencyRepo
    weak var bridge: (any UIBridge)?
    var refs = RefTable()
    var context: AssistantContext?
    var policy: Policy
    /// Existing tasks this turn changed, trashed, completed or restored
    /// without asking. The threshold counts them with the next batch, so
    /// 12 tasks split into three calls of 4 still get confirmed. The session
    /// empties it at the start of each turn.
    var changedWithoutConfirmation: Set<String> = []
    /// Modules turned on or off by `change_settings` this turn: they count
    /// before the next context says so. Emptied at the start of each turn.
    var moduleOverrides: [FeatureModule: Bool] = [:]
    /// The focus this turn started (nil once stopped again); the session
    /// empties it at the start of each turn.
    var focusStarted: FocusRequest?
    /// The calls come from an agent outside the app (`ExternalTools.swift`):
    /// real ids instead of refs, pages of `find_tasks`, whole notes, no
    /// words about cards and settings it can't reach.
    var external = false
    /// The clock when there is no context.
    var currentDate: @Sendable () -> Date = { .now }

    /// The latest data, read at the start of each call.
    var data = TaskData()
    /// The efficiency module's rows, read when a tool needs them.
    var efficiencyData = EfficiencyData()

    init(repo: TaskRepo, policy: Policy = Policy(), bridge: (any UIBridge)? = nil) {
        self.repo = repo
        efficiency = repo.efficiencyRepo()
        self.policy = policy
        self.bridge = bridge
    }

    var now: LocalDateTime { context?.now ?? LocalDateTime(currentDate(), in: repo.timeZone) }
    var today: Day { now.day }

    /// Plans `call` (reading the database fresh).
    func plan(_ call: LLMToolCall) async -> ToolPlan {
        guard let tool = ToolName(rawValue: call.name) else {
            return .done(failure(ToolError("没有叫 \(call.name) 的工具"), label: call.name))
        }
        guard let args = JSONValue(parsing: call.arguments.isEmpty ? "{}" : call.arguments), args.isObject else {
            return .done(failure(ToolError("参数不是合法的 JSON 对象"), label: Self.verb(tool)))
        }
        do {
            data = try await repo.database.readTaskData()
        } catch {
            return .done(failure(ToolError("读数据库出错：\(error.localizedDescription)"), label: Self.verb(tool)))
        }
        do {
            switch tool {
            case .findTasks: return .done(try findTasks(args))
            case .getTask: return .done(try getTask(args))
            case .createTasks: return .write(try createTasks(args))
            case .updateTasks: return .write(try updateTasks(args))
            case .completeTasks: return .write(try completeTasks(args))
            case .trashTasks: return .write(try trashOrRestore(args, trash: true))
            case .restoreTasks: return .write(try trashOrRestore(args, trash: false))
            case .editSubtasks: return .write(try editSubtasks(args))
            case .manageLists: return .write(try manageLists(args))
            case .navigate: return .done(try await navigate(args))
            case .askUser:
                guard let q = args["question"]?.stringValue?.trimmed, !q.isEmpty else { throw ToolError("缺少 question") }
                return .ask(question: q, options: strings(args["options"]))
            case .suggestChanges: return try suggest(args)
            case .getStats: return .done(try await getStats(args))
            case .getSchedule: return .done(try getSchedule(args))
            case .planDay:
                if let p = args["propose"]?.stringValue {
                    guard let kind = LocalPlanKind(rawValue: p) else { throw ToolError("propose 只能是 today 或 overdue") }
                    return proposePlan(kind)
                }
                return .done(try planDay(args))
            case .listHabitsCountdowns: return .done(try await listHabitsCountdowns(args))
            case .habitCheckin: return try await habitCheckin(args)
            case .manageHabitsCountdowns: return try await manageHabitsCountdowns(args)
            case .focus: return .done(try await focus(args))
            case .changeSettings: return try changeSettings(args)
            }
        } catch let e as ToolError {
            return .done(failure(e, label: Self.verb(tool)))
        } catch {
            return .done(failure(ToolError(error.localizedDescription), label: Self.verb(tool)))
        }
    }

    func failure(_ e: ToolError, label: String) -> ToolOutcome {
        ToolOutcome(content: e.json.encoded(), isError: true, label: label + " · 出错")
    }

    static func verb(_ tool: ToolName) -> String {
        switch tool {
        case .findTasks: "查找"
        case .getTask: "读取"
        case .createTasks: "新建"
        case .updateTasks: "修改"
        case .completeTasks: "完成"
        case .trashTasks: "删除"
        case .restoreTasks: "恢复"
        case .editSubtasks: "子任务"
        case .manageLists: "清单"
        case .navigate: "打开"
        case .askUser: "追问"
        case .suggestChanges: "建议"
        case .getStats: "统计"
        case .getSchedule: "日程"
        case .planDay: "计划"
        case .listHabitsCountdowns: "习惯和倒数日"
        case .habitCheckin: "打卡"
        case .manageHabitsCountdowns: "习惯和倒数日"
        case .focus: "专注"
        case .changeSettings: "设置"
        }
    }

    // MARK: Reads

    private func findTasks(_ a: JSONValue) throws -> ToolOutcome {
        var q = TaskQuery()
        var words: [String] = []
        if let k = a["query"]?.stringValue?.trimmed, !k.isEmpty {
            q.keyword = k
            words.append("“\(k)”")
        }
        let lists = strings(a["list"])
        if !lists.isEmpty {
            q.listIds = try lists.map { try listId($0) }
            words += q.listIds!.map { listName($0, listsById) }
        }
        let tags = strings(a["tags"]).map { $0.hasPrefix("#") ? String($0.dropFirst()) : $0 }
        if !tags.isEmpty {
            q.tags = tags
            words += tags.map { $0.isEmpty ? "无标签" : "#\($0)" }
        }
        let dates = strings(a["date"])
        if !dates.isEmpty {
            q.dates = try dates.map(dateValue)
            words += q.dates!.map { DateChoice(rawValue: $0)?.label ?? FilterDateRange(value: $0)?.label(today: today) ?? $0 }
        }
        let priorities = strings(a["priority"])
        if !priorities.isEmpty {
            q.priorities = try priorities.map(priority)
            words += q.priorities!.map { "优先级\(ChangeDescriber.priorityName($0))" }
        }
        switch a["status"]?.stringValue {
        case "done": q.status = .done; words.append("已完成")
        case "all": q.status = .all; words.append("全部")
        case nil, "open": break
        case let s?: throw ToolError("status 只能是 open、done、all，收到的是“\(s)”")
        }
        if a["in_trash"]?.boolValue == true {
            q.inTrash = true
            words.append("垃圾桶")
        }
        switch a["scope"]?.stringValue {
        case "view":
            guard let view = context?.view else { throw ToolError("现在没有正在看的视图") }
            let rules = Dictionary(data.filters.map { ($0.id, FilterRule.parse($0.rule)) }, uniquingKeysWith: { a, _ in a })
            let matches = viewMatcher(view, now, rules)
            q.ids = Set(data.tasks.filter(matches).map(\.id))
            words.append("当前视图")
        case "selected":
            q.ids = Set(context?.selectedTaskIds ?? [])
            words.append("选中的")
        case "open":
            q.ids = Set([context?.openTaskId].compactMap { $0 })
            words.append("打开的任务")
        case nil, "": break
        case let s?: throw ToolError("scope 只能是 view、selected、open，收到的是“\(s)”")
        }
        q.limit = min(max(a["limit"]?.intValue ?? 20, 1), 50)
        // The query cuts at `limit`: ask for the pages before this one too.
        let offset = external ? min(max(a["offset"]?.intValue ?? 0, 0), data.tasks.count) : 0
        q.limit += offset
        if q.status == .open && !q.inTrash && words.isEmpty { words.append("未完成") }

        let checklist = Dictionary(grouping: data.checklistItems, by: \.taskId)
        let r = runTaskQuery(q, tasks: data.tasks, checklist: checklist, now: now)
        let rows = r.tasks.dropFirst(offset).map { row($0) }
        let content = JSONValue.fields([
            ("total", .int(r.total)), ("shown", .int(rows.count)), ("tasks", .array(rows)),
        ]).encoded()
        return ToolOutcome(content: content, label: "查找 · \(words.joined(separator: " "))（\(r.total)）")
    }

    private func getTask(_ a: JSONValue) throws -> ToolOutcome {
        let t = try task(a["task"])
        guard case .object(var o) = row(t) else { return ToolOutcome(content: "{}", label: "读取") }
        // Whole outside: update_tasks replaces the notes, so an agent that
        // read them cut would write them back cut.
        if !t.content.isEmpty { o["notes"] = .string(external ? t.content : String(t.content.prefix(2000))) }
        let items = data.checklistItems.filter { $0.taskId == t.id }
        if !items.isEmpty {
            o["subtasks"] = .array(items.map { i in
                .fields([("ref", .string(refs.ref(.subtask, i.id))), ("title", .string(i.title)), ("done", .bool(i.done))])
            })
        }
        if !t.reminders.isEmpty {
            o["reminders"] = .array(t.reminders.map { .string(reminderLabel($0, allDay: t.dueTime == nil)) })
        }
        return ToolOutcome(content: JSONValue.object(o).encoded(), label: "读取 · \(t.title)")
    }

    /// A task as the model sees it.
    func row(_ t: TodoTask) -> JSONValue {
        var f: [(String, JSONValue)] = [("ref", .string(refs.ref(.task, t.id))), ("title", .string(t.title))]
        f.append(("list", .string(listName(t.listId, listsById))))
        if let s = t.sectionId, let section = data.sections.first(where: { $0.id == s && $0.listId == t.listId }) {
            f.append(("section", .string(section.name)))
        }
        if let d = t.dueDate {
            f.append(("due", .string(dueText(d, t.dueTime, t.duration))))
            if isOverdue(t, now) { f.append(("overdue", .bool(true))) }
        }
        if let r = RepeatRule.tryParse(t.repeatRule), let d = t.dueDate {
            f.append(("repeat", .string(describeRepeat(r, d, repeatFrom: t.repeatFrom))))
        }
        if t.priority != .none { f.append(("priority", .string(priorityKey(t.priority)))) }
        if !t.tags.isEmpty { f.append(("tags", .array(t.tags.map(JSONValue.string)))) }
        if t.status != .open { f.append(("status", .string(t.status == .done ? "done" : "wontDo"))) }
        if t.trashedAt != nil { f.append(("trashed", .bool(true))) }
        if t.pinnedAt != nil { f.append(("pinned", .bool(true))) }
        let items = data.checklistItems.filter { $0.taskId == t.id }
        if !items.isEmpty { f.append(("subtasks", .string("\(items.filter(\.done).count)/\(items.count)"))) }
        return .fields(f)
    }

    /// 2026-12-04 周五 15:00-17:00 / 2026-12-05 周六 至 2026-12-07 周一.
    private func dueText(_ d: Day, _ time: Int?, _ duration: Int?) -> String {
        var s = "\(d.key) \(weekdayName(d))"
        if let time {
            s += " " + clock(time)
            if let duration {
                let end = LocalDateTime(d, minute: time + duration)
                s += end.day == d ? "-" + clock(end.minuteOfDay) : " 至 \(end.day.key) \(clock(end.minuteOfDay))"
            }
        } else if duration != nil {
            let last = spanLastDay(d, nil, duration)
            s += " 至 \(last.key) \(weekdayName(last))"
        }
        return s
    }

    // MARK: Task writes

    private func createTasks(_ a: JSONValue) throws -> WriteBatch {
        let items = a["tasks"]?.arrayValue ?? []
        guard !items.isEmpty else { throw ToolError("tasks 是空的") }
        var out: [WriteItem] = [], errors: [JSONValue] = []
        for (i, item) in items.enumerated() {
            do {
                let new = try newTask(item)
                let summary = ["新建"] + (new.dueDate.map { [dueLabel($0, new.dueTime, today: today, duration: new.duration)] } ?? [])
                out.append(WriteItem(index: i, title: new.title, summary: summary.joined(separator: "，"), op: .create(new)))
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: item["title"]?.stringValue))
            }
        }
        return WriteBatch(tool: .createTasks, label: "新建 · \(out.count) 个任务", items: out, errors: errors,
                          needsConfirmation: policy.needsConfirmation(.createTasks, existingTasks: 0))
    }

    private func newTask(_ a: JSONValue) throws -> NewTask {
        guard let title = a["title"]?.stringValue?.trimmed, !title.isEmpty else { throw ToolError("缺少标题") }
        var new = NewTask(title: title)
        new.content = a["notes"]?.stringValue ?? ""
        if let l = a["list"]?.stringValue?.trimmed, !l.isEmpty { new.listId = try listId(l) }
        if let s = a["section"]?.stringValue?.trimmed, !s.isEmpty { new.sectionId = try sectionId(s, in: new.listId) }
        if let resolved = try when(a) {
            if !resolved.clear {
                new.dueDate = resolved.date
                new.dueTime = resolved.time
                new.duration = resolved.duration
                new.repeatRule = resolved.repeatRule?.description
            }
        }
        if let p = a["priority"]?.stringValue { new.priority = try priority(p) }
        new.tags = strings(a["tags"])
        new.subtasks = strings(a["subtasks"]).filter { !$0.trimmed.isEmpty }
        new.pinned = a["pinned"]?.boolValue ?? false
        if a["reminders"] != nil {
            new.reminders = try reminders(a["reminders"], dated: new.dueDate != nil, dueTime: new.dueTime)
        }
        return new
    }

    private func updateTasks(_ a: JSONValue) throws -> WriteBatch {
        let items = a["updates"]?.arrayValue ?? []
        guard !items.isEmpty else { throw ToolError("updates 是空的") }
        var out: [WriteItem] = [], errors: [JSONValue] = []
        for (i, item) in items.enumerated() {
            do {
                let t = try task(item["task"])
                let edit = try taskEdit(item, t)
                out.append(WriteItem(index: i, title: t.title, summary: editSummary(edit, t), targetId: t.id, op: .edit(t.id, edit)))
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: item["task"]?.stringValue))
            }
        }
        return WriteBatch(tool: .updateTasks, label: "修改 · \(out.count) 个任务", items: out, errors: errors,
                          needsConfirmation: policy.needsConfirmation(.updateTasks, existingTasks: turnCount(out)))
    }

    private func taskEdit(_ a: JSONValue, _ t: TodoTask) throws -> TaskEdit {
        var e = TaskEdit()
        if let title = a["title"]?.stringValue?.trimmed, !title.isEmpty { e.title = title }
        if let notes = a["notes"]?.stringValue { e.content = notes }
        var listId = t.listId
        if let l = a["list"]?.stringValue?.trimmed, !l.isEmpty {
            listId = try self.listId(l)
            if listId != t.listId { e.listId = listId }
        }
        if let s = a["section"]?.stringValue {
            e.sectionId = .some(s.trimmed.isEmpty ? nil : try sectionId(s, in: listId))
        }
        if a["tags"] != nil { e.tags = strings(a["tags"]) }
        e.addTags = strings(a["add_tags"])
        e.removeTags = strings(a["remove_tags"])
        if let pinned = a["pinned"]?.boolValue { e.pinned = pinned }
        if let p = a["priority"]?.stringValue { e.priority = try priority(p) }

        var dated = t.dueDate != nil
        var dueTime = t.dueTime
        if a["clear_date"]?.boolValue == true {
            e.date = .some(nil)
            dated = false
        } else if let r = try when(a) {
            if r.clear {
                e.date = .some(nil)
                dated = false
            } else {
                if r.dateGiven || t.dueDate == nil { e.date = .some(r.date) }
                if r.timeGiven {
                    e.time = .some(r.time)
                    dueTime = r.time
                }
                if r.durationGiven { e.duration = .some(r.duration) }
                if let rule = r.repeatRule { e.repeatRule = .some(rule.description) }
                dated = dated || r.date != nil
            }
        }
        if a["clear_repeat"]?.boolValue == true { e.repeatRule = .some(nil) }
        if a["reminders"] != nil { e.reminders = try reminders(a["reminders"], dated: dated, dueTime: dueTime) }
        if e.repeatRule != nil, !dated { throw ToolError("重复要有日期：请同时给出 when 或 date") }
        if e.isEmpty { throw ToolError("没有要改的字段") }
        return e
    }

    /// For the confirmation card: 日期 → 下周一，优先级 高.
    private func editSummary(_ e: TaskEdit, _ t: TodoTask) -> String {
        var parts: [String] = []
        if let title = e.title { parts.append("标题 → \(title)") }
        if case .some(.none) = e.date { parts.append("去掉日期") } else if e.date != nil || e.time != nil {
            let day = e.date.flatMap { $0 } ?? t.dueDate ?? today
            let time: Int? = if let given = e.time { given } else { t.dueTime }
            parts.append("日期 → \(dueLabel(day, time, today: today))")
        }
        if let l = e.listId { parts.append("→ \(listName(l, listsById))") }
        if let s = e.sectionId { parts.append(s.flatMap { id in data.sections.first { $0.id == id } }.map { "分组 → \($0.name)" } ?? "移出分组") }
        if let p = e.priority { parts.append("优先级 \(ChangeDescriber.priorityName(p))") }
        if let tags = e.tags { parts.append("标签 " + tags.map { "#\($0)" }.joined(separator: " ")) }
        if !e.addTags.isEmpty { parts.append(e.addTags.map { "+#\($0)" }.joined(separator: " ")) }
        if !e.removeTags.isEmpty { parts.append(e.removeTags.map { "−#\($0)" }.joined(separator: " ")) }
        if let p = e.pinned { parts.append(p ? "置顶" : "取消置顶") }
        if e.content != nil { parts.append("改备注") }
        if let r = e.repeatRule { parts.append(r == nil ? "不再重复" : "改重复") }
        if e.reminders != nil { parts.append("改提醒") }
        if e.duration != nil { parts.append("改时间段") }
        return parts.joined(separator: "，")
    }

    private func completeTasks(_ a: JSONValue) throws -> WriteBatch {
        let action = a["action"]?.stringValue ?? "done"
        guard ["done", "undone", "skip"].contains(action) else { throw ToolError("action 只能是 done、undone、skip") }
        let refs = strings(a["tasks"])
        guard !refs.isEmpty else { throw ToolError("tasks 是空的") }
        var out: [WriteItem] = [], errors: [JSONValue] = []
        for (i, r) in refs.enumerated() {
            do {
                let t = try task(.string(r))
                switch action {
                case "skip":
                    guard t.repeatRule != nil, t.dueDate != nil else { throw ToolError("“\(t.title)”不是重复任务，不能跳过此次") }
                    out.append(WriteItem(index: i, title: t.title, summary: "跳过此次", targetId: t.id, op: .skip(t.id)))
                case "undone":
                    out.append(WriteItem(index: i, title: t.title, summary: "取消完成", targetId: t.id, op: .complete(t.id, false)))
                default:
                    guard t.status == .open else { throw ToolError("“\(t.title)”已经完成了") }
                    out.append(WriteItem(index: i, title: t.title, summary: "完成", targetId: t.id, op: .complete(t.id, true)))
                }
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: r))
            }
        }
        let label = action == "skip" ? "跳过" : (action == "undone" ? "取消完成" : "完成")
        return WriteBatch(tool: .completeTasks, label: "\(label) · \(out.count) 个任务", items: out, errors: errors,
                          needsConfirmation: policy.needsConfirmation(.completeTasks, existingTasks: turnCount(out)))
    }

    private func trashOrRestore(_ a: JSONValue, trash: Bool) throws -> WriteBatch {
        let refs = strings(a["tasks"])
        guard !refs.isEmpty else { throw ToolError("tasks 是空的") }
        var out: [WriteItem] = [], errors: [JSONValue] = []
        for (i, r) in refs.enumerated() {
            do {
                let t = try task(.string(r))
                if trash && t.trashedAt != nil { throw ToolError("“\(t.title)”已经在垃圾桶里了") }
                if !trash && t.trashedAt == nil { throw ToolError("“\(t.title)”不在垃圾桶里") }
                out.append(WriteItem(index: i, title: t.title, summary: trash ? "删除（进垃圾桶）" : "从垃圾桶恢复", targetId: t.id,
                                     op: trash ? .trash(t.id) : .restore(t.id)))
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: r))
            }
        }
        let tool: ToolName = trash ? .trashTasks : .restoreTasks
        return WriteBatch(tool: tool, label: "\(trash ? "删除" : "恢复") · \(out.count) 个任务", items: out, errors: errors,
                          needsConfirmation: policy.needsConfirmation(tool, existingTasks: turnCount(out)))
    }

    private func editSubtasks(_ a: JSONValue) throws -> WriteBatch {
        let t = try task(a["task"])
        let items = data.checklistItems.filter { $0.taskId == t.id }
        func subtask(_ s: String) throws -> ChecklistItem {
            let id = refs.id(s, .subtask) ?? s.trimmed
            if let item = items.first(where: { $0.id == id }) { return item }
            let lower = s.trimmed.lowercased()
            let exact = items.filter { $0.title.lowercased() == lower }
            if exact.count == 1 { return exact[0] }
            let near = exact.isEmpty ? items.filter { $0.title.lowercased().contains(lower) } : exact
            if near.count == 1 { return near[0] }
            let candidates = near.map { i in JSONValue.fields([("ref", .string(refs.ref(.subtask, i.id))), ("title", .string(i.title))]) }
            throw ToolError(near.isEmpty ? "“\(t.title)”没有子任务“\(s)”，请先用 get_task 看看" : "子任务“\(s)”有歧义", candidates: candidates)
        }
        var out: [WriteItem] = [], errors: [JSONValue] = []
        var i = 0
        for title in strings(a["add"]) where !title.trimmed.isEmpty {
            out.append(WriteItem(index: i, title: t.title, summary: "+ 子任务 \(title)", targetId: t.id, op: .addSubtask(task: t.id, title: title.trimmed)))
            i += 1
        }
        for u in a["update"]?.arrayValue ?? [] {
            do {
                let item = try subtask(u["subtask"]?.stringValue ?? "")
                let title = u["title"]?.stringValue?.trimmed
                let done = u["done"]?.boolValue
                guard title != nil || done != nil else { throw ToolError("没有要改的") }
                let summary = done.map { $0 ? "✓ 子任务 \(item.title)" : "取消勾选 \(item.title)" } ?? "子任务 \(item.title) → \(title ?? "")"
                out.append(WriteItem(index: i, title: t.title, summary: summary, targetId: t.id,
                                     op: .editSubtask(id: item.id, task: t.id, title: title, done: done)))
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: u["subtask"]?.stringValue))
            }
            i += 1
        }
        for r in strings(a["remove"]) {
            do {
                let item = try subtask(r)
                out.append(WriteItem(index: i, title: t.title, summary: "删除子任务 \(item.title)", targetId: t.id,
                                     op: .removeSubtask(id: item.id, task: t.id)))
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: r))
            }
            i += 1
        }
        if out.isEmpty && errors.isEmpty { throw ToolError("add、update、remove 都是空的") }
        return WriteBatch(tool: .editSubtasks, label: "子任务 · \(t.title)", items: out, errors: errors,
                          needsConfirmation: policy.needsConfirmation(.editSubtasks, existingTasks: 1))
    }

    // MARK: Lists, sections, filters

    private func manageLists(_ a: JSONValue) throws -> WriteBatch {
        let ops = a["ops"]?.arrayValue ?? []
        guard !ops.isEmpty else { throw ToolError("ops 是空的") }
        var out: [WriteItem] = [], errors: [JSONValue] = []
        var deletes = false
        var labels: [String] = []
        for (i, op) in ops.enumerated() {
            do {
                let action = op["action"]?.stringValue ?? ""
                let kind = op["kind"]?.stringValue ?? ""
                let name = op["name"]?.stringValue?.trimmed
                let target = op["target"]?.stringValue?.trimmed ?? ""
                let item: WriteItem
                switch (action, kind) {
                case ("create", "list"):
                    guard let name, !name.isEmpty else { throw ToolError("新清单要有 name") }
                    item = WriteItem(index: i, title: name, summary: "新建清单", op: .addList(name: name, emoji: op["emoji"]?.stringValue))
                case ("create", "section"):
                    guard let name, !name.isEmpty else { throw ToolError("新分组要有 name") }
                    let list = op["list"]?.stringValue?.trimmed ?? inboxListId
                    item = WriteItem(index: i, title: name, summary: "新建分组", op: .addSection(list: list.isEmpty ? inboxListId : list, name: name))
                case ("create", "filter"):
                    guard let name, !name.isEmpty else { throw ToolError("新过滤器要有 name") }
                    let rule = try filterRule(op["rule"])
                    item = WriteItem(index: i, title: name, summary: "新建过滤器", op: .addFilter(name: name, rule: rule))
                case ("update", "list"):
                    let id = try listId(target)
                    guard id != inboxListId else { throw ToolError("收集箱不能改名") }
                    item = WriteItem(index: i, title: listName(id, listsById), summary: name.map { "改名为 \($0)" } ?? "改图标", targetId: id,
                                     op: .updateList(id, name: name, emoji: op["emoji"]?.stringValue))
                case ("update", "section"):
                    let s = try section(target, in: op["list"]?.stringValue)
                    guard let name, !name.isEmpty else { throw ToolError("要给出新的 name") }
                    item = WriteItem(index: i, title: s.name, summary: "改名为 \(name)", targetId: s.id, op: .updateSection(s.id, name: name))
                case ("update", "filter"):
                    let f = try filter(target)
                    let rule = op["rule"] == nil ? nil : try filterRule(op["rule"])
                    guard name != nil || rule != nil else { throw ToolError("要给出新的 name 或 rule") }
                    item = WriteItem(index: i, title: f.name, summary: name.map { "改名为 \($0)" } ?? "改条件", targetId: f.id,
                                     op: .updateFilter(f.id, name: name, rule: rule))
                case ("delete", "list"):
                    let id = try listId(target)
                    guard id != inboxListId else { throw ToolError("收集箱不能删除") }
                    let n = data.tasks.filter { $0.listId == id && $0.trashedAt == nil }.count
                    item = WriteItem(index: i, title: listName(id, listsById), summary: "删除清单" + (n > 0 ? "（\(n) 个任务进垃圾桶）" : ""),
                                     targetId: id, op: .deleteList(id))
                    deletes = true
                case ("delete", "section"):
                    let s = try section(target, in: op["list"]?.stringValue)
                    item = WriteItem(index: i, title: s.name, summary: "删除分组（任务留在清单里）", targetId: s.id, op: .deleteSection(s.id))
                    deletes = true
                case ("delete", "filter"):
                    let f = try filter(target)
                    item = WriteItem(index: i, title: f.name, summary: "删除过滤器", targetId: f.id, op: .deleteFilter(f.id))
                    deletes = true
                default:
                    throw ToolError("action 要是 create、update、delete，kind 要是 list、section、filter")
                }
                out.append(item)
                // 删除清单 · 冒烟测试: the action without its details, then the name.
                let verb = item.summary.split(separator: "（").first.map(String.init) ?? item.summary
                labels.append("\(verb) · \(item.title)")
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: op["target"]?.stringValue ?? op["name"]?.stringValue))
            }
        }
        let label = labels.count == 1 ? labels[0] : "清单 · \(out.count) 项"
        return WriteBatch(tool: .manageLists, label: label, items: out, errors: errors,
                          needsConfirmation: policy.needsConfirmation(.manageLists, existingTasks: 0, deletes: deletes))
    }

    /// A rule as the model wrote it, with lists by ref or name, as stored.
    private func filterRule(_ v: JSONValue?) throws -> JSONValue {
        guard let v, let o = v.object else { throw ToolError("rule 要是对象：{\"match\":\"all\",\"conditions\":[...]}") }
        var conditions: [JSONValue] = []
        for c in o["conditions"]?.arrayValue ?? [] {
            guard let field = c["field"]?.stringValue.flatMap(FilterField.init(rawValue:)) else {
                throw ToolError("条件的 field 要是 list、tag、date、priority、keyword 之一")
            }
            var values = strings(c["values"])
            switch field {
            case .list: values = try values.map { try listId($0) }
            case .date: values = try values.map(dateValue)
            case .priority: values = try values.map { priorityKey(try priority($0)) }
            case .tag: values = values.map { $0.hasPrefix("#") ? String($0.dropFirst()) : $0 }
            case .keyword: break
            }
            conditions.append(FilterCondition(field, values, exclude: c["exclude"]?.boolValue ?? false).toJSON())
        }
        let match = o["match"]?.stringValue == "any" ? "any" : "all"
        return .fields([("match", .string(match)), ("conditions", .array(conditions))])
    }

    // MARK: Interface

    private func navigate(_ a: JSONValue) async throws -> ToolOutcome {
        let target: NavigationTarget
        let name: String
        if a["view"]?.stringValue == "review" {
            target = .review
            name = "回顾"
        } else if let v = a["view"]?.stringValue {
            guard let kind = SmartKind(rawValue: v) else { throw ToolError("view 不认识：\(v)") }
            target = .view(.smart(kind))
            name = viewTitle(.smart(kind), listsById)
        } else if let l = a["list"]?.stringValue {
            let id = try listId(l)
            target = id == inboxListId ? .view(.smart(.inbox)) : .view(.list(id))
            name = listName(id, listsById)
        } else if let tag = a["tag"]?.stringValue {
            let t = tag.hasPrefix("#") ? String(tag.dropFirst()) : tag
            target = .view(.tag(t))
            name = "#\(t)"
        } else if let f = a["filter"]?.stringValue {
            let filter = try filter(f)
            target = .view(.filter(filter.id))
            name = filter.name
        } else if a["task"] != nil {
            let t = try task(a["task"])
            target = .task(t.id)
            name = t.title
        } else if a["calendar_date"] != nil || a["calendar_mode"] != nil {
            var day: Day?
            if let d = a["calendar_date"]?.stringValue {
                guard let parsed = Day(d.trimmed) else { throw ToolError("calendar_date 要写成 YYYY-MM-DD") }
                day = parsed
            }
            target = .calendar(day: day, mode: a["calendar_mode"]?.stringValue)
            name = "日历" + (day.map { " \(dateLabel($0, today: today))" } ?? "")
        } else {
            throw ToolError("要给出 view、list、tag、filter、task 或 calendar_date 之一")
        }
        guard let bridge else {
            throw ToolError("这里做不了：没有打开的应用界面（比如在 Siri 里）")
        }
        if let problem = await bridge.navigate(to: target) { throw ToolError(problem) }
        return ToolOutcome(content: JSONValue.fields([("opened", .string(name))]).encoded(), label: "打开 · \(name)")
    }

    private func suggest(_ a: JSONValue) throws -> ToolPlan {
        let items = a["items"]?.arrayValue ?? []
        guard !items.isEmpty else { throw ToolError("items 是空的") }
        var drafts: [SuggestionDraft] = []
        for (i, item) in items.enumerated() {
            guard let summary = item["summary"]?.stringValue?.trimmed, !summary.isEmpty else { throw ToolError("第 \(i + 1) 条缺少 summary") }
            guard let tool = item["tool"]?.stringValue.flatMap(ToolName.init(rawValue:)), tool.suggestable else {
                throw ToolError("第 \(i + 1) 条的 tool 要是写工具之一（create_tasks、update_tasks、complete_tasks、trash_tasks、edit_subtasks、manage_lists）")
            }
            guard let args = item["arguments"], args.isObject else { throw ToolError("第 \(i + 1) 条缺少 arguments 对象") }
            drafts.append(SuggestionDraft(summary: summary, reason: item["reason"]?.stringValue,
                                          call: LLMToolCall(id: "suggestion-\(i)", name: tool.rawValue, arguments: args.encoded())))
        }
        return .suggest(title: a["title"]?.stringValue ?? "建议", items: drafts)
    }

    /// The existing tasks this turn would have touched without asking once
    /// `items` run: those already changed plus these.
    func turnCount(_ items: [WriteItem]) -> Int {
        changedWithoutConfirmation.union(items.compactMap(\.targetId)).count
    }

    // MARK: Running writes

    /// Runs the items of `batch` (only `accepted` ones, when given), and
    /// says what happened. Changes are numbered from `firstChangeId`.
    func run(_ batch: WriteBatch, accepted: Set<Int>?, firstChangeId: Int) async -> ToolOutcome {
        var results: [(item: WriteItem, done: Executed)] = []
        var errors = batch.errors
        let declined = batch.items.filter { item in accepted.map { !$0.contains(item.index) } ?? false }
        for item in batch.items where accepted?.contains(item.index) ?? true {
            do {
                results.append((item, try await execute(item.op)))
            } catch let e as ToolError {
                errors.append(itemError(item.index, e, title: item.title))
            } catch {
                errors.append(itemError(item.index, ToolError("写入出错：\(error.localizedDescription)"), title: item.title))
            }
        }
        if !results.isEmpty { ChangeSignal.post() }
        if accepted == nil, [.updateTasks, .completeTasks, .trashTasks, .restoreTasks].contains(batch.tool) {
            changedWithoutConfirmation.formUnion(results.compactMap(\.item.targetId))
        }

        // Describe with the data as it is now (new lists have names).
        data = (try? await repo.database.readTaskData()) ?? data
        var changes: [RecordedChange] = []
        var done: [JSONValue] = []
        for r in results {
            guard r.done.subject != nil else {
                // Settings: no row on the card, nothing to undo.
                done.append(.fields([("title", .string(r.item.title)), ("change", .string(r.item.summary))]))
                continue
            }
            let change = describe(r.done, id: firstChangeId + changes.count)
            changes.append(change)
            var f: [(String, JSONValue)] = []
            switch change.subject {
            case .task: f.append(("ref", .string(refs.ref(.task, change.targetId))))
            case .list: f.append(("ref", .string(refs.ref(.list, change.targetId))))
            case .section: f.append(("ref", .string(refs.ref(.section, change.targetId))))
            case .filter: f.append(("ref", .string(refs.ref(.filter, change.targetId))))
            case .habit: f.append(("ref", .string(refs.ref(.habit, change.targetId))))
            case .countdown: f.append(("ref", .string(refs.ref(.countdown, change.targetId))))
            }
            f.append(("title", .string(change.title)))
            f.append(("change", .string(change.marks.isEmpty ? "没有变化" : change.marks.joined(separator: "，"))))
            done.append(.fields(f))
        }
        var fields: [(String, JSONValue)] = [("done", .array(done))]
        if !errors.isEmpty { fields.append(("errors", .array(errors))) }
        if accepted != nil {
            fields.append(("declined", .array(declined.map { .fields([("item", .int($0.index + 1)), ("title", .string($0.title))]) })))
            fields.append(("note", .string(declined.isEmpty
                ? "用户确认了全部 \(results.count) 项"
                : "用户确认了 \(batch.items.count - declined.count) 项，拒绝了 \(declined.count) 项；被拒绝的没有执行，不要重做")))
        }
        let label = batch.label + (errors.isEmpty ? "" : "（\(errors.count) 项出错）")
        return ToolOutcome(content: JSONValue.fields(fields).encoded(), isError: results.isEmpty && !errors.isEmpty,
                           label: label, changes: changes)
    }

    /// What a write did. No subject: a setting (no row on the card).
    struct Executed {
        var subject: RecordedChange.Subject?
        var targetId: String
        var diff: RowDiff
        var skipped = false
    }

    private func execute(_ op: WriteOp) async throws -> Executed {
        switch op {
        case .create(let new):
            let (id, diff) = try await repo.addTaskRecorded(new)
            return Executed(subject: .task, targetId: id, diff: diff)
        case .edit(let id, let edit):
            return Executed(subject: .task, targetId: id, diff: try await repo.editTaskRecorded(id, edit))
        case .complete(let id, let done):
            return Executed(subject: .task, targetId: id, diff: try await repo.setCompletedRecorded(id, done).diff)
        case .skip(let id):
            return Executed(subject: .task, targetId: id, diff: try await repo.skipOccurrenceRecorded(id).diff, skipped: true)
        case .trash(let id):
            return Executed(subject: .task, targetId: id, diff: try await repo.trashTaskRecorded(id))
        case .restore(let id):
            return Executed(subject: .task, targetId: id, diff: try await repo.restoreTaskRecorded(id))
        case .addSubtask(let task, let title):
            return Executed(subject: .task, targetId: task, diff: try await repo.addChecklistItemRecorded(task, title).diff)
        case .editSubtask(let id, let task, let title, let done):
            return Executed(subject: .task, targetId: task, diff: try await repo.updateChecklistItemRecorded(id, title: title, done: done))
        case .removeSubtask(let id, let task):
            return Executed(subject: .task, targetId: task, diff: try await repo.deleteChecklistItemRecorded(id))
        case .addList(let name, let emoji):
            let (id, diff) = try await repo.addListRecorded(name, emoji: emoji?.trimmed.isEmpty == false ? emoji : nil)
            return Executed(subject: .list, targetId: id, diff: diff)
        case .updateList(let id, let name, let emoji):
            var e: String?? = nil
            if let emoji { e = .some(emoji.trimmed.isEmpty ? nil : emoji) }
            return Executed(subject: .list, targetId: id, diff: try await repo.updateListRecorded(id, name: name, emoji: e))
        case .deleteList(let id):
            return Executed(subject: .list, targetId: id, diff: try await repo.deleteListRecorded(id))
        case .addSection(let list, let name):
            data = try await repo.database.readTaskData()
            let listId = try self.listId(list)
            let (id, diff) = try await repo.addSectionRecorded(listId, name)
            return Executed(subject: .section, targetId: id, diff: diff)
        case .updateSection(let id, let name):
            return Executed(subject: .section, targetId: id, diff: try await repo.updateSectionRecorded(id, name: name))
        case .deleteSection(let id):
            return Executed(subject: .section, targetId: id, diff: try await repo.deleteSectionRecorded(id))
        case .addFilter(let name, let rule):
            let (id, diff) = try await repo.addFilterRecorded(name, rule.encoded())
            return Executed(subject: .filter, targetId: id, diff: diff)
        case .updateFilter(let id, let name, let rule):
            return Executed(subject: .filter, targetId: id, diff: try await repo.updateFilterRecorded(id, name: name, rule: rule?.encoded()))
        case .deleteFilter(let id):
            return Executed(subject: .filter, targetId: id, diff: try await repo.deleteFilterRecorded(id))
        default:
            return try await executeEfficiency(op)
        }
    }

    private func describe(_ e: Executed, id: Int) -> RecordedChange {
        let sections = Dictionary(data.sections.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let diff = e.diff
        switch e.subject ?? .task {
        case .task:
            var marks: [String] = []
            if let change = diff.task(e.targetId) {
                marks = ChangeDescriber.taskMarks(change, completion: diff.repeatCompletion, skipped: e.skipped,
                                                  today: today, lists: listsById, sections: sections)
            }
            if diff.task(e.targetId)?.isCreated != true {
                marks += diff.checklist.flatMap(ChangeDescriber.subtaskMarks)
            } else if !diff.checklist.isEmpty {
                marks.append("\(diff.checklist.count) 个子任务")
            }
            let title = diff.task(e.targetId)?.after?.title ?? data.tasks.first { $0.id == e.targetId }?.title ?? ""
            return RecordedChange(id: id, subject: .task, targetId: e.targetId, title: title, marks: marks, diff: diff)
        case .list:
            let c = diff.list(e.targetId)
            let trashed = diff.tasks.filter { $0.before?.trashedAt == nil && $0.after?.trashedAt != nil }.count
            let marks = ChangeDescriber.containerMarks(
                created: c?.isCreated == true, deleted: c?.before?.deletedAt == nil && c?.after?.deletedAt != nil,
                renamed: c.flatMap { c in c.before.map { ($0.name, c.after?.name ?? $0.name) } }, noun: "清单",
                extra: trashed > 0 ? ["\(trashed) 个任务进垃圾桶"] : (c?.before?.emoji != c?.after?.emoji && c?.isCreated == false ? ["改了图标"] : []))
            return RecordedChange(id: id, subject: .list, targetId: e.targetId, title: c?.after?.name ?? "", marks: marks, diff: diff)
        case .section:
            let c = diff.sections.first { ($0.after ?? $0.before)?.id == e.targetId }
            let marks = ChangeDescriber.containerMarks(
                created: c?.isCreated == true, deleted: c?.before?.deletedAt == nil && c?.after?.deletedAt != nil,
                renamed: c.flatMap { c in c.before.map { ($0.name, c.after?.name ?? $0.name) } }, noun: "分组",
                extra: c?.isCreated == true ? ["在 \(listName(c?.after?.listId ?? inboxListId, listsById))"] : [])
            return RecordedChange(id: id, subject: .section, targetId: e.targetId, title: c?.after?.name ?? "", marks: marks, diff: diff)
        case .filter:
            let c = diff.filters.first { ($0.after ?? $0.before)?.id == e.targetId }
            var marks = ChangeDescriber.containerMarks(
                created: c?.isCreated == true, deleted: c?.before?.deletedAt == nil && c?.after?.deletedAt != nil,
                renamed: c.flatMap { c in c.before.map { ($0.name, c.after?.name ?? $0.name) } }, noun: "过滤器")
            if let c, !c.isCreated, c.before?.rule != c.after?.rule { marks.append("改了条件") }
            return RecordedChange(id: id, subject: .filter, targetId: e.targetId, title: c?.after?.name ?? "", marks: marks, diff: diff)
        case .habit:
            let h = diff.habit(e.targetId)
            let name = h?.after?.name ?? efficiencyData.habits.first { $0.id == e.targetId }?.name ?? ""
            let habit = h?.after ?? efficiencyData.habits.first { $0.id == e.targetId }
            let marks = ChangeDescriber.habitMarks(h, checkins: diff.checkins, habit: habit, today: today)
            return RecordedChange(id: id, subject: .habit, targetId: e.targetId, title: name, marks: marks, diff: diff)
        case .countdown:
            let c = diff.countdown(e.targetId)
            return RecordedChange(id: id, subject: .countdown, targetId: e.targetId, title: c?.after?.title ?? "",
                                  marks: ChangeDescriber.countdownMarks(c, today: today), diff: diff)
        }
    }

    // MARK: Looking things up

    var listsById: [String: TaskList] { Dictionary(data.lists.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a }) }

    /// A task by ref (or id); the trash included.
    func task(_ v: JSONValue?) throws -> TodoTask {
        guard let s = v?.stringValue?.trimmed, !s.isEmpty else { throw ToolError("缺少任务\(refWord)（task）") }
        let id = refs.id(s, .task) ?? s
        guard let t = data.tasks.first(where: { $0.id == id && $0.deletedAt == nil }) else {
            throw ToolError("没有\(refWord)为 \(s) 的任务，请先用 find_tasks 查")
        }
        _ = refs.ref(.task, t.id)
        return t
    }

    /// What the caller knows a ref as.
    private var refWord: String { external ? " ID " : "短号" }

    /// A list by ref, id or name (ignoring case, pinyin too). Ambiguous
    /// names come back as candidates.
    func listId(_ s: String) throws -> String {
        let text = s.trimmed
        if let id = refs.id(text, .list) { return id }
        if ["收集箱", "inbox", "收件箱"].contains(text.lowercased()) { return inboxListId }
        if data.lists.contains(where: { $0.id == text }) { return text }
        let found = match(text, data.lists, name: \.name)
        if found.count == 1 { return found[0].id }
        throw ToolError(
            found.isEmpty ? "没有叫“\(text)”的清单" : "清单“\(text)”有歧义，请问用户是哪一个",
            candidates: (found.isEmpty ? data.lists : found).prefix(10).map { l in
                .fields([("ref", .string(refs.ref(.list, l.id))), ("name", .string(l.name))])
            }
        )
    }

    private func sectionId(_ s: String, in listId: String) throws -> String {
        try section(s, in: listId).id
    }

    /// A section by ref, id or name, in `list` (ref, id or name) when given.
    private func section(_ s: String, in list: String?) throws -> ListSection {
        let text = s.trimmed
        var pool = data.sections
        if let list, !list.trimmed.isEmpty {
            let id = try listId(list)
            pool = pool.filter { $0.listId == id }
        }
        if let id = refs.id(text, .section) ?? pool.first(where: { $0.id == text })?.id,
           let found = pool.first(where: { $0.id == id }) {
            return found
        }
        let found = match(text, pool, name: \.name)
        if found.count == 1 { return found[0] }
        throw ToolError(
            found.isEmpty ? "没有叫“\(text)”的分组" : "分组“\(text)”有歧义，请问用户是哪一个",
            candidates: (found.isEmpty ? pool : found).prefix(10).map { sec in
                .fields([("ref", .string(refs.ref(.section, sec.id))), ("name", .string(sec.name)),
                         ("list", .string(listName(sec.listId, listsById)))])
            }
        )
    }

    private func filter(_ s: String) throws -> TaskFilter {
        let text = s.trimmed
        if let id = refs.id(text, .filter) ?? data.filters.first(where: { $0.id == text })?.id,
           let f = data.filters.first(where: { $0.id == id }) {
            return f
        }
        let found = match(text, data.filters, name: \.name)
        if found.count == 1 { return found[0] }
        throw ToolError(
            found.isEmpty ? "没有叫“\(text)”的过滤器" : "过滤器“\(text)”有歧义，请问用户是哪一个",
            candidates: (found.isEmpty ? data.filters : found).prefix(10).map { f in
                .fields([("ref", .string(refs.ref(.filter, f.id))), ("name", .string(f.name))])
            }
        )
    }

    /// Rows whose name is `text` ignoring case; else those search would find
    /// for it (pinyin too: `gz` for 工作).
    func match<R>(_ text: String, _ rows: [R], name: KeyPath<R, String>) -> [R] {
        let lower = text.lowercased()
        let exact = rows.filter { $0[keyPath: name].lowercased() == lower }
        if !exact.isEmpty { return exact }
        let names = Set(tagSuggestions(rows.map { $0[keyPath: name] }, typed: text))
        return rows.filter { names.contains($0[keyPath: name]) }
    }

    // MARK: Arguments

    func when(_ a: JSONValue) throws -> ResolvedWhen? {
        let input = WhenInput(
            when: a["when"]?.stringValue, repeat: a["repeat"]?.stringValue, date: a["date"]?.stringValue,
            time: a["time"]?.stringValue, endDate: a["end_date"]?.stringValue, endTime: a["end_time"]?.stringValue,
            durationMinutes: a["duration_minutes"]?.intValue, allDay: a["all_day"]?.boolValue ?? false
        )
        do {
            return try resolveWhen(input, now: now)
        } catch {
            throw ToolError(error.description)
        }
    }

    func reminders(_ v: JSONValue?, dated: Bool, dueTime: Int?) throws -> [Int] {
        let items = v?.arrayValue ?? (v.map { [$0] } ?? [])
        if items.isEmpty { return [] }
        guard dated else { throw ToolError("提醒要有日期：请同时给出 when 或 date") }
        return try items.map { item in
            if let n = item.intValue { return n }
            let s = item.stringValue ?? ""
            guard let m = parseReminderPhrase(s, dueTime: dueTime) else {
                throw ToolError("提醒“\(s)”没看懂，可以用：准时、提前30分钟、提前1天、前一天晚上8点、当天早上9点")
            }
            return m
        }
    }

    func priority(_ s: String) throws -> Priority {
        switch s.trimmed.lowercased() {
        case "high", "高", "3": .high
        case "medium", "中", "2": .medium
        case "low", "低", "1": .low
        case "none", "无", "0", "": .none
        default: throw ToolError("priority 只能是 high、medium、low、none，收到的是“\(s)”")
        }
    }

    /// A filter date value; a single day becomes a one-day range.
    func dateValue(_ s: String) throws -> String {
        let t = s.trimmed
        if DateChoice(rawValue: t) != nil { return t }
        if let d = Day(t) { return FilterDateRange(d, d).value }
        if let r = FilterDateRange(value: t) { return r.value }
        throw ToolError("日期范围不认识：“\(s)”。可以用 overdue、today、tomorrow、thisWeek、next7、nextWeek、thisMonth、none、YYYY-MM-DD 或 YYYY-MM-DD~YYYY-MM-DD")
    }

    /// Strings from an array (or a lone string).
    func strings(_ v: JSONValue?) -> [String] {
        if let s = v?.stringValue { return [s] }
        return (v?.arrayValue ?? []).compactMap { $0.stringValue ?? $0.intValue.map(String.init) }
    }

    func itemError(_ index: Int, _ e: ToolError, title: String?) -> JSONValue {
        var f: [(String, JSONValue)] = [("item", .int(index + 1))]
        if let title { f.append(("title", .string(title))) }
        f.append(("error", .string(e.message)))
        if !e.candidates.isEmpty { f.append(("candidates", .array(e.candidates))) }
        return .fields(f)
    }
}

func clock(_ minute: Int) -> String {
    let m = ((minute % minutesPerDay) + minutesPerDay) % minutesPerDay
    let h = m / 60, mm = m % 60
    return (h < 10 ? "0" : "") + "\(h):" + (mm < 10 ? "0" : "") + "\(mm)"
}

extension String {
    var trimmed: String { trimmingCharacters(in: .whitespacesAndNewlines) }
}
