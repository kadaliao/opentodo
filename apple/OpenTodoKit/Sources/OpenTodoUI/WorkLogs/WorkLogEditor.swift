// The work log editor: what was done, and which day it was. Opened by
// `model.present.workLog` from a task's 进度记录, from 回顾 (记一条), and
// by an entry in either. The day starts at today; 昨天 and 前天 are one
// tap, for what wasn't written down at the time.

import OpenTodoDomain
import SwiftUI

struct WorkLogEditorSheet: View {
    @Environment(\.uiScale) private var s
    @Environment(\.dismiss) private var dismiss
    @Environment(AppModel.self) private var model
    let request: WorkLogRequest

    @State private var content: String
    @State private var day: Day
    @FocusState private var focused: Bool

    init(request: WorkLogRequest, today: Day) {
        self.request = request
        _content = State(initialValue: request.log?.content ?? "")
        _day = State(initialValue: request.log?.day ?? today)
    }

    private var task: TodoTask? { (request.log?.taskId ?? request.taskId).flatMap { model.task($0) } }
    private var blank: Bool { content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextEditor(text: $content)
                        .uiFont(.body)
                        .focused($focused)
                        .scrollContentBackground(.hidden)
                        .frame(minHeight: 110 * s)
                        .overlay(alignment: .topLeading) {
                            if content.isEmpty {
                                Text(request.taskId == nil && request.log?.taskId == nil ? "做了什么？" : "有什么进展？")
                                    .foregroundStyle(.tertiary)
                                    // Where the text view starts its text.
                                    .padding(.horizontal, 5)
                                    #if os(iOS)
                                    .padding(.vertical, 8)
                                    #endif
                                    .allowsHitTesting(false)
                                    .accessibilityHidden(true)
                            }
                        }
                        .accessibilityLabel("内容")
                } header: {
                    if let task {
                        Label(task.title, systemImage: "checklist").lineLimit(1).uiDefaultFont(.headline)
                    }
                }
                Section {
                    // One row, or two where that's too wide (a phone).
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 8 * s) {
                            recentDays
                            Spacer(minLength: 0)
                            DatePicker("日期", selection: $day.date, displayedComponents: .date)
                                .labelsHidden()
                        }
                        VStack(alignment: .leading, spacing: 12 * s) {
                            HStack(spacing: 8 * s) { recentDays }
                            DatePicker("日期", selection: $day.date, displayedComponents: .date)
                        }
                    }
                }
                if let log = request.log {
                    Section {
                        Button("删除记录", role: .destructive) {
                            dismiss()
                            model.run { await model.workLogs.delete(log) }
                        }
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(request.log == nil ? (request.taskId == nil ? "记一条" : "记进度") : "编辑记录")
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    // Return is a new line in the text, so ⌘Return saves.
                    Button("保存", action: save)
                        .keyboardShortcut(.return, modifiers: .command)
                        .disabled(blank)
                }
            }
        }
        #if os(macOS)
        .frame(minWidth: 420 * s, minHeight: (request.log == nil ? 270 : 330) * s)
        #else
        .presentationDetents([.medium, .large])
        #endif
        .defaultFocus($focused, true)
        .onAppear { if request.log == nil { focused = true } }
    }

    private var recentDays: some View {
        ForEach(0..<3) { back in
            let d = model.today - back
            Button { day = d } label: { Text(["今天", "昨天", "前天"][back]).fixedSize() }
                .buttonStyle(.bordered)
                .tint(day == d ? Color.accentColor : .secondary)
                .accessibilityAddTraits(day == d ? .isSelected : [])
        }
    }

    private func save() {
        guard !blank else { return }
        let content = content, day = day, request = request
        dismiss()
        model.run {
            if let log = request.log {
                await model.workLogs.update(log, day: day, content: content)
            } else {
                await model.workLogs.add(day: day, content: content, taskId: request.taskId)
            }
        }
    }
}
