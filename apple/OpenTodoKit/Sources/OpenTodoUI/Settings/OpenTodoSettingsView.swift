// 设置: on macOS the Settings window's tabs (通用 / 任务 / 通知 / 专注 / 账号 /
// 关于), on iOS one grouped list like the system Settings, the account at
// the top. 专注 is there while the module is on (功能模块, in 通用 / under
// the account). Bound to the app's `LocalSettings`, `SyncController` and
// `ReminderController`:
//
//     Settings { OpenTodoSettingsView(settings: s.settings, sync: s.sync, reminders: s.reminders) }  // macOS
//     NavigationStack { OpenTodoSettingsView(…) }                                                     // iOS sheet
//
// Without a `sync` there is no 账号, without `reminders` the notification
// row reads "never asked". 关于 has 软件更新 on a Mac build that updates
// itself (SoftwareUpdates.swift). AI 助手 on macOS ends with 外部 agent（MCP）
// (System/MCPSettings.swift).

import OpenTodoData
import OpenTodoDomain
import SwiftUI

public enum SettingsTab: String, CaseIterable, Hashable, Sendable {
    case general, tasks, notifications, focus, quickAdd, assistant, account, about
}

public struct OpenTodoSettingsView: View {
    @Environment(\.uiScale) private var s
    let settings: LocalSettings
    let sync: SyncController?
    let reminders: ReminderController?
    let attachments: AttachmentTransfer?
    /// 软件更新 in 关于 (macOS); debug routes give a stand-in.
    let updates: SoftwareUpdates
    @State private var tab: SettingsTab
    @State private var showingAccount: Bool
    /// macOS debug routes: just the pane of `tab`, without the tabs (a
    /// `TabView` in an ordinary window draws its tabs differently from the
    /// Settings window's).
    var paneOnly = false

    /// `tab`: the one to open on (macOS), or `.account` to open 账号 (iOS).
    public init(settings: LocalSettings, sync: SyncController?, reminders: ReminderController?,
                attachments: AttachmentTransfer? = nil, tab: SettingsTab = .general) {
        self.init(settings: settings, sync: sync, reminders: reminders, attachments: attachments, tab: tab, paneOnly: false)
    }

    init(settings: LocalSettings, sync: SyncController?, reminders: ReminderController?,
         attachments: AttachmentTransfer? = nil, tab: SettingsTab, paneOnly: Bool,
         updates: SoftwareUpdates = .shared) {
        self.paneOnly = paneOnly
        self.updates = updates
        self.settings = settings
        self.sync = sync
        self.reminders = reminders
        self.attachments = attachments
        _tab = State(initialValue: tab)
        _showingAccount = State(initialValue: tab == .account)
    }

    private var version: String { AboutInfo.version(Bundle.main.infoDictionary) }

    public var body: some View {
        content
            .task { await reminders?.refreshPermission() }
            .onChange(of: SettingsNavigation.shared.requests, initial: true) {
                if let wanted = SettingsNavigation.shared.requested {
                    SettingsNavigation.shared.requested = nil
                    tab = wanted
                }
            }
    }

    #if os(macOS)
    @ViewBuilder private var content: some View {
        if paneOnly {
            pane(for: tab)
        } else {
            TabView(selection: $tab) {
                Tab("通用", systemImage: "gearshape", value: .general) { pane(for: .general) }
                Tab("任务", systemImage: "checklist", value: .tasks) { pane(for: .tasks) }
                Tab("通知", systemImage: "bell.badge", value: .notifications) { pane(for: .notifications) }
                if settings.settings.isOn(.focus) {
                    Tab("专注", systemImage: "timer", value: .focus) { pane(for: .focus) }
                }
                Tab("快速添加", systemImage: "keyboard", value: .quickAdd) { pane(for: .quickAdd) }
                Tab("AI 助手", systemImage: "sparkles", value: .assistant) { pane(for: .assistant) }
                if sync != nil {
                    Tab("账号", systemImage: "person.crop.circle", value: .account) { pane(for: .account) }
                }
                Tab("关于", systemImage: "info.circle", value: .about) { pane(for: .about) }
            }
        }
    }

    @ViewBuilder private func pane(for tab: SettingsTab) -> some View {
        switch tab {
        case .general: pane { InterfaceSizeSection(); calendar; modules }
        case .tasks: pane { defaultsSection }
        case .notifications: pane { notifications }
        case .focus: pane { focus }
        case .quickAdd: IntegrationSettingsPane().frame(width: 520 * s)
        case .assistant:
            // The longest: it scrolls where the screen is too low for it.
            FitOrScroll(limit: (NSScreen.main?.visibleFrame.height ?? 800) - 120) {
                Form {
                    AssistantSettingsSections(sync: sync, settings: settings, reminders: reminders)
                    if let mcp = SystemServices.shared.mcp { MCPSettingsSection(service: mcp) }
                }
                .formStyle(.grouped)
            }
            .frame(width: 520 * s)
        case .account:
            if let sync { AccountPane(sync: sync, attachments: attachments).frame(width: 520 * s, height: 420 * s) }
        case .about:
            pane {
                Section { AppBadge(version: version) }
                SoftwareUpdateSection(updates: updates)
                AboutSection(version: version, showsVersion: false)
            }
        }
    }

    private func pane<C: View>(@ViewBuilder _ sections: () -> C) -> some View {
        Form(content: sections)
            .formStyle(.grouped)
            .scrollDisabled(true)
            .fixedSize(horizontal: false, vertical: true)
            .frame(width: 520 * s)
    }
    #else
    private var content: some View {
        Form {
            if let sync {
                Section {
                    NavigationLink {
                        AccountPane(sync: sync, attachments: attachments)
                    } label: {
                        SwiftUI.TimelineView(.periodic(from: .now, by: 30)) { context in
                            AccountSettingsRow(account: sync.account, status: sync.status, progress: sync.progress, now: context.date)
                        }
                    }
                }
            }
            Section {
                NavigationLink {
                    AssistantSettingsScreen(sync: sync, settings: settings, reminders: reminders)
                } label: {
                    Label {
                        Text("AI 助手")
                    } icon: {
                        Image(systemName: "sparkles").foregroundStyle(Palette.accent)
                    }
                }
            }
            // Near the top: the welcome list sends people here.
            modules
            notifications
            defaultsSection
            calendar
            if settings.settings.isOn(.focus) { focus }
            AboutSection(version: version)
        }
        .navigationDestination(isPresented: $showingAccount) {
            if let sync { AccountPane(sync: sync, attachments: attachments) }
        }
    }
    #endif

    private var notifications: some View {
        NotificationSettingsSection(
            allowed: reminders?.allowed,
            snoozeMinutes: settings.settings.snoozeMinutes,
            onOpenSystemSettings: { Task { await reminders?.openSettings() } },
            onSnoozeMinutes: { settings.setSnoozeMinutes($0) }
        )
    }

    private var defaultsSection: some View {
        TaskDefaultsSection(defaults: settings.settings.defaults) { settings.setDefaults($0) }
    }

    private var calendar: some View {
        CalendarDisplaySection(prefs: settings.calendarPrefs) { settings.setCalendarPrefs($0) }
    }

    private var modules: some View {
        ModulesSection(
            settings: settings.settings,
            focusUnderway: settings.focusTimer.map { $0.phase != .idle } ?? false
        ) { module, on in
            settings.setModule(module, on)
            reminders?.settingsChanged()
        }
    }

    private var focus: some View {
        FocusSettingsSection(settings: settings.focusSettings) { settings.setFocusSettings($0) }
    }
}

#if os(macOS)
/// As tall as its content, or `limit` high for the content to scroll in.
private struct FitOrScroll: Layout {
    let limit: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let content = subviews.first else { return .zero }
        let ideal = content.sizeThatFits(ProposedViewSize(width: proposal.width, height: nil))
        return CGSize(width: ideal.width, height: min(ideal.height, limit))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }
}
#endif
