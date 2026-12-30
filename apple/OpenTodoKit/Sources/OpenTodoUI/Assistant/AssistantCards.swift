// The cards a command leaves in the panel:
//
//   ChangeSetCard      what it changed: each row the task as the app shows
//                      it, with marks (+ 新建 · 日期 周三 → 周五 · ✓ 完成 · → 工作);
//                      a click opens the task, unticking undoes that row,
//                      撤销全部 at the bottom
//   ConfirmationCard   what it would change, every row ticked: 执行 N 项
//                      (Return) / 取消 (Esc)
//   QuestionCard       its question, the options as buttons
//   SuggestionsCard    接着做: a few one-click follow-ups, or a list to tick
//   ErrorCard          why it couldn't, and the words kept in 收集箱

import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import SwiftUI

/// The rounded box the cards sit in.
private struct CardBackground: ViewModifier {
    @Environment(\.uiScale) private var s
    var tint: Color?

    func body(content: Content) -> some View {
        content
            .background((tint ?? Color.primary).opacity(tint == nil ? 0.045 : 0.08),
                        in: RoundedRectangle(cornerRadius: 12 * s, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 12 * s, style: .continuous)
                .strokeBorder((tint ?? Color.primary).opacity(tint == nil ? 0.08 : 0.25), lineWidth: 0.5))
    }
}

extension View {
    fileprivate func card(tint: Color? = nil) -> some View { modifier(CardBackground(tint: tint)) }
}

// MARK: - Changes

struct ChangeSetCard: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let turn: AssistantTurn
    let openTask: (String) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(turn.changes.enumerated()), id: \.element.id) { i, change in
                if i > 0 { Divider().padding(.leading, 12 * s) }
                row(change)
            }
            Divider()
            footer
        }
        .card()
    }

    @ViewBuilder private func row(_ change: RecordedChange) -> some View {
        let undone = turn.undoneIds.contains(change.id)
        HStack(alignment: .top, spacing: 8 * s) {
            VStack(alignment: .leading, spacing: 3 * s) {
                subject(change)
                ChangeMarks(marks: undone ? ["已撤回"] : change.marks)
                    .padding(.leading, change.subject == .task ? (PriorityCheckbox.defaultSize + TaskRow.Metrics.gap) * s : 0)
                    .padding(.bottom, 6 * s)
            }
            .opacity(undone ? 0.45 : 1)
            .contentShape(Rectangle())
            .onTapGesture {
                if change.subject == .task {
                    if !undone || model.task(change.targetId) != nil { openTask(change.targetId) }
                } else if !undone {
                    model.assistant.openRecord(change)
                }
            }
            .accessibilityAddTraits(change.subject == .section ? [] : .isButton)
            .accessibilityHint(Self.openHint(change.subject))
            keepToggle(change, undone: undone)
        }
        .padding(.horizontal, 12 * s)
        .padding(.top, 2 * s)
    }

    private static func openHint(_ subject: RecordedChange.Subject) -> String {
        switch subject {
        case .task: "打开这个任务"
        case .list: "打开这个清单"
        case .filter: "打开这个过滤器"
        case .habit: "打开习惯"
        case .countdown: "打开倒数日"
        case .section: ""
        }
    }

    private static func symbol(_ subject: RecordedChange.Subject) -> String {
        switch subject {
        case .list: "list.bullet"
        case .section: "rectangle.split.1x2"
        case .filter: "line.3.horizontal.decrease.circle"
        case .habit: "leaf"
        case .countdown: "hourglass"
        case .task: "circle"
        }
    }

    @ViewBuilder private func subject(_ change: RecordedChange) -> some View {
        switch change.subject {
        case .task:
            // The row as it is now; a task undone out of existence as it was.
            if let task = model.task(change.targetId) ?? change.task {
                TaskRow(task, now: model.now, list: model.listsById[task.listId], showList: true,
                        checklist: model.checklistProgress(of: task.id))
            } else {
                Text(change.title).padding(.vertical, TaskRow.Metrics.rowPadding * s)
            }
        case .list, .section, .filter, .habit, .countdown:
            Label {
                Text(change.title).uiFont(TaskRow.Metrics.titleFont)
            } icon: {
                Image(systemName: Self.symbol(change.subject))
                    .foregroundStyle(.secondary)
            }
            .padding(.vertical, TaskRow.Metrics.rowPadding * s)
        }
    }

    private func keepToggle(_ change: RecordedChange, undone: Bool) -> some View {
        Button {
            Task { await model.assistant.undoItem(turn.id, change: change.id) }
        } label: {
            Image(systemName: undone ? "arrow.uturn.backward.circle" : "checkmark.circle.fill")
                .uiFont(.title3)
                .foregroundStyle(undone ? AnyShapeStyle(.tertiary) : AnyShapeStyle(Palette.accent))
                .frame(minWidth: 28 * s, minHeight: 28 * s)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(undone || !model.assistant.canUndo || turn.undoing)
        .help(undone ? "已撤回" : "取消勾选，撤回这一条")
        .accessibilityLabel(undone ? "已撤回" : "保留，点一下撤回这一条")
        .padding(.top, 4 * s)
    }

    private var footer: some View {
        HStack(spacing: 8 * s) {
            if let note = turn.undoNote {
                Label(note, systemImage: "exclamationmark.circle")
                    .foregroundStyle(.orange)
            } else {
                Text(turn.allUndone ? "已全部撤回" : ChangeSetSummary.text(turn.activeChanges))
                    .foregroundStyle(.secondary)
            }
            Spacer(minLength: 8 * s)
            if turn.undoing {
                ProgressView().controlSize(.small)
            }
            Button("撤销全部") {
                Task { await model.assistant.undo(turn.id) }
            }
            .buttonStyle(.borderless)
            .disabled(turn.allUndone || !model.assistant.canUndo || turn.undoing)
        }
        .uiFont(.callout)
        .padding(.horizontal, 12 * s)
        .padding(.vertical, 9 * s)
    }
}

// MARK: - Confirmation

struct ConfirmationCard: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let request: ConfirmationRequest
    let picked: Set<Int>
    @State private var rowsHeight: CGFloat = 0

    /// The rows scroll past this, between the header and the buttons,
    /// which stay put; the half row at the bottom says there's more.
    static let rowsMaxHeight: CGFloat = 250

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6 * s) {
                Image(systemName: "hand.raised.fill").foregroundStyle(.orange)
                Text(request.title).uiFont(.headline)
                Spacer()
                Text("先确认再改").uiFont(.caption).foregroundStyle(.secondary)
            }
            .padding(.horizontal, 12 * s)
            .padding(.vertical, 9 * s)
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(request.items.enumerated()), id: \.element.id) { i, item in
                        if i > 0 { Divider().padding(.leading, 40 * s) }
                        row(item)
                    }
                }
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { rowsHeight = $0 }
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(height: min(max(rowsHeight, 1), Self.rowsMaxHeight * s))
            Divider()
            HStack(spacing: 10 * s) {
                Button(picked.count == request.items.count ? "全不选" : "全选") {
                    let all = Set(request.items.map(\.id))
                    let target: Set<Int> = picked.count == request.items.count ? [] : all
                    for item in request.items where picked.contains(item.id) != target.contains(item.id) {
                        model.assistant.toggleConfirmation(item.id)
                    }
                }
                .buttonStyle(.borderless)
                .uiFont(.callout)
                Spacer()
                Button("取消", role: .cancel) { model.assistant.decline() }
                    .keyboardShortcut(.cancelAction)
                Button("执行 \(picked.count) 项") { model.assistant.confirm() }
                    .modifier(PrimaryButton())
                    .keyboardShortcut(.defaultAction)
                    .disabled(picked.isEmpty)
            }
            .padding(.horizontal, 12 * s)
            .padding(.vertical, 9 * s)
        }
        .card(tint: .orange)
    }

    private func row(_ item: ConfirmationItem) -> some View {
        let on = picked.contains(item.id)
        return Button {
            model.assistant.toggleConfirmation(item.id)
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 10 * s) {
                Image(systemName: on ? "checkmark.square.fill" : "square")
                    .foregroundStyle(on ? AnyShapeStyle(Palette.accent) : AnyShapeStyle(.secondary))
                    .uiFont(.body)
                VStack(alignment: .leading, spacing: 2 * s) {
                    Text(item.title).uiFont(.body).foregroundStyle(on ? .primary : .secondary).lineLimit(2)
                    Text(item.summary).uiFont(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 12 * s)
        .padding(.vertical, 7 * s)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// A card's main button: filled with the accent colour. On the Mac in its
/// own style, filled even when the panel isn't the key window (a
/// bordered-prominent button goes grey there).
struct PrimaryButton: ViewModifier {
    func body(content: Content) -> some View {
        #if os(macOS)
        content.buttonStyle(AssistantPrimaryButtonStyle())
        #else
        content.buttonStyle(.borderedProminent)
        #endif
    }
}

#if os(macOS)
/// The card's main button on the Mac: accent fill, white text, whether or
/// not the window is key.
struct AssistantPrimaryButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    @Environment(\.uiScale) private var s

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .uiFont(.callout, weight: .semibold)
            .foregroundStyle(enabled ? Color.white : Color.secondary)
            .padding(.horizontal, 14 * s)
            .padding(.vertical, 5 * s)
            .background(
                Capsule().fill(enabled ? AnyShapeStyle(Palette.accent) : AnyShapeStyle(.fill.secondary))
            )
            .opacity(configuration.isPressed ? 0.8 : 1)
            .contentShape(Capsule())
    }
}
#endif

// MARK: - Question

struct QuestionCard: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let question: QuestionRequest
    /// Where the person types a free answer, in words (上面 / 下面).
    let fieldPlace: String

    var body: some View {
        VStack(alignment: .leading, spacing: 10 * s) {
            Label {
                Text(question.question).uiFont(.body, weight: .medium)
            } icon: {
                Image(systemName: "questionmark.bubble.fill").foregroundStyle(Palette.accent)
            }
            if question.options.isEmpty {
                Text("在\(fieldPlace)的输入框里回答").uiFont(.caption).foregroundStyle(.secondary)
            } else {
                FlowLayout(spacing: 8 * s, lineSpacing: 8 * s) {
                    ForEach(Array(question.options.enumerated()), id: \.offset) { i, option in
                        Button {
                            model.assistant.answer(option)
                        } label: {
                            Text(option).lineLimit(1)
                        }
                        .buttonStyle(.bordered)
                        .modifier(NumberShortcut(index: i))
                    }
                }
                Text("点一个，或者直接说、直接输入").uiFont(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(12 * s)
        .frame(maxWidth: .infinity, alignment: .leading)
        .card(tint: Palette.accent)
    }
}

/// ⌘1 … ⌘9 for the first options (macOS).
private struct NumberShortcut: ViewModifier {
    let index: Int

    func body(content: Content) -> some View {
        #if os(macOS)
        if index < 9 {
            content.keyboardShortcut(KeyEquivalent(Character("\(index + 1)")), modifiers: .command)
        } else {
            content
        }
        #else
        content
        #endif
    }
}

// MARK: - Suggestions

struct SuggestionsCard: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let turn: AssistantTurn
    let card: SuggestionCard

    /// Up to this many are one-click follow-ups; more are a list to tick.
    static let quickLimit = 3

    /// A few follow-ups without reasons are one-click buttons; a plan, or
    /// anything with reasons, is a list to tick (all ticked to start).
    private var quick: Bool {
        card.items.count <= Self.quickLimit && card.items.allSatisfy { ($0.reason ?? "").isEmpty }
    }

    var body: some View {
        if quick {
            VStack(alignment: .leading, spacing: 6 * s) {
                Text("接着做").uiFont(.caption, weight: .semibold).foregroundStyle(.secondary)
                FlowLayout(spacing: 8 * s, lineSpacing: 8 * s) {
                    ForEach(card.items) { item in
                        Button {
                            model.assistant.applySuggestion(card.id, items: [item.id])
                        } label: {
                            Label(item.summary, systemImage: "arrow.turn.down.right").lineLimit(1)
                        }
                        .buttonStyle(.bordered)
                        .help(item.reason ?? item.summary)
                        .disabled(model.assistant.isRunning)
                    }
                }
            }
        } else {
            list
        }
    }

    private var list: some View {
        let picked = turn.suggestionPicked[card.id] ?? []
        return VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6 * s) {
                Image(systemName: "lightbulb.fill").foregroundStyle(.yellow)
                Text(card.title.isEmpty ? "建议" : card.title).uiFont(.headline)
            }
            .padding(12 * s)
            Divider()
            ForEach(card.items) { item in
                let on = picked.contains(item.id)
                Button {
                    model.assistant.toggleSuggestion(card.id, item.id)
                } label: {
                    HStack(alignment: .firstTextBaseline, spacing: 10 * s) {
                        Image(systemName: on ? "checkmark.square.fill" : "square")
                            .foregroundStyle(on ? AnyShapeStyle(Palette.accent) : AnyShapeStyle(.secondary))
                        VStack(alignment: .leading, spacing: 2 * s) {
                            Text(item.summary).foregroundStyle(on ? .primary : .secondary)
                            if let reason = item.reason {
                                Text(reason).uiFont(.caption).foregroundStyle(.secondary)
                            }
                        }
                        Spacer(minLength: 0)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.horizontal, 12 * s)
                .padding(.vertical, 7 * s)
            }
            Divider()
            HStack {
                Button(picked.count == card.items.count ? "全不选" : "全选") {
                    model.assistant.pickAllSuggestions(card.id, picked.count != card.items.count)
                }
                .buttonStyle(.borderless)
                Spacer()
                Button("不用了") { model.assistant.dismissSuggestion(card.id) }
                Button(picked.count == card.items.count ? "全部采纳" : "采纳 \(picked.count) 条") {
                    model.assistant.applySuggestion(card.id)
                }
                .modifier(PrimaryButton())
                .disabled(picked.isEmpty || model.assistant.isRunning)
            }
            .padding(.horizontal, 12 * s)
            .padding(.vertical, 9 * s)
        }
        .card()
    }
}

// MARK: - Focus

/// The focus a command started: 停止专注 (and 打开专注) while it runs.
struct FocusStartedCard: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let focus: FocusRequest

    var body: some View {
        let running = model.assistant.isFocusing
        HStack(spacing: 10 * s) {
            Image(systemName: "timer")
                .foregroundStyle(running ? AnyShapeStyle(.orange) : AnyShapeStyle(.secondary))
            VStack(alignment: .leading, spacing: 2 * s) {
                Text(running ? "正在专注" : "专注已结束").uiFont(.callout, weight: .semibold)
                if let detail { Text(detail).uiFont(.caption).foregroundStyle(.secondary) }
            }
            Spacer(minLength: 8 * s)
            if running {
                Button("打开专注") { model.assistant.openFocus() }
                    .buttonStyle(.borderless)
                Button("停止专注") { model.assistant.stopFocusFromCard() }
                    .buttonStyle(.bordered)
            }
        }
        .uiFont(.callout)
        .padding(.horizontal, 12 * s)
        .padding(.vertical, 9 * s)
        .card()
    }

    /// 写周报 · 25 分钟 / 正计时.
    private var detail: String? {
        var parts: [String] = []
        if let title = focus.taskTitle, !title.isEmpty { parts.append(title) }
        if focus.stopwatch {
            parts.append("正计时")
        } else {
            parts.append("\(focus.minutes ?? model.settings.focusSettings.pomodoroMinutes) 分钟")
        }
        return parts.joined(separator: " · ")
    }
}

// MARK: - Errors

struct ErrorCard: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let turn: AssistantTurn
    let error: AssistantError
    let openTask: (String) -> Void
    let openSettings: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 8 * s) {
            HStack(alignment: .firstTextBaseline, spacing: 8 * s) {
                Image(systemName: symbol).foregroundStyle(.orange)
                VStack(alignment: .leading, spacing: 3 * s) {
                    Text(error.message).uiFont(.body)
                    if turn.unavailable, turn.sent == nil {
                        Text(turn.savedTaskId == nil ? "正在把原话存进收集箱…" : "原话已经存进收集箱，没有丢。")
                            .uiFont(.callout)
                            .foregroundStyle(.secondary)
                    }
                }
                Spacer(minLength: 0)
            }
            if let id = turn.savedTaskId, let task = model.task(id) {
                TaskRow(task, now: model.now, list: model.listsById[task.listId], showList: true)
                    .padding(.horizontal, 10 * s)
                    .background(.background.opacity(0.6), in: RoundedRectangle(cornerRadius: 8 * s, style: .continuous))
                    .onTapGesture { openTask(id) }
                    .accessibilityAddTraits(.isButton)
            }
            if let openSettings, needsSettings {
                HStack {
                    Spacer()
                    Button(error == .signedOut ? "去登录或设置 AI 服务" : "打开 AI 设置", action: openSettings)
                        .buttonStyle(.bordered)
                }
            }
        }
        .padding(12 * s)
        .frame(maxWidth: .infinity, alignment: .leading)
        .card(tint: .orange)
    }

    private var needsSettings: Bool {
        switch error {
        case .notConfigured, .signedOut, .quota, .upstream: true
        default: false
        }
    }

    private var symbol: String {
        switch error {
        case .network: "wifi.exclamationmark"
        case .quota: "hourglass"
        case .signedOut: "person.crop.circle.badge.exclamationmark"
        default: "exclamationmark.triangle.fill"
        }
    }
}
