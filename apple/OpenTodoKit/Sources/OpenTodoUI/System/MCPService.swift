// 设置 › AI 助手 › 外部 agent（MCP） (macOS): agents on this Mac (Claude
// Code, Codex, Cursor…) read the tasks and, once the person allows it,
// change them. `MCPServer` is the server, `ExternalTools` what it runs;
// docs/mcp.md has the rules. `SystemServices` makes the one there is at
// launch, so agents reach it with every window closed.
//
//     service.setOn(true)       // agents may connect (off by default)
//     service.setCanWrite(true) // and change things (off by default)
//     service.config            // what goes on the clipboard
//
// Where things are kept: the switches and the port in UserDefaults
// (`IntegrationPrefs`: this Mac's, not synced), the token in the keychain,
// never in the database or a log. Where the keychain can't be used, agents
// can't connect.
//
// The setters return at once; what takes time (the keychain, starting and
// stopping) follows, one thing at a time, towards what is wanted by then
// (`apply`).

#if os(macOS)
import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import OpenTodoSystem

@Observable
public final class MCPService {
    /// Why agents can't connect though they may.
    enum Problem: Equatable {
        /// The keychain can't be read or written.
        case keychain
        case portTaken(UInt16)
        /// Those after it are taken too.
        case noPort
        case failed(String)

        var text: String {
            switch self {
            case .keychain: "没能从钥匙串读写令牌，解锁后再试。"
            case .portTaken(let port): "端口 \(port) 被别的程序占用了，agent 连不上。"
            case .noPort: "附近的端口都被占用了，过一会儿再试。"
            case .failed(let why): "没能启动：\(why)"
            }
        }

        /// What the button beside it says.
        var fix: String {
            switch self {
            case .portTaken, .noPort: "换一个端口"
            case .keychain, .failed: "重试"
            }
        }
    }

    private(set) var choices: MCPChoices
    /// Agents can connect.
    private(set) var isRunning = false
    private(set) var problem: Problem?

    @ObservationIgnored private let tools: ExternalTools
    @ObservationIgnored private let version: String
    /// Where the choices are kept; nil: nowhere.
    @ObservationIgnored private let defaults: UserDefaults?
    /// Asked off the main thread: finding out which keychain works takes
    /// writing to it.
    @ObservationIgnored private let tokenStore: @Sendable () -> (any TokenStore)?
    @ObservationIgnored private var token: String?
    @ObservationIgnored private var server: MCPServer?
    /// Counts the servers started, to tell whose failure is reported.
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var work: Task<Void, Never>?

    init(repo: TaskRepo, clock: @escaping @Sendable () -> Date = { Date() }, version: String, choices: MCPChoices,
         defaults: UserDefaults?, tokenStore: @escaping @Sendable () -> (any TokenStore)?) {
        tools = ExternalTools(repo: repo, clock: clock)
        self.version = version
        self.choices = choices
        self.defaults = defaults
        self.tokenStore = tokenStore
        if choices.isOn { enqueue { await self.apply() } }
    }

    /// The app's. A scripted debug run (`-OTDatabasePath`) keeps everything
    /// in memory and lets agents in only with `-OTMCPToken`.
    static func forLaunch(_ services: AppServices, debug: DebugLaunch?) -> MCPService {
        let version = AboutInfo.version(Bundle.main.infoDictionary)
        guard let debug, debug.databasePath != nil else {
            return MCPService(repo: services.repo, version: version, choices: MCPChoices(.standard), defaults: .standard,
                              tokenStore: { KeychainTokenStore.usable(service: mcpKeychainService, account: "token") })
        }
        var choices = MCPChoices()
        choices.isOn = debug.mcpToken != nil
        choices.canWrite = debug.mcpWrite
        choices.port = debug.mcpPort ?? choices.port
        let store = InMemoryKeyStore(debug.mcpToken)
        let tz = services.repo.timeZone
        let pinned = debug.timeOfDay.map { LocalDateTime(Day.today(in: tz), minute: $0).date(in: tz) }
        return MCPService(repo: services.repo, clock: { pinned ?? Date() }, version: version, choices: choices, defaults: nil, tokenStore: { store })
    }

    // MARK: Choices

    /// Lets agents connect, or no longer.
    func setOn(_ on: Bool) {
        choices.isOn = on
        choicesChanged()
    }

    /// 允许修改: it counts from the next call on.
    func setCanWrite(_ on: Bool) {
        choices.canWrite = on
        choicesChanged()
    }

    private func choicesChanged() {
        if let defaults { choices.save(to: defaults) }
        enqueue { await self.apply() }
    }

    /// Tries again after a `problem`: on another port when this one is
    /// taken.
    func fix() async {
        await enqueue {
            let isTaken = switch self.problem {
            case .portTaken, .noPort: true
            default: false
            }
            if isTaken {
                var free = await MCPServer.freePort(from: self.choices.port &+ 1)
                if free == nil { free = await MCPServer.freePort(from: MCPServer.defaultPort) }
                guard let free else { return self.problem = .noPort }
                self.choices.port = free
                if let defaults = self.defaults { self.choices.save(to: defaults) }
            }
            await self.apply()
        }.value
    }

    /// Makes a new token: whoever has the old one is out. False when it
    /// couldn't be kept (the old one goes on).
    func renewToken() async -> Bool {
        var renewed = false
        await enqueue {
            let store = self.tokenStore
            let new = await Task.detached { () -> String? in
                let new = Self.newToken()
                guard let store = store(), (try? store.setToken(new)) != nil else { return nil }
                return new
            }.value
            guard let new else { return }
            renewed = true
            self.token = new
            await self.stopServer()
            await self.apply()
        }.value
        return renewed
    }

    // MARK: Connecting

    var url: String { MCPServer.url(port: choices.port) }

    /// What an agent's settings need to connect, token and all, as the JSON
    /// most of them read; nil while it isn't running. For the clipboard only.
    var config: String? {
        guard isRunning, let server, let token else { return nil }
        return """
        {
          "mcpServers": {
            "opentodo": {
              "type": "http",
              "url": \(JSONValue.string(server.url).encoded()),
              "headers": {
                "Authorization": \(JSONValue.string("Bearer \(token)").encoded())
              }
            }
          }
        }
        """
    }

    // MARK: Work

    /// Runs `job` after what is under way.
    @discardableResult
    private func enqueue(_ job: @escaping () async -> Void) -> Task<Void, Never> {
        let before = work
        let task = Task {
            await before?.value
            await job()
        }
        work = task
        return task
    }

    /// Until nothing is under way.
    func settled() async {
        while let task = work {
            await task.value
            if work == task { work = nil }
        }
    }

    /// Brings the server to what `choices` want.
    private func apply() async {
        if let server, !choices.isOn || server.port != choices.port { await stopServer() }
        problem = choices.isOn && server == nil ? await listen() : nil
        isRunning = server != nil
    }

    private func stopServer() async {
        let old = server
        generation += 1
        server = nil
        isRunning = false
        await old?.stop()
    }

    /// Starts the server, or says why not.
    private func listen() async -> Problem? {
        if token == nil { token = await Self.loadToken(tokenStore) }
        guard let token else { return .keychain }
        let port = choices.port
        let options = MCPOptions(name: "opentodo", title: "OpenTodo", version: version, instructions: ExternalTools.instructions, token: token,
                                 tools: ExternalTool.all.map(\.json)) { [tools, weak self] name, args in
            let r = await tools.call(name, args, canWrite: self?.choices.canWrite ?? false)
            return (r.text, r.isError)
        }
        generation += 1
        let started = generation
        do {
            server = try await MCPServer.start(port: port, options) { [weak self] in
                Task { @MainActor in self?.ended(started) }
            }
            return nil
        } catch {
            switch error {
            case .portTaken: return .portTaken(port)
            case .failed(let why): return .failed(why)
            }
        }
    }

    /// The system ended the server started as `which`.
    private func ended(_ which: Int) {
        enqueue {
            guard which == self.generation else { return }
            await self.stopServer()
            if self.choices.isOn { self.problem = .failed("系统停掉了它") }
        }
    }

    /// The token kept, made the first time; nil when it can't be.
    @concurrent private nonisolated static func loadToken(_ store: @Sendable () -> (any TokenStore)?) async -> String? {
        guard let store = store() else { return nil }
        do {
            if let token = try store.token(), !token.isEmpty { return token }
            let new = newToken()
            try store.setToken(new)
            return new
        } catch {
            return nil
        }
    }

    /// 256 random bits, as fits in a header.
    nonisolated static func newToken() -> String {
        var random = SystemRandomNumberGenerator()
        let bytes = (0..<32).map { _ in UInt8.random(in: .min ... .max, using: &random) }
        return Data(bytes).base64EncodedString()
            .replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}

/// The token's service in the keychain, under the app's bundle id.
private nonisolated let mcpKeychainService = (Bundle.main.bundleIdentifier ?? "com.liaoxingyi.opentodo") + ".mcp"

/// What is chosen in 设置, kept in UserDefaults.
struct MCPChoices: Equatable {
    var isOn = false
    var canWrite = false
    var port = MCPServer.defaultPort

    init() {}

    init(_ defaults: UserDefaults) {
        isOn = defaults.bool(forKey: IntegrationPrefs.mcpOnKey)
        canWrite = defaults.bool(forKey: IntegrationPrefs.mcpCanWriteKey)
        if let kept = UInt16(exactly: defaults.integer(forKey: IntegrationPrefs.mcpPortKey)), kept > 0 { port = kept }
    }

    func save(to defaults: UserDefaults) {
        defaults.set(isOn, forKey: IntegrationPrefs.mcpOnKey)
        defaults.set(canWrite, forKey: IntegrationPrefs.mcpCanWriteKey)
        defaults.set(port == MCPServer.defaultPort ? nil : Int(port), forKey: IntegrationPrefs.mcpPortKey)
    }
}
#endif
