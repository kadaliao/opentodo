// macOS: the assistant over every app, from its global shortcut (⌃⇧Space,
// 设置 → 快速添加) and the menu bar window's microphone. A floating panel
// that doesn't bring OpenTodo forward (`NSPanel`, non-activating, like the
// quick-add panel), showing the same `AssistantPanel` as ⌘K in a window, on
// the menu bar's invisible model (`SystemServices.shared.model`): there is
// no window behind it, so no context chip, no toast and no ⌘Z (the card's
// own 撤销全部 does it), and opening a task or a view goes through an
// `opentodo://` link to the main window.
//
//   tap the shortcut      the command line, to type (again: closes it)
//   hold it               the panel shows and listens; let go to send
//   menu bar microphone   the panel listens; it sends once you stop talking
//
// A finished command's card stays; once the pointer is away from it for 4
// seconds it fades out. Esc (with nothing to cancel) closes it, and so does
// a click elsewhere while nothing has been asked yet. Its top edge stays put
// as it grows.

#if os(macOS)
import AppKit
import OpenTodoAssistant
import OpenTodoSystem
import SwiftUI

@MainActor
final class AssistantPanelController {
    static let shared = AssistantPanelController()

    /// How long a result stays once the pointer is away from it.
    static let lingering: Duration = .seconds(4)

    private var panel: AssistantNSPanel?
    private var fade: Task<Void, Never>?
    private var hovering = false

    private var model: AppModel { SystemServices.shared.model }
    private var assistant: AssistantModel { model.assistant }

    /// Takes the assistant's shortcut. Called once at launch.
    func install() {
        let services = SystemServices.shared
        services.onAssistantTap = { [weak self] in self?.toggleTyping() }
        services.onAssistantHoldBegan = { [weak self] in self?.beginHold() }
        services.onAssistantHoldEnded = { [weak self] in self?.endHold() }
    }

    private var enabled: Bool { AIConfig.load().enabled }

    var isVisible: Bool { panel?.isVisible == true }

    /// The shortcut tapped: the command line, or closed again.
    func toggleTyping() {
        guard enabled else { return }
        if let panel, panel.isVisible, panel.isKeyWindow, !assistant.isRunning {
            close()
            return
        }
        show(key: true)
        assistant.requestFocus()
    }

    /// The shortcut held: listen until it's let go.
    func beginHold() {
        guard enabled else { return }
        show(key: false)
        assistant.startListening(endsBySilence: false)
    }

    func endHold() {
        assistant.stopListening()
    }

    /// The menu bar's microphone: listen, sending once the person stops.
    func listen() {
        guard enabled else { return }
        show(key: true)
        assistant.startListening(endsBySilence: true)
    }

    /// A button's request (the menu bar window's 下一步做什么): the panel,
    /// on the assistant's answer.
    func ask(_ request: (sent: String, shown: String)) {
        guard enabled else { return }
        show(key: true)
        assistant.ask(request.sent, shown: request.shown)
    }

    func show(key: Bool) {
        fade?.cancel()
        let assistant = self.assistant
        assistant.isAccessory = true
        assistant.onTurnFinished = { [weak self] in self?.scheduleFade() }
        assistant.onRequestClose = { [weak self] in self?.scheduleFade(after: .seconds(1)) }
        let panel = self.panel ?? make()
        self.panel = panel
        if !panel.isVisible {
            if let host = panel.contentView { panel.setContentSize(host.fittingSize) }
            let screen = NSScreen.screens.first { NSMouseInRect(NSEvent.mouseLocation, $0.frame, false) } ?? NSScreen.main
            if let frame = screen?.visibleFrame {
                panel.topY = frame.minY + frame.height * 0.8
                let width = panel.frame.width
                panel.setFrame(NSRect(x: frame.midX - width / 2, y: 0, width: width, height: panel.frame.height), display: false)
            }
        }
        panel.alphaValue = 1
        if key {
            panel.makeKeyAndOrderFront(nil)
        } else {
            panel.orderFrontRegardless()
        }
        assistant.isPresented = true
    }

    func close() {
        fade?.cancel()
        fade = nil
        panel?.orderOut(nil)
        panel?.alphaValue = 1
        assistant.isPresented = false
        assistant.closed()
    }

    // MARK: Fading

    /// The pointer came over the panel or left it.
    func hover(_ inside: Bool) {
        hovering = inside
        if inside {
            fade?.cancel()
            panel?.animator().alphaValue = 1
        } else {
            scheduleFade()
        }
    }

    /// Typing, a click: whatever's shown is being used.
    func activity() {
        fade?.cancel()
        panel?.alphaValue = 1
    }

    /// Starts the 4 seconds once there's a finished result and the pointer
    /// is away.
    private func scheduleFade(after delay: Duration = AssistantPanelController.lingering) {
        guard let panel, panel.isVisible, !hovering else { return }
        guard canFade else { return }
        fade?.cancel()
        fade = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard let self, !Task.isCancelled, !self.hovering, self.canFade else { return }
            await NSAnimationContext.runAnimationGroup { context in
                context.duration = 0.35
                panel.animator().alphaValue = 0
            }
            guard !Task.isCancelled, !self.hovering, self.canFade else {
                panel.alphaValue = 1
                return
            }
            self.close()
        }
    }

    /// Nothing waits on the person and nothing is being typed.
    private var canFade: Bool {
        switch assistant.phase {
        case .result, .failed: assistant.input.isEmpty
        case .idle: assistant.input.isEmpty && !(panel?.isKeyWindow ?? false)
        case .listening, .thinking, .confirming, .asking: false
        }
    }

    // MARK: The panel

    private func make() -> AssistantNSPanel {
        let panel = AssistantNSPanel(
            contentRect: NSRect(x: 0, y: 0, width: 640, height: 64),
            styleMask: [.nonactivatingPanel, .borderless, .fullSizeContentView],
            backing: .buffered, defer: true
        )
        panel.isFloatingPanel = true
        panel.level = .floating
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .transient]
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.isMovableByWindowBackground = true
        panel.hidesOnDeactivate = false
        panel.isReleasedWhenClosed = false
        panel.onEscape = { [weak self] in
            guard let self else { return }
            if !self.assistant.escape() { self.close() }
        }
        panel.onResignKey = { [weak self] in
            guard let self else { return }
            // Clicked away before anything was asked: put it away, as
            // Spotlight does. A result stays (and fades).
            if self.assistant.turns.isEmpty && self.assistant.phase == .idle && self.assistant.input.isEmpty {
                self.close()
            } else {
                self.scheduleFade()
            }
        }
        let view = AssistantFloatingView(controller: self)
            .environment(model)
            .interfaceScaleRoot()
        let host = NSHostingView(rootView: view)
        host.sizingOptions = [.intrinsicContentSize]
        panel.contentView = host
        return panel
    }
}

/// Keeps its top edge where it was put while its content grows or
/// shrinks.
final class AssistantNSPanel: NSPanel {
    var topY: CGFloat?
    var onEscape: (() -> Void)?
    var onResignKey: (() -> Void)?

    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { false }

    override func setFrame(_ frameRect: NSRect, display flag: Bool) {
        var r = frameRect
        if let topY { r.origin.y = topY - r.height }
        super.setFrame(r, display: flag)
    }

    override func cancelOperation(_ sender: Any?) { onEscape?() }

    override func resignKey() {
        super.resignKey()
        onResignKey?()
    }
}

struct AssistantFloatingView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.openSettings) private var openSettings
    let controller: AssistantPanelController

    var body: some View {
        AssistantPanel(
            style: .floating,
            maxBodyHeight: 520,
            onClose: { controller.close() },
            onOpenTask: { id in model.assistant.openLink(AppLink.task(id).url()) },
            onOpenSettings: {
                SettingsNavigation.shared.request(.assistant)
                NSApp.activate()
                openSettings()
            }
        )
        .assistantPanelBackground()
        .onHover { controller.hover($0) }
        .onChange(of: model.assistant.input) { controller.activity() }
    }
}
#endif
