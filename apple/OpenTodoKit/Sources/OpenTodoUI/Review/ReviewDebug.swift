// Debug routes for 今日计划 and 回顾 (screenshots; scripted models, no
// network):
//
//     assistant:plan      今天 with the 今日计划 card
//     assistant:planned   帮我排一下 answered: the plan's suggestion card
//     review              回顾 over five weeks of finished tasks
//     review:ai           回顾 with 让 AI 看看 answered: three observations,
//                         three suggestions, the card
//
// The demo data alone has a few days of finishing and two overdue tasks;
// these routes add a history (`DemoData.seedHistory`) so the pace, the
// charts and 一直拖着的 have something to show. The scripts' words are made
// from the same numbers the screen shows.

import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

extension DemoData {
    /// Five weeks of finished tasks (a few a day, at varied hours, some
    /// late), two long overdue and one a month and more in 收集箱. Once.
    static func seedHistory(_ repo: TaskRepo, now: LocalDateTime) async throws {
        if try await repo.getTask("hist-0") != nil { return }
        let tz = repo.timeZone
        let titles: [(String, String)] = [
            ("回复供应商的报价", "work"), ("整理周会纪要", "work"), ("更新项目排期", "work"), ("改需求文档", "work"),
            ("面试一位前端候选人", "work"), ("核对发票", "work"), ("买菜", "life"), ("交水电费", "life"),
            ("洗车", "life"), ("给妈妈打电话", "life"), ("跑步 5 公里", "fitness"), ("拉伸 20 分钟", "fitness"),
            ("读两章书", "reading"), ("买猫粮", "shopping"), ("退掉不合适的鞋", "shopping"),
            ("买洗衣液", "shopping"), ("买抽纸", "shopping"), ("买水果", "shopping"), ("买酸奶", "shopping"),
            ("买苹果和香蕉", "shopping"), ("买洗发水", "shopping"), ("买一箱牛奶", "shopping"),
        ]
        let hours = [9, 10, 11, 14, 15, 16, 17, 20, 21, 10, 15, 16]
        func ms(_ t: LocalDateTime) -> Int { Int(t.date(in: tz).timeIntervalSince1970 * 1000) }
        var n = 0
        for back in 1...35 {
            let day = now.day - back
            let count = (back * 7 + 3) % 5 + (day.weekday >= 6 ? 0 : 2)
            for i in 0..<count {
                let (title, list) = titles[(back * 3 + i) % titles.count]
                let id = "hist-\(n)"
                n += 1
                // Some were due a day before they got done.
                let due: Day? = i % 3 == 0 ? (n % 4 == 0 ? day - 1 : day) : nil
                try await repo.addTask(id: id, title: title, listId: list, dueDate: due)
                let done = LocalDateTime(day, minute: hours[(back + i * 5) % hours.count] * 60 + (i * 13) % 60)
                let created = ms(LocalDateTime(day - (i % 4), minute: 9 * 60))
                let completed = ms(done)
                try await repo.updateTask(id) {
                    $0.createdAt = created
                    $0.status = .done
                    $0.completedAt = completed
                }
            }
        }
        try await repo.addTask(id: "hist-closet", title: "整理家里的旧衣服", listId: "life", dueDate: now.day - 12)
        try await repo.addTask(id: "hist-tax", title: "申报个税专项扣除", listId: "work", dueDate: now.day - 9)
        try await repo.addTask(id: "hist-passport", title: "预约换护照")
        let old = ms(LocalDateTime(now.day - 41, minute: 600))
        try await repo.updateTask("hist-passport") { $0.createdAt = old }
    }
}

extension ScriptedLLMClient {
    /// The tasks (ref, title) the last tool result with tasks listed.
    public static func lastTasks(_ request: LLMRequest) -> [(ref: String, title: String)] {
        for message in request.messages.reversed() {
            if case .tool(_, let content) = message, let tasks = JSONValue(parsing: content)?["tasks"]?.arrayValue {
                return tasks.compactMap { t in
                    guard let ref = t["ref"]?.stringValue, let title = t["title"]?.stringValue else { return nil }
                    return (ref, title)
                }
            }
        }
        return []
    }
}

extension AssistantModel {
    /// 帮我排一下, scripted: today's and the overdue tasks found, a plan for
    /// the ones the demo has, its answer counted from the plan.
    static let planScript: [ScriptedLLMClient.Step] = {
        typealias C = ScriptedLLMClient
        /// title → (when, reason, what the card says).
        let plan: [(title: String, when: String, reason: String, summary: String)] = [
            ("评审设计稿的第二版", "今天上午11点", "过期 2 天、高优先级，周会后先做", "“评审设计稿的第二版”排在今天 11:00"),
            ("报销十一月的差旅费", "今天下午4点30", "过期 1 天，半小时能弄完，放在总结后面", "“报销十一月的差旅费”排在今天 16:30"),
            ("申报个税专项扣除", "明天", "今天排满了，明天上午做", "“申报个税专项扣除”挪到明天"),
            ("整理家里的旧衣服", "周六", "放了 12 天，不急，挪到周末", "“整理家里的旧衣服”挪到周六"),
        ]
        return [
            .events(C.call("find_tasks", #"{"date":["today","overdue"],"status":"open"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let found = Dictionary(C.lastTasks(request).map { ($0.title, $0.ref) }, uniquingKeysWith: { a, _ in a })
                let items = plan.compactMap { p -> String? in
                    guard let ref = found[p.title] else { return nil }
                    return #"{"summary":"\#(p.summary)","reason":"\#(p.reason)","tool":"update_tasks","arguments":{"updates":[{"task":"\#(ref)","when":"\#(p.when)"}]}}"#
                }
                return C.call("suggest_changes", #"{"title":"今天的安排","items":[\#(items.joined(separator: ","))]}"#)
                    + [.finished("tool_calls")]
            },
            .respond { request in
                let found = Set(C.lastTasks(request).map(\.title))
                let today = plan.filter { found.contains($0.title) && $0.when.hasPrefix("今天") }.count
                let later = plan.filter { found.contains($0.title) && !$0.when.hasPrefix("今天") }.count
                return [.text("今天除了到期的，再插进 \(today) 件过期的，排在空档里；另外 \(later) 件挪到以后。勾掉不想要的再采纳。"),
                        .finished("stop")]
            },
        ]
    }()

    /// 让 AI 看看, scripted from `summary`'s numbers.
    static func reviewScript(_ summary: ReviewSummary) -> [ScriptedLLMClient.Step] {
        typealias C = ScriptedLLMClient
        let s = summary.stats
        var observations = ["\(summary.period.label)完成 \(s.completed) 件" + (summary.completedNote.map { "，\($0)" } ?? "") + "。"]
        if let rate = summary.onTimePercent {
            observations.append(summary.stats.onTime.onTime == summary.stats.onTime.dated
                ? "有日期的 \(summary.stats.onTime.dated) 件全部按时完成，日期定得比较实在。"
                : "按时完成率 \(rate)（\(summary.onTimeNote)），晚了的多是本来就过期的。")
        } else {
            observations.append("这段时间完成的大多没有日期，看不出按不按时。")
        }
        observations.append((s.peakHour.map { "完成最多在 \($0) 点前后；" } ?? "")
            + "过期 7 天以上的有 \(s.longOverdue.count) 件，收集箱里放了 30 天以上的有 \(s.oldInInbox.count) 件。")
        let advice = [
            "过期最久的几件先定个日子，或者干脆清掉日期（下面的卡片可以直接采纳）。",
            s.peakHour.map { "重要的事排在 \($0) 点前后做，那是你最能完成事情的时候。" } ?? "给重要的事排一个固定的时间段。",
            "每周日花 10 分钟清一次收集箱，放久了的要么定清单，要么删掉。",
        ]
        let text = "三条观察：\n" + observations.enumerated().map { "\($0.offset + 1). \($0.element)" }.joined(separator: "\n")
            + "\n\n三条建议：\n" + advice.enumerated().map { "\($0.offset + 1). \($0.element)" }.joined(separator: "\n")
        return [
            .events(C.call("find_tasks", #"{"date":["overdue"],"status":"open"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let found = Dictionary(C.lastTasks(request).map { ($0.title, $0.ref) }, uniquingKeysWith: { a, _ in a })
                var items: [String] = []
                if let r = found["整理家里的旧衣服"] {
                    items.append(#"{"summary":"“整理家里的旧衣服”清掉日期","reason":"过期 12 天了，不是非做不可","tool":"update_tasks","arguments":{"updates":[{"task":"\#(r)","clear_date":true}]}}"#)
                }
                if let r = found["申报个税专项扣除"] {
                    items.append(#"{"summary":"“申报个税专项扣除”排到明天上午10点","reason":"有截止日，给它一个确定的时间","tool":"update_tasks","arguments":{"updates":[{"task":"\#(r)","when":"明天上午10点"}]}}"#)
                }
                if let r = found["评审设计稿的第二版"] {
                    items.append(#"{"summary":"“评审设计稿的第二版”设成今天","reason":"高优先级，已经过期 2 天","tool":"update_tasks","arguments":{"updates":[{"task":"\#(r)","when":"今天"}]}}"#)
                }
                return C.call("suggest_changes", #"{"title":"可以先这样改","items":[\#(items.joined(separator: ","))]}"#)
                    + [.finished("tool_calls")]
            },
            .events([.text(text), .finished("stop")]),
        ]
    }

    /// `assistant:plan` / `assistant:planned`: 今天 (with the history, so
    /// the card has a pace and 3 overdue), and for `planned` 帮我排一下.
    func runPlanDebug(planned: Bool) async {
        guard let app else { return }
        try? await DemoData.seedHistory(app.repo, now: app.now)
        await waitForHistory()
        let client = ScriptedLLMClient(Self.planScript)
        makeClient = { _, _ in client }
        isScripted = true
        app.switchTo(.tasks)
        app.select(.smart(.today))
        guard planned else { return }
        ask(PlanRequests.plan.sent, shown: PlanRequests.plan.shown)
    }

    /// `review` / `review:ai`.
    func runReviewDebug(ai: Bool) async {
        guard let app else { return }
        try? await DemoData.seedHistory(app.repo, now: app.now)
        await waitForHistory()
        app.openReview()
        guard ai else { return }
        app.efficiency.start(app)
        let eff = app.efficiency
        let summary = ReviewSummary(
            period: .thisWeek, tasks: app.data.tasks, lists: app.listsById, now: app.now, timeZone: app.timeZone,
            focusSessions: app.isOn(.focus) ? eff.sessions : nil, habits: app.isOn(.habits) ? eff.habits : nil,
            checkins: eff.checkins)
        let client = ScriptedLLMClient(Self.reviewScript(summary))
        makeClient = { _, _ in client }
        ask(summary.aiRequest, shown: summary.aiShown)
    }

    /// `quickadd:guess`: 收集箱 with 买牛奶 typed, once the history is in
    /// and the index built.
    func runQuickAddGuessDebug() async {
        guard let app else { return }
        try? await DemoData.seedHistory(app.repo, now: app.now)
        await waitForHistory()
        app.switchTo(.tasks)
        app.select(.smart(.inbox))
        // The index is rebuilt a moment after the last change: wait for the
        // one with the history in it.
        app.wantListGuess()
        app.rebuildListGuess(after: .zero)
        let before = app.listGuessVersion
        for _ in 0..<200 where app.listGuessVersion == before { try? await Task.sleep(for: .milliseconds(20)) }
        app.taskList.prefill = "买牛奶"
        // A phone has the field in the add sheet.
        if app.width == .compact { app.present.quickAdd = true }
    }

    private func waitForHistory() async {
        for _ in 0..<200 {
            if app?.data.tasks.contains(where: { $0.id == "hist-passport" }) == true { return }
            try? await Task.sleep(for: .milliseconds(20))
        }
    }
}
