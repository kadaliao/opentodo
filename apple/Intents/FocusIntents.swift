// The focus timer's buttons: on the Live Activity and Dynamic Island
// (iPhone), the 专注 widget, and the 专注 control. They change the app's
// one timer (`FocusTimerStore`), never a copy of their own: each runs in
// the app's process and hands its action to what the app registered
// (`FocusRemote`, set up by OpenTodoUI's `FocusSystem`), which also
// brings the Live Activity and the widgets up to date.
//
// - iOS: `LiveActivityIntent` — the system runs it in the app's process,
//   launching the app in the background when it isn't running, without
//   bringing it to the front.
// - macOS has no `LiveActivityIntent` (nor Live Activities): the intent
//   brings the app to the front (`supportedModes = .foreground`, so it
//   runs in the app's process) and shows the focus screen. If it ever ran
//   in the extension, nothing is registered there and it just opens the
//   focus screen (`opentodo://focus`).
//
// Here in Intents/ because the widget extension names them and the app
// runs them (the folder is compiled into both).

import AppIntents
import Foundation
import OpenTodoSystem

#if os(iOS)
/// Runs in the app's process, in the background.
typealias FocusButtonIntent = LiveActivityIntent
#else
typealias FocusButtonIntent = AppIntent
#endif

// MARK: - 暂停 / 继续 / 开始

/// The main button: starts a pomodoro when idle, pauses or resumes one.
struct ToggleFocusIntent: FocusButtonIntent {
    static let title: LocalizedStringResource = "开始或暂停专注"
    static let description = IntentDescription("空闲时开始一个番茄；专注中暂停，暂停时继续。")
    static let isDiscoverable = false
    #if os(macOS)
    static let supportedModes: IntentModes = .foreground(.immediate)
    #endif

    init() {}

    #if os(iOS)
    func perform() async throws -> some IntentResult {
        await FocusRemote.perform(.toggle)
        return .result()
    }
    #else
    func perform() async throws -> some IntentResult & OpensIntent {
        await FocusRemote.perform(.toggle)
        return .result(opensIntent: OpenURLIntent(AppLink.focus.url()))
    }
    #endif
}

// MARK: - 放弃 / 结束

/// The second button, as in the app: gives up a pomodoro (kept as focus
/// time past 5 minutes, not as a 番茄), finishes the stopwatch.
struct EndFocusIntent: FocusButtonIntent {
    static let title: LocalizedStringResource = "结束专注"
    static let description = IntentDescription("放弃正在进行的番茄（满 5 分钟的记下专注时长，不算番茄），或结束正计时。")
    static let isDiscoverable = false
    #if os(macOS)
    static let supportedModes: IntentModes = .foreground(.immediate)
    #endif

    init() {}

    #if os(iOS)
    func perform() async throws -> some IntentResult {
        await FocusRemote.perform(.end)
        return .result()
    }
    #else
    func perform() async throws -> some IntentResult & OpensIntent {
        await FocusRemote.perform(.end)
        return .result(opensIntent: OpenURLIntent(AppLink.focus.url()))
    }
    #endif
}

// MARK: - 跳过休息

struct SkipBreakIntent: FocusButtonIntent {
    static let title: LocalizedStringResource = "跳过休息"
    static let description = IntentDescription("结束这次休息；开了“自动开始下一个”时接着开始下一个番茄。")
    static let isDiscoverable = false
    #if os(macOS)
    static let supportedModes: IntentModes = .foreground(.immediate)
    #endif

    init() {}

    #if os(iOS)
    func perform() async throws -> some IntentResult {
        await FocusRemote.perform(.skipBreak)
        return .result()
    }
    #else
    func perform() async throws -> some IntentResult & OpensIntent {
        await FocusRemote.perform(.skipBreak)
        return .result(opensIntent: OpenURLIntent(AppLink.focus.url()))
    }
    #endif
}

// MARK: - The control's switch

/// The 专注 control (`Widgets/FocusControl.swift`): on starts a pomodoro
/// (or resumes a paused one), off pauses it (a break ends).
struct SetFocusRunningIntent: SetValueIntent, FocusButtonIntent {
    static let title: LocalizedStringResource = "专注"
    static let description = IntentDescription("打开开始一个番茄（暂停的接着计时），关掉暂停。")
    static let isDiscoverable = false
    #if os(macOS)
    static let supportedModes: IntentModes = .foreground(.immediate)
    #endif

    @Parameter(title: "专注中")
    var value: Bool

    init() {}

    #if os(iOS)
    func perform() async throws -> some IntentResult {
        await FocusRemote.perform(value ? .start : .pause)
        return .result()
    }
    #else
    func perform() async throws -> some IntentResult & OpensIntent {
        await FocusRemote.perform(value ? .start : .pause)
        return .result(opensIntent: OpenURLIntent(AppLink.focus.url()))
    }
    #endif
}
