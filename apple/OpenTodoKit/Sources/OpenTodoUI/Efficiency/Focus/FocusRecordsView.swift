// 专注记录: every session by day, latest first; swipe to delete, + to add
// one by hand. And the focus settings.

import OpenTodoDomain
import SwiftUI

struct FocusRecordsView: View {
    var sessions: [FocusSession]
    var tasks: [TodoTask]
    var today: Day
    var timeZone: TimeZone
    var onSaveSession: (FocusSession) -> Void
    var clock: () -> Int

    @State private var adding = false

    var body: some View {
        let days = focusRecordDays(sessions, in: timeZone)
        List {
            if days.isEmpty {
                ContentUnavailableView("还没有专注记录", systemImage: "timer", description: Text("开始一个番茄，或者点加号补记一条。"))
            }
            ForEach(days, id: \.day) { group in
                Section {
                    ForEach(group.sessions) { s in
                        FocusSessionRow(session: s, taskTitle: tasks.first { $0.id == s.taskId }?.title, timeZone: timeZone)
                            .swipeActions {
                                Button("删除", systemImage: "trash", role: .destructive) { onSaveSession(deletedSession(s, now: clock())) }
                            }
                            .contextMenu {
                                Button("删除", systemImage: "trash", role: .destructive) { onSaveSession(deletedSession(s, now: clock())) }
                            }
                    }
                } header: {
                    Group {
                        HStack {
                            Text(group.day == today ? "今天" : dayText(group.day, today: today))
                            Spacer()
                            Text(durationText(group.sessions.reduce(0) { $0 + $1.duration }))
                                .monospacedDigit()
                        }
                    }
                    .uiDefaultFont(.subheadline, weight: .semibold)
                }
            }
        }
        .navigationTitle("专注记录")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("补记", systemImage: "plus") { adding = true }
            }
        }
        .sheet(isPresented: $adding) {
            FocusSessionEditor(tasks: tasks, today: today) { day, start, minutes, kind, taskId, note in
                onSaveSession(manualFocusSession(day: day, startMinute: start, minutes: minutes, kind: kind,
                                                 taskId: taskId, note: note, in: timeZone, now: clock()))
            }
        }
    }
}

/// 补记一条专注.
struct FocusSessionEditor: View {
    @Environment(\.uiScale) private var s
    var tasks: [TodoTask]
    var today: Day
    var onSave: (Day, Int, Int, FocusKind, String?, String) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var day: Day
    @State private var start = 9 * 60
    @State private var minutes = 25
    @State private var kind = FocusKind.pomodoro
    @State private var taskId: String?
    @State private var note = ""

    init(tasks: [TodoTask], today: Day, onSave: @escaping (Day, Int, Int, FocusKind, String?, String) -> Void) {
        self.tasks = tasks
        self.today = today
        self.onSave = onSave
        _day = State(initialValue: today)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker("类型", selection: $kind) {
                        Text("番茄").tag(FocusKind.pomodoro)
                        Text("正计时").tag(FocusKind.stopwatch)
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    DatePicker("日期", selection: $day.date, in: ...today.start(), displayedComponents: .date)
                    DatePicker("开始", selection: $start.timeOfDay, displayedComponents: .hourAndMinute)
                    Stepper(value: $minutes, in: 1...600, step: 5) {
                        LabeledContent("时长", value: durationText(minutes * 60))
                    }
                }
                Section {
                    Picker("任务", selection: $taskId) {
                        Text("不关联").tag(String?.none)
                        ForEach(tasks.filter { isOpen($0) && $0.deletedAt == nil }) { t in
                            Text(t.title).tag(Optional(t.id))
                        }
                    }
                    TextField("备注", text: $note, axis: .vertical)
                }
            }
            .formStyle(.grouped)
            .navigationTitle("补记专注")
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("添加") {
                        onSave(day, start, minutes, kind, taskId, note.trimmingCharacters(in: .whitespacesAndNewlines))
                        dismiss()
                    }
                }
            }
        }
        #if os(macOS)
        .frame(minWidth: 400 * s, minHeight: 420 * s)
        #endif
    }
}

// MARK: - Settings

struct FocusSettingsView: View {
    var settings: FocusSettings
    var onChange: (FocusSettings) -> Void

    @State private var draft: FocusSettings

    init(settings: FocusSettings, onChange: @escaping (FocusSettings) -> Void) {
        self.settings = settings
        self.onChange = onChange
        _draft = State(initialValue: settings)
    }

    var body: some View {
        Form {
            Section {
                Stepper(value: $draft.pomodoroMinutes, in: 5...120, step: 5) {
                    LabeledContent("番茄", value: "\(draft.pomodoroMinutes)分钟")
                }
                Stepper(value: $draft.shortBreakMinutes, in: 1...30) {
                    LabeledContent("短休息", value: "\(draft.shortBreakMinutes)分钟")
                }
                Stepper(value: $draft.longBreakMinutes, in: 5...60, step: 5) {
                    LabeledContent("长休息", value: "\(draft.longBreakMinutes)分钟")
                }
                Stepper(value: $draft.longBreakEvery, in: 2...8) {
                    LabeledContent("长休息间隔", value: "每\(draft.longBreakEvery)个番茄")
                }
            } header: {
                Text("时长").uiDefaultFont(.headline)
            }
            Section {
                Toggle("自动开始下一个", isOn: $draft.autoStartNext)
            } footer: {
                Group {
                    Text("自动开始：番茄结束后直接开始休息，休息结束后直接开始下一个番茄。不足\(focusMinimumSeconds / 60)分钟的专注不会记录。")
                }
                .uiDefaultFont(.subheadline)
            }
            Section {
                Toggle("结束提示音", isOn: $draft.endSound)
                if draft.endSound {
                    chimePicker("番茄结束", $draft.focusEndSound, fallback: FocusSounds.defaultFocusEnd)
                    chimePicker("休息结束", $draft.breakEndSound, fallback: FocusSounds.defaultBreakEnd)
                }
            } header: {
                Text("声音").uiDefaultFont(.headline)
            }
            Section {
                Picker("背景音", selection: ambient) {
                    Text("无").tag("")
                    ForEach(FocusSounds.ambients) { Text($0.name).tag($0.id) }
                }
                if !draft.ambientSound.isEmpty {
                    LabeledContent("音量") {
                        Slider(value: volume, in: 0.05...1) {
                            Text("背景音音量")
                        } minimumValueLabel: {
                            Image(systemName: "speaker.fill")
                        } maximumValueLabel: {
                            Image(systemName: "speaker.wave.3.fill")
                        }
                        .labelsHidden()
                        #if os(macOS)
                        .frame(maxWidth: 220)
                        #endif
                    }
                }
            } footer: {
                Text("背景音在专注时循环播放，暂停、休息和结束时停下。")
                    .uiDefaultFont(.subheadline)
            }
        }
        .formStyle(.grouped)
        .navigationTitle("专注设置")
        #if os(iOS)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .onChange(of: draft) { _, new in onChange(new) }
    }

    /// A chime's picker; what is picked plays.
    private func chimePicker(_ title: String, _ value: Binding<String>, fallback: String) -> some View {
        let known = Binding<String>(
            get: { FocusSounds.chime(value.wrappedValue, fallback: fallback)?.id ?? FocusSounds.none },
            set: { new in
                value.wrappedValue = new
                if let c = FocusSounds.chime(new, fallback: fallback) { FocusSoundPlayer.shared.play(c) }
            })
        return Picker(title, selection: known) {
            ForEach(FocusSounds.chimes) { Text($0.name).tag($0.id) }
            Text("无").tag(FocusSounds.none)
        }
    }

    /// The background sound; what is picked plays for a few seconds.
    private var ambient: Binding<String> {
        Binding(
            get: { FocusSounds.ambient(draft.ambientSound)?.id ?? "" },
            set: { new in
                draft.ambientSound = new
                FocusSoundPlayer.shared.preview(FocusSounds.ambient(new), volume: Double(draft.ambientVolume) / 100)
            })
    }

    private var volume: Binding<Double> {
        Binding(
            get: { Double(draft.ambientVolume) / 100 },
            set: {
                draft.ambientVolume = max(1, min(100, Int(($0 * 100).rounded())))
                FocusSoundPlayer.shared.setVolume(Double(draft.ambientVolume) / 100)
            })
    }
}

