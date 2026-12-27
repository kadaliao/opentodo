// The focus timer outside the app's windows, on the app's side: the one
// place that follows the app's `FocusTimerStore` and keeps the system in
// step with it, whatever changed it (the focus screen, the menu bar, a
// task's 开始专注, a button on the Live Activity, the widget or the control):
//
// - the 专注 widget and the 专注 control are reloaded (the widget also when
//   a focus record is written: today's totals);
// - on iPhone, the Live Activity (lock screen, Dynamic Island) is started,
//   updated and ended (`FocusLiveActivity`): one at a time, its content
//   worked out by `focusLiveState` / `focusLiveEnding` (OpenTodoSystem).
//
// It also takes the buttons: their intents (`Intents/FocusIntents.swift`)
// run in this process — a `LiveActivityIntent` launches the app in the
// background if it isn't running — and reach the timer through
// `FocusRemote`, registered here. The database is woken for them (iOS
// suspends it in the background) and the Live Activity and widgets are
// brought up to date before the intent returns.
//
//     FocusSystem.shared.start(services: services)     // OpenTodoApp.init

import Foundation
import Observation
import OpenTodoSystem
import WidgetKit

@MainActor
public final class FocusSystem {
    public static let shared = FocusSystem()

    /// The widget's and the control's kind (`Widgets/FocusWidget.swift`,
    /// `Widgets/FocusControl.swift`).
    public static let widgetKind = "focus"
    public static let controlKind = "focus"

    private var services: AppServices?
    private var watch: Task<Void, Never>?
    private var sessionsWatch: ObservationHandle?
    /// The task whose title the activity shows, looked up once.
    private var title: (id: String, title: String?)?

    private init() {}

    /// Follows `services.focusTimer` and takes the buttons. Once; later
    /// calls do nothing.
    public func start(services: AppServices) {
        guard self.services == nil else { return }
        self.services = services
        FocusRemote.handler = { [weak self] action in await self?.perform(action) }
        let store = services.focusTimer, settings = services.settings
        watch = Task { [weak self] in
            // The sound too: the Live Activity says which one plays.
            for await _ in Observations({ (store.timer, settings.focusSettings.ambientSound) }) {
                await self?.changed()
            }
        }
        sessionsWatch = services.database.observeFocusSessions().start { _ in
            WidgetCenter.shared.reloadTimelines(ofKind: Self.widgetKind)
        }
    }

    /// A button from the Live Activity, the widget or the control, on the
    /// app's timer: the session it ends is saved, then the timer, then the
    /// system shows it — all with the database awake.
    func perform(_ action: FocusRemoteAction) async {
        guard let services else { return }
        await services.lifecycle.awake("专注") {
            let store = services.focusTimer
            store.catchUp()
            var t = store.timer
            if t.phase == .idle { t.settings = services.settings.focusSettings }
            if let session = applyFocusRemote(action, to: &t, at: store.nowMillis) {
                try? await services.efficiency.saveFocusSession(session)
            }
            // Started from outside while 专注 is turned off: turn it on, or
            // the app would have a timer running with no screen for it.
            if t.phase != .idle && !services.settings.settings.isOn(.focus) {
                services.settings.setModule(.focus, true)
            }
            store.update(t)
            await changed()
        }
    }

    /// The timer changed (or the app came back): widgets, control, Live
    /// Activity.
    func changed() async {
        guard let services else { return }
        WidgetCenter.shared.reloadTimelines(ofKind: Self.widgetKind)
        ControlCenter.shared.reloadControls(ofKind: Self.controlKind)
        #if os(iOS)
        let t = services.focusTimer.timer
        await FocusLiveActivity.sync(t, taskTitle: await taskTitle(t.taskId), settings: services.settings.focusSettings,
                                     now: services.focusTimer.nowMillis)
        #endif
    }

    private func taskTitle(_ id: String?) async -> String? {
        guard let id, let services else { return nil }
        if let title, title.id == id { return title.title }
        let task = try? await services.repo.getTask(id)
        let found = task.map { $0.title.isEmpty ? "无标题" : $0.title }
        title = (id, found)
        return found
    }
}

#if os(iOS)
import ActivityKit

/// The focus timer's Live Activity: started when a stretch starts, updated
/// on every change, ended when nothing runs. Ended with its last word
/// (番茄完成 / 休息结束) when a stretch ran out, at once otherwise.
nonisolated enum FocusLiveActivity {
    /// Off the main actor: ActivityKit's `Activity` isn't `Sendable`, and
    /// its async methods run elsewhere, so the activities stay in here.
    @concurrent
    static func sync(_ t: FocusTimer, taskTitle: String?, settings: FocusSettings, now: Int) async {
        let all = Activity<FocusActivityAttributes>.activities
        let live = all.filter { $0.activityState == .active || $0.activityState == .stale }
        if let state = focusLiveState(t, taskTitle: taskTitle, settings: settings, now: now) {
            let content = ActivityContent(state: state, staleDate: state.staleDate)
            // A last word still on the lock screen makes way.
            for a in all where a.activityState == .ended { await a.end(nil, dismissalPolicy: .immediate) }
            if let current = live.first {
                if current.content.state != state || current.content.staleDate != content.staleDate { await current.update(content) }
                for extra in live.dropFirst() { await extra.end(nil, dismissalPolicy: .immediate) }
            } else if ActivityAuthorizationInfo().areActivitiesEnabled {
                _ = try? Activity.request(attributes: FocusActivityAttributes(), content: content)
            }
        } else {
            for a in live {
                switch focusLiveEnding(last: a.content.state, timer: t, now: now) {
                case .dismiss:
                    await a.end(nil, dismissalPolicy: .immediate)
                case .show(let s, let until):
                    await a.end(ActivityContent(state: s, staleDate: nil), dismissalPolicy: .after(until))
                }
            }
        }
    }
}
#endif
