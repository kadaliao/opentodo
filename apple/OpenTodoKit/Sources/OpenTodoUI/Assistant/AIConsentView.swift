// What the OpenTodo server's AI asks before its first request (`AIConsent`,
// `AssistantModel.consentRequest`): what is sent, through what, to whom
// and when, with 同意并继续 / 暂不使用. iOS shows it as a sheet over the
// assistant's; the Mac's floating panel shows it in place of the
// conversation. 设置 → AI 助手 says the same (`AIConsentView.points`) and
// can take the consent back.

import OpenTodoAssistant
import SwiftUI

struct AIConsentView: View {
    enum Style { case sheet, inline }

    @Environment(\.uiScale) private var s
    var style: Style = .sheet
    var onAgree: () -> Void
    var onDecline: () -> Void

    static let title = "使用 AI 助手前，请确认"
    static let lead = "AI 助手的回答由 \(AIConsent.provider)（深度求索）的大模型生成。使用时，下面这些内容会离开这台设备："
    struct Point: Hashable {
        var symbol: String
        var text: String
        init(_ symbol: String, _ text: String) {
            self.symbol = symbol
            self.text = text
        }
    }

    static let points: [Point] = [
        Point("text.bubble", "发送什么：你输入或说出的话（语音在这台设备上转成文字，声音不上传），以及完成这句话要用到的任务信息，比如任务的标题、日期、备注，清单名和标签。"),
        Point("arrow.triangle.branch", "发到哪里：经 OpenTodo 的服务器 \(AIConsent.relay) 转发给 \(AIConsent.provider)，由它生成回答。"),
        Point("hand.tap", "什么时候发：只在你发出一句话，或点“拆成子任务”“让 AI 看看”这类按钮时。"),
        Point("lock", "OpenTodo 的服务器不保存这些内容，只记每天用了几次；\(AIConsent.provider) 按它的隐私政策处理收到的内容。"),
    ]
    static let footnote = "不同意也能照常使用其他功能。以后可以在“设置 → AI 助手”里撤回。"

    var body: some View {
        switch style {
        case .sheet: sheet
        case .inline: inline
        }
    }

    // MARK: iOS

    private var sheet: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18 * s) {
                    Image(systemName: "sparkles")
                        .uiFont(size: 34, weight: .medium)
                        .foregroundStyle(Palette.accent)
                        .frame(maxWidth: .infinity)
                        .accessibilityHidden(true)
                    Text(Self.title)
                        .uiFont(.title2, weight: .bold)
                        .multilineTextAlignment(.center)
                        .frame(maxWidth: .infinity)
                    explanation
                }
                .padding(.horizontal, 24 * s)
                .padding(.top, 8 * s)
                .padding(.bottom, 16 * s)
            }
            .safeAreaBar(edge: .bottom) {
                VStack(spacing: 10 * s) {
                    Button(action: onAgree) {
                        Text("同意并继续").frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.large)
                    .accessibilityIdentifier("ai-consent-agree")
                    Button("暂不使用", action: onDecline)
                        .accessibilityIdentifier("ai-consent-decline")
                }
                .padding(.horizontal, 24 * s)
                .padding(.bottom, 8 * s)
            }
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(role: .close, action: onDecline)
                }
            }
            #endif
        }
    }

    // MARK: macOS (the floating panel)

    private var inline: some View {
        VStack(alignment: .leading, spacing: 12 * s) {
            Label(Self.title, systemImage: "sparkles")
                .uiFont(.headline)
                .labelStyle(.titleAndIcon)
                .foregroundStyle(.primary)
            explanation
            HStack {
                Spacer()
                Button("暂不使用", action: onDecline)
                    .accessibilityIdentifier("ai-consent-decline")
                Button("同意并继续", action: onAgree)
                    .buttonStyle(.borderedProminent)
                    .accessibilityIdentifier("ai-consent-agree")
            }
        }
        .padding(16 * s)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    // MARK: Shared

    private var explanation: some View {
        VStack(alignment: .leading, spacing: 12 * s) {
            Text(Self.lead)
                .fixedSize(horizontal: false, vertical: true)
            ForEach(Self.points, id: \.self) { point in
                Label {
                    Text(point.text).fixedSize(horizontal: false, vertical: true)
                } icon: {
                    Image(systemName: point.symbol).foregroundStyle(Palette.accent)
                }
            }
            Text(Self.footnote)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Text(LocalizedStringKey(AboutInfo.privacyLine))
                .foregroundStyle(.secondary)
        }
        .uiFont(style == .sheet ? .body : .callout)
    }
}
