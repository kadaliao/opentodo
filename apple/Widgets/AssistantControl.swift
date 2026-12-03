// “和 OpenTodo 说”: a control for Control Center, the lock screen and the
// Action button (iOS), and Control Center / the menu bar (macOS 26). A
// press opens the app with the AI assistant listening — tap mode, sent
// after 1.5 s of quiet (`ListenToAssistantIntent`, `opentodo://assistant?listen=1`).

import AppIntents
import SwiftUI
import WidgetKit

struct AssistantControl: ControlWidget {
    static let kind = "assistant"

    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: Self.kind) {
            ControlWidgetButton(action: ListenToAssistantIntent()) {
                Label("和 OpenTodo 说", systemImage: "mic.fill")
            }
        }
        .displayName("和 OpenTodo 说")
        .description("打开 OpenTodo 并开始听，说完停一下就交给 AI 助手。")
    }
}
