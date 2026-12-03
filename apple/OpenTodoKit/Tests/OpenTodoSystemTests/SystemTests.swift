import Foundation
import Testing
@testable import OpenTodoSystem

/// Thursday 26 November 2026, 14:20.
private let now = LocalDateTime(2026, 11, 26, 14, 20)
private let today = now.day

private func task(_ id: String, _ title: String = "", due: Day? = nil, time: Int? = nil, duration: Int? = nil,
                  priority: Priority = .none, list: String = inboxListId, done: Bool = false,
                  trashed: Bool = false, rule: String? = nil) -> TodoTask {
    TodoTask(id: id, listId: list, title: title.isEmpty ? id : title, priority: priority, dueDate: due,
             dueTime: time, duration: duration, status: done ? .done : .open, repeatRule: rule,
             trashedAt: trashed ? 1 : nil)
}

// MARK: - Links

@Suite struct AppLinks {
    @Test(arguments: [AppLink.task("01J9-abc"), .list("work"), .today, .quickAdd, .habits, .countdowns, .focus, .review,
                      .view(.today), .view(.tomorrow), .view(.next7), .view(.inbox), .view(.completed), .view(.trash),
                      .tag("工作"), .tag("a b/c?#"), .filter("important-week"),
                      .calendar(nil, nil), .calendar(Day(2026, 12, 3), nil), .calendar(nil, .week),
                      .calendar(Day(2026, 1, 9), .multiWeek)]
              + CalendarMode.allCases.map { AppLink.calendar(Day(2026, 12, 3), $0) })
    func roundTrip(_ link: AppLink) {
        #expect(AppLink(link.url(scheme: "opentodo")) == link)
        #expect(AppLink(link.url(scheme: "opentodo-dev")) == link)
    }

    @Test func readsTheDocumentedForms() {
        #expect(AppLink(URL(string: "opentodo://task/t1")!) == .task("t1"))
        #expect(AppLink(URL(string: "OpenTodo://TASK/t1")!) == .task("t1"))
        #expect(AppLink(URL(string: "opentodo-dev://list/work")!) == .list("work"))
        #expect(AppLink(URL(string: "opentodo://quickadd")!) == .quickAdd)
        #expect(AppLink(URL(string: "opentodo-dev://review")!) == .review)
        #expect(AppLink.review.url(scheme: "opentodo").absoluteString == "opentodo://review")
        #expect(AppLink(URL(string: "opentodo://today/")!) == .today)
        #expect(AppLink(URL(string: "opentodo://view/next7")!) == .view(.next7))
        #expect(AppLink(URL(string: "opentodo://tag/%E5%B7%A5%E4%BD%9C")!) == .tag("工作"))
        #expect(AppLink(URL(string: "opentodo://filter/f1")!) == .filter("f1"))
        #expect(AppLink(URL(string: "opentodo://calendar")!) == .calendar(nil, nil))
        #expect(AppLink(URL(string: "opentodo://calendar/2026-12-03?mode=week")!) == .calendar(Day(2026, 12, 3), .week))
        #expect(AppLink(URL(string: "opentodo://calendar/2026-12-03")!) == .calendar(Day(2026, 12, 3), nil))
        #expect(AppLink(URL(string: "opentodo://calendar?mode=agenda")!) == .calendar(nil, .agenda))
        #expect(AppLink(URL(string: "opentodo://calendar/2026-12-03?mode=threeDay")!) == .calendar(Day(2026, 12, 3), .threeDays))
    }

    @Test func calendarLinksAsWritten() {
        #expect(AppLink.calendar(Day(2026, 12, 3), .month).url(scheme: "opentodo").absoluteString
                == "opentodo://calendar/2026-12-03?mode=month")
        #expect(AppLink.calendar(nil, nil).url(scheme: "opentodo").absoluteString == "opentodo://calendar")
        #expect(AppLink.view(.next7).url(scheme: "opentodo").absoluteString == "opentodo://view/next7")
        #expect(AppLink.tag("工作").url(scheme: "opentodo").absoluteString == "opentodo://tag/%E5%B7%A5%E4%BD%9C")
    }

    /// The control-centre control and the widget's mic (`listen=1`), and
    /// Siri's “在应用里接着说” (`text=`).
    @Test(arguments: [AppLink.assistant(), .assistant(listen: true), .assistant(text: "把工作清单挪到下周五"),
                      .assistant(text: "a&b=c+d #工作 ?/100%"), .assistant(listen: true, text: "x")])
    func assistantRoundTrip(_ link: AppLink) {
        #expect(AppLink(link.url(scheme: "opentodo")) == link)
        #expect(AppLink(link.url(scheme: "opentodo-dev")) == link)
    }

    @Test func assistantLinksAsWritten() {
        #expect(AppLink.assistant(listen: true).url(scheme: "opentodo").absoluteString == "opentodo://assistant?listen=1")
        #expect(AppLink.assistant().url(scheme: "opentodo").absoluteString == "opentodo://assistant")
        #expect(AppLink.assistant(text: "").url(scheme: "opentodo").absoluteString == "opentodo://assistant")
        #expect(AppLink.assistant(text: "a&b").url(scheme: "opentodo").absoluteString == "opentodo://assistant?text=a%26b")
        #expect(AppLink(URL(string: "opentodo://assistant?listen=1")!) == .assistant(listen: true))
        #expect(AppLink(URL(string: "opentodo-dev://assistant?listen=true")!) == .assistant(listen: true))
        #expect(AppLink(URL(string: "opentodo://assistant?listen=0")!) == .assistant())
        #expect(AppLink(URL(string: "opentodo://assistant/")!) == .assistant())
        #expect(AppLink(URL(string: "opentodo://assistant?text=%E5%BC%80%E4%BC%9A")!) == .assistant(text: "开会"))
        #expect(AppLink(URL(string: "opentodo://assistant/x")!) == nil)
    }

    @Test func idsAreEscaped() {
        let link = AppLink.task("a b/c#d")
        let url = link.url(scheme: "opentodo")
        #expect(url.absoluteString == "opentodo://task/a%20b%2Fc%23d")
        #expect(AppLink(url) == link)
    }

    @Test(arguments: ["https://task/t1", "opentodo://task", "opentodo://task/", "opentodo://task/a/b",
                      "opentodo://nowhere", "opentodo://today/x", "opentodo:task/t1",
                      "opentodo://view", "opentodo://view/someday", "opentodo://view/today/x", "opentodo://tag",
                      "opentodo://filter/", "opentodo://calendar/2026-13-01", "opentodo://calendar/tomorrow",
                      "opentodo://calendar/2026-12-03?mode=fortnight", "opentodo://calendar/2026-12-03/x"])
    func rejects(_ text: String) {
        #expect(AppLink(URL(string: text)!) == nil)
    }

    @Test func schemeFromTheBundle() {
        #expect(AppLink.scheme(Bundle(for: BundleToken.self)) == "opentodo") // no OTURLScheme: the release one
    }
}

private final class BundleToken {}

// MARK: - The today widget

@Suite struct TodayWidgetContent {
    let lists = [TaskList(id: "work", name: "工作")]

    @Test func inTheTodayViewsOrderOnlyOpenOnes() {
        let tasks = [
            task("later", due: today, time: 18 * 60, list: "work"),
            task("allday", due: today),
            task("old", due: today - 2, priority: .high),
            task("morning", due: today, time: 9 * 60),
            task("done", due: today, done: true),
            task("trashed", due: today, trashed: true),
            task("tomorrow", due: today + 1),
            task("undated"),
        ]
        let w = todayWidget(tasks, lists: lists, now: now, limit: 10)
        // The 今天 view's order: earlier days, then today's all-day ones, then by time.
        #expect(w.tasks.map(\.id) == ["old", "allday", "morning", "later"])
        #expect(w.total == 4)
        #expect(w.overdue == 2) // 2 days ago, and 9:00 has passed
        #expect(Set(w.tasks.map(\.id)) == ["old", "morning", "allday", "later"])
        let byId = Dictionary(uniqueKeysWithValues: w.tasks.map { ($0.id, $0) })
        #expect(byId["old"]?.timeText == "11月24日")
        #expect(byId["old"]?.priority == .high)
        #expect(byId["morning"]?.timeText == "上午9:00")
        #expect(byId["morning"]?.overdue == true)
        #expect(byId["allday"]?.timeText == nil)
        #expect(byId["later"]?.listName == "工作")
        #expect(byId["allday"]?.listName == "收集箱")
    }

    @Test func limitAndMore() {
        let tasks = (0..<8).map { task("t\($0)", due: today, time: 15 * 60 + $0) }
        let w = todayWidget(tasks, lists: [], now: now, limit: 3)
        #expect(w.tasks.map(\.id) == ["t0", "t1", "t2"])
        #expect(w.total == 8)
        #expect(w.more == 5)
        #expect(todayWidget([], lists: [], now: now, limit: 3) == TodayWidget(today: today))
    }

    @Test func spansThatHaveStarted() {
        // Started yesterday evening, still going: today's, by its time.
        let s = task("span", due: today - 1, time: 22 * 60, duration: 24 * 60)
        let w = todayWidget([s], lists: [], now: now, limit: 5)
        #expect(w.tasks.map(\.id) == ["span"])
        #expect(w.tasks[0].overdue == false)
        #expect(w.tasks[0].timeText == "下午10:00-10:00")
        #expect(widgetTimeText(task("x", due: today, time: 600, duration: 90), now: now) == "上午10:00-11:30")
        #expect(widgetTimeText(task("y", due: today - 1, time: 600), now: now) == "昨天")
    }

    @Test func repeatsMarked() {
        let w = todayWidget([task("r", due: today, rule: "FREQ=DAILY")], lists: [], now: now, limit: 5)
        #expect(w.tasks[0].repeats)
    }
}

@Suite struct WidgetRefresh {
    @Test func atTheNextDueMomentsAndMidnight() {
        let tasks = [
            task("past", due: today, time: 9 * 60),            // already due
            task("soon", due: today, time: 15 * 60),
            task("span", due: today, time: 16 * 60, duration: 90), // due when it ends
            task("same", due: today, time: 15 * 60),            // the same moment once
            task("tomorrow", due: today + 1, time: 8 * 60),
            task("later", due: today + 3, time: 8 * 60),       // beyond the timeline
            task("done", due: today, time: 20 * 60, done: true),
            task("allday", due: today),
        ]
        #expect(widgetRefreshTimes(tasks, now: now) == [
            LocalDateTime(today, minute: 15 * 60),
            LocalDateTime(today, minute: 17 * 60 + 30),
            LocalDateTime(today + 1),
            LocalDateTime(today + 1, minute: 8 * 60),
        ])
        #expect(widgetRefreshTimes([], now: now) == [LocalDateTime(today + 1)])
        #expect(widgetRefreshTimes(tasks, now: now, limit: 2).count == 2)
    }
}

// MARK: - Habits, countdowns, focus

@Suite struct OtherWidgets {
    @Test func habitsOfToday() {
        let water = Habit(id: "water", name: "喝水", goalKind: .count, goal: 8, unit: "杯", startDate: today - 10)
        let read = Habit(id: "read", name: "读书", startDate: today - 10)
        let archived = Habit(id: "old", name: "旧的", startDate: today - 10, archivedAt: 1)
        let checkins = [
            HabitCheckin(habitId: "water", day: today, value: 3, status: .partial),
            HabitCheckin(habitId: "read", day: today, value: 1, status: .done),
            HabitCheckin(habitId: "read", day: today - 1, value: 1, status: .done),
        ]
        let w = habitsWidget([water, read, archived], checkins: checkins, today: today)
        #expect(Set(w.habits.map(\.id)) == ["water", "read"])
        let byId = Dictionary(uniqueKeysWithValues: w.habits.map { ($0.id, $0) })
        #expect(byId["read"]?.done == true)
        #expect(byId["read"]?.progress == 1)
        #expect(byId["read"]?.amountText == nil)
        #expect(byId["water"]?.done == false)
        #expect(byId["water"]?.amountText == "3/8杯")
        #expect(abs((byId["water"]?.progress ?? 0) - 0.375) < 0.001)
        #expect((w.done, w.due) == (1, 2))
    }

    @Test func countdownPickedOrFirst() {
        let trip = Countdown(id: "trip", title: "旅行", kind: .countdown, date: today + 10)
        let exam = Countdown(id: "exam", title: "考试", kind: .countdown, date: today + 3)
        let wed = Countdown(id: "wed", title: "结婚纪念日", kind: .anniversary, date: Day(2020, 5, 20))
        let first = widgetCountdown([trip, exam, wed], picked: nil, today: today)
        #expect(first?.id == "exam")
        #expect(first?.days == 3)
        #expect(first?.lead == "还有")
        #expect(first?.dateText == "2026年11月29日 周日")
        let picked = widgetCountdown([trip, exam, wed], picked: "wed", today: today)
        #expect(picked?.past == true)
        #expect(picked?.lead == "已经")
        #expect(picked?.days == Day(2020, 5, 20).days(to: today))
        #expect(widgetCountdown([trip], picked: "gone", today: today)?.id == "trip")
        #expect(widgetCountdown([], picked: nil, today: today) == nil)
    }

    @Test func focusText() {
        #expect(focusDurationText(seconds: 0) == "0分钟")
        #expect(focusDurationText(seconds: 25 * 60 + 59) == "25分钟")
        #expect(focusDurationText(seconds: 3600) == "1小时")
        #expect(focusDurationText(seconds: 85 * 60) == "1小时25分钟")
        #expect(focusDurationText(seconds: -5) == "0分钟")
    }
}

// MARK: - Sharing

@Suite struct Sharing {
    @Test func aPageWithItsTitle() {
        let d = shareDraft(SharedItem(url: URL(string: "https://example.com/post/1")!, pageTitle: "  一篇文章 "))
        #expect(d == ShareDraft(title: "一篇文章", content: "https://example.com/post/1"))
    }

    @Test func aLinkWithoutATitle() {
        let d = shareDraft(SharedItem(url: URL(string: "https://www.example.com/post/1")!))
        #expect(d == ShareDraft(title: "example.com/post/1", content: "https://www.example.com/post/1"))
        #expect(shareDraft(SharedItem(url: URL(string: "https://example.com/")!)).title == "example.com")
    }

    @Test func plainText() {
        #expect(shareDraft(SharedItem(text: "买牛奶")) == ShareDraft(title: "买牛奶"))
        #expect(shareDraft(SharedItem(text: "周会纪要\n\n1. 上线\n2. 招聘")) == ShareDraft(title: "周会纪要", content: "1. 上线\n2. 招聘"))
    }

    @Test func textWithALinkInIt() {
        // As apps share "title + link" in one string.
        let d = shareDraft(SharedItem(text: "这个值得一看 https://example.com/a?b=1"))
        #expect(d == ShareDraft(title: "这个值得一看", content: "https://example.com/a?b=1"))
        // Only a link: the address is the title.
        #expect(shareDraft(SharedItem(text: "https://example.com/x")) == ShareDraft(title: "example.com/x", content: "https://example.com/x"))
    }

    @Test func textAndTheSameLink() {
        let d = shareDraft(SharedItem(text: "读一下 https://example.com/a", url: URL(string: "https://example.com/a")!, pageTitle: "文章"))
        #expect(d == ShareDraft(title: "文章", content: "https://example.com/a\n\n读一下"))
    }

    @Test func aLongFirstLine() {
        let long = String(repeating: "字", count: 250)
        let d = shareDraft(SharedItem(text: long))
        #expect(d.title.count == shareTitleLimit)
        #expect(d.content.count == 50)
    }

    @Test func nothing() {
        #expect(shareDraft(SharedItem(text: "   ")) == ShareDraft(title: ""))
    }
}

// MARK: - Writing from outside

@Suite struct Writing {
    @Test func anExtensionDoesNotMakeTheDatabaseBeforeTheApp() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("ot-writer-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        let url = dir.appendingPathComponent("opentodo.sqlite")
        #expect(throws: SharedWriterError.appNotOpenedYet) { try SharedWriter.open(at: url) }
        #expect(!FileManager.default.fileExists(atPath: url.path))
        _ = try AppDatabase.open(at: url) // the app's first launch
        let writer = try SharedWriter.open(at: url)
        _ = try await writer.add(title: "买牛奶")
    }

    @Test func completeAndAdd() async throws {
        let db = try AppDatabase.inMemory()
        let writer = SharedWriter(db)
        let id = try await writer.add(title: "买牛奶", content: "https://example.com", listId: "nowhere", date: today, time: 600)
        var t = try #require(try await writer.repo.getTask(id))
        #expect(t.listId == inboxListId) // an unknown list: the inbox
        #expect(t.content == "https://example.com")
        #expect((t.dueDate, t.dueTime, t.reminders) == (today, 600, [0])) // the default 准时
        try await writer.complete(id)
        t = try #require(try await writer.repo.getTask(id))
        #expect(t.status == .done)
        try await writer.complete("gone") // nothing happens
        let undated = try await writer.add(title: "读书")
        #expect(try await writer.repo.getTask(undated)?.reminders == [])
    }

    @Test func signalName() {
        #expect(ChangeSignal.name(appGroup: "group.com.liaoxingyi.opentodo") == "group.com.liaoxingyi.opentodo.changed")
        #expect(ChangeSignal.name(appGroup: nil) == "com.liaoxingyi.opentodo.changed")
    }
}

// MARK: - Hot key

@Suite struct HotKeys {
    @Test func theDefault() {
        let k = HotKey.quickAddDefault
        #expect(k.display == "⌃⇧A")
        #expect(k.carbonModifiers == 0x1000 | 0x200)
        #expect(k.isValid)
    }

    @Test func displayOrder() {
        let k = HotKey(keyCode: 49, modifiers: [.command, .shift, .option, .control], keyName: "Space")
        #expect(k.display == "⌃⌥⇧⌘Space")
        #expect(k.carbonModifiers == 0x1B00)
    }

    @Test func storage() {
        let k = HotKey(keyCode: 3, modifiers: [.command, .option], keyName: "F")
        #expect(HotKey(storage: k.storage) == k)
        #expect(HotKey(storage: "0:4:A") == nil) // shift alone
        #expect(HotKey(storage: "x:1:A") == nil)
        #expect(HotKey(storage: "0:1:") == nil)
        #expect(HotKey(storage: "12:1:a:b")?.keyName == "a:b")
    }

    @Test func keyNames() {
        #expect(HotKey.keyName(keyCode: 0, characters: "a") == "A")
        #expect(HotKey.keyName(keyCode: 49, characters: " ") == "Space")
        #expect(HotKey.keyName(keyCode: 122, characters: nil) == "F1")
        #expect(HotKey.keyName(keyCode: 126, characters: nil) == "↑")
        #expect(HotKey.keyName(keyCode: 200, characters: "") == "#200")
    }

    @Test func prefs() {
        let d = UserDefaults(suiteName: "hotkey-test-\(UUID())")!
        #expect(IntegrationPrefs.hotKey(d) == .quickAddDefault)
        d.set("3:8:F", forKey: IntegrationPrefs.hotKeyKey)
        #expect(IntegrationPrefs.hotKey(d)?.display == "⌘F")
        d.set(false, forKey: IntegrationPrefs.hotKeyEnabledKey)
        #expect(IntegrationPrefs.hotKey(d) == nil)
    }

    @Test func theAssistantsDefault() {
        let k = HotKey.assistantDefault
        #expect(k.display == "⌃⇧Space")
        #expect(k.keyCode == 49 && k.isValid)
        #expect(!k.sameKeys(as: .quickAddDefault))
        #expect(HotKey(storage: k.storage) == k)
    }

    @Test func assistantPrefsAreTheirOwn() {
        let d = UserDefaults(suiteName: "hotkey-test-\(UUID())")!
        #expect(IntegrationPrefs.assistantHotKey(d) == .assistantDefault)
        d.set("3:8:F", forKey: IntegrationPrefs.assistantHotKeyKey)
        #expect(IntegrationPrefs.assistantHotKey(d)?.display == "⌘F")
        #expect(IntegrationPrefs.hotKey(d) == .quickAddDefault) // the other one untouched
        d.set("garbage", forKey: IntegrationPrefs.assistantHotKeyKey)
        #expect(IntegrationPrefs.assistantHotKey(d) == .assistantDefault)
        d.set(false, forKey: IntegrationPrefs.assistantHotKeyEnabledKey)
        #expect(IntegrationPrefs.assistantHotKey(d) == nil)
        #expect(IntegrationPrefs.hotKey(d) == .quickAddDefault)
        d.set(false, forKey: IntegrationPrefs.hotKeyEnabledKey)
        d.set(true, forKey: IntegrationPrefs.assistantHotKeyEnabledKey)
        #expect(IntegrationPrefs.hotKey(d) == nil)
        #expect(IntegrationPrefs.assistantHotKey(d) == .assistantDefault) // still the unreadable text
    }

    @Test func eachRoleHasItsOwnId() {
        #expect(HotKeyRole.quickAdd.rawValue == 1)
        #expect(HotKeyRole.assistant.rawValue == 2)
    }
}

@Suite struct HotKeyPlans {
    @Test func bothDifferent() {
        let plan = HotKeyPlan(quickAdd: .quickAddDefault, assistant: .assistantDefault)
        #expect(plan[.quickAdd] == .quickAddDefault && plan[.assistant] == .assistantDefault)
        #expect(!plan.assistantDuplicate)
        #expect(plan.status(.quickAdd, registered: true) == .registered)
        #expect(plan.status(.assistant, registered: false) == .taken)
    }

    @Test func theSameKeysGoToQuickAdd() {
        // Recorded with a different name, still the same keys.
        let same = HotKey(keyCode: 0, modifiers: [.control, .shift], keyName: "a")
        let plan = HotKeyPlan(quickAdd: .quickAddDefault, assistant: same)
        #expect(plan[.quickAdd] == .quickAddDefault)
        #expect(plan[.assistant] == nil)
        #expect(plan.assistantDuplicate)
        #expect(plan.status(.assistant, registered: false) == .duplicate)
        #expect(plan.status(.quickAdd, registered: false) == .taken)
    }

    @Test func noDuplicateWhenQuickAddIsOff() {
        let plan = HotKeyPlan(quickAdd: nil, assistant: .quickAddDefault)
        #expect(plan[.assistant] == .quickAddDefault && !plan.assistantDuplicate)
        #expect(plan.status(.quickAdd, registered: false) == .off)
        #expect(plan.status(.assistant, registered: true) == .registered)
    }

    @Test func offIsOff() {
        let plan = HotKeyPlan(quickAdd: nil, assistant: nil)
        #expect(plan.status(.quickAdd, registered: false) == .off)
        #expect(plan.status(.assistant, registered: false) == .off)
    }

    @Test func otherModifiersAreOtherKeys() {
        let plan = HotKeyPlan(quickAdd: .quickAddDefault,
                              assistant: HotKey(keyCode: 0, modifiers: [.control, .option], keyName: "A"))
        #expect(!plan.assistantDuplicate && plan[.assistant] != nil)
    }
}

// MARK: - Hold to talk

@Suite struct PushToTalkTests {
    @Test func aQuickPressIsATap() {
        var p = PushToTalk()
        p.press(at: 10)
        #expect(p.holdDeadline.map { abs($0 - 10.3) < 1e-9 } == true)
        #expect(p.release(at: 10.1) == .tap)
        #expect(!p.isDown)
        // The timer set for that press runs later and finds nothing.
        #expect(p.timerFired(at: 10.3) == nil)
    }

    @Test func aHoldBeginsAtTheThresholdAndEndsOnRelease() {
        var p = PushToTalk()
        p.press(at: 0)
        #expect(p.timerFired(at: 0.3) == .holdBegan)
        #expect(p.isHolding && p.holdDeadline == nil)
        #expect(p.timerFired(at: 0.6) == nil) // only once
        #expect(p.release(at: 2) == .holdEnded)
        #expect(!p.isDown)
    }

    @Test func aTimerAHairEarlyStillCounts() {
        var p = PushToTalk()
        p.press(at: 1)
        #expect(p.timerFired(at: 1.298) == .holdBegan)
    }

    @Test func aTimerTooEarlyDoesNothing() {
        var p = PushToTalk()
        p.press(at: 1)
        #expect(p.timerFired(at: 1.2) == nil)
        #expect(p.release(at: 1.25) == .tap)
    }

    @Test func autoRepeatIsIgnored() {
        var p = PushToTalk()
        p.press(at: 0)
        p.press(at: 0.25) // repeat: doesn't restart the clock
        #expect(p.holdDeadline == 0.3)
        #expect(p.timerFired(at: 0.3) == .holdBegan)
        p.press(at: 0.5) // repeat while holding
        #expect(p.isHolding)
        #expect(p.release(at: 1) == .holdEnded)
    }

    @Test func aReleaseWithoutAPressIsIgnored() {
        var p = PushToTalk()
        #expect(p.release(at: 5) == nil)
        #expect(p.timerFired(at: 5) == nil)
    }

    @Test func aStaleTimerFromThePressBeforeIsIgnored() {
        var p = PushToTalk()
        p.press(at: 0)
        #expect(p.release(at: 0.1) == .tap)
        p.press(at: 0.2)
        #expect(p.timerFired(at: 0.3) == nil) // the first press's timer
        #expect(p.timerFired(at: 0.5) == .holdBegan) // the second's
        #expect(p.release(at: 0.9) == .holdEnded)
    }

    @Test func aLateTimerAfterTheReleaseMakesItATap() {
        // Main thread busy: the release comes before the timer ran.
        var p = PushToTalk()
        p.press(at: 0)
        #expect(p.release(at: 0.5) == .tap)
        #expect(p.timerFired(at: 0.51) == nil)
    }

    @Test func resetForgetsThePress() {
        var p = PushToTalk()
        p.press(at: 0)
        #expect(p.timerFired(at: 0.3) == .holdBegan)
        p.reset()
        #expect(!p.isDown)
        #expect(p.release(at: 1) == nil)
    }
}

// MARK: - Spotlight

@Test func spotlightIndexesOpenTasks() {
    let lists = [TaskList(id: "work", name: "工作")]
    var report = task("r", "写周报", due: today + 1, time: 900, list: "work")
    report.tags = ["工作"]
    report.content = "重点写上线的项目\n第二行"
    let entries = spotlightEntries([report, task("d", due: today, done: true), task("t", trashed: true), task("i", "买牛奶")],
                                   lists: lists, today: today)
    #expect(entries == [
        SpotlightEntry(id: "r", title: "写周报", details: "工作 · 明天, 下午3:00 · 重点写上线的项目", keywords: ["工作"]),
        SpotlightEntry(id: "i", title: "买牛奶", details: "收集箱", keywords: []),
    ])
}

// MARK: - 添加任务's date and time

@Test func intentDateAndTime() {
    let tz = TimeZone(identifier: "Asia/Shanghai")!
    let date = LocalDateTime(2026, 12, 3, 0, 0).date(in: tz)
    let time = LocalDateTime(2000, 1, 1, 15, 30).date(in: tz)
    let now = LocalDateTime(2026, 11, 26, 9, 0).date(in: tz)
    #expect(intentDue(date: nil, time: nil, now: now, in: tz) == (nil, nil))
    #expect(intentDue(date: date, time: nil, now: now, in: tz) == (Day(2026, 12, 3), nil))
    #expect(intentDue(date: date, time: time, now: now, in: tz) == (Day(2026, 12, 3), 930))
    #expect(intentDue(date: nil, time: time, now: now, in: tz) == (Day(2026, 11, 26), 930)) // today
}
