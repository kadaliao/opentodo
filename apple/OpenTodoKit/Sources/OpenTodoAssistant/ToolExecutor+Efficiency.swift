// The assistant's tools for the efficiency module and settings:
// `list_habits_countdowns`, `habit_checkin`, `manage_habits_countdowns`
// (writes that go on the card and undo, through `EfficiencyRepo`'s recorded
// writes), `focus` (through `UIBridge`: the timer lives in the UI; not
// undoable, the turn's `focusStarted` lets the card offer 停止) and
// `change_settings` (through `UIBridge`: modules and task defaults only;
// always confirmed, not undoable).
//
// A tool for a module that's off answers “这个模块没开，问用户要不要打开”;
// the model asks, and turns it on with `change_settings` (confirmed). A
// module turned on or off here counts at once (`moduleOverrides`), before
// the next context says so.

import Foundation
import OpenTodoData
import OpenTodoDomain

extension ToolExecutor {
    // MARK: Modules

    /// Whether `module` is on: as changed this conversation, else as the
    /// context says, else as stored.
    func isModuleOn(_ module: FeatureModule) -> Bool {
        if let v = moduleOverrides[module] { return v }
        if let context { return context.modules.contains(module) }
        return ((try? AppSettings.load(repo.database)) ?? AppSettings()).isOn(module)
    }

    func requireModule(_ module: FeatureModule) throws {
        guard isModuleOn(module) else { throw moduleOff(ContextBuilder.moduleName(module), habits: module == .habits) }
    }

    func moduleOff(_ name: String, habits: Bool = true) -> ToolError {
        if external { return ToolError("这个模块没开（\(name)），要用的话请用户在 OpenTodo 的设置里打开") }
        return ToolError("这个模块没开，问用户要不要打开（\(name)；用户同意后用 change_settings 打开，会先让用户确认）。"
                  + "如果用户说的其实是任务（“吃药打卡”而有“吃药”这个任务），就是完成任务，用 complete_tasks，不用问"
                  + (habits ? "；“每天早上8点提醒我喝水”这种带时间、要提醒的事是重复任务，用 create_tasks 建，也不用问" : ""))
    }

    // MARK: Finding habits and countdowns

    /// A habit by ref (h1), id or name; archived ones too.
    func habit(_ s: String) throws -> Habit {
        let text = s.trimmed
        guard !text.isEmpty else { throw ToolError("缺少习惯（短号或名字）") }
        let pool = efficiencyData.habits
        let id = refs.id(text, .habit) ?? text
        if let h = pool.first(where: { $0.id == id }) { _ = refs.ref(.habit, h.id); return h }
        let found = match(text, pool, name: \.name)
        let live = found.filter { $0.archivedAt == nil }
        if found.count == 1 || live.count == 1 {
            let h = found.count == 1 ? found[0] : live[0]
            _ = refs.ref(.habit, h.id)
            return h
        }
        throw ToolError(
            found.isEmpty ? "没有叫“\(text)”的习惯" : "习惯“\(text)”有歧义，请问用户是哪一个",
            candidates: (found.isEmpty ? pool : found).prefix(10).map { h in
                .fields([("ref", .string(refs.ref(.habit, h.id))), ("name", .string(h.name))])
            }
        )
    }

    func countdown(_ s: String) throws -> Countdown {
        let text = s.trimmed
        guard !text.isEmpty else { throw ToolError("缺少倒数日（短号或标题）") }
        let pool = efficiencyData.countdowns
        let id = refs.id(text, .countdown) ?? text
        if let c = pool.first(where: { $0.id == id }) { _ = refs.ref(.countdown, c.id); return c }
        let found = match(text, pool, name: \.title)
        if found.count == 1 { _ = refs.ref(.countdown, found[0].id); return found[0] }
        throw ToolError(
            found.isEmpty ? "没有叫“\(text)”的倒数日" : "倒数日“\(text)”有歧义，请问用户是哪一个",
            candidates: (found.isEmpty ? pool : found).prefix(10).map { c in
                .fields([("ref", .string(refs.ref(.countdown, c.id))), ("title", .string(c.title))])
            }
        )
    }

    // MARK: list_habits_countdowns

    func listHabitsCountdowns(_ a: JSONValue) async throws -> ToolOutcome {
        let kind = a["kind"]?.stringValue ?? "all"
        guard ["habits", "countdowns", "all"].contains(kind) else { throw ToolError("kind 要是 habits、countdowns 或 all") }
        let wantHabits = kind != "countdowns", wantCountdowns = kind != "habits"
        let habitsOn = isModuleOn(.habits), countdownsOn = isModuleOn(.countdowns)
        if kind == "habits" { try requireModule(.habits) }
        if kind == "countdowns" { try requireModule(.countdowns) }
        if kind == "all" && !habitsOn && !countdownsOn {
            throw moduleOff("习惯和倒数日都没开")
        }
        efficiencyData = try await repo.database.readEfficiencyData()
        var f: [(String, JSONValue)] = [("today", .string(dayText(today)))]
        var counts: [String] = []
        if wantHabits && habitsOn {
            let archived = a["include_archived"]?.boolValue ?? false
            let habits = efficiencyData.habits.filter { archived || $0.archivedAt == nil }
            let byKey = Dictionary(efficiencyData.checkins.map { ($0.id, $0) }, uniquingKeysWith: { x, _ in x })
            f.append(("habits", .array(habits.map { h in
                let c = byKey[HabitCheckin.id(habitId: h.id, day: today)]
                let st = streak(h, checkins: efficiencyData.checkins, today: today)
                var r: [(String, JSONValue)] = [("ref", .string(refs.ref(.habit, h.id))), ("name", .string(h.name)),
                                                ("frequency", .string(describeHabitFrequency(h.frequency)))]
                if h.goalKind == .count { r.append(("goal", .string("每天 \(ChangeDescriber.number(h.goal)) \(h.unit)"))) }
                let state: String = switch dayState(h, on: today, checkin: c, today: today) {
                case .beforeStart: "还没开始"
                case .notDue: "今天不用打"
                case .done: "已打卡"
                case .partial: "进行中 \(ChangeDescriber.number(c?.value ?? 0))/\(ChangeDescriber.number(h.goal)) \(h.unit)"
                case .abandoned: "今天放弃了"
                default: "未打卡"
                }
                r.append(("today", .string(state)))
                r.append(("streak", .string("\(st.current) \(st.unit == .weeks ? "周" : "天")")))
                if h.archivedAt != nil { r.append(("archived", .bool(true))) }
                return .fields(r)
            })))
            counts.append("习惯 \(habits.count)")
        } else if wantHabits {
            f.append(("habits", .string("习惯模块没开")))
        }
        if wantCountdowns && countdownsOn {
            f.append(("countdowns", .array(efficiencyData.countdowns.map { c in
                var r: [(String, JSONValue)] = [("ref", .string(refs.ref(.countdown, c.id))), ("title", .string(c.title)),
                                                ("type", .string(c.kind.name)), ("date", .string(c.date.key + (c.lunar ? "（按农历）" : "")))]
                if let s = countdownStatus(c, today: today) {
                    r.append(("status", .string(s.days == 0 ? "就是今天" : s.past ? "已经 \(s.days) 天" : "还有 \(s.days) 天（\(s.target.key)）")))
                }
                return .fields(r)
            })))
            counts.append("倒数日 \(efficiencyData.countdowns.count)")
        } else if wantCountdowns {
            f.append(("countdowns", .string("倒数日模块没开")))
        }
        return ToolOutcome(content: JSONValue.fields(f).encoded(), label: "习惯和倒数日 · " + counts.joined(separator: "，"))
    }

    // MARK: habit_checkin

    func habitCheckin(_ a: JSONValue) async throws -> ToolPlan {
        let names = strings(a["habits"])
        guard !names.isEmpty else { throw ToolError("habits 是空的") }
        efficiencyData = try await repo.database.readEfficiencyData()
        // “吃药打卡” with a task 吃药 and no such habit: finishing the task.
        let tasks = names.compactMap { n -> TodoTask? in
            guard (try? habit(n)) == nil || !isModuleOn(.habits) else { return nil }
            let open = data.tasks.filter { isOpen($0) && $0.deletedAt == nil }
            return match(n.trimmed, open, name: \.title).first
        }
        if tasks.count == names.count {
            throw ToolError("没有这个习惯，但有同名的任务：用户说的“打卡”是完成任务，用 complete_tasks",
                            candidates: tasks.map { t in .fields([("ref", .string(refs.ref(.task, t.id))), ("title", .string(t.title))]) })
        }
        try requireModule(.habits)
        let action = a["action"]?.stringValue ?? "done"
        guard action == "done" || action == "undo" else { throw ToolError("action 要是 done 或 undo") }
        let day = try dayArgument(a["date"], default: today)
        guard day <= today else { throw ToolError("不能给以后的日子打卡") }
        let amount = a["amount"]?.doubleValue, value = a["value"]?.doubleValue
        if let v = value, v < 0 { throw ToolError("value 不能小于 0") }
        var out: [WriteItem] = [], errors: [JSONValue] = []
        for (i, name) in names.enumerated() {
            do {
                let h = try habit(name)
                guard h.archivedAt == nil else { throw ToolError("“\(h.name)”已经归档，要先取消归档") }
                let when = dateLabel(day, today: today)
                let item: WriteItem
                if action == "undo" {
                    guard efficiencyData.checkins.contains(where: { $0.habitId == h.id && $0.day == day }) else {
                        throw ToolError("“\(h.name)”\(when)没有打卡，不用取消")
                    }
                    item = WriteItem(index: i, title: h.name, summary: "取消\(when)的打卡", targetId: h.id, op: .undoCheckin(habit: h.id, day: day))
                } else if let value, h.goalKind == .count {
                    item = WriteItem(index: i, title: h.name, summary: "\(when)记为 \(ChangeDescriber.number(value)) \(h.unit)", targetId: h.id,
                                     op: .setCheckin(habit: h.id, day: day, value: value))
                } else {
                    let existing = efficiencyData.checkins.first { $0.habitId == h.id && $0.day == day }
                    if h.goalKind == .once, existing?.status == .done { throw ToolError("“\(h.name)”\(when)已经打过卡了") }
                    let step = h.goalKind == .count ? (amount ?? h.step) : nil
                    item = WriteItem(index: i, title: h.name,
                                     summary: step.map { "\(when)加 \(ChangeDescriber.number($0)) \(h.unit)" } ?? "\(when)打卡",
                                     targetId: h.id, op: .checkIn(habit: h.id, day: day, amount: step))
                }
                out.append(item)
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: name))
            }
        }
        let label = (action == "undo" ? "取消打卡" : "打卡") + " · " + (out.count == 1 ? out[0].title : "\(out.count) 个习惯")
        return .write(WriteBatch(tool: .habitCheckin, label: label, items: out, errors: errors,
                                 needsConfirmation: policy.needsConfirmation(.habitCheckin, existingTasks: 0)))
    }

    // MARK: manage_habits_countdowns

    func manageHabitsCountdowns(_ a: JSONValue) async throws -> ToolPlan {
        let ops = a["ops"]?.arrayValue ?? []
        guard !ops.isEmpty else { throw ToolError("ops 是空的") }
        efficiencyData = try await repo.database.readEfficiencyData()
        var out: [WriteItem] = [], errors: [JSONValue] = []
        var deletes = false
        for (i, op) in ops.enumerated() {
            do {
                let action = op["action"]?.stringValue ?? ""
                let kind = op["kind"]?.stringValue ?? ""
                guard kind == "habit" || kind == "countdown" else { throw ToolError("kind 要是 habit 或 countdown") }
                if action == "create" && kind == "habit" && !isModuleOn(.habits) {
                    throw ToolError("习惯模块没开。用户没明确说要建“习惯”的话（“每天早上8点提醒我喝水”），这是一个重复任务：用 create_tasks 建（when + repeat），不用问；"
                                    + "用户明确要习惯时，再用 ask_user 问要不要打开习惯模块")
                }
                try requireModule(kind == "habit" ? .habits : .countdowns)
                let target = op["target"]?.stringValue ?? ""
                let item: WriteItem
                switch (action, kind) {
                case ("create", "habit"):
                    var d = HabitDraft(name: try newName(op))
                    if let same = efficiencyData.habits.first(where: { $0.name == d.name }) {
                        throw ToolError("已经有叫“\(d.name)”的习惯（\(refs.ref(.habit, same.id))\(same.archivedAt != nil ? "，归档了" : "")），不要重复建；要打卡用 habit_checkin")
                    }
                    let edit = try habitEdit(op)
                    d.emoji = edit.emoji ?? nil
                    d.goalKind = edit.goalKind ?? .once
                    d.goal = edit.goal ?? 1
                    d.step = edit.step ?? 1
                    d.unit = edit.unit ?? ""
                    d.frequency = edit.frequency ?? .daily
                    d.section = edit.section ?? .anytime
                    d.reminders = edit.reminders ?? []
                    item = WriteItem(index: i, title: d.name, summary: "新建习惯（\(describeHabitFrequency(d.frequency))）", op: .addHabit(d))
                case ("update", "habit"), ("archive", "habit"), ("unarchive", "habit"):
                    let h = try habit(target)
                    var edit = try habitEdit(op)
                    if let n = op["name"]?.stringValue?.trimmed, !n.isEmpty { edit.name = n }
                    if action != "update" { edit.archived = action == "archive" }
                    guard !edit.isEmpty else { throw ToolError("没有要改的") }
                    let summary = action == "archive" ? "归档" : action == "unarchive" ? "取消归档" : "修改习惯"
                    item = WriteItem(index: i, title: h.name, summary: summary, targetId: h.id, op: .editHabit(h.id, edit))
                case ("delete", "habit"):
                    let h = try habit(target)
                    let n = efficiencyData.checkins.filter { $0.habitId == h.id }.count
                    item = WriteItem(index: i, title: h.name, summary: "删除习惯" + (n > 0 ? "（连同 \(n) 次打卡记录）" : ""), targetId: h.id,
                                     op: .deleteHabit(h.id))
                    deletes = true
                case ("create", "countdown"):
                    let title = try newName(op)
                    let edit = try countdownEdit(op)
                    guard let date = edit.date else { throw ToolError("倒数日要有日期：给 date（YYYY-MM-DD）或 when") }
                    let kind = edit.kind ?? .countdown
                    var d = CountdownDraft(title: title, kind: kind, date: date)
                    d.lunar = edit.lunar ?? false
                    d.repeats = edit.repeats ?? (kind == .countdown ? .none : .yearly)
                    d.emoji = edit.emoji ?? nil
                    d.showInToday = edit.showInToday ?? false
                    d.pinned = edit.pinned ?? false
                    item = WriteItem(index: i, title: title, summary: "新建\(kind.name) \(date.key)", op: .addCountdown(d))
                case ("update", "countdown"):
                    let c = try countdown(target)
                    var edit = try countdownEdit(op)
                    if let n = op["name"]?.stringValue?.trimmed, !n.isEmpty { edit.title = n }
                    guard !edit.isEmpty else { throw ToolError("没有要改的") }
                    item = WriteItem(index: i, title: c.title, summary: "修改倒数日", targetId: c.id, op: .editCountdown(c.id, edit))
                case ("delete", "countdown"):
                    let c = try countdown(target)
                    item = WriteItem(index: i, title: c.title, summary: "删除倒数日", targetId: c.id, op: .deleteCountdown(c.id))
                    deletes = true
                case ("archive", _), ("unarchive", _):
                    throw ToolError("倒数日没有归档，要删除就用 delete")
                default:
                    throw ToolError("action 要是 create、update、archive、unarchive、delete")
                }
                out.append(item)
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: op["target"]?.stringValue ?? op["name"]?.stringValue))
            }
        }
        let label = out.count == 1 ? "\(out[0].summary) · \(out[0].title)" : "习惯和倒数日 · \(out.count) 项"
        return .write(WriteBatch(tool: .manageHabitsCountdowns, label: label, items: out, errors: errors,
                                 needsConfirmation: policy.needsConfirmation(.manageHabitsCountdowns, existingTasks: 0, deletes: deletes)))
    }

    private func newName(_ op: JSONValue) throws -> String {
        guard let n = op["name"]?.stringValue?.trimmed, !n.isEmpty else { throw ToolError("新建要有 name") }
        return n
    }

    /// The habit fields an op gives (the name aside).
    private func habitEdit(_ op: JSONValue) throws -> HabitEdit {
        var e = HabitEdit()
        if let v = op["emoji"]?.stringValue { e.emoji = .some(v.trimmed.isEmpty ? nil : v.trimmed) }
        if let v = op["frequency"]?.stringValue {
            guard let f = parseHabitFrequency(v) else {
                throw ToolError("frequency 看不懂：“\(v)”。可以用：每天、每周一三五、工作日、周末、每周3次")
            }
            e.frequency = f
        }
        if let g = op["goal"]?.doubleValue {
            guard g > 0 else { throw ToolError("goal 要大于 0") }
            e.goalKind = g == 1 && op["unit"] == nil ? .once : .count
            e.goal = g
        }
        if let s = op["step"]?.doubleValue {
            guard s > 0 else { throw ToolError("step 要大于 0") }
            e.step = s
        }
        if let u = op["unit"]?.stringValue {
            e.unit = u.trimmed
            if e.goalKind == nil, !u.trimmed.isEmpty { e.goalKind = .count }
        }
        if let s = op["section"]?.stringValue {
            let sections: [String: HabitSection] = ["morning": .morning, "afternoon": .afternoon, "evening": .evening, "anytime": .anytime]
            guard let v = sections[s] else { throw ToolError("section 要是 morning、afternoon、evening、anytime") }
            e.section = v
        }
        if op["reminder_times"] != nil {
            e.reminders = try strings(op["reminder_times"]).map { s in
                guard let m = parseClock(s) else { throw ToolError("提醒时间“\(s)”要写成 HH:mm") }
                return m
            }
        }
        return e
    }

    /// The countdown fields an op gives (the title aside).
    private func countdownEdit(_ op: JSONValue) throws -> CountdownEdit {
        var e = CountdownEdit()
        if let v = op["emoji"]?.stringValue { e.emoji = .some(v.trimmed.isEmpty ? nil : v.trimmed) }
        if let t = op["type"]?.stringValue {
            let kinds: [String: CountdownKind] = ["countdown": .countdown, "anniversary": .anniversary, "birthday": .birthday, "holiday": .holiday]
            guard let k = kinds[t] else { throw ToolError("type 要是 countdown、anniversary、birthday、holiday") }
            e.kind = k
        }
        if let s = op["date"]?.stringValue {
            guard let d = Day(s.trimmed) else { throw ToolError("date 要写成 YYYY-MM-DD") }
            e.date = d
        } else if let w = op["when"]?.stringValue, !w.trimmed.isEmpty {
            guard let r = try when(.fields([("when", .string(w))])), let d = r.date else {
                throw ToolError("when 看不懂：“\(w)”，请给 date（YYYY-MM-DD）")
            }
            e.date = d
            if w.contains("农历") || w.contains("阴历") { e.lunar = true }
        }
        if let r = op["repeat"]?.stringValue {
            let repeats: [String: CountdownRepeat] = ["none": .none, "yearly": .yearly, "monthly": .monthly]
            guard let v = repeats[r] else { throw ToolError("repeat 要是 none、yearly、monthly") }
            e.repeats = v
        }
        if let v = op["lunar"]?.boolValue { e.lunar = v }
        if let v = op["show_in_today"]?.boolValue { e.showInToday = v }
        if let v = op["pinned"]?.boolValue { e.pinned = v }
        return e
    }

    // MARK: focus

    func focus(_ a: JSONValue) async throws -> ToolOutcome {
        try requireModule(.focus)
        let action = a["action"]?.stringValue ?? ""
        guard action == "start" || action == "stop" else { throw ToolError("action 要是 start 或 stop") }
        guard let bridge else { throw ToolError("这里做不了：没有打开的应用界面（比如在 Siri 里），专注要在应用里开始") }
        if action == "stop" {
            if let problem = await bridge.stopFocus() { throw ToolError(problem) }
            focusStarted = nil
            return ToolOutcome(content: JSONValue.fields([("stopped", .bool(true))]).encoded(), label: "专注 · 停止")
        }
        var request = FocusRequest()
        if a["task"] != nil {
            let t = try task(a["task"])
            guard t.trashedAt == nil else { throw ToolError("“\(t.title)”在垃圾桶里") }
            request.taskId = t.id
            request.taskTitle = t.title
        }
        if let m = a["minutes"]?.intValue {
            guard (1...240).contains(m) else { throw ToolError("minutes 要在 1 到 240 之间") }
            request.minutes = m
        }
        request.stopwatch = a["mode"]?.stringValue == "stopwatch"
        if let problem = await bridge.startFocus(request) { throw ToolError(problem) }
        focusStarted = request
        var f: [(String, JSONValue)] = [("started", .string(request.stopwatch ? "正计时" : "番茄钟"))]
        if let m = request.minutes { f.append(("minutes", .int(m))) }
        if let title = request.taskTitle { f.append(("task", .string(title))) }
        f.append(("note", .string("专注不能撤销；用户要停就再调 focus stop")))
        let what = request.taskTitle.map { " · \($0)" } ?? ""
        return ToolOutcome(content: JSONValue.fields(f).encoded(),
                           label: "专注 · 开始" + (request.stopwatch ? "正计时" : request.minutes.map { " \($0) 分钟" } ?? "") + what)
    }

    // MARK: change_settings

    func changeSettings(_ a: JSONValue) throws -> ToolPlan {
        var out: [WriteItem] = [], errors: [JSONValue] = []
        var i = 0
        for m in a["modules"]?.arrayValue ?? [] {
            defer { i += 1 }
            guard let module = m["module"]?.stringValue.flatMap(FeatureModule.init(rawValue:)) else {
                errors.append(itemError(i, ToolError("module 要是 matrix、focus、habits、countdowns"), title: m["module"]?.stringValue))
                continue
            }
            guard let on = m["on"]?.boolValue else {
                errors.append(itemError(i, ToolError("缺少 on（true 打开，false 关闭）"), title: module.rawValue))
                continue
            }
            let name = ContextBuilder.moduleName(module)
            if isModuleOn(module) == on {
                errors.append(itemError(i, ToolError("\(name)已经是\(on ? "打开" : "关闭")的"), title: name))
                continue
            }
            out.append(WriteItem(index: i, title: name, summary: on ? "打开\(name)" : "关闭\(name)（数据保留，只是不显示）",
                                 op: .setModule(module, on)))
        }
        if a["timed_reminders"] != nil || a["all_day_reminders"] != nil || a["span_minutes"] != nil {
            do {
                let old = ((try? AppSettings.load(repo.database)) ?? AppSettings()).defaults
                var new = old
                var parts: [String] = []
                if a["timed_reminders"] != nil {
                    new.timedReminders = try reminders(a["timed_reminders"], dated: true, dueTime: 9 * 60).sorted()
                    parts.append("有时间的任务提醒：\(remindersSummary(new.timedReminders, allDay: false))")
                }
                if a["all_day_reminders"] != nil {
                    new.allDayReminders = try reminders(a["all_day_reminders"], dated: true, dueTime: nil).sorted()
                    parts.append("全天任务提醒：\(remindersSummary(new.allDayReminders, allDay: true))")
                }
                if let m = a["span_minutes"]?.intValue {
                    guard (5...24 * 60).contains(m) else { throw ToolError("span_minutes 要在 5 到 1440 之间") }
                    new.spanMinutes = m
                    parts.append("时间段默认 \(m) 分钟")
                }
                if new == old { throw ToolError("新任务的默认设置已经是这样了") }
                out.append(WriteItem(index: i, title: "新任务的默认设置", summary: parts.joined(separator: "；"), op: .setDefaults(new)))
            } catch let e as ToolError {
                errors.append(itemError(i, e, title: "新任务的默认设置"))
            }
        }
        if out.isEmpty && errors.isEmpty {
            throw ToolError("没有要改的。只能改：modules（打开或关闭四象限、专注、习惯、倒数日），timed_reminders、all_day_reminders、span_minutes")
        }
        let label = "设置 · " + (out.count == 1 ? out[0].summary : "\(out.count) 项")
        // Always confirmed (Policy), even when the batch is only errors.
        return .write(WriteBatch(tool: .changeSettings, label: label, items: out, errors: errors,
                                 needsConfirmation: policy.needsConfirmation(.changeSettings, existingTasks: 0)))
    }

    // MARK: Running

    func executeEfficiency(_ op: WriteOp) async throws -> Executed {
        switch op {
        case .checkIn(let habit, let day, let amount):
            let (c, diff) = try await efficiency.checkInRecorded(habit, on: day, amount: amount)
            guard c != nil else { throw ToolError("这个习惯已经不在了") }
            return Executed(subject: .habit, targetId: habit, diff: diff)
        case .setCheckin(let habit, let day, let value):
            let (c, diff) = try await efficiency.setCheckinValueRecorded(habit, on: day, value: value)
            guard c != nil else { throw ToolError("这个习惯已经不在了") }
            return Executed(subject: .habit, targetId: habit, diff: diff)
        case .undoCheckin(let habit, let day):
            return Executed(subject: .habit, targetId: habit, diff: try await efficiency.undoCheckinRecorded(habit, on: day))
        case .addHabit(let d):
            let (id, diff) = try await efficiency.addHabitRecorded(
                name: d.name, emoji: d.emoji, goalKind: d.goalKind, goal: d.goal, step: d.step, unit: d.unit, frequency: d.frequency,
                reminders: d.reminders, startDate: today, section: d.section)
            return Executed(subject: .habit, targetId: id, diff: diff)
        case .editHabit(let id, let edit):
            return Executed(subject: .habit, targetId: id, diff: try await efficiency.updateHabitRecorded(id, edit))
        case .deleteHabit(let id):
            return Executed(subject: .habit, targetId: id, diff: try await efficiency.deleteHabitRecorded(id))
        case .addCountdown(let d):
            let (id, diff) = try await efficiency.addCountdownRecorded(
                title: d.title, kind: d.kind, date: d.date, lunar: d.lunar, repeats: d.repeats, emoji: d.emoji, showInToday: d.showInToday,
                pinned: d.pinned)
            return Executed(subject: .countdown, targetId: id, diff: diff)
        case .editCountdown(let id, let edit):
            return Executed(subject: .countdown, targetId: id, diff: try await efficiency.updateCountdownRecorded(id, edit))
        case .deleteCountdown(let id):
            return Executed(subject: .countdown, targetId: id, diff: try await efficiency.deleteCountdownRecorded(id))
        case .setModule(let module, let on):
            guard let bridge else { throw ToolError("这里做不了：没有打开的应用界面，要在应用的设置里改") }
            if let problem = await bridge.setModule(module, on: on) { throw ToolError(problem) }
            moduleOverrides[module] = on
            return Executed(subject: nil, targetId: module.rawValue, diff: RowDiff())
        case .setDefaults(let defaults):
            guard let bridge else { throw ToolError("这里做不了：没有打开的应用界面，要在应用的设置里改") }
            if let problem = await bridge.setTaskDefaults(defaults) { throw ToolError(problem) }
            return Executed(subject: nil, targetId: "defaults", diff: RowDiff())
        default:
            throw ToolError("内部错误：不是效率模块的写入")
        }
    }
}
