// The assistant's settings on this device: on or off, our server or an
// OpenAI-compatible address of the person's own (with a model per tier and
// optional extra request fields per tier), and how many existing tasks one
// command may change before it asks first. Kept in UserDefaults, like
// `IntegrationPrefs`: signing out clears `key_values` (`SyncEngine`), and a
// key the person typed in shouldn't go with it. The key itself is in the
// keychain (`AIKeyStore`).
//
//     var config = AIConfig.load()
//     config.provider = .custom; config.customBaseURL = "https://api.deepseek.com/v1"
//     config.save()
//     let client = try makeLLMClient(config: config, account: account, keys: AIKeyStore.default())

import Foundation
import OpenTodoData
import OpenTodoDomain
import Synchronization

public struct AIConfig: Sendable, Hashable {
    public enum Provider: String, Sendable, Hashable, CaseIterable {
        /// Our server, with the sign-in; a daily limit.
        case server
        /// The person's own address and key; no limit.
        case custom
    }

    /// How many existing tasks one command changes without asking first.
    public static let defaultConfirmThreshold = 5

    public var enabled: Bool
    public var provider: Provider
    /// `https://api.deepseek.com/v1` and the like (`/chat/completions` is
    /// added).
    public var customBaseURL: String
    public var customFastModel: String
    /// Empty: the fast one.
    public var customSmartModel: String
    /// A JSON object merged into each fast / smart request body as it is
    /// (`{"thinking":{"type":"disabled"}}`, `{"temperature":0.3}` …). Empty
    /// or not an object: nothing.
    public var customFastExtra: String
    public var customSmartExtra: String
    /// More existing tasks than this in one command are shown first and
    /// changed only when confirmed; 0 asks before every change.
    public var confirmThreshold: Int

    public init(enabled: Bool = true, provider: Provider = .server, customBaseURL: String = "", customFastModel: String = "",
                customSmartModel: String = "", customFastExtra: String = "", customSmartExtra: String = "",
                confirmThreshold: Int = AIConfig.defaultConfirmThreshold) {
        self.enabled = enabled
        self.provider = provider
        self.customBaseURL = customBaseURL
        self.customFastModel = customFastModel
        self.customSmartModel = customSmartModel
        self.customFastExtra = customFastExtra
        self.customSmartExtra = customSmartExtra
        self.confirmThreshold = confirmThreshold
    }

    /// The address and a model are filled in (the key is checked apart).
    public var isCustomComplete: Bool {
        !customBaseURL.trimmingCharacters(in: .whitespaces).isEmpty && !customFastModel.trimmingCharacters(in: .whitespaces).isEmpty
    }

    /// The extra fields for `tier`, read; nil when the text is set but isn't
    /// a JSON object (the settings screen can say so).
    public func extra(for tier: LLMTier) -> JSONObject? {
        let text = (tier == .fast ? customFastExtra : customSmartExtra).trimmingCharacters(in: .whitespacesAndNewlines)
        if text.isEmpty { return JSONObject() }
        return JSONValue(parsing: text)?.object
    }

    // MARK: Stored

    public static func load(from defaults: UserDefaults = .standard) -> AIConfig {
        let threshold = defaults.object(forKey: AIPrefs.confirmThreshold) as? Int
        return AIConfig(
            enabled: defaults.object(forKey: AIPrefs.enabled) as? Bool ?? true,
            provider: defaults.string(forKey: AIPrefs.provider).flatMap(Provider.init(rawValue:)) ?? .server,
            customBaseURL: defaults.string(forKey: AIPrefs.customBaseURL) ?? "",
            customFastModel: defaults.string(forKey: AIPrefs.customFastModel) ?? "",
            customSmartModel: defaults.string(forKey: AIPrefs.customSmartModel) ?? "",
            customFastExtra: defaults.string(forKey: AIPrefs.customFastExtra) ?? "",
            customSmartExtra: defaults.string(forKey: AIPrefs.customSmartExtra) ?? "",
            confirmThreshold: max(threshold ?? defaultConfirmThreshold, 0)
        )
    }

    public func save(to defaults: UserDefaults = .standard) {
        defaults.set(enabled, forKey: AIPrefs.enabled)
        defaults.set(provider.rawValue, forKey: AIPrefs.provider)
        defaults.set(customBaseURL, forKey: AIPrefs.customBaseURL)
        defaults.set(customFastModel, forKey: AIPrefs.customFastModel)
        defaults.set(customSmartModel, forKey: AIPrefs.customSmartModel)
        defaults.set(customFastExtra, forKey: AIPrefs.customFastExtra)
        defaults.set(customSmartExtra, forKey: AIPrefs.customSmartExtra)
        defaults.set(confirmThreshold, forKey: AIPrefs.confirmThreshold)
    }
}

/// The UserDefaults keys of `AIConfig`.
public enum AIPrefs {
    /// Bool, default true.
    public static let enabled = "OTAIEnabled"
    /// `server` / `custom`, default server.
    public static let provider = "OTAIProvider"
    public static let customBaseURL = "OTAICustomBaseURL"
    public static let customFastModel = "OTAICustomFastModel"
    public static let customSmartModel = "OTAICustomSmartModel"
    public static let customFastExtra = "OTAICustomFastExtra"
    public static let customSmartExtra = "OTAICustomSmartExtra"
    /// Int, default 5.
    public static let confirmThreshold = "OTAIConfirmThreshold"
}

/// The person's consent to the OpenTodo server's AI: before the first
/// request through it, the app says what is sent where — what the person
/// says or types and the tasks the command needs, through the sync server
/// to DeepSeek — and nothing goes until they agree. Kept in UserDefaults
/// beside `AIConfig` (signing out doesn't take it back); 设置 → AI 助手
/// shows it and can take it back. Their own service (`.custom`) is theirs
/// to choose and needs none.
///
///     AIConsent.isGranted()        // makeLLMClient's default
///     AIConsent.grant()            // 同意 in the consent sheet
///     AIConsent.revoke()           // 设置 → AI 助手
public enum AIConsent {
    /// The model provider behind the OpenTodo server.
    public static let provider = "DeepSeek"
    /// The server the requests go through.
    public static let relay = "todo.liaoxingyi.com"
    /// Double (seconds since 1970): when the person agreed; absent: not yet,
    /// or taken back.
    public static let defaultsKey = "OTAIServerConsentAt"

    public static func grantedAt(in defaults: UserDefaults = .standard) -> Date? {
        guard let t = defaults.object(forKey: defaultsKey) as? Double else { return nil }
        return Date(timeIntervalSince1970: t)
    }

    public static func isGranted(in defaults: UserDefaults = .standard) -> Bool {
        grantedAt(in: defaults) != nil
    }

    public static func grant(in defaults: UserDefaults = .standard, at date: Date = Date()) {
        defaults.set(date.timeIntervalSince1970, forKey: defaultsKey)
    }

    public static func revoke(in defaults: UserDefaults = .standard) {
        defaults.removeObject(forKey: defaultsKey)
    }
}

/// Where the person's own API key is kept: the keychain, service
/// `<bundle id>.ai`, account `key`. Never the database: `KeyValueTokenStore`
/// is where the sign-in token falls back to, and the key would overwrite it.
public enum AIKeyStore {
    public static func keychain(bundleId: String = Bundle.main.bundleIdentifier ?? "com.liaoxingyi.opentodo",
                                dataProtection: Bool = true) -> KeychainTokenStore {
        KeychainTokenStore(service: bundleId + ".ai", account: "key", dataProtection: dataProtection)
    }

    /// The data-protection keychain; on macOS without its entitlement
    /// (Developer ID builds), the login keychain, as `defaultTokenStore`
    /// does. Nil when neither can be written: then no key can be kept.
    public static func `default`(bundleId: String = Bundle.main.bundleIdentifier ?? "com.liaoxingyi.opentodo") -> (any TokenStore)? {
        let keychain = keychain(bundleId: bundleId)
        #if os(macOS)
        let login = Self.keychain(bundleId: bundleId, dataProtection: false)
        if keychain.isUsable {
            if login.isUsable, let key = try? login.token(), (try? keychain.token()) == nil {
                try? keychain.setToken(key)
                try? login.setToken(nil)
            }
            return keychain
        }
        return login.isUsable ? login : nil
        #else
        return keychain.isUsable ? keychain : nil
        #endif
    }
}

/// A key kept in memory: tests and previews.
public final class InMemoryKeyStore: TokenStore {
    private let value: Mutex<String?>

    public init(_ key: String? = nil) { value = Mutex(key) }

    public func token() throws -> String? { value.withLock { $0 } }
    public func setToken(_ token: String?) throws { value.withLock { $0 = token } }
}

/// The client `config` calls for: through the server with `account`'s
/// sign-in, or the custom address with the key in `keys`. The server's
/// needs the person's consent (`consent`, `AIConsent`): `.needsConsent`
/// before they agreed, and the client asks again before each request, so
/// taking it back in 设置 stops the next one.
public func makeLLMClient(config: AIConfig, account: Account?, keys: (any TokenStore)?,
                          consent: @escaping @Sendable () -> Bool = { AIConsent.isGranted() },
                          session: URLSession = .shared) throws(AssistantError) -> OpenAICompatibleClient {
    guard config.enabled else { throw .notConfigured }
    switch config.provider {
    case .server:
        guard let account, !account.token.isEmpty else { throw .signedOut }
        guard consent() else { throw .needsConsent }
        return OpenAICompatibleClient(endpoint: .server(url: account.serverUrl, token: account.token), session: session,
                                      consent: consent)
    case .custom:
        guard config.isCustomComplete, let key = (try? keys?.token()) ?? nil, !key.isEmpty else { throw .notConfigured }
        return OpenAICompatibleClient(
            endpoint: .custom(
                baseURL: config.customBaseURL, key: key, fastModel: config.customFastModel.trimmingCharacters(in: .whitespaces),
                smartModel: config.customSmartModel.trimmingCharacters(in: .whitespaces),
                fastExtra: config.extra(for: .fast) ?? JSONObject(), smartExtra: config.extra(for: .smart) ?? JSONObject()
            ),
            session: session
        )
    }
}
