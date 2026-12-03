// Quick add in 收集箱 guessing where a task goes (自动归类): as 买橙子 is
// typed, a faint “→ 购物 #家” shows at the end of the line, worked out on
// the device from past tasks (`ListGuessIndex`, no model, no network).
// Tab (the Mac) or a tap (iOS) takes it: the list becomes where the task
// is added, the tags are written into the line as #tags. Nothing is
// guessed outside 收集箱, once a #tag is written, or when nothing is sure
// enough.
//
// The index is the window's (`AppModel.listGuess`): built off the main
// thread the first time a field in 收集箱 asks for it, then rebuilt a
// moment after each change of the data.

import OpenTodoDomain
import SwiftUI

extension AppModel {
    /// Called by a field that guesses: from now on the index is kept.
    func wantListGuess() {
        guard !listGuessWanted else { return }
        listGuessWanted = true
        rebuildListGuess(after: .zero)
    }

    func rebuildListGuess(after delay: Duration = .milliseconds(800)) {
        listGuessBuild?.cancel()
        let tasks = data.tasks
        listGuessBuild = Task { [weak self] in
            if delay > .zero { try? await Task.sleep(for: delay) }
            guard !Task.isCancelled else { return }
            let index = await Task.detached(priority: .utility) { ListGuessIndex(tasks) }.value
            guard !Task.isCancelled else { return }
            self?.listGuess = index
        }
    }
}

/// A guess for a line of quick add, and what taking it does.
struct QuickAddGuess: Equatable {
    var listId: String?
    var listName: String?
    var tags: [String]

    /// → 购物 #家
    var text: String {
        ([listName.map { "→ \($0)" }].compactMap { $0 } + tags.map { "#\($0)" }).joined(separator: " ")
    }

    /// Nil outside 收集箱, once the line has a #tag (or a ~list), or
    /// when nothing is sure enough.
    static func make(_ line: String, parsed: QuickAddResult?, inInbox: Bool, index: ListGuessIndex?,
                     lists: [String: TaskList]) -> QuickAddGuess? {
        guard inInbox, let index, let parsed, !parsed.title.isEmpty, parsed.tags.isEmpty,
              !line.contains("~"), !line.contains("#") else { return nil }
        let g = index.guess(parsed.title)
        let list = g.list.flatMap { lists[$0.key] }
        let tags = Array(g.tags.prefix(2).map(\.key))
        guard list != nil || !tags.isEmpty else { return nil }
        return QuickAddGuess(listId: list?.id, listName: list?.name, tags: tags)
    }
}

/// The guess at the end of the line: faint until taken.
struct QuickAddGuessChip: View {
    @Environment(\.uiScale) private var s
    let guess: QuickAddGuess
    let accept: () -> Void

    var body: some View {
        Button(action: accept) {
            HStack(spacing: 4 * s) {
                Text(guess.text)
                #if os(macOS)
                Text("Tab").uiFont(.caption2, weight: .medium)
                    .padding(.horizontal, 4 * s)
                    .overlay(RoundedRectangle(cornerRadius: 3 * s).strokeBorder(.tertiary))
                #endif
            }
            .uiFont(.caption)
            .foregroundStyle(.tertiary)
            .lineLimit(1)
            .fixedSize()
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        #if os(macOS)
        .help("按 Tab 采用")
        #endif
        .accessibilityLabel("猜测：\(guess.text)")
        .accessibilityHint("采用")
    }
}

/// Where the task will go once a guess is taken: solid, with × to undo.
struct QuickAddTakenChip: View {
    @Environment(\.uiScale) private var s
    let name: String
    let undo: () -> Void

    var body: some View {
        HStack(spacing: 3 * s) {
            Text("→ \(name)")
            Button(action: undo) { Image(systemName: "xmark.circle.fill") }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                .accessibilityLabel("不放进“\(name)”")
        }
        .uiFont(.caption)
        .foregroundStyle(.tint)
        .lineLimit(1)
        .padding(.horizontal, 8 * s)
        .padding(.vertical, 3 * s)
        .background(.tint.opacity(0.12), in: Capsule())
        .fixedSize()
    }
}
