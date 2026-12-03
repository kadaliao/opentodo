// “和 OpenTodo 说”: the control-centre / lock-screen control's action
// (`Widgets/AssistantControl.swift`). It brings the app to the front and
// opens `opentodo://assistant?listen=1` — the AI assistant's panel,
// listening at once, sending after 1.5 s of quiet (`SystemIntegration`'s
// `openAssistant`). Here in Intents/ because the control (in the widget
// extension) names it and the app runs it: being foreground-only, it runs
// in the app's process.

import AppIntents
import Foundation
import OpenTodoSystem

struct ListenToAssistantIntent: AppIntent {
    static let title: LocalizedStringResource = "和 OpenTodo 说"
    static let description = IntentDescription("打开 OpenTodo 并开始听，说完停一下就交给 AI 助手。")
    /// The app in front before `perform`.
    static let supportedModes: IntentModes = .foreground(.immediate)

    init() {}

    func perform() async throws -> some IntentResult & OpensIntent {
        .result(opensIntent: OpenURLIntent(AppLink.assistant(listen: true).url()))
    }
}
