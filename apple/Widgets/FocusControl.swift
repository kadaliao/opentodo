// 专注: a switch for Control Center, the lock screen and the Action button
// (iOS 18+), and Control Center / the menu bar (macOS 26). On while a
// pomodoro, a break or the stopwatch runs; turning it on starts a pomodoro
// (a paused one carries on), off pauses it (a break ends). The intent runs
// in the app's process on its timer (`SetFocusRunningIntent`); the value
// is read from the timer the app saved and caught up here
// (`focusControlValue`). The app reloads the control whenever the timer
// changes (`FocusSystem`).

import AppIntents
import OpenTodoSystem
import SwiftUI
import WidgetKit

struct FocusControl: ControlWidget {
    static let kind = "focus"

    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: Self.kind, provider: FocusControlProvider()) { value in
            ControlWidgetToggle(isOn: value.isOn, action: SetFocusRunningIntent()) {
                Label("专注", systemImage: "timer")
            } valueLabel: { isOn in
                Label(value.title, systemImage: isOn ? "timer" : "play.fill")
            }
            .tint(WidgetLook.accent)
        }
        .displayName("专注")
        .description("打开开始一个番茄，关掉暂停。")
    }
}

struct FocusControlProvider: ControlValueProvider {
    var previewValue: FocusControlValue { FocusControlValue(isOn: false, title: "开始专注") }

    func currentValue() async throws -> FocusControlValue {
        let timer = await WidgetStore.focusTimer(WidgetStore.open())
        return focusControlValue(timer, now: Int((Date.now.timeIntervalSince1970 * 1000).rounded()))
    }
}
