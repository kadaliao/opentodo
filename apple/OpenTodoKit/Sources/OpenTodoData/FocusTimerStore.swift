// The focus timer of the whole app: one per process (`AppServices
// .focusTimer`), so two Mac windows or two iPad scenes show the same
// pomodoro instead of each running its own and recording it twice.
//
// It keeps the `FocusTimer` (docs/apple.md §8), saves it in `key_values`
// after every change (`LocalSettings.setFocusTimer`) so a relaunch carries
// on, and while a pomodoro or a break runs looks at the clock every second:
// a stretch that has run out is recorded here (`EfficiencyRepo
// .saveFocusSession`), once, whichever windows are open. The screens only
// show `timer` and hand changes in with `update(_:)`.
//
// It also watches the task the timer is on. Deleted (moved to the trash,
// deleted for good, or gone with the data), the timer lets go of it at
// once: what runs goes on with no task, and the next focus doesn't start on
// a task that isn't there. Finished (done or won't-do), it stays while a
// focus stretch is underway (focusing or paused) so that stretch is still
// recorded against it, and is let go once idle or resting (a repeating task
// stays open after one occurrence, so it stays).
//
//     services.focusTimer.update(t)        // after start / pause / abandon …
//     services.focusTimer.timer            // what to show
//     services.focusTimer.onStretchEnded   // the UI's end chime

import Foundation
import GRDB
import Observation
import OpenTodoDomain

@MainActor @Observable
public final class FocusTimerStore {
    public private(set) var timer: FocusTimer

    @ObservationIgnored private let settings: LocalSettings
    @ObservationIgnored private let repo: EfficiencyRepo
    @ObservationIgnored private let clock: @Sendable () -> Date
    @ObservationIgnored private var ticker: Task<Void, Never>?
    /// Books (nil: cancels) the notification for the end of what runs,
    /// with its text and its sound (a file in the app's bundle; nil:
    /// silent). Tests replace it.
    @ObservationIgnored public var scheduleEnd: @MainActor (Date?, String, String?) -> Void = { FocusEndNotifier.schedule($0, $1, sound: $2) }
    /// Called when a pomodoro or a break runs out (the UI plays its
    /// chime), with which ran out (`.focus` for a pomodoro; the last, when
    /// both did since the last look) and when, in milliseconds. Not for
    /// what ran out before the store was made (it isn't set yet then).
    @ObservationIgnored public var onStretchEnded: (@MainActor (FocusStep, Int) -> Void)?
    /// A recorded session that couldn't be written.
    @ObservationIgnored public var onError: (@MainActor (any Error) -> Void)?
    /// How often a running timer is looked at.
    @ObservationIgnored private let interval: Duration
    /// The watch on the timer's task, which task that is, and its last
    /// observed state.
    @ObservationIgnored private var taskWatch: ObservationHandle?
    @ObservationIgnored private var watchedTask: String?
    @ObservationIgnored private var watchedTaskState: WatchedTaskState = .open

    public init(settings: LocalSettings, repo: EfficiencyRepo, clock: @escaping @Sendable () -> Date = { Date() },
                interval: Duration = .seconds(1)) {
        self.settings = settings
        self.repo = repo
        self.clock = clock
        self.interval = interval
        var t = settings.focusTimer ?? FocusTimer(settings: settings.focusSettings)
        if t.phase == .idle { t.settings = settings.focusSettings }
        timer = t
        catchUp()
        runTicker()
        watchTask()
    }

    public var nowMillis: Int { Int((clock().timeIntervalSince1970 * 1000).rounded()) }

    /// The timer after something the person did: kept, saved, its end
    /// booked. Sessions the change produced (an abandon, a stopwatch's end)
    /// are the caller's to save.
    public func update(_ t: FocusTimer) {
        guard t != timer else { return }
        var t = t
        if let id = t.taskId, shouldDropTask(readTaskState(id), phase: t.phase) {
            t.taskId = nil
        }
        guard t != timer else { return }
        timer = t
        settings.setFocusTimer(t)
        bookEnd()
        runTicker()
        watchTask()
    }

    /// New lengths: saved, and taken by the timer at once if it's idle
    /// (otherwise from its next start).
    public func setSettings(_ s: FocusSettings) {
        settings.setFocusSettings(s)
        if timer.phase == .idle {
            var t = timer
            t.settings = s
            update(t)
        }
    }

    /// Records whatever ran out by now, each session once. Returns them.
    @discardableResult
    public func catchUp() -> [FocusSession] {
        var t = timer
        let now = nowMillis
        let was = t.phase
        let due = t.endsAt(at: now)
        var recorded: [FocusSession] = []
        if let id = t.taskId, let end = due, end <= now {
            let state = readTaskState(id)
            if state != .open {
                if shouldDropTask(state, phase: t.phase) {
                    t.taskId = nil
                    recorded = t.tick(at: now)
                } else {
                    // Focusing on a finished task: let this pomodoro finish and
                    // record against it, then drop the task before any break or
                    // auto-started next pomodoro.
                    recorded = t.tick(at: end)
                    if shouldDropTask(state, phase: t.phase) { t.taskId = nil }
                    recorded += t.tick(at: now)
                }
            } else {
                recorded = t.tick(at: now)
            }
        } else {
            recorded = t.tick(at: now)
        }
        if let id = t.taskId, id == watchedTask, shouldDropTask(watchedTaskState, phase: t.phase) {
            t.taskId = nil
        }
        // A break that ran out records nothing but still moves the timer on
        // (to idle, or to the next focus with `autoStartNext`): kept too.
        guard t != timer else { return [] }
        timer = t
        settings.setFocusTimer(t)
        if !recorded.isEmpty {
            let repo = self.repo
            let report = onError
            Task {
                for s in recorded {
                    do { try await repo.saveFocusSession(s) } catch { report?(error) }
                }
            }
        }
        if let ended = focusStretchEnded(was: was, now: t, recorded: !recorded.isEmpty) {
            let at: Int? = if ended == .focus { recorded.last?.endedAt } else if case .resting = was { due } else { nil }
            onStretchEnded?(ended, at ?? now)
        }
        // Nothing runs after a break that ran out: its notification is due
        // now, so it's left alone.
        if !recorded.isEmpty || t.isRunning { bookEnd() }
        watchTask()
        return recorded
    }

    /// Books the notification for the end of what's running, or cancels it.
    public func bookEnd() {
        let end = timer.endsAt(at: nowMillis).map { Date(timeIntervalSince1970: Double($0) / 1000) }
        let ending: FocusStep = if case .resting(let step) = timer.phase { step } else { .focus }
        let sound = FocusSounds.chime(after: ending, settings.focusSettings).map { FocusSounds.fileName(chime: $0) }
        scheduleEnd(end, focusEndMessage(timer), sound)
    }

    private func readTaskState(_ id: String) -> WatchedTaskState {
        (try? repo.database.writer.read { try fetchWatchedTaskState($0, id: id) }) ?? .open
    }

    /// Watches the task the timer is on (again when it's another): once it
    /// is gone (in the trash or deleted), or finished with no focus
    /// underway, the timer has no task.
    private func watchTask() {
        let id = timer.taskId
        guard id != watchedTask else { return }
        watchedTask = id
        watchedTaskState = .open
        taskWatch = nil
        guard let id else { return }
        let handle = repo.database.observe { db in
            try fetchWatchedTaskState(db, id: id)
        }.start { [weak self] state in
            guard let self, self.timer.taskId == id else { return }
            self.watchedTaskState = state
            guard shouldDropTask(state, phase: self.timer.phase) else { return }
            var t = self.timer
            t.taskId = nil
            self.update(t)
        }
        // The first answer comes before `start` returns: if the task was
        // dropped already there's nothing left to watch.
        if timer.taskId == id { taskWatch = handle }
    }

    private func runTicker() {
        guard timer.isRunning, ticker == nil else { return }
        let interval = self.interval
        ticker = Task { [weak self] in
            while let self, self.timer.isRunning, !Task.isCancelled {
                try? await Task.sleep(for: interval)
                self.catchUp()
            }
            self?.ticker = nil
        }
    }
}

/// What a watched task is to the focus timer: still open (kept), finished
/// (done or won't-do: kept while a focus stretch is underway, let go once
/// idle or resting), or gone (trashed, deleted, or missing: let go at once).
private enum WatchedTaskState: Sendable, Equatable {
    case open
    case finished
    case gone
}

private func fetchWatchedTaskState(_ db: Database, id: String) throws -> WatchedTaskState {
    guard let raw = try Int.fetchOne(
        db,
        sql: "SELECT status FROM tasks WHERE id = ? AND trashed_at IS NULL AND deleted_at IS NULL",
        arguments: [id]
    ) else { return .gone }
    return (TaskStatus(rawValue: raw) ?? .open) == .open ? .open : .finished
}

private func keepsFinishedTask(_ phase: FocusPhase) -> Bool {
    switch phase {
    case .focusing, .paused: true
    case .idle, .resting: false
    }
}

private func shouldDropTask(_ state: WatchedTaskState, phase: FocusPhase) -> Bool {
    switch state {
    case .open: false
    case .finished: !keepsFinishedTask(phase)
    case .gone: true
    }
}

/// The notification's text for the end of what `t` is running.
public func focusEndMessage(_ t: FocusTimer) -> String {
    switch t.phase {
    case .resting: "休息结束，开始下一个番茄吧"
    default: t.mode == .pomodoro ? "番茄完成了，休息一下吧" : "专注结束"
    }
}
