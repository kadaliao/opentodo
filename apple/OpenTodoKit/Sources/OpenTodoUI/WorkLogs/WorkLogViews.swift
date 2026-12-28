// Where work logs are listed: 进度记录 in a task's detail, 工作记录 in
// 回顾 (by day, with the tasks finished that day).

import OpenTodoDomain
import SwiftUI
#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// 进度记录 of a task's detail: newest day first, the last few until asked
/// for all.
struct WorkLogsSection: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    var taskId: String
    var readOnly: Bool

    @State private var showsAll = false
    private static let short = 5

    var body: some View {
        let logs = model.workLogs.logs(of: taskId)
        if !readOnly || !logs.isEmpty {
            let shown = showsAll ? logs : Array(logs.prefix(Self.short))
            Section {
                if let note = model.workLogs.serverNote {
                    Label(note, systemImage: "exclamationmark.triangle")
                        .uiFont(.caption)
                        .foregroundStyle(.secondary)
                }
                if !readOnly {
                    Button {
                        model.present.workLog = WorkLogRequest(taskId: taskId)
                    } label: {
                        HStack(spacing: 8 * s) {
                            Image(systemName: "plus").frame(width: PriorityCheckbox.defaultSize * s)
                            Text("记一下进展")
                        }
                        .foregroundStyle(.tint)
                        // The whole row, not just the words.
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)
                }
                ForEach(shown) { log in
                    WorkLogRow(log: log, note: dateLabel(log.day, today: model.today), readOnly: readOnly)
                }
                .onDelete(perform: readOnly ? nil : { offsets in
                    for i in offsets {
                        let log = shown[i]
                        model.run { await model.workLogs.delete(log) }
                    }
                })
                if logs.count > shown.count {
                    Button { showsAll = true } label: {
                        Text("显示全部 \(logs.count) 条")
                            .foregroundStyle(.tint)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.borderless)
                }
            } header: {
                Text(verbatim: logs.isEmpty ? "进度记录" : "进度记录 \(logs.count)").uiDefaultFont(.headline)
            }
        }
    }
}

/// An entry: its text, and under it what isn't clear from where it's
/// listed (its day, or its task). Click or tap to edit.
struct WorkLogRow: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    var log: WorkLog
    var note: String?
    var readOnly = false

    var body: some View {
        Button {
            model.present.workLog = WorkLogRequest(log: log)
        } label: {
            VStack(alignment: .leading, spacing: 2 * s) {
                Text(log.content).uiFont(.body).foregroundStyle(.primary).multilineTextAlignment(.leading)
                if let note {
                    Text(note).uiFont(.caption).foregroundStyle(.secondary).lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .allowsHitTesting(!readOnly)
        .accessibilityHint(readOnly ? "" : "编辑这条记录")
        .contextMenu {
            Button("拷贝", systemImage: "doc.on.doc") { copyText(log.content) }
            if !readOnly {
                Button("编辑…", systemImage: "pencil") { model.present.workLog = WorkLogRequest(log: log) }
                Button("删除", systemImage: "trash", role: .destructive) {
                    model.run { await model.workLogs.delete(log) }
                }
            }
        }
    }
}

/// 工作记录 of 回顾: the period's days, newest first, each with what was
/// written down and the tasks finished; 记一条 and 复制为文字.
struct ReviewWorkLogs: View {
    @Environment(\.uiScale) private var s
    @Environment(AppModel.self) private var model
    var period: ReviewPeriod

    /// Enough for a week; a month shows these until asked for all.
    private static let short = 7
    @State private var showsAll = false

    var body: some View {
        let range = period.stats.range(today: model.today)
        let days = workDays(model.workLogs.logs, tasks: model.data.tasks, range: range, timeZone: model.timeZone)
        let shown = showsAll ? days.reversed() : days.reversed().prefix(Self.short).map { $0 }
        VStack(alignment: .leading, spacing: 10 * s) {
            HStack(alignment: .firstTextBaseline, spacing: 14 * s) {
                Text("工作记录").uiFont(.headline)
                Spacer(minLength: 0)
                Button("复制为文字") { copy(days, range: range) }
                    .help("把\(period.label)完成的任务和工作记录按天拼成文字，可以贴给写周报、月报的助手")
                    .disabled(days.isEmpty)
                Button("记一条") { model.present.workLog = WorkLogRequest() }
            }
            .buttonStyle(.borderless)
            .foregroundStyle(.primary)
            if let note = model.workLogs.serverNote {
                Label(note, systemImage: "exclamationmark.triangle").uiFont(.caption).foregroundStyle(.secondary)
            }
            if days.isEmpty {
                Text("这段时间还没有记录。下班前记一条今天做了什么，忘了的话之后可以补。")
                    .uiFont(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ForEach(Array(shown.enumerated()), id: \.element.id) { i, day in
                if i > 0 { Divider() }
                dayView(day)
            }
            if days.count > shown.count {
                Button("显示全部 \(days.count) 天") { showsAll = true }
                    .buttonStyle(.borderless)
                    .uiFont(.callout)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .panel()
        .onChange(of: period) { showsAll = false }
    }

    private func dayView(_ day: WorkDay) -> some View {
        VStack(alignment: .leading, spacing: 6 * s) {
            Text(daySectionTitle(day.day, today: model.today)).uiFont(.subheadline, weight: .semibold).foregroundStyle(.secondary)
            ForEach(day.logs) { log in
                WorkLogRow(log: log, note: log.taskId.flatMap { model.task($0)?.title })
            }
            if !day.finished.isEmpty {
                HStack(alignment: .firstTextBaseline, spacing: 6 * s) {
                    Image(systemName: "checkmark.circle").foregroundStyle(.tint)
                    Text("完成 \(day.finished.count) 件：" + day.finished.map(\.title).joined(separator: "、"))
                        .fixedSize(horizontal: false, vertical: true)
                }
                .uiFont(.callout)
                .foregroundStyle(.secondary)
                .accessibilityElement(children: .combine)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func copy(_ days: [WorkDay], range: StatsRange) {
        let tasks = Dictionary(model.data.tasks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        copyText(workDaysText(days, title: period.label, range: range, tasks: tasks, lists: model.listsById))
        model.notices.show("已复制\(period.label)的工作记录")
    }
}

private func copyText(_ text: String) {
    #if os(macOS)
    NSPasteboard.general.clearContents()
    NSPasteboard.general.setString(text, forType: .string)
    #else
    UIPasteboard.general.string = text
    #endif
}
