// “用 OpenTodo 记一下”: Siri and Shortcuts hand a sentence to the AI
// assistant, which runs a whole turn in the background without opening the
// app, and Siri reads back the model's last words.
//
// It lives in the app target, not Intents/: Intents/ is also built into the
// widget extension, which can't read the sign-in token or the custom key in
// the app's keychain. In the app's process it runs on the app's own
// services (`BackgroundAssistant`, OpenTodoUI), so reminders for what it
// adds are scheduled right away. The command's rules (no confirmations or
// questions here, 收集箱 when the assistant can't be used) are
// `BackgroundCommand` in OpenTodoAssistant, which has the tests.
//
// What waits for the person — a batch to confirm, a question, suggestions
// to take — isn't done here: Siri says so and offers to open the app
// (`continueInForeground`), where the panel opens with the words in its
// field (`opentodo://assistant?text=…`) to send again.

import AppIntents
import Foundation
import OpenTodoAssistant
import OpenTodoSystem
import OpenTodoUI
import WidgetKit
#if os(macOS)
import AppKit
#else
import UIKit
#endif

struct AssistantCommandIntent: AppIntent {
    static let title: LocalizedStringResource = "用 OpenTodo 记一下"
    static let description = IntentDescription(
        "说一句要做的事，AI 助手在后台建任务、改日期、整理清单，不用打开应用。AI 用不了时，原话存进收集箱。")
    /// In the background; to the app only when the person says so.
    static let supportedModes: IntentModes = [.background, .foreground(.dynamic)]

    @Parameter(title: "内容", requestValueDialog: "要记什么？")
    var text: String

    static var parameterSummary: some ParameterSummary {
        Summary("用 OpenTodo 记一下“\(\.$text)”")
    }

    init() {}

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let words = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !words.isEmpty else { throw $text.needsValueError("要记什么？") }
        let outcome = await BackgroundAssistant.run(words)
        WidgetCenter.shared.reloadAllTimelines()
        guard case .needsApp(let reply) = outcome, systemContext.currentMode.canContinueInForeground else {
            return .result(dialog: "\(outcome.reply)")
        }
        // Throws when the person says no; Siri ends there.
        try await continueInForeground("\(reply)要打开 OpenTodo 吗？", alwaysConfirm: true)
        open(AppLink.assistant(text: words).url())
        return .result(dialog: "已在 OpenTodo 里打开")
    }

    /// The app's own link, now that it's in front: the window opens the
    /// assistant's panel (`SystemIntegration`).
    @MainActor
    private func open(_ url: URL) {
        #if os(macOS)
        NSWorkspace.shared.open(url)
        #else
        UIApplication.shared.open(url)
        #endif
    }
}
