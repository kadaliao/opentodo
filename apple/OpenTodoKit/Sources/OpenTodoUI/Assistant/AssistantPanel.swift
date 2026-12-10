// The assistant's panel, on both platforms: a command line, and under it,
// only once there is something to show, what the last commands did.
//
//   ┌──────────────────────────────────────────────────────────┐
//   │ ✦  明天下午3点开会 #工作             (正在看：工作 ×)    🎙 │   the input line
//   ├──────────────────────────────────────────────────────────┤
//   │ 🎙 “明天下午3点开会 #工作”                              │   the words, dates and #tags tinted
//   │ (+ 新建 · 1 个任务)                                      │   step chips
//   │ ┌ ○ 开会            今天 15:00 · #工作            ✓ ┐     │   the change card
//   │ │   + 新建  明天 下午3:00  #工作                    │     │
//   │ └ 新建 1 个任务                         撤销全部 ┘     │
//   │ 接着做  (↳ 提前 30 分钟提醒)                             │   suggestions
//   └──────────────────────────────────────────────────────────┘
//
// `.floating` is the Mac's (⌘K over the window, the global panel): the
// line on top, the panel as tall as its content up to a cap. `.sheet` is
// the iOS sheet's content: the conversation above, the line at the bottom
// over the keyboard. Both draw `model.assistant`; they act through it.

import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import SwiftUI

public struct AssistantPanel: View {
    public enum Style: Sendable { case floating, sheet }

    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let style: Style
    /// The panel should go (Esc with nothing to cancel).
    var onClose: () -> Void
    /// A row was clicked.
    var onOpenTask: (String) -> Void
    /// 打开 AI 设置 (an error that needs it); nil: no button.
    var onOpenSettings: (() -> Void)?
    /// The tallest the conversation gets (floating) before it scrolls.
    var maxBodyHeight: CGFloat = 460

    /// iOS: the height the sheet's content wants (conversation and input
    /// bar), for a detent that fits it.
    var onFitHeight: ((CGFloat) -> Void)?
    @State private var sheetContentHeight: CGFloat = 0
    @State private var sheetBarHeight: CGFloat = 0
    /// Not being scrolled by a finger (or flung): the conversation can be
    /// put in place.
    @State private var sheetScrollIdle = true

    /// Puts the cursor in the field when it shows (iOS: only when opened
    /// to type, not to follow what listening sent).
    var focusesOnAppear = true

    @FocusState private var focused: Bool
    @State private var bodyHeight: CGFloat = 0

    public init(style: Style, maxBodyHeight: CGFloat = 460, focusesOnAppear: Bool = true, onClose: @escaping () -> Void,
                onOpenTask: @escaping (String) -> Void, onOpenSettings: (() -> Void)? = nil,
                onFitHeight: ((CGFloat) -> Void)? = nil) {
        self.style = style
        self.onFitHeight = onFitHeight
        self.focusesOnAppear = focusesOnAppear
        self.maxBodyHeight = maxBodyHeight
        self.onClose = onClose
        self.onOpenTask = onOpenTask
        self.onOpenSettings = onOpenSettings
    }

    private var a: AssistantModel { model.assistant }

    public var body: some View {
        Group {
            switch style {
            case .floating: floating
            case .sheet: sheet
            }
        }
        .onChange(of: a.focusRequests) { focused = true }
        .onChange(of: a.isRunning) { _, running in
            // iOS: once a command goes, the keyboard makes way for its card.
            if running && style == .sheet { focused = false }
        }
        .onAppear { if focusesOnAppear { focused = true } }
        .onChange(of: a.input) { _, text in
            // Return in a multi-line field types a newline: send instead.
            if text.contains("\n") {
                a.input = text.replacingOccurrences(of: "\n", with: "")
                a.submit()
            }
        }
        #if os(iOS)
        // The consent the server's AI asks first, over the assistant's sheet.
        .sheet(item: consentItem) { _ in
            AIConsentView(style: .sheet, onAgree: { a.acceptConsent() }, onDecline: { a.declineConsent() })
                .presentationDetents([.large])
        }
        .onChange(of: a.consentRequest?.id) { _, id in
            if id != nil { focused = false }
        }
        #endif
    }

    /// The consent request, for the iOS sheet (swiped away: declined).
    private var consentItem: Binding<AssistantModel.ConsentRequest?> {
        Binding(get: { style == .sheet ? a.consentRequest : nil }, set: { if $0 == nil { a.declineConsent() } })
    }

    // MARK: Floating (macOS)

    private var floating: some View {
        VStack(spacing: 0) {
            inputLine(fontSize: 20)
                .padding(.horizontal, 16 * s)
                .padding(.vertical, 12 * s)
                .frame(minHeight: 56 * s)
            if let status = statusLine {
                status
                    .padding(.horizontal, 18 * s)
                    .padding(.bottom, 10 * s)
            }
            if a.consentRequest != nil {
                Divider()
                AIConsentView(style: .inline, onAgree: { a.acceptConsent() }, onDecline: { a.declineConsent() })
            } else if a.turns.isEmpty && a.phase == .idle && a.input.isEmpty {
                Divider()
                floatingExamples
            }
            if !a.turns.isEmpty && a.consentRequest == nil {
                Divider()
                ScrollViewReader { proxy in
                    ScrollView {
                        conversation
                            .padding(14 * s)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { bodyHeight = $0 }
                    }
                    .scrollBounceBehavior(.basedOnSize)
                    .frame(height: min(max(bodyHeight, 1), maxBodyHeight * s))
                    // The command being worked on at the top: a long card
                    // (nine rows to confirm) shows its command and header
                    // first, not its last rows.
                    .onChange(of: a.current?.id, initial: true) { _, id in
                        if let id { proxy.scrollTo(id, anchor: .top) }
                    }
                    .onChange(of: a.phase) { _, _ in
                        if let id = a.current?.id {
                            withAnimation(.snappy(duration: 0.2)) { proxy.scrollTo(id, anchor: .top) }
                        }
                    }
                }
            }
        }
        .frame(width: 640 * s)
        #if os(macOS)
        .onExitCommand {
            if !a.escape() { onClose() }
        }
        #endif
    }

    /// What one can say, under the empty command line (Mac): a click puts
    /// it in the field.
    private var floatingExamples: some View {
        HStack(spacing: 8 * s) {
            Text("试试").uiFont(.callout).foregroundStyle(.secondary)
            ForEach(["明天下午3点开会 #工作", "把今天没做完的挪到明天", "打开最近7天"], id: \.self) { example in
                Button {
                    a.input = example
                    focused = true
                } label: {
                    Text(example)
                        .uiFont(.callout)
                        .lineLimit(1)
                        .padding(.horizontal, 10 * s)
                        .padding(.vertical, 4 * s)
                        .background(.fill.tertiary, in: Capsule())
                }
                .buttonStyle(.plain)
                .help("填进输入框")
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16 * s)
        .padding(.vertical, 10 * s)
    }

    // MARK: Sheet (iOS)

    private var sheet: some View {
        ScrollViewReader { proxy in
            ScrollView {
                Group {
                    if a.turns.isEmpty && a.phase != .listening {
                        examples
                    } else {
                        conversation
                    }
                }
                .padding(.horizontal, 16 * s)
                .padding(.vertical, 12 * s)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: {
                    sheetContentHeight = $0
                    onFitHeight?(sheetContentHeight + sheetBarHeight)
                }
                .id(Self.sheetContentID)
            }
            .scrollDismissesKeyboard(.interactively)
            // Where the conversation sits is set here, not left to the
            // scroll view's anchors (`defaultScrollAnchor` for size changes
            // left it below the input bar on a phone, under a blank sheet,
            // after the keyboard or the sheet's height changed).
            .onScrollPhaseChange { _, phase, context in
                sheetScrollIdle = phase == .idle
                if phase == .idle { place(SheetScroll(context.geometry), resized: false, proxy) }
            }
            .onScrollGeometryChange(for: SheetScroll.self) { SheetScroll($0) } action: { old, new in
                guard sheetScrollIdle else { return }
                place(new, resized: abs(new.content - old.content) > 0.5 || abs(new.visible - old.visible) > 0.5, proxy)
            }
            .safeAreaBar(edge: .bottom) {
                VStack(alignment: .leading, spacing: 8 * s) {
                    if let status = statusLine { status }
                    if let label = a.contextLabel { contextChip(label) }
                    inputLine(fontSize: nil)
                        .padding(.leading, 14 * s)
                        .padding(.trailing, 6 * s)
                        .padding(.vertical, 6 * s)
                        .frame(minHeight: 48 * s)
                        .glassEffect(.regular.interactive(), in: RoundedRectangle(cornerRadius: 24 * s, style: .continuous))
                }
                .padding(.horizontal, 12 * s)
                .padding(.bottom, 8 * s)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: {
                    sheetBarHeight = $0
                    onFitHeight?(sheetContentHeight + sheetBarHeight)
                }
            }
        }
    }

    private static let sheetContentID = "assistant-sheet-content"

    /// The conversation shorter than what shows of the sheet sits at the
    /// top, the room left over under it; taller, it shows its end (the
    /// newest) right above the input bar — each time either height changes
    /// (an answer coming in, the keyboard, the sheet pulled up or down),
    /// and whenever it ends up scrolled past either end.
    private func place(_ g: SheetScroll, resized: Bool, _ proxy: ScrollViewProxy) {
        let end = max(0, g.content - g.visible)
        let anchor: UnitPoint?
        if g.content <= g.visible + 1 {
            anchor = abs(g.offset) > 1 ? .top : nil
        } else if resized {
            anchor = abs(g.offset - end) > 1 ? .bottom : nil
        } else if g.offset < -1 {
            anchor = .top
        } else if g.offset > end + 1 {
            anchor = .bottom
        } else {
            anchor = nil
        }
        if let anchor { proxy.scrollTo(Self.sheetContentID, anchor: anchor) }
    }

    /// What one can say, before the first command (iOS).
    private var examples: some View {
        VStack(alignment: .leading, spacing: 10 * s) {
            Text("说一句要做的事，或者问一个问题")
                .uiFont(.subheadline)
                .foregroundStyle(.secondary)
            ForEach(Self.exampleCommands, id: \.self) { example in
                Button {
                    a.input = example
                    focused = true
                } label: {
                    HStack {
                        Text(example).foregroundStyle(.primary)
                        Spacer(minLength: 0)
                        Image(systemName: "arrow.up.left").foregroundStyle(.tertiary)
                    }
                    .padding(.horizontal, 14 * s)
                    .padding(.vertical, 11 * s)
                    .background(.fill.tertiary, in: RoundedRectangle(cornerRadius: 12 * s, style: .continuous))
                }
                .buttonStyle(.plain)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.top, 8 * s)
    }

    static let exampleCommands = [
        "明天下午3点开会 #工作",
        "把今天没做完的挪到明天",
        "买牛奶、交电费、周五前写完周报",
        "打开最近7天",
    ]

    // MARK: The input line

    private func inputLine(fontSize: CGFloat?) -> some View {
        HStack(alignment: .center, spacing: 10 * s) {
            Image(systemName: "sparkles")
                .uiFont(fontSize == nil ? .body : .title3, weight: .medium)
                .foregroundStyle(Palette.accent)
                .accessibilityHidden(true)
            ZStack(alignment: .leading) {
                if a.phase == .listening {
                    listeningText(fontSize: fontSize)
                } else {
                    field(fontSize: fontSize)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if style == .floating, let label = a.contextLabel { contextChip(label) }
            if a.phase == .listening, let voice = a.voice {
                VoiceLevelBars(level: voice.level, tint: .red)
            }
            AssistantActionButton(size: fontSize == nil ? 30 : 26)
        }
    }

    @ViewBuilder private func field(fontSize: CGFloat?) -> some View {
        @Bindable var a = a
        let field = TextField(placeholder, text: $a.input, axis: .vertical)
            .textFieldStyle(.plain)
            .lineLimit(1...6)
            .focused($focused)
            .onSubmit { a.submit() }
            .submitLabel(.send)
            .accessibilityLabel("给 AI 助手的话")
        if let fontSize {
            field.uiFont(size: fontSize)
        } else {
            field.uiFont(.body)
        }
    }

    private var placeholder: String {
        if let q = a.current?.question { return q.options.isEmpty ? "输入回答" : "点选项，或者输入回答" }
        #if os(macOS)
        if a.current?.confirmation != nil { return "回车执行，Esc 取消，或者说要怎么改" }
        #else
        if a.current?.confirmation != nil { return "点“执行”，或者说要怎么改" }
        #endif
        if a.isRunning { return "正在处理…" }
        if a.turns.isEmpty {
            // One line beside the context chip in the floating panel.
            return style == .floating ? "说一件事，或者问一个问题" : "说一句要做的事，比如“明天下午3点开会 #工作”"
        }
        return "接着说，或者说一件新的事"
    }

    @ViewBuilder private func listeningText(fontSize: CGFloat?) -> some View {
        if a.input.isEmpty {
            Text(listeningPrompt)
                .foregroundStyle(.secondary)
                .uiFont(size: fontSize ?? 17)
        } else {
            CommandText(text: a.input, now: model.now)
                .uiFont(size: fontSize ?? 17)
                .lineLimit(6)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var listeningPrompt: String {
        if case .downloading(let p)? = a.voice?.phase { return VoiceCapture.downloadingText(p) }
        if case .preparing? = a.voice?.phase { return "准备中…" }
        return "正在听…"
    }

    private func contextChip(_ label: String) -> some View {
        HStack(spacing: 4 * s) {
            Image(systemName: "eye").imageScale(.small)
            Text(label).lineLimit(1)
            Button {
                a.contextDismissed = true
            } label: {
                Image(systemName: "xmark").imageScale(.small).padding(2 * s)
            }
            .buttonStyle(.plain)
            .help("不带上当前视图和所选任务")
            .accessibilityLabel("去掉“\(label)”")
        }
        .uiFont(.caption)
        .foregroundStyle(.secondary)
        .padding(.leading, 8 * s)
        .padding(.trailing, 4 * s)
        .padding(.vertical, 3 * s)
        .background(.fill.tertiary, in: Capsule())
        .fixedSize()
        .help("AI 会把当前视图、打开和选中的任务当作“这个”“这些”")
    }

    /// Under the line: listening's state or why it failed.
    private var statusLine: AnyView? {
        if let failure = a.voiceFailure {
            return AnyView(HStack(spacing: 8 * s) {
                Label(failure.message, systemImage: "mic.slash")
                    .foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
                if case .permissionDenied = failure {
                    Button("打开系统设置") { a.openVoiceSettings() }
                        .buttonStyle(.borderless)
                }
                Spacer(minLength: 0)
            }
            .uiFont(.callout))
        }
        if a.phase == .listening {
            let hint = a.listensBySilence ? "说完停一下就会发送" : (a.isAccessory ? "松开快捷键发送" : "点停止按钮发送")
            return AnyView(Text(hint).uiFont(.caption).foregroundStyle(.secondary)
                .frame(maxWidth: .infinity, alignment: .leading))
        }
        return nil
    }

    // MARK: The conversation

    private var conversation: some View {
        VStack(alignment: .leading, spacing: 14 * s) {
            if style == .floating && !a.isRunning {
                HStack {
                    Spacer()
                    Button {
                        a.newConversation()
                    } label: {
                        Label("新对话", systemImage: "square.and.pencil")
                    }
                    .buttonStyle(.borderless)
                    .uiFont(.caption)
                    .help("清空上下文，开始新的对话")
                }
                .padding(.bottom, -8 * s)
            }
            ForEach(a.turns.dropLast()) { turn in
                PreviousTurnLine(turn: turn)
            }
            if let turn = a.current {
                TurnView(turn: turn, fieldPlace: style == .floating ? "上面" : "下面",
                         onOpenTask: onOpenTask, onOpenSettings: onOpenSettings)
                    .id(turn.id)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The sheet's conversation, as its scroll view lays it out.
private struct SheetScroll: Equatable {
    /// The conversation's height.
    var content: CGFloat
    /// What shows of it: the scroll view less the title and input bars and
    /// the keyboard.
    var visible: CGFloat
    /// How far it's scrolled: 0 at its top.
    var offset: CGFloat

    init(_ g: ScrollGeometry) {
        content = g.contentSize.height
        visible = g.bounds.height - g.contentInsets.top - g.contentInsets.bottom
        offset = g.contentOffset.y + g.contentInsets.top
    }
}

/// An earlier command of the conversation, in one line.
private struct PreviousTurnLine: View {
    @Environment(\.uiScale) private var s
    let turn: AssistantTurn

    var body: some View {
        HStack(spacing: 8 * s) {
            Image(systemName: turn.fromVoice ? "mic" : "text.bubble").foregroundStyle(.tertiary)
            Text(turn.command).lineLimit(1).foregroundStyle(.secondary)
            Spacer(minLength: 8 * s)
            Text(outcome).lineLimit(1).foregroundStyle(.tertiary)
        }
        .uiFont(.callout)
    }

    private var outcome: String {
        if turn.allUndone { return "已撤回" }
        if !turn.changes.isEmpty { return ChangeSetSummary.text(turn.activeChanges) }
        if turn.savedTaskId != nil { return "存进了收集箱" }
        if let e = turn.error { return e.message }
        return turn.navigated ? "已打开" : ""
    }
}

/// The current command: its words, steps, cards and answer.
struct TurnView: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let turn: AssistantTurn
    let fieldPlace: String
    let onOpenTask: (String) -> Void
    let onOpenSettings: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 10 * s) {
            HStack(alignment: .firstTextBaseline, spacing: 8 * s) {
                Image(systemName: turn.fromVoice ? "mic.fill" : "text.bubble.fill")
                    .foregroundStyle(.tertiary)
                    .accessibilityLabel(turn.fromVoice ? "说的是" : "输入的是")
                CommandText(text: turn.command, now: model.now, font: .body)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ForEach(turn.exchanges) { x in
                VStack(alignment: .leading, spacing: 2 * s) {
                    Text(x.question).foregroundStyle(.secondary)
                    Text("→ \(x.answer)")
                }
                .uiFont(.callout)
                .padding(.leading, 24 * s)
            }
            if !turn.steps.isEmpty { StepChips(steps: turn.steps) }
            if thinking {
                HStack(spacing: 8 * s) {
                    ProgressView().controlSize(.small)
                    Text(turn.steps.isEmpty ? "正在理解…" : "正在想下一步…").foregroundStyle(.secondary)
                }
                .uiFont(.callout)
                .transition(.opacity)
            }
            if let request = turn.confirmation {
                ConfirmationCard(request: request, picked: turn.confirmationPicked)
            }
            if let q = turn.question {
                QuestionCard(question: q, fieldPlace: fieldPlace)
            }
            if !answer.characters.isEmpty {
                Text(answer)
                    .uiFont(.body)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !turn.changes.isEmpty {
                ChangeSetCard(turn: turn, openTask: onOpenTask)
            }
            if let focus = turn.focus {
                FocusStartedCard(focus: focus)
            }
            ForEach(turn.suggestions.filter { !turn.suggestionsDone.contains($0.id) }) { card in
                SuggestionsCard(turn: turn, card: card)
            }
            if let error = turn.error {
                if turn.unavailable && turn.changes.isEmpty {
                    ErrorCard(turn: turn, error: error, openTask: onOpenTask, openSettings: onOpenSettings)
                } else {
                    Label(error == .cancelled ? "已停止，做了的改动可以撤销" : error.message,
                          systemImage: error == .cancelled ? "stop.circle" : "exclamationmark.circle")
                        .uiFont(.callout)
                        .foregroundStyle(error == .cancelled ? AnyShapeStyle(.secondary) : AnyShapeStyle(.orange))
                }
            }
            if turn.finished && nothingShown {
                Text("没有需要改的。").uiFont(.callout).foregroundStyle(.secondary)
            }
            if turn.finished, let n = model.assistant.remaining, n <= 20 {
                Text("今天还能用 \(n) 次").uiFont(.caption).foregroundStyle(.tertiary)
            }
        }
        .animation(.snappy(duration: 0.2), value: turn.steps.count)
        .animation(.snappy(duration: 0.2), value: turn.changes.count)
    }

    private var thinking: Bool {
        !turn.finished && turn.confirmation == nil && turn.question == nil && !turn.steps.contains(where: \.running)
    }

    private var nothingShown: Bool {
        turn.changes.isEmpty && answer.characters.isEmpty && turn.error == nil && turn.suggestions.isEmpty && !turn.navigated
            && turn.focus == nil
    }

    /// The model's answer, its inline Markdown (bold, code) honoured.
    private var answer: AttributedString {
        let text = turn.text.trimmingCharacters(in: .whitespacesAndNewlines)
        return (try? AttributedString(markdown: text, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            ?? AttributedString(text)
    }
}

#if os(macOS)
extension View {
    /// The Mac panel's backing, like Spotlight's: a thick material with the
    /// window colour over it, so the list behind doesn't show through, and
    /// a hairline edge; in dark a shade lighter than the window, so it
    /// stands off it.
    func assistantPanelBackground(cornerRadius: CGFloat = 24) -> some View {
        modifier(AssistantPanelBackground(cornerRadius: cornerRadius))
    }
}

private struct AssistantPanelBackground: ViewModifier {
    @Environment(\.colorScheme) private var scheme
    let cornerRadius: CGFloat

    func body(content: Content) -> some View {
        let shape = RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
        let dark = scheme == .dark
        content
            .background {
                shape.fill(.thickMaterial)
                    .overlay(shape.fill(Color(nsColor: .windowBackgroundColor).opacity(0.72)))
                    .overlay(shape.fill(Color.white.opacity(dark ? 0.06 : 0)))
            }
            .clipShape(shape)
            .overlay(shape.strokeBorder(dark ? Color.white.opacity(0.16) : Color.black.opacity(0.12), lineWidth: 0.5))
    }
}
#endif
