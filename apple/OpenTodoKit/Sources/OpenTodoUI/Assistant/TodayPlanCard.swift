// 今日计划: a card on top of 今天 (where today's countdowns are), there
// each day until closed (×; it stays away the rest of that day). It shows
// at once what's known here — 今天 6 件 · 过期 3 件 · 你平时一天完成 4–6
// 件 (`planCandidates`, `usualPace`) — and hands the rest to the assistant
// on the smart model: 帮我排一下 (which to do today, what moves, time
// slots; a suggestion card to take whole or in part) and, with 3 or more
// overdue, 3 个过期 · 整理. Without the means to ask (signed out, no service
// of one's own) the button says how to get them. Never while the assistant
// is off, nor when 设置 → AI 助手 → 今日计划卡片 is off.

import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import SwiftUI

/// The numbers the card shows, worked out here and now.
struct TodayPlanSummary: Equatable {
    /// Open tasks due today (a time earlier today still counts).
    var today: Int
    /// Open tasks overdue from before today.
    var overdue: Int
    /// 4–6 件; nil without enough days to tell.
    var pace: String?

    init(tasks: [TodoTask], now: LocalDateTime, timeZone: TimeZone) {
        let candidates = planCandidates(tasks, now: now)
        today = candidates.filter { $0.factors.dueToday || $0.factors.overdueDays == 0 }.count
        overdue = candidates.filter { ($0.factors.overdueDays ?? 0) > 0 }.count
        pace = usualPace(tasks, today: now.day, timeZone: timeZone)?.label
    }

    /// 今天 6 件 · 过期 3 件 · 你平时一天完成 4–6 件.
    var line: String {
        var parts = [today == 0 ? "今天还没有任务" : "今天 \(today) 件"]
        if overdue > 0 { parts.append("过期 \(overdue) 件") }
        if let pace { parts.append("你平时一天完成 \(pace)") }
        return parts.joined(separator: " · ")
    }

    /// Overdue tasks from this many up get their own 整理 line.
    static let tidyFrom = 3
}

/// What the card's buttons ask the assistant: the words sent, and what the
/// panel shows for them.
enum PlanRequests {
    static let plan = (
        sent: "帮我排一下今天：按我平时一天完成的量挑今天做哪几件，做不完的挪到明天或下周，今天的空档里能排进去的给个时间，每条附一句理由。用建议卡片给我，先不要改。",
        shown: "帮我排一下今天"
    )

    static func tidy(_ overdue: Int) -> (sent: String, shown: String) {
        ("整理一下过期的任务：按以后几天的负荷把它们摊开改期，放了很久的建议清掉日期或删掉，重复任务建议完成或跳过此次。用建议卡片给我，先不要改。",
         "整理 \(overdue) 个过期的任务")
    }

    static func split(_ title: String) -> (sent: String, shown: String) {
        ("把打开的这个任务“\(title)”拆成 3 到 7 个子任务，每步一句话、能直接动手。用建议卡片给我，先不要改。",
         "拆成子任务：\(title)")
    }

    static func next(minutes: Int) -> (sent: String, shown: String) {
        ("我有 \(minutes) 分钟，现在做什么好？按剩下的时间、优先级和截止时间挑 1 到 3 件，说一句理由。",
         "我有 \(minutes) 分钟，做什么好")
    }
}

struct TodayPlanCard: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    @AppStorage(AIPrefs.enabled) private var assistantOn = true
    @AppStorage(AIPrefs.provider) private var provider = AIConfig.Provider.server.rawValue
    // No onAppear here: in a List a row that draws nothing never appears.
    var body: some View {
        if shown {
            card(TodayPlanSummary(tasks: model.data.tasks, now: model.now, timeZone: model.timeZone))
        }
    }

    private var shown: Bool {
        assistantOn && model.settings.settings.planCard && model.settings.planCardClosed != model.today
    }

    /// Whether a request can go anywhere: signed in for the server, or a
    /// service of one's own filled in.
    private var canAsk: Bool {
        if model.assistant.isScripted { return true }
        if provider == AIConfig.Provider.custom.rawValue { return model.assistant.loadConfig().isCustomComplete }
        return model.services?.sync.account != nil || model.services == nil
    }

    private func card(_ summary: TodayPlanSummary) -> some View {
        VStack(alignment: .leading, spacing: 8 * s) {
            HStack(alignment: .firstTextBaseline, spacing: 6 * s) {
                Image(systemName: "sparkles").foregroundStyle(Palette.accent)
                Text("今日计划").uiFont(.subheadline, weight: .semibold)
                Spacer(minLength: 4 * s)
                Button {
                    withAnimation(.snappy) { model.settings.closePlanCard(model.today) }
                } label: {
                    Image(systemName: "xmark")
                        .uiFont(.caption, weight: .semibold)
                        .foregroundStyle(.secondary)
                        .frame(width: 22 * s, height: 22 * s)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("今天不再显示")
                .accessibilityLabel("关闭今日计划")
            }
            Text(summary.line)
                .uiFont(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            if canAsk {
                HStack(spacing: 8 * s) {
                    Button {
                        model.assistant.ask(PlanRequests.plan.sent, shown: PlanRequests.plan.shown)
                    } label: {
                        // Icon and title laid out by hand: a Label in iOS's
                        // prominent button left the icon out (an empty gap).
                        HStack(spacing: 5 * s) {
                            Image(systemName: "wand.and.stars")
                            Text("帮我排一下")
                        }
                    }
                    .modifier(PrimaryButton())
                    .controlSize(.small)
                    if summary.overdue >= TodayPlanSummary.tidyFrom {
                        let tidy = PlanRequests.tidy(summary.overdue)
                        Button {
                            model.assistant.ask(tidy.sent, shown: tidy.shown)
                        } label: {
                            Text("\(summary.overdue) 个过期 · 整理")
                        }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                        .tint(.red)
                    }
                }
                .disabled(model.assistant.isRunning)
            } else {
                Button {
                    model.openAccountSettings()
                } label: {
                    Label("登录后可以让 AI 帮你排", systemImage: "person.crop.circle")
                }
                .buttonStyle(.borderless)
                .uiFont(.callout)
            }
        }
        .padding(.horizontal, 12 * s)
        .padding(.vertical, 10 * s)
        .background(Palette.accent.opacity(0.07), in: RoundedRectangle(cornerRadius: 10 * s, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 10 * s, style: .continuous).strokeBorder(Palette.accent.opacity(0.18)))
        .listRowSeparator(.hidden)
        .selectionDisabled()
        .transition(.opacity)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("今日计划")
    }
}

extension AppModel {
    /// 设置 → 账号: the Mac's Settings window on that tab, the iOS settings.
    func openAccountSettings() {
        #if os(macOS)
        SettingsNavigation.shared.request(.account)
        #endif
        present.settings = true
    }
}
