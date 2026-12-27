// What the focus timer looks like outside the app — the iPhone's Live
// Activity and Dynamic Island, the 专注 widget, the 专注 control — worked
// out from the plain `FocusTimer` so it can be tested. The app drives the
// Live Activity from its one `FocusTimerStore` (OpenTodoUI's
// `FocusSystem`); the widget and the control read the timer the app saved
// in `key_values` (`focus.timer`) and catch it up themselves.
//
//     focusLiveState(timer, taskTitle: "写周报", now: ms)    // nil: idle
//     focusLiveEnding(last: shown, timer: timer, now: ms)   // idle: how the activity ends
//     focusWidgetEntries(timer, sessions: s, …)             // the widget's timeline
//     focusControlValue(timer, now: ms)                     // the control's on / off

import Foundation
import OpenTodoData
import OpenTodoDomain

// MARK: - The running stretch

/// What runs: a pomodoro, one of the breaks, or the stopwatch.
public enum FocusStage: String, Codable, Sendable, Hashable, CaseIterable {
    case focus
    case shortBreak
    case longBreak
    case stopwatch

    /// 专注 / 短休息 / 长休息 / 正计时.
    public var title: String {
        switch self {
        case .focus: "专注"
        case .shortBreak: "短休息"
        case .longBreak: "长休息"
        case .stopwatch: "正计时"
        }
    }

    public var isBreak: Bool { self == .shortBreak || self == .longBreak }

    /// SF Symbol for the stage.
    public var symbol: String {
        switch self {
        case .focus: "timer"
        case .shortBreak: "cup.and.saucer.fill"
        case .longBreak: "sofa.fill"
        case .stopwatch: "stopwatch"
        }
    }
}

/// The running (or paused) stretch as the Live Activity and the widgets
/// show it: the content state of the Live Activity, so plain `Codable`.
///
/// A running countdown shows `start...end` with `Text(timerInterval:)` /
/// `ProgressView(timerInterval:)`: `start` is moved later by the pauses,
/// so the bar is as full as the focus so far. The stopwatch counts up from
/// `start`. Paused, the clock stands at `seconds`.
public struct FocusLiveState: Codable, Sendable, Hashable {
    public var stage: FocusStage
    public var paused: Bool
    /// Where the clock counts from (see above).
    public var start: Date
    /// When the pomodoro or break runs out; nil for the stopwatch.
    public var end: Date?
    /// The clock when this was worked out: seconds left of a countdown,
    /// seconds gone by of the stopwatch. What a paused clock shows.
    public var seconds: Int
    /// How far through the countdown, 0…1 (nil: stopwatch), at that time.
    public var progress: Double?
    /// The task focused on, if any.
    public var taskTitle: String?
    /// The background sound playing (a `FocusSounds.ambients` ID), if any.
    public var soundId: String?
    /// The stretch is over and this is its last word (番茄完成 / 休息结束),
    /// shown by an activity that has ended.
    public var done: Bool

    public init(stage: FocusStage, paused: Bool = false, start: Date, end: Date? = nil, seconds: Int = 0,
                progress: Double? = nil, taskTitle: String? = nil, soundId: String? = nil, done: Bool = false) {
        self.stage = stage
        self.paused = paused
        self.start = start
        self.end = end
        self.seconds = seconds
        self.progress = progress
        self.taskTitle = taskTitle
        self.soundId = soundId
        self.done = done
    }

    /// The background sound, by name and symbol.
    public var sound: FocusSound? { done ? nil : soundId.flatMap(FocusSounds.ambient) }

    /// A countdown (pomodoro or break) rather than the stopwatch.
    public var countsDown: Bool { end != nil }

    /// Running down to `end`: the time to call the activity stale (the
    /// app may be suspended when it runs out; the view then says it's over
    /// until the app catches up).
    public var staleDate: Date? { paused || done ? nil : end }

    /// What the stretch says when it's over: 番茄完成 / 休息结束 / 专注结束.
    public var overText: String {
        switch stage {
        case .focus: "番茄完成"
        case .shortBreak, .longBreak: "休息结束"
        case .stopwatch: "专注结束"
        }
    }

    /// The line under it once over.
    public var overDetail: String {
        stage.isBreak ? "开始下一个番茄吧" : (stage == .focus ? "休息一下吧" : "")
    }

    /// The headline: 专注 / 短休息 / 长休息 / 正计时, 已暂停 while paused.
    public var headline: String { paused ? "已暂停" : stage.title }

    /// The buttons, the main one first.
    public var controls: [FocusRemoteAction] {
        if done { return [] }
        if stage.isBreak { return [.skipBreak] }
        return [paused ? .resume : .pause, .end]
    }

    /// The end button's word: 放弃 a pomodoro (as in the app: recorded
    /// only past 5 minutes, not as a 番茄), 结束 the stopwatch.
    public var endTitle: String { stage == .stopwatch ? "结束" : "放弃" }

    /// 12:34 / 1:02:03 for `seconds`.
    public var clockText: String { focusClockText(seconds) }
}

/// 25:00, 4:05, 1:02:03.
public func focusClockText(_ seconds: Int) -> String {
    let s = max(seconds, 0)
    let h = s / 3600, m = s / 60 % 60, sec = s % 60
    return h > 0 ? String(format: "%d:%02d:%02d", h, m, sec) : String(format: "%d:%02d", m, sec)
}

private func date(_ ms: Int) -> Date { Date(timeIntervalSince1970: Double(ms) / 1000) }

/// The stretch `t` runs (or holds, paused) at `now` (epoch ms); nil while
/// idle. Pass a timer that has been caught up (`tick(at: now)`). With the
/// focus settings it also says which background sound plays.
public func focusLiveState(_ t: FocusTimer, taskTitle: String?, settings: FocusSettings? = nil, now: Int) -> FocusLiveState? {
    let stage: FocusStage
    switch t.phase {
    case .idle: return nil
    case .resting(let step): stage = step == .longBreak ? .longBreak : .shortBreak
    case .focusing, .paused: stage = t.mode == .stopwatch ? .stopwatch : .focus
    }
    let elapsed = t.elapsed(at: now)
    let paused = t.phase == .paused
    let sound = settings.flatMap { FocusSounds.ambient(for: t, $0)?.sound.id }
    let title = stage.isBreak ? nil : taskTitle.flatMap { $0.isEmpty ? nil : $0 }
    if let length = t.length {
        // Where a countdown without its pauses would have begun.
        let end = t.endsAt(at: now) ?? (now + (length - elapsed) * 1000)
        return FocusLiveState(
            stage: stage, paused: paused, start: date(end - length * 1000), end: date(end),
            seconds: max(length - elapsed, 0), progress: t.progress(at: now), taskTitle: title, soundId: sound)
    }
    return FocusLiveState(stage: stage, paused: paused, start: date(now - elapsed * 1000), seconds: elapsed,
                          taskTitle: title, soundId: sound)
}

/// How the Live Activity goes once the timer stops running.
public enum FocusLiveEnding: Sendable, Hashable {
    /// Gone at once: given up, finished by hand, or nothing left to say.
    case dismiss
    /// Its last word (番茄完成 / 休息结束) stays on the lock screen until
    /// the date, or until the next stretch starts.
    case show(FocusLiveState, until: Date)
}

/// How long the last word of a finished stretch stays.
public let focusLiveLingerSeconds = 10 * 60

/// The ending for an idle `t`, given what the activity showed last: a
/// pomodoro that ended (the break is due) says 番茄完成, a break that ran
/// out says 休息结束; anything stopped by hand goes at once.
public func focusLiveEnding(last: FocusLiveState?, timer t: FocusTimer, now: Int) -> FocusLiveEnding {
    let until = date(now + focusLiveLingerSeconds * 1000)
    if t.phase == .idle && t.upNext.isBreak {
        let s = FocusLiveState(stage: .focus, start: last?.start ?? date(now), end: date(now), seconds: 0, progress: 1,
                               taskTitle: last?.taskTitle, done: true)
        return .show(s, until: until)
    }
    if let last, last.stage.isBreak, !last.paused, let end = last.end, end.timeIntervalSince1970 * 1000 <= Double(now + 1000) {
        var s = last
        s.done = true
        s.soundId = nil
        s.seconds = 0
        s.progress = 1
        return .show(s, until: until)
    }
    return .dismiss
}

// MARK: - Buttons (Live Activity, widget, control)

/// A button on the Live Activity, the widget or the control, run in the
/// app's process on its one timer (`FocusRemote`).
public enum FocusRemoteAction: String, Codable, Sendable, Hashable, CaseIterable {
    /// Idle: start a pomodoro (or the stopwatch, whichever the timer is
    /// set to; a break that was due is skipped). Paused: resume.
    case start
    /// Focusing: pause. During a break (which can't pause): end the break,
    /// without starting the next pomodoro.
    case pause
    case resume
    /// Running or paused: start / pause.
    case toggle
    /// The app's second button: 放弃 a pomodoro, 结束 (complete) the
    /// stopwatch; during a break, skip it.
    case end
    /// 跳过休息 (and with 自动开始, the next pomodoro starts).
    case skipBreak

    public var title: String {
        switch self {
        case .start: "开始专注"
        case .pause: "暂停"
        case .resume: "继续"
        case .toggle: "暂停 / 继续"
        case .end: "结束"
        case .skipBreak: "跳过休息"
        }
    }

    public var symbol: String {
        switch self {
        case .start, .resume: "play.fill"
        case .pause: "pause.fill"
        case .toggle: "playpause.fill"
        case .end: "xmark"
        case .skipBreak: "forward.end.fill"
        }
    }
}

/// Applies a button to the timer at `now` (catch the timer up first);
/// returns the session it recorded, for the caller to save before the
/// timer.
@discardableResult
public func applyFocusRemote(_ action: FocusRemoteAction, to t: inout FocusTimer, at now: Int) -> FocusSession? {
    switch action {
    case .start:
        switch t.phase {
        case .idle: t.start(at: now)
        case .paused: t.resume(at: now)
        case .focusing, .resting: break
        }
    case .resume:
        t.resume(at: now)
    case .pause:
        switch t.phase {
        case .focusing:
            t.pause(at: now)
        case .resting:
            t.skipBreak(at: now)
            // 自动开始 began the next pomodoro: "off" means nothing runs.
            if t.phase == .focusing && t.elapsed(at: now) == 0 { t.abandon(at: now) }
        case .idle, .paused: break
        }
    case .toggle:
        return applyFocusRemote(t.isRunning ? .pause : .start, to: &t, at: now)
    case .end:
        switch t.phase {
        case .focusing, .paused: return t.mode == .stopwatch ? t.complete(at: now) : t.abandon(at: now)
        case .resting: t.skipBreak(at: now)
        case .idle: break
        }
    case .skipBreak:
        t.skipBreak(at: now)
    }
    return nil
}

/// Where the app takes the buttons: the app shell registers a handler on
/// its `AppServices` (OpenTodoUI's `FocusSystem.start`). The buttons'
/// intents run in the app's process (`LiveActivityIntent`; launched in the
/// background if need be), so they change the app's own timer rather than
/// a copy of it. In an extension nothing is registered and `perform` says
/// so.
@MainActor
public enum FocusRemote {
    public static var handler: (@MainActor (FocusRemoteAction) async -> Void)?

    /// Runs the button on the app's timer; false when there's no app here.
    @discardableResult
    public static func perform(_ action: FocusRemoteAction) async -> Bool {
        guard let handler else { return false }
        await handler(action)
        return true
    }
}

// MARK: - The 专注 widget and control

/// The 专注 widget at one moment.
public struct FocusWidgetState: Sendable, Hashable {
    /// What runs; nil when idle.
    public var live: FocusLiveState?
    /// Idle: 番茄专注 / 正计时 / 休息一下 (a break is due).
    public var idleTitle: String
    /// Idle with a break due: its length, minutes; else the next stretch's.
    public var nextMinutes: Int?
    /// Today's 番茄 and focus time.
    public var pomodoros: Int
    public var seconds: Int

    public init(live: FocusLiveState? = nil, idleTitle: String = "番茄专注", nextMinutes: Int? = 25, pomodoros: Int = 0,
                seconds: Int = 0) {
        self.live = live
        self.idleTitle = idleTitle
        self.nextMinutes = nextMinutes
        self.pomodoros = pomodoros
        self.seconds = seconds
    }

    /// 1小时25分钟.
    public var durationText: String { focusDurationText(seconds: seconds) }

    /// The main button: start when idle, then the live one's first.
    public var mainAction: FocusRemoteAction { live?.controls.first ?? .start }
}

/// The widget at `now` for `t` (not caught up; this does) and the recorded
/// `sessions` (today's totals by `timeZone`).
public func focusWidgetState(_ t: FocusTimer, sessions: [FocusSession], taskTitle: String?, now: Int,
                             timeZone: TimeZone) -> FocusWidgetState {
    var t = t
    let recorded = t.tick(at: now)
    let today = Day(date(now), in: timeZone)
    let summary = focusSummary(sessions + recorded, on: today, in: timeZone)
    let idleTitle = t.upNext.isBreak ? "休息一下" : (t.mode == .stopwatch ? "正计时" : "番茄专注")
    return FocusWidgetState(
        live: focusLiveState(t, taskTitle: taskTitle, now: now), idleTitle: idleTitle,
        nextMinutes: t.length.map { $0 / 60 }, pomodoros: summary.pomodoros, seconds: summary.seconds)
}

/// The widget's timeline: now, each moment the running stretch runs out
/// (worked out with `tick`, as the app will when it runs: a pomodoro is
/// recorded, the break starts or is due, …), and the next midnight (today's
/// totals start over). Earliest first, at most `limit`.
public func focusWidgetEntries(_ t: FocusTimer, sessions: [FocusSession], taskTitle: String?, now: Int,
                               timeZone: TimeZone, limit: Int = 8) -> [(date: Date, state: FocusWidgetState)] {
    var moments: Set<Int> = [now]
    var probe = t
    _ = probe.tick(at: now)
    var at = now
    while moments.count < limit, let end = probe.endsAt(at: at), end > at {
        moments.insert(end)
        _ = probe.tick(at: end)
        at = end
    }
    let midnight = LocalDateTime(Day(date(now), in: timeZone) + 1).date(in: timeZone)
    moments.insert(Int((midnight.timeIntervalSince1970 * 1000).rounded()))
    return moments.sorted().prefix(limit).map { m in
        (date(m), focusWidgetState(t, sessions: sessions, taskTitle: taskTitle, now: m, timeZone: timeZone))
    }
}

/// The 专注 control: on while a pomodoro, a break or the stopwatch runs
/// (paused is off), and the word beside it.
public struct FocusControlValue: Sendable, Hashable {
    public var isOn: Bool
    /// 专注中 / 短休息 / 已暂停 / 开始专注.
    public var title: String

    public init(isOn: Bool, title: String) {
        self.isOn = isOn
        self.title = title
    }
}

public func focusControlValue(_ t: FocusTimer, now: Int) -> FocusControlValue {
    var t = t
    _ = t.tick(at: now)
    switch t.phase {
    case .idle: return FocusControlValue(isOn: false, title: "开始专注")
    case .paused: return FocusControlValue(isOn: false, title: "已暂停")
    case .focusing: return FocusControlValue(isOn: true, title: t.mode == .stopwatch ? "正计时" : "专注中")
    case .resting(let s): return FocusControlValue(isOn: true, title: s == .longBreak ? "长休息" : "短休息")
    }
}

// MARK: - Live Activity attributes (iOS)

#if os(iOS) && canImport(ActivityKit)
import ActivityKit

/// The focus timer's Live Activity: everything is in the content state,
/// one activity at a time (the app keeps it in step with its timer).
public struct FocusActivityAttributes: ActivityAttributes {
    public typealias ContentState = FocusLiveState

    public init() {}
}
#endif

// MARK: - Reading it

extension WidgetStore {
    /// The timer the app saved last (`focus.timer`), not caught up; a new
    /// one with the saved settings when there's none.
    public static func focusTimer(_ db: AppDatabase?) async -> FocusTimer {
        guard let db else { return FocusTimer() }
        let settings = FocusSettings.decode((try? await db.getValue(Keys.focusSettings)) ?? nil)
        guard let text = (try? await db.getValue(Keys.focusTimer)) ?? nil,
              let t = try? JSONDecoder().decode(FocusTimer.self, from: Data(text.utf8))
        else { return FocusTimer(settings: settings) }
        return t
    }

    /// The title of the task `id`, if it's there and not deleted.
    public static func taskTitle(_ db: AppDatabase?, id: String?) async -> String? {
        guard let db, let id else { return nil }
        let tasks = (try? await db.observeTasks().first()) ?? []
        return tasks.first { $0.id == id && $0.trashedAt == nil && $0.deletedAt == nil }.map { $0.title.isEmpty ? "无标题" : $0.title }
    }
}
