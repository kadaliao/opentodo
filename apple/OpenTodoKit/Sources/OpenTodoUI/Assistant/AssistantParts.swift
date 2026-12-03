// The small pieces of the assistant's panel: the step chips (查找 · 工作（6）),
// the change marks (+ 新建, 日期 周三 → 周五), the voice level bars, the
// command as it was said (with what quick add would recognise tinted), and
// the mic button.

import OpenTodoAssistant
import OpenTodoDomain
import SwiftUI

/// One tool call: a capsule with its label; a spinner while it runs, red
/// when it failed.
struct StepChips: View {
    @Environment(\.uiScale) private var s
    let steps: [AssistantStepState]

    var body: some View {
        FlowLayout(spacing: 6 * s, lineSpacing: 6 * s) {
            ForEach(steps) { state in
                HStack(spacing: 5 * s) {
                    if state.running {
                        ProgressView().controlSize(.mini)
                    } else {
                        Image(systemName: state.step.isError ? "exclamationmark.circle" : symbol(state.step.tool))
                            .imageScale(.small)
                    }
                    Text(state.step.label)
                        .lineLimit(1)
                }
                .uiFont(.caption)
                .foregroundStyle(state.step.isError ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                .padding(.horizontal, 8 * s)
                .padding(.vertical, 3 * s)
                .background(.fill.tertiary, in: Capsule())
                .accessibilityElement(children: .combine)
                .accessibilityLabel(state.running ? "正在\(state.step.label)" : state.step.label)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func symbol(_ tool: String) -> String {
        switch tool {
        case "find_tasks": "magnifyingglass"
        case "get_task": "doc.text"
        case "create_tasks": "plus"
        case "update_tasks": "pencil"
        case "complete_tasks": "checkmark"
        case "trash_tasks": "trash"
        case "restore_tasks": "arrow.uturn.backward"
        case "edit_subtasks": "checklist"
        case "manage_lists": "list.bullet"
        case "navigate": "arrow.up.forward.square"
        case "ask_user": "questionmark"
        case "suggest_changes": "lightbulb"
        default: "sparkles"
        }
    }
}

/// What a change did, as small capsules under its row.
struct ChangeMarks: View {
    @Environment(\.uiScale) private var s
    let marks: [String]

    var body: some View {
        FlowLayout(spacing: 4 * s, lineSpacing: 4 * s) {
            ForEach(Array(marks.enumerated()), id: \.offset) { _, mark in
                Text(mark)
                    .uiFont(.caption, weight: .medium)
                    .lineLimit(1)
                    .foregroundStyle(tint(mark))
                    .padding(.horizontal, 6 * s)
                    .padding(.vertical, 2 * s)
                    .background(tint(mark).opacity(0.12), in: RoundedRectangle(cornerRadius: 5 * s, style: .continuous))
            }
        }
        .accessibilityElement(children: .combine)
    }

    private func tint(_ mark: String) -> Color {
        if mark.hasPrefix("+ 新建") || mark.hasPrefix("✓") { return Palette.accent }
        if mark.hasPrefix("删除") { return .red }
        return .secondary
    }
}

/// Five bars that follow the microphone's level.
struct VoiceLevelBars: View {
    @Environment(\.uiScale) private var s
    let level: Double
    var tint: Color = Palette.accent

    private static let weights: [Double] = [0.45, 0.8, 1, 0.7, 0.5]

    var body: some View {
        HStack(alignment: .center, spacing: 2.5 * s) {
            ForEach(Self.weights.indices, id: \.self) { i in
                Capsule()
                    .fill(tint)
                    .frame(width: 3 * s, height: (4 + 14 * min(max(level, 0), 1) * Self.weights[i]) * s)
            }
        }
        .frame(height: 18 * s)
        .animation(.easeOut(duration: 0.12), value: level)
        .accessibilityHidden(true)
    }
}

/// The words as said or typed, quick add's dates, times, #tags and
/// !priorities tinted.
struct CommandText: View {
    let text: String
    let now: LocalDateTime
    var font: Font.TextStyle = .body

    var body: some View {
        Text(Self.highlighted(text, now: now))
            .uiFont(font)
            .textSelection(.enabled)
    }

    static func highlighted(_ text: String, now: LocalDateTime) -> AttributedString {
        var a = AttributedString(text)
        let tokens = parseQuickAdd(text, now: now).tokens
        for t in tokens {
            guard t.end <= text.utf16.count, var r = Range(t.range(in: text), in: a) else { continue }
            // Quick add's tags run to the next space; a sentence goes on
            // after the punctuation ("#工作，周五前…").
            if t.kind == .tag, let stop = a[r].characters.firstIndex(where: { "，。、；！？,;!?".contains($0) }) {
                r = r.lowerBound..<stop
            }
            a[r].foregroundColor = Palette.accent
            a[r].backgroundColor = Palette.accent.opacity(0.12)
        }
        return a
    }
}

/// The button at the end of the input line: the microphone; while
/// listening, stop (and send); while a command runs, stop it; with text
/// typed, send.
struct AssistantActionButton: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    var size: CGFloat = 26

    var body: some View {
        let a = model.assistant
        Group {
            if a.phase == .listening {
                button("停止并发送", "stop.circle.fill", .red) { a.stopListening() }
            } else if a.isRunning && a.current?.question == nil && a.current?.confirmation == nil {
                button("停止", "stop.circle.fill", .secondary) { a.cancel() }
            } else if !a.input.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                button("发送", "arrow.up.circle.fill", Palette.accent) { a.submit() }
            } else {
                button("说话", "mic.circle.fill", Palette.accent) { a.startListening(endsBySilence: true) }
                    .help("点一下开始说话，说完会自动发送")
            }
        }
        .animation(.snappy(duration: 0.15), value: a.phase)
    }

    private func button(_ label: String, _ symbol: String, _ tint: Color, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .resizable()
                .scaledToFit()
                .frame(width: size * s, height: size * s)
                .foregroundStyle(.white, tint)
                .contentTransition(.symbolEffect(.replace))
        }
        .buttonStyle(.plain)
        .help(label)
        .accessibilityLabel(label)
    }
}
