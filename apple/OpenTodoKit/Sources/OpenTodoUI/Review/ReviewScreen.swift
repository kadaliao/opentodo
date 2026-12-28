// 回顾: how a week or a month went, from 已完成 (its top line 本周完成 23 件 ·
// 查看回顾), the `opentodo://review` link, the Sunday reminder, or the
// assistant (“这周怎么样” → `navigate`). On the Mac and iPad it takes the
// list's place in the tasks module; on a phone it's pushed from 已完成.
//
//   - 本周 / 上周 / 本月 / 上月;
//   - the numbers: finished (against the stretches before), on time, new
//     against finished, focus (专注 on), habits (习惯 on);
//   - 工作记录 by day, with the tasks finished; 记一条, 复制为文字
//     (WorkLogs/WorkLogViews.swift);
//   - charts: by day, by list, by hour;
//   - 一直拖着的: long overdue, or a month in 收集箱, each with 改到今天,
//     清日期 and 删除;
//   - 让 AI 看看: only when pressed (it costs a request), the totals —
//     never a task — to the assistant on the fast model, for three
//     observations and three suggestions (a suggestion card).
//
// Everything is worked out here (`ReviewSummary`); nothing is stored.

import Charts
import OpenTodoAssistant
import OpenTodoDomain
import SwiftUI

struct ReviewScreen: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    @AppStorage(AIPrefs.enabled) private var assistantOn = true
    @State private var period: ReviewPeriod = .thisWeek

    var body: some View {
        let summary = self.summary
        ScrollView {
            VStack(alignment: .leading, spacing: 16 * s) {
                header(summary)
                numbers(summary)
                ReviewWorkLogs(period: period)
                byDay(summary)
                HStack(alignment: .top, spacing: 16 * s) {
                    byList(summary)
                    byHour(summary)
                }
                .modifier(StackWhenNarrow())
                stale(summary)
                if assistantOn { askAI(summary) }
            }
            .padding(20 * s)
            .frame(maxWidth: 760 * s)
            .frame(maxWidth: .infinity)
        }
        .background(Color.groupedBackground)
        .navigationTitle("回顾")
        #if os(macOS)
        .navigationSubtitle(summary.rangeLabel)
        #else
        .navigationBarTitleDisplayMode(.large)
        #endif
        .toolbar {
            if model.width != .compact {
                ToolbarItem(placement: .navigation) {
                    Button("已完成", systemImage: "chevron.backward") { model.reviewShown = false }
                        .help("回到已完成")
                }
            }
        }
        .task {
            model.efficiency.start(model)
            model.workLogs.start(model)
        }
    }

    private var summary: ReviewSummary {
        let eff = model.efficiency
        return ReviewSummary(
            period: period, tasks: model.data.tasks, lists: model.listsById, now: model.now, timeZone: model.timeZone,
            focusSessions: model.isOn(.focus) ? eff.sessions : nil,
            habits: model.isOn(.habits) ? eff.habits : nil, checkins: eff.checkins
        )
    }

    // MARK: Header

    private func header(_ summary: ReviewSummary) -> some View {
        HStack(alignment: .center, spacing: 12 * s) {
            Picker("范围", selection: $period) {
                ForEach(ReviewPeriod.allCases) { Text($0.label).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
            Spacer(minLength: 0)
            #if os(iOS)
            Text(summary.rangeLabel).uiFont(.subheadline).foregroundStyle(.secondary)
            #endif
        }
    }

    // MARK: Numbers

    private func numbers(_ summary: ReviewSummary) -> some View {
        // Two a row on a phone, as many as fit elsewhere.
        let minimum: CGFloat = model.width == .compact ? 140 : 200
        return LazyVGrid(columns: [GridItem(.adaptive(minimum: minimum * s), spacing: 12 * s, alignment: .top)], spacing: 12 * s) {
            ReviewTile(title: "完成", value: "\(summary.stats.completed)", unit: "件", symbol: "checkmark.circle.fill",
                       tint: .accentColor, note: summary.completedNote)
            ReviewTile(title: "按时完成", value: summary.onTimePercent ?? "—", unit: "", symbol: "clock.badge.checkmark.fill",
                       tint: .green, note: summary.onTimeNote)
            ReviewTile(title: "新增减完成", value: summary.netText, unit: "件", symbol: "tray.full.fill",
                       tint: summary.stats.net > 0 ? .orange : .teal, note: summary.netNote)
            if let seconds = summary.focusSeconds {
                ReviewTile(title: "专注", value: durationText(seconds), unit: "", symbol: "timer",
                           tint: .orange, note: seconds == 0 ? "这段时间没有专注记录" : nil)
            }
            if let habits = summary.habits {
                ReviewTile(title: "习惯完成率", value: summary.habitPercent ?? "—", unit: "", symbol: "leaf.fill",
                           tint: .green, note: habits.wanted == 0 ? "这段时间没有要打卡的" : "该打 \(habits.wanted) 次，打了 \(habits.done) 次")
            }
        }
    }

    // MARK: Charts

    private func byDay(_ summary: ReviewSummary) -> some View {
        VStack(alignment: .leading, spacing: 10 * s) {
            Text("每天完成").uiFont(.headline)
            Chart(summary.stats.byDay, id: \.day) { d in
                BarMark(x: .value("日期", summary.dayLabel(d.day)), y: .value("完成", d.count))
                    .foregroundStyle(d.day == model.today ? AnyShapeStyle(Color.accentColor.gradient)
                                     : AnyShapeStyle(Color.accentColor.opacity(0.55).gradient))
                    .cornerRadius(4)
            }
            .chartXAxis {
                AxisMarks { v in
                    if summary.period.isMonth {
                        // Every fifth day is enough on a month.
                        if let label = v.as(String.self), let n = Int(label), n == 1 || n % 5 == 0 { AxisValueLabel() }
                    } else {
                        AxisValueLabel()
                    }
                }
            }
            .chartYAxis { AxisMarks(position: .leading) { _ in AxisGridLine(); AxisValueLabel() } }
            .frame(height: 170 * s)
            .accessibilityLabel(Text("每天完成的任务数"))
        }
        .panel()
    }

    private func byList(_ summary: ReviewSummary) -> some View {
        let rows = Array(summary.stats.byList.prefix(6))
        return VStack(alignment: .leading, spacing: 10 * s) {
            Text("按清单").uiFont(.headline)
            if rows.isEmpty {
                Text("还没有完成的任务").uiFont(.callout).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, minHeight: 120 * s)
            } else {
                Chart(rows, id: \.key) { row in
                    BarMark(x: .value("完成", row.count), y: .value("清单", summary.listNames[row.key] ?? row.key))
                        .foregroundStyle(Palette.list(model.listsById[row.key]?.color).gradient)
                        .cornerRadius(4)
                        .annotation(position: .trailing) {
                            Text("\(row.count)").uiFont(.caption).foregroundStyle(.secondary).monospacedDigit()
                        }
                }
                .chartXAxis(.hidden)
                .frame(height: CGFloat(rows.count) * 28 * s + 10 * s)
                .accessibilityLabel(Text("按清单的完成数"))
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .panel()
    }

    private func byHour(_ summary: ReviewSummary) -> some View {
        // The hours as categories (0…23): bars of one width, every label shown.
        let hours = summary.stats.byHour.enumerated().map { (hour: "\($0.offset)", count: $0.element) }
        let peak = summary.stats.peakHour.map { "\($0)" }
        return VStack(alignment: .leading, spacing: 10 * s) {
            HStack(alignment: .firstTextBaseline) {
                Text("一天里的钟点").uiFont(.headline)
                Spacer()
                if let peak = summary.stats.peakHour {
                    Text("\(peak) 点最多").uiFont(.caption).foregroundStyle(.secondary)
                }
            }
            Chart(hours, id: \.hour) { h in
                BarMark(x: .value("钟点", h.hour), y: .value("完成", h.count), width: .ratio(0.7))
                    .foregroundStyle(h.hour == peak ? AnyShapeStyle(Color.indigo.gradient)
                                     : AnyShapeStyle(Color.indigo.opacity(0.45).gradient))
                    .cornerRadius(2)
            }
            .chartXAxis {
                AxisMarks(values: ["0", "6", "12", "18"]) { _ in AxisValueLabel() }
            }
            .chartYAxis(.hidden)
            .frame(height: 150 * s)
            .accessibilityLabel(Text("一天里各个钟点完成的任务数"))
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .panel()
    }

    // MARK: Dragging on

    @ViewBuilder private func stale(_ summary: ReviewSummary) -> some View {
        VStack(alignment: .leading, spacing: 4 * s) {
            HStack(alignment: .firstTextBaseline) {
                Text("一直拖着的").uiFont(.headline)
                Spacer()
                Text("过期 7 天以上、收集箱里 30 天以上").uiFont(.caption).foregroundStyle(.secondary)
            }
            .padding(.bottom, 4 * s)
            if summary.stale.isEmpty {
                Label("没有拖着的任务", systemImage: "checkmark.seal")
                    .uiFont(.callout)
                    .foregroundStyle(.secondary)
                    .padding(.vertical, 6 * s)
            } else {
                ForEach(Array(summary.stale.prefix(12).enumerated()), id: \.element.id) { i, item in
                    if i > 0 { Divider() }
                    StaleRow(item: item)
                }
                if summary.stale.count > 12 {
                    Text("还有 \(summary.stale.count - 12) 件").uiFont(.caption).foregroundStyle(.secondary).padding(.top, 4 * s)
                }
            }
        }
        .panel()
    }

    // MARK: AI

    private func askAI(_ summary: ReviewSummary) -> some View {
        VStack(alignment: .leading, spacing: 8 * s) {
            HStack(spacing: 6 * s) {
                Image(systemName: "sparkles").foregroundStyle(Palette.accent)
                Text("让 AI 看看").uiFont(.headline)
            }
            Text("把上面的汇总数字（不是任务明细）发给 AI，回最多三条要注意的和怎么做，能落到任务上的可以一键采纳。用一次 AI。")
                .uiFont(.callout)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Button {
                model.assistant.ask(summary.aiRequest, shown: summary.aiShown)
            } label: {
                HStack(spacing: 5 * s) {
                    Image(systemName: "sparkles")
                    Text("让 AI 看看\(summary.period.label)")
                }
            }
            .modifier(PrimaryButton())
            .disabled(model.assistant.isRunning)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .panel()
    }
}

/// A number with what it's compared to.
private struct ReviewTile: View {
    @Environment(\.uiScale) private var s
    var title: String
    var value: String
    var unit: String
    var symbol: String
    var tint: Color
    var note: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 6 * s) {
            Label(title, systemImage: symbol)
                .uiFont(.subheadline)
                .foregroundStyle(.secondary)
                .labelStyle(TintedIconLabelStyle(tint: tint))
            HStack(alignment: .firstTextBaseline, spacing: 2 * s) {
                Text(value).uiFont(.title) { $0.bold() }.monospacedDigit()
                Text(unit).uiFont(.subheadline).foregroundStyle(.secondary)
            }
            // Two lines kept for every note, so a row's tiles are as tall.
            Text(note ?? " ")
                .uiFont(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(2, reservesSpace: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .panel(padding: 14)
        .accessibilityElement(children: .combine)
    }
}

/// A task dragging on: open it, or 改到今天 / 清日期 / 删除.
private struct StaleRow: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    let item: ReviewStaleTask

    var body: some View {
        let t = model.task(item.id) ?? item.task
        HStack(spacing: 10 * s) {
            VStack(alignment: .leading, spacing: 2 * s) {
                Text(t.title).lineLimit(1)
                Text("\(item.why) · \(listName(t.listId, model.listsById))").uiFont(.caption).foregroundStyle(.secondary)
            }
            .contentShape(Rectangle())
            .onTapGesture { model.revealTaskFromReview(t.id) }
            .accessibilityAddTraits(.isButton)
            .accessibilityHint("打开这个任务")
            Spacer(minLength: 8 * s)
            Button("改到今天") { model.run { await model.setQuickDate(t, .today) } }
            if t.dueDate != nil {
                Button("清日期") { model.run { await model.setQuickDate(t, .none) } }
            }
            Button("删除", role: .destructive) { model.run { await model.trash(t) } }
        }
        .buttonStyle(.borderless)
        .uiFont(.callout)
        .padding(.vertical, 6 * s)
    }
}

/// Side by side while there's room, else one over the other.
private struct StackWhenNarrow: ViewModifier {
    @Environment(AppModel.self) private var model

    func body(content: Content) -> some View {
        if model.width == .compact {
            VStack(spacing: 16) { content }
        } else {
            content
        }
    }
}

extension AppModel {
    /// A row of 回顾 opened: on a phone pushed over it; elsewhere the task
    /// in 已完成's detail would hide nothing, so it's shown where it lives.
    func revealTaskFromReview(_ id: String) {
        if width == .compact {
            open(taskId: id)
        } else {
            revealTask(id)
        }
    }
}

/// 已完成's top line: 本周完成 23 件 · 查看回顾.
struct ReviewEntryRow: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model

    var body: some View {
        let week = StatsPeriod.thisWeek.range(today: model.today)
        let done = taskStats(model.data.tasks, range: week, now: model.now, timeZone: model.timeZone,
                             options: StatsOptions(previousCount: 0)).completed
        Button {
            model.openReview()
        } label: {
            HStack(spacing: 8 * s) {
                Image(systemName: "chart.bar.xaxis").foregroundStyle(Palette.accent)
                Text("本周完成 \(done) 件")
                Text("·").foregroundStyle(.tertiary)
                Text("查看回顾").foregroundStyle(Palette.accent)
                Image(systemName: "chevron.forward").uiFont(.caption, weight: .semibold).foregroundStyle(.tertiary)
                Spacer(minLength: 0)
            }
            .uiFont(.callout)
            .padding(.vertical, 8 * s)
            .padding(.horizontal, 12 * s)
            .background(Palette.accent.opacity(0.07), in: RoundedRectangle(cornerRadius: 10 * s, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .listRowSeparator(.hidden)
        .selectionDisabled()
        .accessibilityLabel("本周完成 \(done) 件，查看回顾")
    }
}
