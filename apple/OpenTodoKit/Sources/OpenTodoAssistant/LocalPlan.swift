// 帮我排一下 and 整理过期 as a suggestion card, worked out on the device by
// `planToday` / `tidyOverdue` (OpenTodoDomain/Insights/DayPlan.swift): no
// model decides what moves. Two ways in:
//
// - the 今日计划 card's buttons: `AssistantSession.offer(_:command:context:)`
//   shows the card as a turn of its own, without a request;
// - asked in words (“帮我排一下今天”): the model calls `plan_day` with
//   `propose`, and the same card comes back from the tool.
//
// Either way the history gets the card in words (short refs and all), so
// what is said next (“照无眠留到明天”) is understood.

import Foundation
import OpenTodoDomain

/// Which plan.
public enum LocalPlanKind: String, Sendable, Hashable {
    /// 帮我排一下今天.
    case today
    /// 整理过期.
    case overdue
}

/// A plan as the card shows it and as the model is told it.
struct LocalPlanCard: Sendable {
    var title: String
    var drafts: [SuggestionDraft]
    /// The answer under the card: one or two sentences.
    var summary: String
    /// The card in words, for the model.
    var detail: String
    /// The step chip.
    var label: String
}

extension ToolExecutor {
    /// `kind`'s plan over `data` (read it fresh first) as of `now`.
    func localPlan(_ kind: LocalPlanKind) -> LocalPlanCard {
        let tasksById = Dictionary(data.tasks.map { ($0.id, $0) }, uniquingKeysWith: { x, _ in x })
        let pace = usualPace(data.tasks, today: today, timeZone: timeZone)
        let plan = kind == .today ? planToday(data.tasks, now: now, pace: pace) : tidyOverdue(data.tasks, now: now)
        func title(_ id: String) -> String { tasksById[id]?.title ?? "任务" }

        var drafts: [SuggestionDraft] = []
        var lines: [String] = []
        for (i, step) in plan.steps.enumerated() {
            let name = title(step.taskId)
            let (summary, call) = draft(step, i)
            let reason = reason(step, plan: plan, kind: kind)
            drafts.append(SuggestionDraft(summary: "“\(name)”\(summary)", reason: reason, call: call))
            lines.append("- \(refs.ref(.task, step.taskId)) \(name)：\(summary)（\(reason)）")
        }

        let summary = kind == .today ? todaySummary(plan, title: title) : tidySummary(plan)
        let cardTitle = kind == .today ? "今天的安排" : "整理过期"
        var detail = "（应用在本机按规则\(kind == .today ? "排好了今天" : "整理了过期的任务")，"
        if drafts.isEmpty {
            detail += "没有要改的。）"
        } else {
            detail += "显示成建议卡片“\(cardTitle)”，用户勾选采纳后才执行：\n" + lines.joined(separator: "\n") + "\n）"
        }
        if kind == .today, !plan.today.isEmpty {
            detail += "\n采纳后今天的任务：" + plan.today.map { "\(refs.ref(.task, $0)) \(title($0))" }.joined(separator: "、")
        }
        detail += "\n" + summary
        let label = kind == .today
            ? "计划 · 今天 \(plan.today.count) 件" + (drafts.isEmpty ? "，不用调整" : "，\(drafts.count) 条建议")
            : "整理 · " + (drafts.isEmpty ? "没有过期的" : "\(drafts.count) 条建议")
        return LocalPlanCard(title: cardTitle, drafts: drafts, summary: summary, detail: detail, label: label)
    }

    /// What the card says it does (after the title) and the write it holds.
    private func draft(_ step: PlanStep, _ i: Int) -> (String, LLMToolCall) {
        let id = "plan-\(i)"
        switch step.action {
        case .toToday(let allDay):
            var u: [(String, JSONValue)] = [("task", .string(step.taskId)), ("date", .string(today.key))]
            if allDay { u.append(("all_day", .bool(true))) }
            return ("挪到今天", LLMToolCall(id: id, name: ToolName.updateTasks.rawValue,
                                         arguments: JSONValue.fields([("updates", .array([.fields(u)]))]).encoded()))
        case .moveTo(let day):
            let u: JSONValue = .fields([("task", .string(step.taskId)), ("date", .string(day.key))])
            return ("挪到\(dateLabel(day, today: today))", LLMToolCall(id: id, name: ToolName.updateTasks.rawValue,
                                                                       arguments: JSONValue.fields([("updates", .array([u]))]).encoded()))
        case .clearDate:
            let u: JSONValue = .fields([("task", .string(step.taskId)), ("clear_date", .bool(true))])
            return ("去掉日期", LLMToolCall(id: id, name: ToolName.updateTasks.rawValue,
                                        arguments: JSONValue.fields([("updates", .array([u]))]).encoded()))
        case .skip:
            return ("跳过这一次", LLMToolCall(id: id, name: ToolName.completeTasks.rawValue,
                                         arguments: JSONValue.fields([("tasks", .array([.string(step.taskId)])), ("action", .string("skip"))]).encoded()))
        }
    }

    private func reason(_ step: PlanStep, plan: DayPlan, kind: LocalPlanKind) -> String {
        let why = reasons(step.factors).joined(separator: "、")
        let overdue = step.factors.overdueDays.map { "过期 \($0) 天" } ?? why
        switch step.action {
        case .toToday:
            return kind == .today ? why + "，今天还排得下" : overdue + "，今天事少"
        case .moveTo(let day):
            let target = dateLabel(day, today: today)
            if kind == .overdue { return overdue + "，\(target)事少" }
            let full = "今天已经排满 \(plan.capacity) 件"
            let load = step.dayLoad.map { $0 == 0 ? "，\(target)还没有安排" : "，\(target)只有 \($0) 件" } ?? ""
            return step.factors.overdueDays != nil ? "\(overdue)，\(full)\(load)" : "\(full)，这件排在后面\(load)"
        case .clearDate:
            return "\(overdue)了，先去掉日期，想做时再排"
        case .skip:
            return "重复任务过期了，这次跳过，下一次照常"
        }
    }

    private func todaySummary(_ plan: DayPlan, title: (String) -> String) -> String {
        let n = plan.today.count
        var text: String
        if plan.steps.isEmpty {
            text = "今天 \(n) 件" + (plan.pace.map { "，在你平时一天的量（\($0.label)）以内" } ?? "") + "，不用调整。"
        } else {
            text = "今天排 \(n) 件" + (plan.pulledIn > 0 ? "，其中 \(plan.pulledIn) 件从过期里拉进来" : "")
            var rest: [String] = []
            if plan.movedLater > 0 { rest.append("\(plan.movedLater) 件挪到以后") }
            if plan.cleared > 0 { rest.append("\(plan.cleared) 件过期一个月以上，建议去掉日期") }
            if plan.skipped > 0 { rest.append("\(plan.skipped) 件重复任务跳过这次") }
            if !rest.isEmpty { text += "；" + rest.joined(separator: "，") }
            text += "。" + (plan.pace.map { "按你平时一天完成 \($0.label)来排。" }
                ?? "最近完成记录太少，先按一天 \(defaultDayCapacity) 件排。")
        }
        if let first = plan.running.first, let t = data.tasks.first(where: { $0.id == first }), let due = t.dueDate {
            let end = spanLastDay(due, t.dueTime, t.duration)
            text += "“\(t.title)”" + (plan.running.count > 1 ? "等 \(plan.running.count) 件" : "")
                + "还在进行中（到\(dateLabel(end, today: today))），没动。"
        }
        if !plan.steps.isEmpty { text += "勾掉不想要的再采纳，要改哪件直接跟我说。" }
        return text
    }

    private func tidySummary(_ plan: DayPlan) -> String {
        guard !plan.steps.isEmpty else { return "没有过期的任务。" }
        var parts: [String] = []
        let moved = plan.pulledIn + plan.movedLater
        if moved > 0 { parts.append("\(moved) 件按以后几天的空闲摊开") }
        if plan.cleared > 0 { parts.append("\(plan.cleared) 件放了一个月以上，建议去掉日期") }
        if plan.skipped > 0 { parts.append("\(plan.skipped) 件是重复任务，跳过这次") }
        return "过期 \(plan.steps.count) 件：" + parts.joined(separator: "，") + "。勾掉不想要的再采纳。"
    }

    /// `plan_day` with `propose`: the card, or nothing to change.
    func proposePlan(_ kind: LocalPlanKind) -> ToolPlan {
        let card = localPlan(kind)
        guard !card.drafts.isEmpty else {
            return .done(ToolOutcome(content: JSONValue.fields([("no_changes", .bool(true)), ("summary", .string(card.summary))]).encoded(),
                                     label: card.label))
        }
        return .suggest(title: card.title, items: card.drafts,
                        note: "应用已经在本机排好并显示成建议卡片，不要再用 suggest_changes 另排。回答照这段说：" + card.summary)
    }
}
