// Where the assistant's panel shows in a window:
//
// - macOS: floating near the top of the window (⌘K, 编辑 › AI 助手), like
//   search (`.searchOverlay`); a click outside or Esc closes it, the
//   conversation stays for the next time.
// - iOS: a sheet (`AssistantSheet`) from the bar above the tab bar
//   (`AssistantAccessory`), shown by `DialogHost`.
//
// Opening a task from a card shows it in the window and closes the panel;
// a command that only opened something closes it too.

import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import SwiftUI

struct AssistantHost: ViewModifier {
    @Environment(AppModel.self) private var model
    /// The window's height: how tall the panel's conversation may get.
    @State private var height: CGFloat = 760
    @Environment(\.uiScale) private var s
    #if os(macOS)
    @Environment(\.openSettings) private var openSettings
    #endif

    func body(content: Content) -> some View {
        @Bindable var assistant = model.assistant
        content
            #if os(macOS)
            .searchOverlay(isPresented: $assistant.isPresented) {
                AssistantPanel(
                    style: .floating,
                    // Below the input line, down to near the window's bottom
                    // (the overlay starts 12% down).
                    maxBodyHeight: max(260, height * 0.88 - 110) / s,
                    onClose: { assistant.isPresented = false },
                    onOpenTask: { id in
                        assistant.isPresented = false
                        model.revealTask(id)
                    },
                    onOpenSettings: {
                        SettingsNavigation.shared.request(.assistant)
                        openSettings()
                    }
                )
                .assistantPanelBackground()
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
            #endif
            .onChange(of: assistant.isPresented) { _, shown in
                if shown {
                    model.search.isPresented = false
                } else {
                    assistant.closed()
                }
            }
            .onChange(of: model.search.isPresented) { _, shown in
                #if os(macOS)
                if shown { assistant.isPresented = false }
                #endif
            }
            .onAppear {
                let a = model.assistant
                a.onRequestClose = { [weak a] in a?.isPresented = false }
            }
    }
}

extension AppModel {
    /// The assistant's panel: to type in (`typing`), or to follow what
    /// listening sends.
    public func presentAssistant(typing: Bool) {
        #if os(iOS)
        if present.assistant == nil { present.assistant = AssistantSheetRequest(typing: typing) }
        #else
        assistant.isPresented = true
        #endif
        if typing { assistant.requestFocus() }
    }

    /// ⌘K: the assistant's panel, ready for typing (or closed again).
    public func toggleAssistant() {
        if assistant.isPresented {
            assistant.isPresented = false
        } else {
            assistant.open()
        }
    }
}

/// Asks the Settings window (macOS) to show a tab: 打开 AI 设置 from the
/// panel.
@Observable
final class SettingsNavigation {
    static let shared = SettingsNavigation()
    var requested: SettingsTab?
    var requests = 0

    func request(_ tab: SettingsTab) {
        requested = tab
        requests += 1
    }
}

#if os(iOS)
/// The iOS sheet: the panel, a title, 新对话 and a close button; its
/// settings link pushes 设置 → AI 助手 in the sheet.
///
/// Opened to type it's full height (the keyboard needs the room). Once a
/// command is sent, and when opened otherwise, it's as tall as what it
/// shows — the words heard, a card — so a short answer doesn't sit under an
/// empty half sheet. It can always be pulled up to full height.
struct AssistantSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var showsSettings = false
    @State private var expanded: Bool
    /// Full height only because a card was too tall for the fitted
    /// height: it comes down again once what shows is shorter (不用了,
    /// 撤销全部), rather than leaving the rest of the sheet empty. Not when
    /// it was opened to type or pulled up by hand.
    @State private var expandedForCard = false
    /// The content's height, title bar included.
    @State private var fitHeight: CGFloat = 220
    let typing: Bool

    /// Room for the navigation bar above the content.
    static let titleBar: CGFloat = 64
    static let minFit: CGFloat = 180
    /// Above this the fitted detent stops growing (the content scrolls, or
    /// the sheet goes to full height for a card).
    static let maxFitFraction: CGFloat = 0.82

    init(typing: Bool) {
        self.typing = typing
        _expanded = State(initialValue: typing)
    }

    var body: some View {
        let a = model.assistant
        let fit = PresentationDetent.height(fitHeight)
        NavigationStack {
            AssistantPanel(
                style: .sheet,
                focusesOnAppear: typing,
                onClose: { dismiss() },
                onOpenTask: { id in
                    dismiss()
                    model.revealTask(id)
                },
                onOpenSettings: { showsSettings = true },
                onFitHeight: { content in
                    let height = (content + Self.titleBar).rounded()
                    let cap = Self.maxFitFraction * screenHeight
                    // Taller than the cap: a big card wants the whole sheet.
                    if height > cap, !expanded, a.phase == .confirming || a.phase == .result {
                        expanded = true
                        expandedForCard = true
                    } else if height <= cap, expanded, expandedForCard {
                        expanded = false
                        expandedForCard = false
                    }
                    let fitted = min(max(height, Self.minFit), cap)
                    if abs(fitted - fitHeight) > 1 { fitHeight = fitted }
                }
            )
            .navigationTitle("AI 助手")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("新对话", systemImage: "square.and.pencil") { a.newConversation() }
                        .disabled(a.turns.isEmpty || a.isRunning)
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button(role: .close) { dismiss() }
                }
            }
            .navigationDestination(isPresented: $showsSettings) {
                AssistantSettingsScreen(sync: model.services?.sync, settings: model.settings, reminders: model.services?.reminders)
            }
        }
        .presentationDetents([fit, .large], selection: Binding(
            get: { expanded ? .large : fit },
            set: {
                // Dragged: it stays where it was put.
                expanded = $0 == .large
                expandedForCard = false
            }
        ))
        .animation(.snappy(duration: 0.25), value: fitHeight)
        .onChange(of: showsSettings) { _, shown in
            if shown {
                expanded = true
                expandedForCard = false
            }
        }
        // Sent: the keyboard goes (AssistantPanel), and the sheet comes down
        // to what it shows rather than staying full height over nothing.
        .onChange(of: a.isRunning) { _, running in
            if running, !showsSettings {
                expanded = false
                expandedForCard = false
            }
        }
    }

    private var screenHeight: CGFloat {
        (UIApplication.shared.connectedScenes.first as? UIWindowScene)?.screen.bounds.height ?? 800
    }
}
#endif
