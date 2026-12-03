// Siri's and Shortcuts' “用 OpenTodo 记一下” on the app's side: the intent
// (`App/AssistantIntent.swift`) runs in the app's own process — launched
// in the background if it isn't running — so it uses the app's
// `AppServices` (the app shell hands them over at launch, `register`)
// rather than a database of its own like the extensions: the keychain's
// sign-in and custom key are readable here, the windows, widgets and
// Spotlight see the writes at once (one database pool), and reminders are
// scheduled before the process may be suspended (`scheduleNow`).
//
//     BackgroundAssistant.register(services)                  // OpenTodoApp.init
//     let outcome = await BackgroundAssistant.run("明天下午3点开会")
//     outcome.reply                                           // what Siri says
//
// The command itself — no bridge, no view, confirmations and questions
// left to the app, 收集箱 when the assistant can't be used — is
// `BackgroundCommand` (OpenTodoAssistant).

import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain

public enum BackgroundAssistant {
    /// The app's services; nil until the app shell registered them.
    public private(set) static var services: AppServices?

    public static func register(_ services: AppServices) {
        self.services = services
    }

    /// Runs `text` with the registered services; without them (can't
    /// happen in the app) says to open the app.
    public static func run(_ text: String) async -> BackgroundOutcome {
        guard let services else { return .failed(reply: "请先打开一次 OpenTodo") }
        return await run(text, services: services)
    }

    /// Runs `text` on `services`, with the database awake for it (on iOS
    /// the app may be in the background, its database suspended), then
    /// hands reminders over at once. `makeClient`, `config` and `now` are
    /// for tests; by default the client is made from the settings and the
    /// signed-in account, as the panel makes it.
    public static func run(
        _ text: String,
        services: AppServices,
        config: AIConfig = AIConfig.load(),
        makeClient: @escaping (AIConfig, Account?) throws -> any LLMClient = { config, account in
            try makeLLMClient(config: config, account: account, keys: AIKeyStore.default())
        },
        now: Date = Date(),
        timeout: Duration = BackgroundCommand.defaultTimeout
    ) async -> BackgroundOutcome {
        await services.lifecycle.awake("用 OpenTodo 记一下") {
            let account = try? await Account.load(services.database, tokens: services.tokens)
            let data = (try? await services.database.readTaskData()) ?? .empty
            let tz = services.repo.timeZone
            let settings = services.settings.settings
            let context = AssistantContext(
                data: data, now: LocalDateTime(now, in: tz), timeZone: tz,
                modules: FeatureModule.allCases.filter { settings.isOn($0) })
            let outcome = await BackgroundCommand.run(
                text, makeClient: { try makeClient(config, account) }, repo: services.repo, config: config,
                context: context, defaults: settings.defaults, timeout: timeout)
            await services.reminders.scheduleNow()
            return outcome
        }
    }
}
