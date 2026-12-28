// macOS: the parts of the app that live outside its windows — the menu bar
// window, the global quick-add shortcut with its panel, the AI
// assistant's shortcut, and the server agents connect to (`MCPService`,
// which needs no model). The others share one `AppModel` (the "accessory" model,
// on the same database as the windows; the app's `AppServices`), made when
// first needed.
//
// The app shell calls `SystemServices.shared.start(services:debug:)` once at launch
// and adds `MenuBarScene()` to its scenes.
//
// The two shortcuts (设置 → 快速添加) each have a status: registered, off,
// taken by another app, or the same keys as the other one (`HotKeyPlan`:
// quick add keeps them). The assistant's key is hold-to-talk
// (`PushToTalk`): what it does is up to whoever sets the callbacks —
//
//     SystemServices.shared.onAssistantTap = { … open the command bar … }
//     SystemServices.shared.onAssistantHoldBegan = { … start listening … }
//     SystemServices.shared.onAssistantHoldEnded = { … stop and send … }
//
// Unset, a tap or a hold does nothing; `start` sets them to the global
// assistant panel (`AssistantPanelController`). A scripted debug run (with
// `-OTDatabasePath`) registers neither shortcut.

#if os(macOS)
import AppKit
import OpenTodoSystem
import SwiftUI

@MainActor @Observable
public final class SystemServices {
    public static let shared = SystemServices()

    /// What became of the quick-add shortcut.
    public private(set) var quickAddHotKeyStatus: HotKeyStatus = .off
    /// What became of the assistant's shortcut.
    public private(set) var assistantHotKeyStatus: HotKeyStatus = .off

    /// What lets agents on this Mac connect (设置 › AI 助手).
    private(set) var mcp: MCPService?

    /// The assistant's key, tapped (let go within 0.3 s).
    @ObservationIgnored public var onAssistantTap: (@MainActor () -> Void)?
    /// The assistant's key held 0.3 s: start listening.
    @ObservationIgnored public var onAssistantHoldBegan: (@MainActor () -> Void)?
    /// The assistant's key let go after a hold: stop listening and send.
    @ObservationIgnored public var onAssistantHoldEnded: (@MainActor () -> Void)?

    @ObservationIgnored private var debug: DebugLaunch?
    @ObservationIgnored private var services: AppServices?
    @ObservationIgnored private var hotKeys: [HotKeyRole: GlobalHotKey] = [:]
    @ObservationIgnored private var applied: HotKeyPlan?
    @ObservationIgnored private var pushToTalk = PushToTalk()
    @ObservationIgnored private var defaultsObserver: (any NSObjectProtocol)?
    @ObservationIgnored private var _model: AppModel?

    private init() {}

    /// Registers the shortcut and follows changes to it in 设置, and starts
    /// the server for agents when it's on. `services`
    /// are the app's (the one database, repository and settings).
    public func start(services: AppServices, debug: DebugLaunch?) {
        guard defaultsObserver == nil else { return }
        self.services = services
        self.debug = debug
        AssistantPanelController.shared.install()
        mcp = .forLaunch(services, debug: debug)
        updateHotKeys()
        defaultsObserver = NotificationCenter.default.addObserver(
            forName: UserDefaults.didChangeNotification, object: nil, queue: .main
        ) { _ in
            MainActor.assumeIsolated { SystemServices.shared.updateHotKeys() }
        }
    }

    /// The model the menu bar window and the panel use, on the app's
    /// services. Its view is 收集箱, so quick add without a date goes to the
    /// inbox.
    public var model: AppModel {
        if let _model { return _model }
        let services = self.services ?? AppModel.launchServices(debug)
        self.services = services
        let model = AppModel(repo: services.repo, settings: services.settings, services: services)
        model.select(.smart(.inbox))
        model.assistant.isAccessory = true
        let debug = self.debug
        model.assistant.makeVoice = { VoiceCapture.forLaunch(debug) }
        if case .system("quickpanel")? = debug?.open { model.taskList.prefill = debug?.quickAddText }
        _model = model
        SystemSync.shared.register(model)
        Task { await model.start() }
        return model
    }

    /// Registers what 设置 asks for, after a change there.
    private func updateHotKeys() {
        // Scripted debug runs (screenshots, on a database of their own)
        // leave the person's keyboard alone.
        let scripted = debug?.databasePath != nil
        let plan = HotKeyPlan(quickAdd: scripted ? nil : IntegrationPrefs.hotKey(),
                              assistant: scripted ? nil : IntegrationPrefs.assistantHotKey())
        guard plan != applied else { return }
        let changed = HotKeyRole.allCases.filter { applied?[$0] != plan[$0] || applied == nil }
        // Let go of the old ones first: the new quick-add keys may be the
        // assistant's old ones.
        for role in changed {
            hotKeys[role]?.invalidate()
            hotKeys[role] = nil
            if role == .assistant { assistantKeyGone() }
        }
        for role in changed {
            guard let key = plan[role] else { continue }
            hotKeys[role] = switch role {
            case .quickAdd:
                GlobalHotKey(key, role: .quickAdd) { [weak self] in
                    guard let self else { return }
                    QuickAddPanelController.shared.toggle(model: self.model)
                }
            case .assistant:
                GlobalHotKey(key, role: .assistant,
                             onPress: { [weak self] in self?.assistantKeyDown() },
                             onRelease: { [weak self] in self?.assistantKeyUp() })
            }
        }
        applied = plan
        quickAddHotKeyStatus = plan.status(.quickAdd, registered: hotKeys[.quickAdd] != nil)
        assistantHotKeyStatus = plan.status(.assistant, registered: hotKeys[.assistant] != nil)
    }

    // MARK: Hold to talk

    private var uptime: TimeInterval { ProcessInfo.processInfo.systemUptime }

    private func assistantKeyDown() {
        guard !pushToTalk.isDown else { return } // auto-repeat
        pushToTalk.press(at: uptime)
        guard let deadline = pushToTalk.holdDeadline else { return }
        let wait = max(0, deadline - uptime)
        Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(wait))
            guard let self else { return }
            if let event = self.pushToTalk.timerFired(at: self.uptime) { self.deliver(event) }
        }
    }

    private func assistantKeyUp() {
        if let event = pushToTalk.release(at: uptime) { deliver(event) }
    }

    /// The assistant's key was unregistered: a hold under way ends there.
    private func assistantKeyGone() {
        let wasHolding = pushToTalk.isHolding
        pushToTalk.reset()
        if wasHolding { deliver(.holdEnded) }
    }

    private func deliver(_ event: PushToTalk.Event) {
        switch event {
        case .tap: onAssistantTap?()
        case .holdBegan: onAssistantHoldBegan?()
        case .holdEnded: onAssistantHoldEnded?()
        }
    }
}
#endif
