// The assistant's read-only tools for reviews and plans: `get_stats`
// (TaskStats, plus focus time and habit rates when those modules are on),
// `get_schedule` (timed tasks and free time) and `plan_day` (the material
// for today's plan, the overdue tidy-up and “我有半小时”). The numbers are
// worked out here, on the device (`OpenTodoDomain/Insights/`); the model
// only gets the totals and a few rows, never every task. Plans don't write
// anything: the prompt has the model turn them into `suggest_changes`.

import Foundation
import OpenTodoData
import OpenTodoDomain

extension ToolExecutor {
    var timeZone: TimeZone { context?.timeZone ?? repo.timeZone }

    /// 2026-12-03 周四.
    func dayText(_ d: Day) -> String { "\(d.key) \(weekdayName(d))" }

    private func percent(_ x: Double?) -> JSONValue { x.map { .int(Int(($0 * 100).rounded())) } ?? .null }

    // MARK: get_stats

    func getStats(_ a: JSONValue) async throws -> ToolOutcome {
        let range: StatsRange
        let name: String
        if a["from"] != nil || a["to"] != nil {
            guard let f = a["from"]?.stringValue.flatMap({ Day($0.trimmed) }), let t = a["to"]?.stringValue.flatMap({ Day($0.trimmed) }) else {
                throw ToolError("自定义范围要同时给 from 和 to，写成 YYYY-MM-DD")
            }
            range = StatsRange(from: f, through: t)
            guard range.days <= 366 else { throw ToolError("范围最长一年") }
            name = range.description
        } else {
            let p = a["period"]?.stringValue ?? StatsPeriod.thisWeek.rawValue
            guard let period = StatsPeriod(rawValue: p) else {
                throw ToolError("period 不认识：\(p)。可以用 today、this_week、last_week、this_month、last_month、last_7_days、last_30_days")
            }
            range = period.range(today: today)
            name = period.label
        }
        let compare = min(max(a["compare"]?.intValue ?? 4, 0), 12)
        let groups = Set(strings(a["group_by"]).isEmpty ? ["day", "list"] : strings(a["group_by"]))
        let s = taskStats(data.tasks, range: range, now: now, timeZone: timeZone, options: StatsOptions(previousCount: compare))
        let tasksById = Dictionary(data.tasks.map { ($0.id, $0) }, uniquingKeysWith: { x, _ in x })

        var f: [(String, JSONValue)] = [
            ("range", .string("\(name)：\(range.from.key) 至 \(range.through.key)")),
        ]
        if range.through > today, range.from <= today {
            f.append(("note", .string("范围还没过完，数到今天（\(today.key)）为止")))
        }
        f.append(("completed", .int(s.completed)))
        if !s.previous.isEmpty {
            f.append(("previous", .array(s.previous.map { p in
                .fields([("range", .string("\(p.range.from.key) 至 \(p.range.through.key)")), ("completed", .int(p.completed)),
                         ("created", .int(p.created))])
            })))
            if let avg = s.previousAverage { f.append(("previous_average", .double((avg * 10).rounded() / 10))) }
        }
        f.append(("on_time", .fields([
            ("finished_with_date", .int(s.onTime.dated)), ("on_time", .int(s.onTime.onTime)), ("rate_percent", percent(s.onTime.rate)),
        ])))
        f.append(("created", .int(s.created)))
        f.append(("backlog", .string(s.net > 0 ? "新增比完成多 \(s.net) 个，积压在变多" : s.net < 0 ? "完成比新增多 \(-s.net) 个，积压在变少" : "新增和完成一样多")))
        f.append(("open_now", .int(s.openNow)))
        f.append(("overdue_by_list", .array(s.overdueByList.prefix(10).map { k in
            .fields([("list", .string(listName(k.key, listsById))), ("overdue", .int(k.count))])
        })))
        func staleRows(_ xs: [StaleTask], unit: String) -> JSONValue {
            .fields([("count", .int(xs.count)), ("top", .array(xs.prefix(5).compactMap { x in
                tasksById[x.taskId].map { t in
                    .fields([("ref", .string(refs.ref(.task, t.id))), ("title", .string(t.title)), (unit, .int(x.days))])
                }
            }))])
        }
        f.append(("overdue_over_7_days", staleRows(s.longOverdue, unit: "overdue_days")))
        f.append(("in_inbox_over_30_days", staleRows(s.oldInInbox, unit: "days_in_inbox")))
        if groups.contains("day") {
            f.append(("by_day", .array(s.byDay.filter { $0.day <= today || $0.count > 0 }.map { d in
                .fields([("date", .string(dayText(d.day))), ("completed", .int(d.count))])
            })))
        }
        if groups.contains("list") {
            f.append(("by_list", .array(s.byList.prefix(10).map { k in
                .fields([("list", .string(listName(k.key, listsById))), ("completed", .int(k.count))])
            })))
        }
        if groups.contains("tag") {
            f.append(("by_tag", .array(s.byTag.prefix(10).map { k in .fields([("tag", .string(k.key)), ("completed", .int(k.count))]) })))
            f.append(("untagged", .int(s.untagged)))
        }
        if groups.contains("hour") {
            f.append(("by_hour", .array(s.byHour.enumerated().filter { $0.element > 0 }.map { h in
                .fields([("hour", .int(h.offset)), ("completed", .int(h.element))])
            })))
        }
        if let peak = s.peakHour { f.append(("peak_hour", .int(peak))) }

        // The efficiency modules, when on.
        let focusOn = isModuleOn(.focus), habitsOn = isModuleOn(.habits)
        if focusOn || habitsOn { efficiencyData = try await repo.database.readEfficiencyData() }
        if focusOn {
            let now = focusSummary(efficiencyData.focusSessions, from: range.from, through: range.through, in: timeZone)
            let before = range.back(1)
            let then = focusSummary(efficiencyData.focusSessions, from: before.from, through: before.through, in: timeZone)
            f.append(("focus", .fields([
                ("minutes", .int(now.seconds / 60)), ("pomodoros", .int(now.pomodoros)), ("sessions", .int(now.sessions)),
                ("previous_minutes", .int(then.seconds / 60)),
            ])))
        }
        if habitsOn {
            let habits = efficiencyData.habits.filter { $0.archivedAt == nil }
            let c = habitsCompletion(habits, checkins: efficiencyData.checkins, range: range, today: today)
            f.append(("habits", .fields([
                ("done_days", .int(c.done)), ("due_days", .int(c.wanted)),
                ("rate_percent", percent(c.wanted == 0 ? nil : Double(c.done) / Double(c.wanted))),
                ("each", .array(habits.prefix(10).map { h in
                    let st = streak(h, checkins: efficiencyData.checkins, today: today)
                    let rate = habitCompletionRate(h, checkins: efficiencyData.checkins, from: range.from, through: range.through, today: today)
                    return .fields([("name", .string(h.name)), ("rate_percent", percent(rate)),
                                    ("streak", .string("\(st.current) \(st.unit == .weeks ? "周" : "天")"))])
                })),
            ])))
        }
        return ToolOutcome(content: JSONValue.fields(f).encoded(), label: "统计 · \(name)（完成 \(s.completed)）")
    }

    // MARK: get_schedule

    /// A day from today / tomorrow / YYYY-MM-DD / words (下周一).
    func dayArgument(_ v: JSONValue?, default fallback: Day) throws -> Day {
        guard let s = v?.stringValue?.trimmed, !s.isEmpty else { return fallback }
        switch s.lowercased() {
        case "today", "今天": return today
        case "tomorrow", "明天": return today + 1
        case "yesterday", "昨天": return today - 1
        default: break
        }
        if let d = Day(s) { return d }
        if let r = try when(.fields([("when", .string(s))])), let d = r.date { return d }
        throw ToolError("日期看不懂：“\(s)”，写成 YYYY-MM-DD")
    }

    private func workHours(_ a: JSONValue) throws -> WorkHours {
        var h = WorkHours.standard
        if let s = a["work_start"]?.stringValue {
            guard let m = parseClock(s) else { throw ToolError("work_start 要写成 HH:mm") }
            h.start = m
        }
        if let s = a["work_end"]?.stringValue {
            guard let m = parseClock(s) else { throw ToolError("work_end 要写成 HH:mm") }
            h.end = m == 0 ? minutesPerDay : m
        }
        guard h.start < h.end else { throw ToolError("工作时段的开始要早于结束") }
        return h
    }

    func getSchedule(_ a: JSONValue) throws -> ToolOutcome {
        let first = try dayArgument(a["date"], default: today)
        let days = min(max(a["days"]?.intValue ?? 1, 1), 7)
        let hours = try workHours(a)
        var out: [JSONValue] = []
        var totalTimed = 0
        for d in first..<(first + days) {
            let onDay = data.tasks.filter { t in
                t.deletedAt == nil && t.trashedAt == nil && t.status != .wontDo && t.dueDate == d
            }
            let timed = onDay.filter { $0.dueTime != nil }.sorted { ($0.dueTime ?? 0, $0.title) < ($1.dueTime ?? 0, $1.title) }
            let allDay = onDay.filter { $0.dueTime == nil && isOpen($0) }
            totalTimed += timed.count
            let free = freeSlots(data.tasks, on: d, now: now, hours: hours)
            var f: [(String, JSONValue)] = [("date", .string(dayText(d)))]
            f.append(("timed", .array(timed.map { t in
                let start = t.dueTime!
                let time = t.duration.map { clock(start) + "–" + clock(start + $0) } ?? clock(start)
                var r: [(String, JSONValue)] = [("ref", .string(refs.ref(.task, t.id))), ("title", .string(t.title)), ("time", .string(time))]
                if t.status == .done { r.append(("done", .bool(true))) }
                return .fields(r)
            })))
            f.append(("all_day_open", .int(allDay.count)))
            if !allDay.isEmpty {
                f.append(("all_day", .array(allDay.prefix(5).map { t in
                    .fields([("ref", .string(refs.ref(.task, t.id))), ("title", .string(t.title))])
                })))
            }
            f.append(("free", .array(free.map { .string(clock($0.start) + "–" + clock($0.end)) })))
            f.append(("free_minutes", .int(free.map(\.minutes).reduce(0, +))))
            out.append(.fields(f))
        }
        let content = JSONValue.fields([
            ("work_hours", .string(clock(hours.start) + "–" + (hours.end == minutesPerDay ? "24:00" : clock(hours.end)))), ("days", .array(out)),
        ]).encoded()
        let label = days == 1 ? "日程 · \(dateLabel(first, today: today))（\(totalTimed)）" : "日程 · \(dateLabel(first, today: today))起 \(days) 天"
        return ToolOutcome(content: content, label: label)
    }

    // MARK: plan_day

    /// The reason material of a candidate, in words: 过期 3 天、高优先级.
    func reasons(_ f: PlanFactors) -> [String] {
        var out: [String] = []
        if let d = f.overdueDays { out.append(d == 0 ? "今天的时间已经过了" : "过期 \(d) 天") }
        if let until = f.runningUntil {
            out.append("进行中，\(until == today ? "今天" : dateLabel(until, today: today))结束")
        } else {
            if f.dueToday { out.append(f.timeToday.map { "今天 \(timeLabel($0))" } ?? "今天到期") }
            if let d = f.dueInDays { out.append(d == 1 ? "明天到期" : "后天到期") }
        }
        switch f.priority {
        case .high: out.append("高优先级")
        case .medium: out.append("中优先级")
        case .low, .none: break
        }
        if f.pinned { out.append("置顶") }
        if let m = f.minutes { out.append("约 \(m) 分钟") }
        return out
    }

    func planDay(_ a: JSONValue) throws -> ToolOutcome {
        let limit = min(max(a["limit"]?.intValue ?? 10, 1), 20)
        let spread = min(max(a["spread_days"]?.intValue ?? 5, 1), 14)
        let tasksById = Dictionary(data.tasks.map { ($0.id, $0) }, uniquingKeysWith: { x, _ in x })
        let candidates = planCandidates(data.tasks, now: now)
        let pace = usualPace(data.tasks, today: today, timeZone: timeZone)
        let open = data.tasks.filter { isOpen($0) && $0.deletedAt == nil }
        let overdue = open.filter { isOverdue($0, now) }
        let dueToday = open.filter { t in
            guard let d = t.dueDate, !isOverdue(t, now) else { return false }
            return d <= today && spanLastDay(d, t.dueTime, t.duration) >= today
        }
        func row(_ c: PlanCandidate) -> JSONValue? {
            guard let t = tasksById[c.taskId] else { return nil }
            var f: [(String, JSONValue)] = [
                ("ref", .string(refs.ref(.task, t.id))), ("title", .string(t.title)), ("list", .string(listName(t.listId, listsById))),
                ("score", .int(c.score)), ("why", .array(reasons(c.factors).map(JSONValue.string))),
            ]
            if t.repeatRule != nil { f.append(("repeating", .bool(true))) }
            return .fields(f)
        }

        var f: [(String, JSONValue)] = [("today", .string(dayText(today) + " " + clock(now.minuteOfDay)))]
        f.append(("usual_pace", pace.map { .string("平时有完成的日子一天完成 \($0.label)（中位数 \($0.median)，最近 4 周 \($0.activeDays) 天）") }
            ?? .string("最近 4 周完成记录太少，说不出平时的量")))
        f.append(("due_today", .int(dueToday.count)))
        f.append(("overdue", .int(overdue.count)))
        f.append(("candidates", .array(candidates.prefix(limit).compactMap(row))))
        let free = freeSlots(data.tasks, on: today, now: now)
        f.append(("free_today", .array(free.map { .string(clock($0.start) + "–" + clock($0.end)) })))
        f.append(("free_minutes_today", .int(free.map(\.minutes).reduce(0, +))))

        let plan = spreadOverdue(data.tasks, now: now, days: spread)
        if !plan.isEmpty {
            f.append(("overdue_plan", .array(plan.prefix(30).compactMap { r in
                guard let t = tasksById[r.taskId] else { return nil }
                var x: [(String, JSONValue)] = [("ref", .string(refs.ref(.task, t.id))), ("title", .string(t.title)),
                                                ("overdue_days", .int(r.overdueDays))]
                if let d = r.date {
                    x.append(("suggest_date", .string(d.key)))
                } else if r.repeating {
                    x.append(("repeating", .bool(true)))
                    x.append(("suggest", .string("重复任务，改日期会挪动整个系列：建议跳过这一次（complete_tasks 的 skip）")))
                } else {
                    x.append(("stale", .bool(true)))
                    x.append(("suggest", .string("放了很久：建议清掉日期（clear_date）或删除（trash_tasks）")))
                }
                return .fields(x)
            })))
            if plan.count > 30 { f.append(("overdue_plan_more", .int(plan.count - 30))) }
        }
        if let minutes = a["minutes"]?.intValue {
            guard minutes > 0 else { throw ToolError("minutes 要大于 0") }
            let fits = pickForMinutes(candidates, tasks: data.tasks, minutes: minutes, now: now)
            f.append(("fits_\(minutes)_minutes", .array(fits.compactMap(row))))
            f.append(("fits_note", .string("没写时长的任务按 30 分钟算")))
        }
        // The card is the app's: an agent outside has none to show.
        if !external { f.append(("note", .string("这些是本机算好的素材，不是改动。要排今天或整理过期，用 plan_day 带 propose，应用会直接给出建议卡片，不要自己用 suggest_changes 另排。"))) }
        return ToolOutcome(content: JSONValue.fields(f).encoded(),
                           label: "计划 · 今天 \(dueToday.count) 件，过期 \(overdue.count) 件" + (pace.map { "，平时 \($0.label)" } ?? ""))
    }
}
