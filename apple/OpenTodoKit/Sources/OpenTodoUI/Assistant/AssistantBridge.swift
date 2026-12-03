// The rest of `AssistantModel`'s `UIBridge`: focus (the `focus` tool) and
// settings (`change_settings`, after the person confirmed). Each does what
// the app's own buttons do — the focus screen's 开始 / 停止, 设置's module
// switches and 新任务默认 — on the window's model; the Mac's menu bar model
// (the global panel's) shares the same timer and settings, so they work
// there too. A method returns nil when it's done, else why not (Chinese:
// the model reads it and tells the person).

import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import OpenTodoSystem

extension AssistantModel {
    // MARK: Focus

    public func startFocus(_ request: FocusRequest) -> String? {
        guard let app else { return "界面已经关闭了" }
        guard app.isOn(.focus) else { return "专注模块没开" }
        var task: TodoTask?
        if let id = request.taskId {
            guard let t = app.task(id), t.trashedAt == nil else { return "找不到这个任务" }
            task = t
        }
        let eff = app.efficiency
        eff.start(app)
        eff.catchUp()
        var t = eff.timer
        let now = eff.nowMillis
        switch t.phase {
        case .focusing, .paused:
            // Already on it: only what it's on can change.
            guard let task else {
                let minutes = t.elapsed(at: now) / 60
                return "已经在专注了（进行了 \(minutes) 分钟），没有重新开始"
            }
            t.taskId = task.id
            t.habitId = nil
            eff.timerChanged(t)
            return nil
        case .resting:
            t.skipBreak(at: now)
        case .idle:
            break
        }
        var settings = app.settings.focusSettings
        if let m = request.minutes, m > 0 { settings.pomodoroMinutes = min(m, 240) }
        t.settings = settings
        t.setMode(request.stopwatch ? .stopwatch : .pomodoro)
        t.start(at: now, taskId: task?.id)
        eff.timerChanged(t)
        return nil
    }

    public func stopFocus() -> String? {
        guard let app else { return "界面已经关闭了" }
        let eff = app.efficiency
        eff.start(app)
        eff.catchUp()
        var t = eff.timer
        switch t.phase {
        case .idle: return "现在没有在专注"
        case .resting: return "现在是休息时间，没有在专注"
        case .focusing, .paused: break
        }
        // The screen's own 停止: a stopwatch finishes, a pomodoro is given
        // up (kept if it was long enough, as there).
        let control: FocusControl = focusControls(t).contains(.finish) ? .finish : .abandon
        if let session = applyFocusControl(control, to: &t, at: eff.nowMillis) { eff.saveSession(session) }
        eff.timerChanged(t)
        return nil
    }

    /// Whether a focus is running or paused now (the card's 停止专注).
    public var isFocusing: Bool {
        guard let app else { return false }
        let phase = app.efficiency.repo == nil ? app.settings.focusTimer?.phase : app.efficiency.timer.phase
        return phase == .focusing || phase == .paused
    }

    /// 停止专注 on a result card.
    public func stopFocusFromCard() {
        if let problem = stopFocus() {
            app?.notices.show(problem)
        } else if !isAccessory {
            app?.notices.show("已停止专注")
        }
    }

    /// 打开专注 on a result card.
    public func openFocus() {
        guard let app else { return }
        if isAccessory {
            openLink(AppLink.focus.url())
        } else {
            app.switchTo(.focus)
            isPresented = false
        }
    }

    // MARK: Settings

    public func setModule(_ module: FeatureModule, on: Bool) -> String? {
        guard let app else { return "界面已经关闭了" }
        if !on, module == .focus, isFocusing {
            return "专注计时还没结束，先停止专注再关专注模块"
        }
        app.settings.setModule(module, on)
        // What 设置's switch does after (other windows follow the shared
        // settings themselves).
        app.modulesChanged()
        app.services?.reminders.settingsChanged()
        return nil
    }

    public func setTaskDefaults(_ defaults: TaskDefaults) -> String? {
        guard let app else { return "界面已经关闭了" }
        app.settings.setDefaults(defaults)
        return nil
    }

    // MARK: Rows that aren't tasks

    /// A habit's or a countdown's row on the result card: its page.
    public func openRecord(_ change: RecordedChange) {
        guard let app else { return }
        let module: AppModule
        switch change.subject {
        case .habit: module = .habits
        case .countdown: module = .countdowns
        case .list:
            _ = navigate(to: .view(.list(change.targetId)))
            return
        case .filter:
            _ = navigate(to: .view(.filter(change.targetId)))
            return
        case .task, .section:
            return
        }
        if isAccessory {
            openLink((module == .habits ? AppLink.habits : AppLink.countdowns).url())
        } else {
            app.efficiency.open(module, detail: change.targetId, in: app)
            isPresented = false
        }
    }
}
