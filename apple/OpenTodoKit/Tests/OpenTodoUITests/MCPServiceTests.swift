// `MCPService`: off and read-only until the person says otherwise, the
// token in its store and nowhere else, the port taken, a restart.

#if os(macOS)
import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import OpenTodoSystem
import Testing
@testable import OpenTodoUI

@Suite struct MCPServiceTests {
    private struct Locked: TokenStore, Error {
        func token() throws -> String? { throw self }
        func setToken(_ token: String?) throws { throw self }
    }

    /// A UserDefaults of the test's own.
    private func withDefaults(_ body: (UserDefaults) async throws -> Void) async throws {
        let name = "ot-mcp-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        try await body(defaults)
    }

    private func service(_ db: AppDatabase, _ defaults: UserDefaults?, _ store: (any TokenStore)?) async throws -> MCPService {
        var choices = defaults.map(MCPChoices.init) ?? MCPChoices()
        if choices.port == MCPServer.defaultPort { // not the one the app itself may have
            choices.port = try #require(await MCPServer.freePort(from: .random(in: 50000...60000)))
        }
        let s = MCPService(repo: TaskRepo(db), version: "1.2.3", choices: choices, defaults: defaults, tokenStore: { store })
        await s.settled()
        return s
    }

    /// Calls a tool the way an agent given `config` would: the status (0:
    /// nobody there) and what came back.
    private func call(_ config: String?, _ name: String, _ args: String = "{}") async throws -> (Int, JSONValue?) {
        let config = try #require(config)
        let server = try #require(JSONValue(parsing: config)?["mcpServers"]?["opentodo"])
        var r = URLRequest(url: try #require(server["url"]?.stringValue.flatMap(URL.init(string:))))
        r.httpMethod = "POST"
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.setValue(server["headers"]?["Authorization"]?.stringValue, forHTTPHeaderField: "Authorization")
        r.httpBody = Data(#"{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"\#(name)","arguments":\#(args)}}"#.utf8)
        let configuration = URLSessionConfiguration.ephemeral
        configuration.connectionProxyDictionary = [:]
        guard let (data, response) = try? await URLSession(configuration: configuration).data(for: r) else { return (0, nil) }
        return ((response as? HTTPURLResponse)?.statusCode ?? 0, JSONValue(parsing: String(decoding: data, as: UTF8.self)))
    }

    @Test func offByDefault() async throws {
        try await withDefaults { defaults in
            let store = InMemoryKeyStore()
            let s = try await service(.inMemory(), defaults, store)
            #expect(!s.choices.isOn && !s.choices.canWrite && !s.isRunning && s.config == nil)
            #expect(try store.token() == nil) // nothing made with nothing on
        }
    }

    @Test func onAndOff() async throws {
        try await withDefaults { defaults in
            let db = try AppDatabase.inMemory(), store = InMemoryKeyStore()
            let s = try await service(db, defaults, store)
            s.setOn(true)
            await s.settled()
            var config = s.config
            let first = try #require(try store.token())
            #expect(s.isRunning && first.count >= 40 && config?.contains(first) == true)
            #expect(try await call(config, "list_lists").0 == 200)

            // Reading only, until the person says otherwise; from the next
            // call on.
            let one = #"{"tasks":[{"title":"从外面来的"}]}"#
            #expect(try await call(config, "create_tasks", one).1?["result"]?["isError"] == .bool(true))
            s.setCanWrite(true)
            #expect(try await call(config, "create_tasks", one).1?["result"]?["isError"] == .bool(false))
            s.setCanWrite(false)
            #expect(try await call(config, "create_tasks", one).1?["result"]?["isError"] == .bool(true))
            #expect(try await db.readTaskData().tasks.filter { $0.title == "从外面来的" }.count == 1)

            // Another token: the old configuration is out.
            #expect(await s.renewToken())
            #expect(try await call(config, "list_lists").0 == 401)
            config = s.config
            #expect(try await call(config, "list_lists").0 == 200)

            s.setOn(false)
            await s.settled()
            #expect(try await call(config, "list_lists").0 == 0)
            #expect(s.config == nil && !s.isRunning)
            // The token is in its store and nowhere else.
            let token = try #require(try store.token())
            #expect(token != first && !defaults.dictionaryRepresentation().description.contains(token))
            #expect(try db.getValueNow(Keys.token) == nil)
        }
    }

    /// Switched back and forth, it ends where the last one says.
    @Test func theLastSwitchCounts() async throws {
        let s = try await service(.inMemory(), nil, InMemoryKeyStore())
        for on in [true, false, true, false, true] { s.setOn(on) }
        await s.settled()
        #expect(s.isRunning && s.problem == nil)
        for on in [false, true, false] { s.setOn(on) }
        await s.settled()
        #expect(!s.isRunning && s.problem == nil)
    }

    /// Opened again, the choices, the port and the token are the same: an
    /// agent's configuration goes on working.
    @Test func afterARestart() async throws {
        try await withDefaults { defaults in
            let db = try AppDatabase.inMemory(), store = InMemoryKeyStore()
            let s = try await service(db, defaults, store)
            s.setOn(true)
            s.setCanWrite(true)
            await s.settled()
            let config = s.config, kept = MCPChoices(defaults)
            #expect(kept == s.choices)
            s.setOn(false) // lets go of the port, as quitting does
            await s.settled()
            kept.save(to: defaults)
            let again = try await service(db, defaults, store)
            #expect(again.isRunning && again.choices.canWrite && again.config == config)
            #expect(try await call(config, "list_lists").0 == 200)
            again.setOn(false)
            await again.settled()
        }
    }

    /// Without a keychain agents can't connect; another try may do.
    @Test func noKeychain() async throws {
        for store in [nil, Locked()] as [(any TokenStore)?] {
            let s = try await service(.inMemory(), nil, store)
            s.setOn(true)
            await s.settled()
            #expect(!s.isRunning && s.problem == .keychain && s.config == nil && s.problem?.fix == "重试")
            #expect(await !s.renewToken())
            s.setOn(false)
            await s.settled()
            #expect(s.problem == nil)
        }
    }

    @Test func portTaken() async throws {
        try await withDefaults { defaults in
            let other = try await MCPServer.start(port: 0, MCPOptions(name: "", title: "", version: "", instructions: "", token: "x", tools: []) { _, _ in ("", true) })
            defaults.set(Int(other.port), forKey: IntegrationPrefs.mcpPortKey)
            let s = try await service(.inMemory(), defaults, InMemoryKeyStore())
            s.setOn(true)
            await s.settled()
            #expect(!s.isRunning && s.problem == .portTaken(other.port) && s.problem?.text.contains("\(other.port)") == true)
            #expect(s.problem?.fix == "换一个端口")
            await s.fix()
            #expect(s.isRunning && s.problem == nil && s.choices.port != other.port)
            #expect(MCPChoices(defaults).port == s.choices.port)
            #expect(s.config?.contains(":\(s.choices.port)/mcp") == true)
            s.setOn(false)
            await s.settled()
            await other.stop()
        }
    }

    /// A scripted run touches nothing of the person's.
    @Test func debugLaunch() async throws {
        let db = try AppDatabase.inMemory()
        let services = AppServices(database: db, tokens: KeyValueTokenStore(db), reminderBackend: MemoryReminderBackend())
        let off = MCPService.forLaunch(services, debug: DebugLaunch(arguments: ["app", "-OTDatabasePath", "x.sqlite"]))
        await off.settled()
        #expect(!off.choices.isOn && !off.isRunning)
        let port = try #require(await MCPServer.freePort(from: .random(in: 50000...60000)))
        let launch = DebugLaunch(arguments: ["app", "-OTDatabasePath", "x.sqlite", "-OTMCPToken", "abc", "-OTMCPPort", "\(port)", "-OTMCPWrite", "yes"])
        #expect(launch.problems.isEmpty)
        let on = MCPService.forLaunch(services, debug: launch)
        await on.settled()
        #expect(on.isRunning && on.choices.canWrite && on.url == "http://127.0.0.1:\(port)/mcp" && on.config?.contains("Bearer abc") == true)
        on.setOn(false)
        await on.settled()
        #expect(DebugLaunch(arguments: ["app", "-OTMCPPort", "0", "-OTMCPWrite", "1"]).problems.count == 2)
    }
}
#endif
