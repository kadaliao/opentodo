// 设置 → AI 助手 (a tab of the Mac's Settings window; a page of the iOS
// settings, also reached from the assistant's sheet):
//
//   - the switch;
//   - the service: the OpenTodo server (today's requests left, from
//     `/v1/ai/status`), or an OpenAI-compatible address of one's own — the
//     address, a fast and a smart model, the key (in the keychain, typed
//     into a password field) and, folded away, extra request fields;
//   - when to ask before changing several tasks;
//   - the language listening listens for;
//   - 今日计划卡片 and 周日晚上的回顾提醒 (in `AppSettings`: reminders
//     read them);
//   - what is sent where, and (the OpenTodo server) the consent to send it
//     to DeepSeek (`AIConsent`): given in `AIConsentView`, taken back here.
//
// `AIConfig` lives in this device's UserDefaults (`AIPrefs`); a command
// sent after a change here picks it up.

import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import SwiftUI

/// The sections of the page, for a `Form`.
struct AssistantSettingsSections: View {
    @Environment(\.uiScale) private var s
    let sync: SyncController?
    /// The two switches of 今日计划和回顾 (nil: not shown).
    var settings: LocalSettings? = nil
    var reminders: ReminderController? = nil
    /// The key store (nil: this device can't keep one).
    var keys: (any TokenStore)? = AIKeyStore.default()
    var fetchStatus: (Account) async throws -> AIStatus = { account in
        try await fetchAIStatus(serverUrl: account.serverUrl, token: account.token)
    }

    @State private var config = AIConfig.load()
    @State private var key = ""
    @State private var keyLoaded = false
    @State private var keySave: Task<Void, Never>?
    @State private var status: StatusLine = .loading
    @State private var showsAdvanced = false
    @State private var consentAt: Date? = AIConsent.grantedAt()
    @State private var showsConsent = false
    @AppStorage(VoiceLocale.defaultsKey) private var voiceLocale = ""

    enum StatusLine: Equatable {
        case loading
        case signedOut
        case remaining(Int, of: Int)
        case off
        case failed(String)
    }

    var body: some View {
        Section {
            Toggle(isOn: $config.enabled) {
                Label {
                    Text("使用 AI 助手")
                    Text("一句话建任务、改日期、整理清单")
                } icon: {
                    Image(systemName: "sparkles").foregroundStyle(Palette.accent)
                }
            }
        } footer: {
            Text(Self.privacyNote).uiDefaultFont(.subheadline)
        }
        .onChange(of: config) { _, c in c.save() }
        .task { loadKey() }
        .task(id: statusKey) { await refreshStatus() }
        if config.enabled {
            serviceSection
            if config.provider == .server { consentSection }
            if config.provider == .custom { customSection }
            confirmSection
            voiceSection
        }
        if let settings { planSection(settings) }
    }

    // MARK: Plan and review

    /// The review reminder needs no AI, so it stays when the assistant is off.
    private func planSection(_ settings: LocalSettings) -> some View {
        Section {
            Toggle(isOn: Binding(get: { settings.settings.planCard }, set: { settings.setPlanCard($0) })) {
                Text("今日计划卡片")
                Text("每天第一次打开“今天”时在顶上出现，关掉后当天不再出现")
            }
            .disabled(!config.enabled)
            Toggle(isOn: Binding(get: { settings.settings.weeklyReview }, set: {
                settings.setWeeklyReview($0)
                reminders?.settingsChanged()
            })) {
                Text("周日晚上的回顾提醒")
                Text("周日 20:00 提醒“上周回顾已经准备好”，点开是回顾页")
            }
        } header: {
            Text("今日计划和回顾").uiDefaultFont(.headline)
        } footer: {
            Text("回顾页的数字都在这台设备上算；只有点“让 AI 看看”时，才把汇总的数字（不是任务明细）发给模型。")
                .uiDefaultFont(.subheadline)
        }
    }

    static let privacyNote = "只在你使用时，把你说的话和相关的任务发给模型：用 OpenTodo 服务器时经 \(AIConsent.relay) 发给 \(AIConsent.provider)，用自定义服务时直接发给你填的地址。服务器不保存内容。"

    // MARK: Consent

    /// The consent to the server's AI: on once agreed in `AIConsentView`;
    /// turning it off takes it back (the next command asks again).
    private var consentSection: some View {
        Section {
            Toggle(isOn: Binding(get: { consentAt != nil }, set: { on in
                if on {
                    showsConsent = true
                } else {
                    AIConsent.revoke()
                    consentAt = nil
                }
            })) {
                Text("允许发送给 \(AIConsent.provider)")
                Text(consentAt.map { "已于 \(Self.consentDate($0)) 同意" } ?? "未同意：第一次使用前会先问你")
            }
            .accessibilityIdentifier("ai-consent-toggle")
        } header: {
            Text("数据发送").uiDefaultFont(.headline)
        } footer: {
            Text("用 OpenTodo 服务器时，你输入或说出的话和要用到的任务信息经 \(AIConsent.relay) 转发给 \(AIConsent.provider) 生成回答，服务器不保存内容。关掉即撤回同意：之后不再发送，下次使用前会重新询问。")
                .uiDefaultFont(.subheadline)
        }
        .sheet(isPresented: $showsConsent) {
            #if os(macOS)
            AIConsentView(style: .inline, onAgree: agree, onDecline: { showsConsent = false })
                .frame(width: 520 * s)
            #else
            AIConsentView(style: .sheet, onAgree: agree, onDecline: { showsConsent = false })
                .presentationDetents([.large])
            #endif
        }
        .onAppear { consentAt = AIConsent.grantedAt() }
    }

    private func agree() {
        AIConsent.grant()
        consentAt = AIConsent.grantedAt()
        showsConsent = false
    }

    static func consentDate(_ date: Date) -> String {
        date.formatted(.dateTime.year().month().day().locale(Locale(identifier: "zh_CN")))
    }

    // MARK: Service

    private var serviceSection: some View {
        Section {
            Picker("服务", selection: $config.provider) {
                Text("OpenTodo 服务器").tag(AIConfig.Provider.server)
                Text("自定义（OpenAI 兼容）").tag(AIConfig.Provider.custom)
            }
            if config.provider == .server {
                LabeledContent("今天") { statusView }
            }
        } header: {
            Text("服务").uiDefaultFont(.headline)
        } footer: {
            Group {
                if config.provider == .server {
                    Text("经 OpenTodo 的服务器调用模型，用同步的账号，每天有次数限制。")
                } else {
                    Text("直接连你自己的服务（DeepSeek、通义、Kimi 等 OpenAI 兼容的接口），不占次数。")
                }
            }
            .uiDefaultFont(.subheadline)
        }
    }

    @ViewBuilder private var statusView: some View {
        switch status {
        case .loading: ProgressView().controlSize(.small)
        case .signedOut: Text("登录后可以用").foregroundStyle(.secondary)
        case .remaining(let n, let limit):
            Text(limit > 0 ? "还剩 \(n) 次（每天 \(limit) 次）" : "还剩 \(n) 次")
                .foregroundStyle(n == 0 ? AnyShapeStyle(.orange) : AnyShapeStyle(.secondary))
                .monospacedDigit()
        case .off: Text("服务器暂时没有开放 AI").foregroundStyle(.orange)
        case .failed(let why): Text(why).foregroundStyle(.secondary).lineLimit(2)
        }
    }

    private var statusKey: String {
        "\(config.enabled)|\(config.provider.rawValue)|\(sync?.account?.token ?? "")"
    }

    private func refreshStatus() async {
        guard config.enabled, config.provider == .server else { return }
        guard let account = sync?.account else { status = .signedOut; return }
        status = .loading
        do {
            let s = try await fetchStatus(account)
            status = s.enabled ? .remaining(s.remaining, of: s.limit) : .off
        } catch let e as AssistantError {
            status = e == .signedOut ? .signedOut : e == .disabled ? .off : .failed(e.message)
        } catch {
            status = .failed(AssistantError(error).message)
        }
    }

    // MARK: Custom

    private var customSection: some View {
        Section {
            field("地址", text: $config.customBaseURL, prompt: "https://api.deepseek.com/v1", url: true)
            field("快模型", text: $config.customFastModel, prompt: "deepseek-flash")
            field("强模型", text: $config.customSmartModel, prompt: "可不填，用快模型")
            secureKey
            DisclosureGroup("高级：额外参数", isExpanded: $showsAdvanced) {
                extraField("快模型", text: $config.customFastExtra, tier: .fast)
                extraField("强模型", text: $config.customSmartExtra, tier: .smart)
            }
        } header: {
            Text("自定义服务").uiDefaultFont(.headline)
        } footer: {
            Group {
                if keys == nil {
                    Text("这台设备不能把密钥存进钥匙串，自定义服务用不了。")
                } else if !config.isCustomComplete || key.isEmpty {
                    Text("填好地址、快模型和密钥后才能用。密钥只存在这台设备的钥匙串里。")
                } else {
                    Text("密钥只存在这台设备的钥匙串里。普通指令用快模型，计划、复盘这类用强模型。")
                }
            }
            .uiDefaultFont(.subheadline)
        }
    }

    @ViewBuilder
    private func field(_ title: String, text: Binding<String>, prompt: String, url: Bool = false) -> some View {
        #if os(iOS)
        LabeledContent(title) {
            TextField(title, text: text, prompt: Text(prompt))
                .multilineTextAlignment(.trailing)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .keyboardType(url ? .URL : .asciiCapable)
        }
        #else
        TextField(title, text: text, prompt: Text(prompt))
            .autocorrectionDisabled()
        #endif
    }

    @ViewBuilder private var secureKey: some View {
        #if os(iOS)
        LabeledContent("密钥") {
            SecureField("密钥", text: $key, prompt: Text("sk-…"))
                .multilineTextAlignment(.trailing)
        }
        .onChange(of: key) { saveKeySoon() }
        .disabled(keys == nil)
        #else
        SecureField("密钥", text: $key, prompt: Text("sk-…"))
            .onChange(of: key) { saveKeySoon() }
            .disabled(keys == nil)
        #endif
    }

    private func extraField(_ title: String, text: Binding<String>, tier: LLMTier) -> some View {
        VStack(alignment: .leading, spacing: 4 * s) {
            TextField(title, text: text, prompt: Text(#"{"temperature": 0.3}"#), axis: .vertical)
                .uiFont(size: 12)
                .fontDesign(.monospaced)
                .autocorrectionDisabled()
                .lineLimit(1...4)
            if config.extra(for: tier) == nil {
                Label("不是 JSON 对象，不会生效", systemImage: "exclamationmark.triangle")
                    .uiFont(.caption)
                    .foregroundStyle(.orange)
            }
        }
    }

    private func loadKey() {
        guard !keyLoaded else { return }
        keyLoaded = true
        key = ((try? keys?.token()) ?? nil) ?? ""
    }

    private func saveKeySoon() {
        guard keyLoaded else { return }
        keySave?.cancel()
        let value = key.trimmingCharacters(in: .whitespacesAndNewlines)
        let keys = self.keys
        keySave = Task {
            try? await Task.sleep(for: .milliseconds(400))
            guard !Task.isCancelled else { return }
            try? keys?.setToken(value.isEmpty ? nil : value)
        }
    }

    // MARK: Confirm

    private var confirmSection: some View {
        Section {
            Picker("改动多个已有任务前先确认", selection: $config.confirmThreshold) {
                ForEach(Self.thresholds(including: config.confirmThreshold), id: \.self) { n in
                    Text(n == 0 ? "每次都先确认" : "超过 \(n) 个时").tag(n)
                }
            }
        } header: {
            Text("确认").uiDefaultFont(.headline)
        } footer: {
            Text("新建任务、改几个任务直接做，结果卡片上可以撤销；删除清单、分组、过滤器总是先确认。")
                .uiDefaultFont(.subheadline)
        }
    }

    static func thresholds(including value: Int) -> [Int] {
        var all = [0, 3, 5, 10, 20]
        if !all.contains(value) { all.append(value); all.sort() }
        return all
    }

    // MARK: Voice

    private var voiceSection: some View {
        Section {
            Picker("识别语言", selection: $voiceLocale) {
                ForEach(Self.voiceLocales, id: \.id) { option in
                    Text(option.title).tag(option.id)
                }
            }
        } header: {
            Text("语音").uiDefaultFont(.headline)
        } footer: {
            Group {
                #if os(macOS)
                Text("在设备上识别，声音不会离开这台 Mac。按住说话的快捷键在“快速添加”里设置：按住说话，松开发送；轻按打开指令条。")
                #else
                Text("在设备上识别，声音不会离开这台设备。按住底部的“问点什么…”说话，松开发送。")
                #endif
            }
            .uiDefaultFont(.subheadline)
        }
    }

    /// The recognisers' Chinese languages (`VoiceLocale`), and the system's.
    static let voiceLocales: [(id: String, title: String)] = [
        ("", "跟随系统"),
        ("zh-CN", "普通话（简体）"),
        ("zh-TW", "普通话（繁体）"),
        ("zh-HK", "粤语"),
        ("en-US", "英语"),
    ]
}

/// The page on its own: the iOS settings' row, and the sheet's 打开 AI 设置.
struct AssistantSettingsScreen: View {
    let sync: SyncController?
    var settings: LocalSettings? = nil
    var reminders: ReminderController? = nil

    var body: some View {
        Form {
            AssistantSettingsSections(sync: sync, settings: settings, reminders: reminders)
        }
        .formStyle(.grouped)
        .navigationTitle("AI 助手")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
    }
}
