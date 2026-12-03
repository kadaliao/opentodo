// What a window does for the system integration (docs/apple.md, 系统集成),
// attached once at the root:
//
// - `opentodo://` links (widgets, the share extension, App Intents, the
//   menu bar window, the AI assistant's panel) and Spotlight results open
//   the task / list / view / tag / filter / module, or the calendar on a
//   day and in a mode; a module that's turned off leaves things as they are;
//   `assistant` opens the AI assistant's panel, listening or with words in
//   its field (the control-centre control, the widget's mic, Siri);
// - the window's model is registered with `SystemSync`, which keeps it up
//   to date with other processes' writes. Widgets and Spotlight follow the
//   database there too, for the whole process, windows or not.

import CoreSpotlight
import OpenTodoSystem
import SwiftUI

struct SystemIntegration: ViewModifier {
    @Environment(AppModel.self) private var model
    let route: DebugRoute?

    func body(content: Content) -> some View {
        content
            .onOpenURL { url in
                if let link = AppLink(url) { model.open(link) }
            }
            .onContinueUserActivity(CSSearchableItemActionType) { activity in
                if let id = activity.userInfo?[CSSearchableItemActivityIdentifier] as? String { model.open(.task(id)) }
            }
            #if os(macOS)
            // Links go to this window rather than opening a new one.
            .handlesExternalEvents(preferring: ["*"], allowing: ["*"])
            #endif
            .task { SystemSync.shared.register(model) }
            .modifier(SystemDebugPresenter(route: route))
    }
}

extension AppModel {
    /// Opens an `opentodo://` link in this window.
    public func open(_ link: AppLink) {
        switch link {
        case .task(let id): applyWhenLoaded(.task(id))
        case .list(let id): applyWhenLoaded(.list(id))
        case .today: applyWhenLoaded(.smart(SmartKind.today.rawValue))
        case .quickAdd:
            switchTo(.tasks)
            requestQuickAdd()
        case .habits: switchTo(.habits)
        case .countdowns: switchTo(.countdowns)
        case .focus: switchTo(.focus)
        case .review: openReview()
        case .view(let kind): applyWhenLoaded(.smart(kind.rawValue))
        case .tag(let name): applyWhenLoaded(.tag(name))
        case .filter(let id): applyWhenLoaded(.filter(id))
        case .calendar(let day, let mode): openCalendar(on: day, mode: mode)
        case .assistant(let listen, let text): openAssistant(listen: listen, text: text)
        }
    }

    /// `opentodo://assistant`: the control-centre control and the 今天
    /// widget's mic open the panel listening, as a tap on the mic does
    /// (it stops after 1.5 s of quiet and sends); Siri's “在应用里接着说”
    /// puts the words in the field for the person to send. Listening goes
    /// ahead with the assistant turned off too: the words then go to 收集箱,
    /// as the panel does.
    func openAssistant(listen: Bool, text: String?) {
        if listen {
            presentAssistant(typing: false)
            assistant.startListening(endsBySilence: true)
        } else {
            if let text, !text.isEmpty, !assistant.isRunning { assistant.input = text }
            presentAssistant(typing: true)
        }
    }
}

/// The Spotlight index of open tasks.
enum Spotlight {
    static let domain = "tasks"

    static func index(_ entries: [SpotlightEntry]) async {
        let index = CSSearchableIndex.default()
        let items = entries.map { e in
            let attributes = CSSearchableItemAttributeSet(contentType: .text)
            attributes.title = e.title
            attributes.contentDescription = e.details
            attributes.keywords = e.keywords
            return CSSearchableItem(uniqueIdentifier: e.id, domainIdentifier: domain, attributeSet: attributes)
        }
        try? await index.deleteSearchableItems(withDomainIdentifiers: [domain])
        guard !items.isEmpty else { return }
        try? await index.indexSearchableItems(items)
    }
}
