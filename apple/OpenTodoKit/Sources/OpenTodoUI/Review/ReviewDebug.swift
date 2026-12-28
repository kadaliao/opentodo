// Debug routes for 今日计划 and 回顾 (screenshots; scripted models, no
// network):
//
//     assistant:plan      今天 with the 今日计划 card
//     assistant:plan-detail  the same with a task's detail open
//     assistant:planned   帮我排一下 pressed: the plan's suggestion card
//                         (worked out on the device, as in the app)
//     review              回顾 over five weeks of finished tasks
//     review:ai           回顾 with 让 AI 看看 answered: three observations,
//                         three suggestions, the card
//     review:log          回顾 with the 工作记录 editor open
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
    /// late), two long overdue and one a month and more in 收集箱, and a
    /// few work logs. Once.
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
        for (id, back, content, task) in [
            ("hist-log-1", 0, "和设计对了两处改动，明天出新稿", nil),
            ("hist-log-2", 0, "数据部分写完，还差结论", "report"),
            ("hist-log-3", 1, "搭好大纲，找齐三个月的数据", "report"),
            ("hist-log-4", 2, "排查线上登录偶发超时：\n连接池太小，已调大，观察两天", nil),
            ("hist-log-5", 6, "和各组收了一轮素材", "report"),
        ] as [(String, Int, String, String?)] {
            try await repo.addWorkLog(day: now.day - back, content: content, taskId: task, id: id)
        }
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
    /// 让 AI 看看, scripted from `summary`'s numbers.
    static func reviewScript(_ summary: ReviewSummary) -> [ScriptedLLMClient.Step] {
        typealias C = ScriptedLLMClient
        let s = summary.stats
        // The shape the prompt asks for: at most three, one line each, problem then what to do.
        let advice = [
            "过期 7 天以上的 \(s.longOverdue.count) 件：定个日子，或清掉日期。",
            s.peakHour.map { "你多在 \($0) 点前后完成：重要的事排在那时。" } ?? "完成的大多没日期：重要的事定个时间。",
            s.oldInInbox.isEmpty ? "新增的先进收集箱：每周日清一次。" : "收集箱有 \(s.oldInInbox.count) 件放了 30 天以上：周日清一次。",
        ]
        let text = advice.enumerated().map { "\($0.offset + 1). \($0.element)" }.joined(separator: "\n")
        return [
            .events(C.call("find_tasks", #"{"date":["overdue"],"status":"open"}"#) + [.finished("tool_calls")]),
            .respond { request in
                let found = Dictionary(C.lastTasks(request).map { ($0.title, $0.ref) }, uniquingKeysWith: { a, _ in a })
                var items: [String] = []
                if let r = found["整理家里的旧衣服"] {
                    items.append(#"{"summary":"“整理家里的旧衣服”清掉日期","reason":"过期 12 天，不急","tool":"update_tasks","arguments":{"updates":[{"task":"\#(r)","clear_date":true}]}}"#)
                }
                if let r = found["申报个税专项扣除"] {
                    items.append(#"{"summary":"“申报个税专项扣除”排到明天上午10点","reason":"有截止日，定个时间","tool":"update_tasks","arguments":{"updates":[{"task":"\#(r)","when":"明天上午10点"}]}}"#)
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

    /// `assistant:plan` / `assistant:planned` / `assistant:plan-detail`:
    /// 今天 (with the history, so the card has a pace and 3 overdue); for
    /// `planned` 帮我排一下, for `plan-detail` the task `detail` open.
    func runPlanDebug(planned: Bool, detail: String? = nil) async {
        guard let app else { return }
        try? await DemoData.seedHistory(app.repo, now: app.now)
        await waitForHistory()
        // The plan itself is worked out on the device; what is said after
        // it gets “好的。”.
        let client = ScriptedLLMClient([], latency: ScriptedLLMClient.launchLatency)
        makeClient = { _, _ in client }
        isScripted = true
        app.switchTo(.tasks)
        app.select(.smart(.today))
        if let detail { app.revealTask(detail) }
        guard planned else { return }
        plan(.today, shown: PlanRequests.plan)
    }

    /// `review` / `review:ai` / `review:log`.
    func runReviewDebug(ai: Bool, log: Bool = false) async {
        guard let app else { return }
        try? await DemoData.seedHistory(app.repo, now: app.now)
        await waitForHistory()
        app.openReview()
        if log { app.present.workLog = WorkLogRequest() }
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
