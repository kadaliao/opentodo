// iOS / iPadOS: the bar above the tab bar (`tabViewBottomAccessory`, the
// system's Liquid Glass), on every tab: 问点什么… and a microphone.
//
// - Tap the bar: the command sheet, keyboard up.
// - Tap the microphone: the sheet, listening; it sends once the person
//   stops talking.
// - Hold the bar: listening right there (the words show in the bar), let go
//   to send — the sheet then shows what it did; slide up to cancel. A tap
//   of feedback when it starts, when the finger crosses into cancel, and
//   when it sends.
//
// Hidden while the assistant is turned off (设置 → AI 助手).

#if os(iOS)
import OpenTodoAssistant
import SwiftUI

struct AssistantAccessoryHost: ViewModifier {
    @AppStorage(AIPrefs.enabled) private var enabled = true

    func body(content: Content) -> some View {
        if #available(iOS 26.1, *) {
            content.tabViewBottomAccessory(isEnabled: enabled) { AssistantAccessory() }
        } else {
            content.tabViewBottomAccessory { AssistantAccessory() }
        }
    }
}

struct AssistantAccessory: View {
    @Environment(AppModel.self) private var model
    @State private var pressedAt: Date?
    @State private var holdTimer: Task<Void, Never>?
    @State private var holding = false
    @State private var cancelling = false
    @State private var sends = 0

    /// Slide up this far while holding to cancel.
    static let cancelDistance: CGFloat = 60

    var body: some View {
        let a = model.assistant
        // Held (or listening without the sheet up): the words, in the bar.
        let listening = holding || (a.phase == .listening && !a.isPresented)
        HStack(spacing: 10) {
            if listening {
                Image(systemName: cancelling ? "xmark.circle.fill" : "waveform")
                    .foregroundStyle(cancelling ? .red : Palette.accent)
                    .symbolEffect(.variableColor.iterative, isActive: !cancelling)
                Text(holdingText)
                    .lineLimit(1)
                    .truncationMode(.head)
                    .foregroundStyle(cancelling ? .red : .primary)
                Spacer(minLength: 4)
                if !cancelling, let voice = a.voice { VoiceLevelBars(level: voice.level, tint: Palette.accent) }
            } else {
                Image(systemName: "sparkles").foregroundStyle(Palette.accent)
                Text(prompt)
                    .lineLimit(1)
                    .foregroundStyle(.secondary)
                Spacer(minLength: 4)
                if a.isRunning { ProgressView().controlSize(.small) }
                Button {
                    model.presentAssistant(typing: false)
                    a.startListening(endsBySilence: true)
                } label: {
                    Image(systemName: "mic.fill")
                        .frame(width: 36, height: 36)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .foregroundStyle(Palette.accent)
                .accessibilityLabel("说话")
                .accessibilityHint("说完会自动发送")
            }
        }
        .padding(.leading, 16)
        .padding(.trailing, 8)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .contentShape(Rectangle())
        .gesture(press)
        .sensoryFeedback(.impact(weight: .medium), trigger: holding) { _, now in now }
        .sensoryFeedback(.selection, trigger: cancelling)
        .sensoryFeedback(.success, trigger: sends)
        .animation(.snappy(duration: 0.18), value: holding)
        .animation(.snappy(duration: 0.18), value: cancelling)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("AI 助手")
        .accessibilityHint("点一下输入，按住说话")
        .accessibilityAction { model.presentAssistant(typing: true) }
    }

    private var prompt: String {
        let a = model.assistant
        if a.isRunning { return "正在处理…" }
        return "问点什么…"
    }

    private var holdingText: String {
        if cancelling { return "松开手指，取消" }
        let a = model.assistant
        if a.input.isEmpty {
            if case .downloading(let p)? = a.voice?.phase { return VoiceCapture.downloadingText(p) }
            return "正在听… 上滑取消"
        }
        return a.input
    }

    private var press: some Gesture {
        DragGesture(minimumDistance: 0, coordinateSpace: .local)
            .onChanged { value in
                if pressedAt == nil {
                    pressedAt = .now
                    holdTimer = Task { @MainActor in
                        try? await Task.sleep(for: .milliseconds(300))
                        guard !Task.isCancelled, pressedAt != nil else { return }
                        beginHold()
                    }
                }
                if holding {
                    cancelling = value.translation.height < -Self.cancelDistance
                } else if abs(value.translation.width) > 12 || abs(value.translation.height) > 12 {
                    // A swipe, not a press.
                    holdTimer?.cancel()
                }
            }
            .onEnded { value in
                holdTimer?.cancel()
                defer {
                    pressedAt = nil
                    holding = false
                    cancelling = false
                }
                if holding {
                    if cancelling {
                        model.assistant.cancelListening()
                    } else {
                        model.assistant.stopListening()
                        model.presentAssistant(typing: false)
                        sends += 1
                    }
                } else if abs(value.translation.width) <= 12 && abs(value.translation.height) <= 12 {
                    model.presentAssistant(typing: true)
                }
            }
    }

    private func beginHold() {
        let a = model.assistant
        guard !a.isRunning else { return }
        holding = true
        a.startListening(endsBySilence: false)
    }
}
#endif
