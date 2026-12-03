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
                .glassEffect(.regular, in: .rect(cornerRadius: 24))
            }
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
/// The iOS sheet: the panel, a title, 新对话 and 完成; its settings link
/// pushes 设置 → AI 助手 in the sheet.
struct AssistantSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var showsSettings = false
    @State private var detent: PresentationDetent
    let typing: Bool

    init(typing: Bool) {
        self.typing = typing
        _detent = State(initialValue: typing ? .large : .medium)
    }

    var body: some View {
        let a = model.assistant
        NavigationStack {
            AssistantPanel(
                style: .sheet,
                focusesOnAppear: typing,
                onClose: { dismiss() },
                onOpenTask: { id in
                    dismiss()
                    model.revealTask(id)
                },
                onOpenSettings: { showsSettings = true }
            )
            .navigationTitle("AI 助手")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("新对话", systemImage: "square.and.pencil") { a.newConversation() }
                        .disabled(a.turns.isEmpty || a.isRunning)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("完成", systemImage: "checkmark") { dismiss() }
                }
            }
            .navigationDestination(isPresented: $showsSettings) {
                AssistantSettingsScreen(sync: model.services?.sync)
            }
        }
        .presentationDetents([.medium, .large], selection: $detent)
        .onChange(of: a.phase) { _, phase in
            // Cards need the room.
            if phase == .confirming || phase == .result, a.current.map({ $0.changes.count > 2 || $0.confirmation != nil }) == true {
                detent = .large
            }
        }
    }
}
#endif
