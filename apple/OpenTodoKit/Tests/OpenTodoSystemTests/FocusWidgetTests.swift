import Foundation
import Testing
@testable import OpenTodoSystem

// The focus timer outside the app (Live Activity, widget, control) and the
// lock-screen widgets' words.

private let fwZone = TimeZone(identifier: "Asia/Shanghai")!
/// 2026-11-26 14:00 in Shanghai, epoch ms.
private let fwNow = Int(LocalDateTime(2026, 11, 26, 14, 0).date(in: fwZone).timeIntervalSince1970 * 1000)
private let fwMinute = 60_000

private func fwTimer(mode: FocusKind = .pomodoro, auto: Bool = false) -> FocusTimer {
    FocusTimer(settings: FocusSettings(autoStartNext: auto), mode: mode)
}

private func fwSeconds(_ d: Date) -> Int { Int((d.timeIntervalSince1970 * 1000).rounded()) }

@Suite struct FocusLiveStates {
    @Test func idleHasNone() {
        #expect(focusLiveState(fwTimer(), taskTitle: "写周报", now: fwNow) == nil)
    }

    @Test func runningPomodoroCountsDownToItsEnd() {
        var t = fwTimer()
        t.start(at: fwNow, taskId: "t1")
        let s = focusLiveState(t, taskTitle: "写周报", now: fwNow + 5 * fwMinute)
        #expect(s?.stage == .focus)
        #expect(s?.paused == false)
        #expect(s.map { fwSeconds($0.start) } == fwNow)
        #expect(s?.end.map(fwSeconds) == fwNow + 25 * fwMinute)
        #expect(s?.seconds == 20 * 60)
        #expect(s?.progress == 0.2)
        #expect(s?.taskTitle == "写周报")
        #expect(s?.staleDate == s?.end)
        #expect(s?.controls == [.pause, .end])
        #expect(s?.endTitle == "放弃")
        #expect(s?.headline == "专注")
        #expect(s?.clockText == "20:00")
    }

    @Test func saysWhichSoundPlays() throws {
        let settings = FocusSettings(ambientSound: "piano")
        var t = fwTimer()
        t.start(at: fwNow)
        let on = focusLiveState(t, taskTitle: nil, settings: settings, now: fwNow)
        #expect(on?.sound?.name == "琴声")
        #expect(focusLiveState(t, taskTitle: nil, settings: FocusSettings(), now: fwNow)?.sound == nil)
        t.pause(at: fwNow + fwMinute)
        #expect(focusLiveState(t, taskTitle: nil, settings: settings, now: fwNow + fwMinute)?.sound == nil)
        // An activity an earlier version started has no sound in it.
        var old = try #require(JSONSerialization.jsonObject(with: JSONEncoder().encode(on)) as? [String: Any])
        old["soundId"] = nil
        let read = try JSONDecoder().decode(FocusLiveState.self, from: JSONSerialization.data(withJSONObject: old))
        #expect(read.sound == nil && read.stage == .focus)
    }

    @Test func pausesMoveTheStartAndStopTheClock() {
        var t = fwTimer()
        t.start(at: fwNow)
        t.pause(at: fwNow + 10 * fwMinute)
        let paused = focusLiveState(t, taskTitle: nil, now: fwNow + 30 * fwMinute)
        #expect(paused?.paused == true)
        #expect(paused?.seconds == 15 * 60)
        #expect(paused?.progress == 0.4)
        #expect(paused?.staleDate == nil)
        #expect(paused?.controls == [.resume, .end])
        #expect(paused?.headline == "已暂停")
        t.resume(at: fwNow + 30 * fwMinute)
        let running = focusLiveState(t, taskTitle: nil, now: fwNow + 30 * fwMinute)
        // 20 minutes paused: it ends 20 minutes later, and the bar is drawn
        // from a start 20 minutes later too.
        #expect(running?.end.map(fwSeconds) == fwNow + 45 * fwMinute)
        #expect(running.map { fwSeconds($0.start) } == fwNow + 20 * fwMinute)
        #expect(running?.seconds == 15 * 60)
    }

    @Test func breaksHaveNoTaskAndOnlySkip() {
        var t = fwTimer()
        t.start(at: fwNow, taskId: "t1")
        _ = t.tick(at: fwNow + 25 * fwMinute)
        t.startBreak(at: fwNow + 26 * fwMinute)
        let s = focusLiveState(t, taskTitle: "写周报", now: fwNow + 27 * fwMinute)
        #expect(s?.stage == .shortBreak)
        #expect(s?.taskTitle == nil)
        #expect(s?.controls == [.skipBreak])
        #expect(s?.seconds == 4 * 60)
        #expect(s?.overText == "休息结束")
    }

    @Test func stopwatchCountsUp() {
        var t = fwTimer(mode: .stopwatch)
        t.start(at: fwNow)
        let s = focusLiveState(t, taskTitle: "", now: fwNow + 90 * fwMinute + 5000)
        #expect(s?.stage == .stopwatch)
        #expect(s?.end == nil)
        #expect(s?.countsDown == false)
        #expect(s?.staleDate == nil)
        #expect(s.map { fwSeconds($0.start) } == fwNow)
        #expect(s?.seconds == 90 * 60 + 5)
        #expect(s?.clockText == "1:30:05")
        #expect(s?.taskTitle == nil)
        #expect(s?.endTitle == "结束")
    }

    @Test func endings() {
        // A pomodoro that ran out: 番茄完成 stays a while.
        var t = fwTimer()
        t.start(at: fwNow, taskId: "t1")
        let last = focusLiveState(t, taskTitle: "写周报", now: fwNow + fwMinute)
        _ = t.tick(at: fwNow + 25 * fwMinute)
        let end = fwNow + 26 * fwMinute
        guard case .show(let s, let until) = focusLiveEnding(last: last, timer: t, now: end) else {
            Issue.record("expected the last word")
            return
        }
        #expect(s.done && s.overText == "番茄完成" && s.taskTitle == "写周报" && s.controls.isEmpty)
        #expect(fwSeconds(until) == end + focusLiveLingerSeconds * 1000)

        // Given up: gone at once.
        var given = fwTimer()
        given.start(at: fwNow)
        let shown = focusLiveState(given, taskTitle: nil, now: fwNow)
        given.abandon(at: fwNow + 10 * fwMinute)
        #expect(focusLiveEnding(last: shown, timer: given, now: fwNow + 10 * fwMinute) == .dismiss)

        // A break that ran out vs. one skipped.
        var brk = fwTimer()
        brk.start(at: fwNow)
        _ = brk.tick(at: fwNow + 25 * fwMinute)
        brk.startBreak(at: fwNow + 25 * fwMinute)
        let resting = focusLiveState(brk, taskTitle: nil, now: fwNow + 26 * fwMinute)
        var ranOut = brk
        _ = ranOut.tick(at: fwNow + 31 * fwMinute)
        if case .show(let s, _) = focusLiveEnding(last: resting, timer: ranOut, now: fwNow + 31 * fwMinute) {
            #expect(s.overText == "休息结束" && s.done)
        } else {
            Issue.record("a break that ran out says so")
        }
        var skipped = brk
        skipped.skipBreak(at: fwNow + 27 * fwMinute)
        #expect(focusLiveEnding(last: resting, timer: skipped, now: fwNow + 27 * fwMinute) == .dismiss)

        // The stopwatch finished by hand.
        var sw = fwTimer(mode: .stopwatch)
        sw.start(at: fwNow)
        sw.complete(at: fwNow + 30 * fwMinute)
        #expect(focusLiveEnding(last: nil, timer: sw, now: fwNow + 30 * fwMinute) == .dismiss)
    }
}

@Suite struct FocusRemoteButtons {
    @Test func startPauseResume() {
        var t = fwTimer()
        applyFocusRemote(.start, to: &t, at: fwNow)
        #expect(t.phase == .focusing)
        applyFocusRemote(.toggle, to: &t, at: fwNow + fwMinute)
        #expect(t.phase == .paused)
        applyFocusRemote(.toggle, to: &t, at: fwNow + 2 * fwMinute)
        #expect(t.phase == .focusing)
        applyFocusRemote(.start, to: &t, at: fwNow + 3 * fwMinute)
        #expect(t.phase == .focusing)
        applyFocusRemote(.pause, to: &t, at: fwNow + 4 * fwMinute)
        applyFocusRemote(.start, to: &t, at: fwNow + 5 * fwMinute)
        #expect(t.phase == .focusing)
        #expect(t.elapsed(at: fwNow + 5 * fwMinute) == 3 * 60)
    }

    @Test func startSkipsADueBreak() {
        var t = fwTimer()
        t.start(at: fwNow)
        _ = t.tick(at: fwNow + 25 * fwMinute)
        #expect(t.upNext.isBreak)
        applyFocusRemote(.start, to: &t, at: fwNow + 26 * fwMinute)
        #expect(t.phase == .focusing)
    }

    @Test func endGivesUpAPomodoroAsTheAppDoes() {
        var t = fwTimer()
        t.start(at: fwNow, taskId: "t1")
        let short = applyFocusRemote(.end, to: &t, at: fwNow + 2 * fwMinute)
        #expect(short == nil)
        #expect(t.phase == .idle && !t.upNext.isBreak)
        t.start(at: fwNow + 10 * fwMinute)
        let kept = applyFocusRemote(.end, to: &t, at: fwNow + 20 * fwMinute)
        #expect(kept?.completed == false)
        #expect(kept?.duration == 10 * 60)
    }

    @Test func endFinishesTheStopwatch() {
        var t = fwTimer(mode: .stopwatch)
        applyFocusRemote(.start, to: &t, at: fwNow)
        let s = applyFocusRemote(.end, to: &t, at: fwNow + 40 * fwMinute)
        #expect(s?.kind == .stopwatch && s?.completed == true && s?.duration == 40 * 60)
        #expect(t.phase == .idle)
    }

    @Test func breaksSkipAndOffStopsEverything() {
        for auto in [false, true] {
            var t = fwTimer(auto: auto)
            t.start(at: fwNow)
            _ = t.tick(at: fwNow + 25 * fwMinute)
            if !auto { t.startBreak(at: fwNow + 25 * fwMinute) }
            var skipped = t
            applyFocusRemote(.skipBreak, to: &skipped, at: fwNow + 27 * fwMinute)
            #expect(skipped.phase == (auto ? .focusing : .idle))
            var off = t
            applyFocusRemote(.pause, to: &off, at: fwNow + 27 * fwMinute)
            #expect(off.phase == .idle)
            #expect(!off.upNext.isBreak)
            var ended = t
            applyFocusRemote(.end, to: &ended, at: fwNow + 27 * fwMinute)
            #expect(ended.phase == (auto ? .focusing : .idle))
        }
    }

    @Test func control() {
        var t = fwTimer()
        #expect(focusControlValue(t, now: fwNow) == FocusControlValue(isOn: false, title: "开始专注"))
        t.start(at: fwNow)
        #expect(focusControlValue(t, now: fwNow + fwMinute) == FocusControlValue(isOn: true, title: "专注中"))
        // Ran out while the app slept: the control catches up by itself.
        #expect(focusControlValue(t, now: fwNow + 26 * fwMinute).isOn == false)
        t.pause(at: fwNow + fwMinute)
        #expect(focusControlValue(t, now: fwNow + 2 * fwMinute) == FocusControlValue(isOn: false, title: "已暂停"))
        var auto = fwTimer(auto: true)
        auto.start(at: fwNow)
        #expect(focusControlValue(auto, now: fwNow + 26 * fwMinute) == FocusControlValue(isOn: true, title: "短休息"))
    }

    @MainActor @Test func registryRunsTheAppsHandler() async {
        let before = FocusRemote.handler
        defer { FocusRemote.handler = before }
        FocusRemote.handler = nil
        #expect(await FocusRemote.perform(.toggle) == false)
        var got: [FocusRemoteAction] = []
        FocusRemote.handler = { got.append($0) }
        #expect(await FocusRemote.perform(.skipBreak) == true)
        #expect(got == [.skipBreak])
    }
}

@Suite struct FocusWidgetTimeline {
    private func session(_ start: Int, minutes: Int, pomodoro: Bool = true) -> FocusSession {
        FocusSession(startedAt: start, endedAt: start + minutes * fwMinute, duration: minutes * 60,
                     completed: pomodoro)
    }

    @Test func idleShowsTodaysTotals() {
        let sessions = [
            session(fwNow - 3 * 60 * fwMinute, minutes: 25),
            session(fwNow - 2 * 60 * fwMinute, minutes: 12, pomodoro: false),
            session(fwNow - 24 * 60 * fwMinute, minutes: 25),
        ]
        let w = focusWidgetState(fwTimer(), sessions: sessions, taskTitle: nil, now: fwNow, timeZone: fwZone)
        #expect(w.live == nil)
        #expect(w.pomodoros == 1)
        #expect(w.seconds == 37 * 60)
        #expect(w.durationText == "37分钟")
        #expect(w.idleTitle == "番茄专注")
        #expect(w.nextMinutes == 25)
        #expect(w.mainAction == .start)
    }

    @Test func entriesAtEachEndAndMidnight() {
        var t = fwTimer(auto: true)
        t.start(at: fwNow, taskId: "t1")
        let entries = focusWidgetEntries(t, sessions: [], taskTitle: "写周报", now: fwNow + fwMinute, timeZone: fwZone,
                                         limit: 5)
        #expect(entries.count == 5)
        let at = entries.map { fwSeconds($0.date) }
        // now, pomodoro ends (25), break ends (30), next pomodoro ends (55), its break (60).
        #expect(at == [fwNow + fwMinute, fwNow + 25 * fwMinute, fwNow + 30 * fwMinute, fwNow + 55 * fwMinute,
                       fwNow + 60 * fwMinute])
        #expect(entries[0].state.live?.stage == .focus)
        #expect(entries[1].state.live?.stage == .shortBreak)
        #expect(entries[1].state.pomodoros == 1)
        #expect(entries[2].state.live?.stage == .focus)
        #expect(entries[4].state.pomodoros == 2)
    }

    @Test func withoutAutoStartItStopsAndWaitsForMidnight() {
        var t = fwTimer()
        t.start(at: fwNow)
        let entries = focusWidgetEntries(t, sessions: [], taskTitle: nil, now: fwNow, timeZone: fwZone)
        let midnight = Int(LocalDateTime(Day(2026, 11, 27)).date(in: fwZone).timeIntervalSince1970 * 1000)
        #expect(entries.map { fwSeconds($0.date) } == [fwNow, fwNow + 25 * fwMinute, midnight])
        #expect(entries[1].state.live == nil)
        #expect(entries[1].state.idleTitle == "休息一下")
        #expect(entries[1].state.nextMinutes == 5)
        #expect(entries[1].state.pomodoros == 1)
        // A new day: the 番茄 recorded yesterday no longer count.
        #expect(entries[2].state.pomodoros == 0)
    }

    @Test func pausedOnlyNowAndMidnight() {
        var t = fwTimer()
        t.start(at: fwNow)
        t.pause(at: fwNow + fwMinute)
        let entries = focusWidgetEntries(t, sessions: [], taskTitle: nil, now: fwNow + 2 * fwMinute, timeZone: fwZone)
        #expect(entries.count == 2)
        #expect(entries[0].state.live?.paused == true)
        #expect(entries[0].state.mainAction == .resume)
    }
}

@Suite struct AccessoryWords {
    @Test func todayLine() {
        let day = Day(2026, 11, 26)
        #expect(todayInlineText(TodayWidget(total: 0, today: day)) == "今天的任务都完成了")
        #expect(todayInlineText(TodayWidget(total: 3, today: day)) == "今天还有 3 件")
        #expect(todayInlineText(TodayWidget(total: 3, overdue: 2, today: day)) == "今天还有 3 件（2 件过期）")
        #expect(todayProgress(open: 0, done: 0) == 1)
        #expect(todayProgress(open: 3, done: 1) == 0.25)
    }

    @Test func doneToday() {
        let day = Day(2026, 11, 26)
        let at = Int(LocalDateTime(day, minute: 9 * 60).date(in: fwZone).timeIntervalSince1970 * 1000)
        let yesterday = at - 24 * 60 * fwMinute
        let tasks = [
            TodoTask(id: "a", title: "a", status: .done, completedAt: at),
            TodoTask(id: "b", title: "b", status: .done, completedAt: yesterday),
            TodoTask(id: "c", title: "c", status: .done, completedAt: at, trashedAt: 1),
            TodoTask(id: "d", title: "d", status: .open),
        ]
        #expect(todayDoneCount(tasks, day: day, timeZone: fwZone) == 1)
    }

    @Test func countdownLines() {
        let c = WidgetCountdown(id: "c", title: "春节", days: 72, past: false, dateText: "")
        #expect(c.inlineText == "春节还有 72 天")
        #expect(c.shortNumber == "72")
        let today = WidgetCountdown(id: "c", title: "生日", days: 0, past: false, dateText: "")
        #expect(today.inlineText == "今天是生日")
        #expect(today.shortNumber == "今天")
        let past = WidgetCountdown(id: "c", title: "在一起", days: 1000, past: true, dateText: "")
        #expect(past.inlineText == "在一起已经 1000 天")
        #expect(HabitsWidget(done: 1, due: 4).progress == 0.25)
        #expect(HabitsWidget().progress == 0)
    }
}
