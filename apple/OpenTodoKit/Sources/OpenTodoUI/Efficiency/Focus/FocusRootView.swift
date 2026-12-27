// 专注: the module's root. The big timer ring (pomodoro or stopwatch) with
// its buttons and the task it's for, the background sounds, today's totals
// and sessions; the records, statistics and settings open from the toolbar.
//
// A self-contained component. The timer is a value (`FocusTimer`, from the
// domain) the caller keeps: every change comes back through
// `onTimerChange` to be saved, and the timer passed in on the next launch
// carries on where the clock says it is. Finished sessions, deleted ones
// (tombstoned) and ones typed in come back through `onSaveSession`.
// `onEndScheduled` gives the moment the running pomodoro or break will end
// (nil: nothing running) for the caller to schedule a notification.
// `onPickTask` lets the caller present its own task picker and call back
// with the choice; without it a simple list of `tasks` is offered, and with
// `onCreateTask` (the caller adds a task from the text and gives it back)
// the list's field also makes a new task to focus on.
//
//     FocusRootView(timer: saved, settings: settings, sessions: sessions,
//                   tasks: openTasks, lists: lists,
//                   onTimerChange: store.saveTimer, onSaveSession: repo.save,
//                   onSettingsChange: store.saveSettings,
//                   onEndScheduled: notifier.scheduleFocusEnd)

import OpenTodoDomain
import SwiftUI

public struct FocusRootView: View {
    @Environment(\.uiScale) private var s
    public var timer: FocusTimer
    public var settings: FocusSettings
    public var sessions: [FocusSession]
    public var tasks: [TodoTask]
    public var lists: [TaskList]
    public var timeZone: TimeZone
    public var onTimerChange: (FocusTimer) -> Void
    public var onSaveSession: (FocusSession) -> Void
    public var onSettingsChange: (FocusSettings) -> Void
    public var onPickTask: ((@escaping (TodoTask?) -> Void) -> Void)?
    /// Adds a task from what was typed in the picker (quick-add text) and
    /// returns it; nil when nothing was added. Without it the picker only
    /// picks.
    public var onCreateTask: ((String) async -> TodoTask?)?
    public var onEndScheduled: (Date?) -> Void
    var clock: () -> Int
    /// Whether this view runs the clock itself (records what runs out).
    /// In the app the shared `FocusTimerStore` does, so two windows don't
    /// both record it; the view just shows the timer it's given.
    var selfTicking = true

    @State private var current: FocusTimer
    @State private var path: [FocusPage]
    @State private var confirmingAbandon = false
    @State private var pickingTask: Bool
    /// What the picker's field starts with (a debug route's text).
    private var pickText: String
    /// The task just added from the picker, until `tasks` has it: its title
    /// for the ring. (Only until then, or it would go on naming the task
    /// after it's deleted.)
    @State private var added: TodoTask?

    public init(
        timer: FocusTimer,
        settings: FocusSettings,
        sessions: [FocusSession],
        tasks: [TodoTask] = [],
        lists: [TaskList] = [],
        timeZone: TimeZone = .current,
        onTimerChange: @escaping (FocusTimer) -> Void,
        onSaveSession: @escaping (FocusSession) -> Void,
        onSettingsChange: @escaping (FocusSettings) -> Void,
        onPickTask: ((@escaping (TodoTask?) -> Void) -> Void)? = nil,
        onCreateTask: ((String) async -> TodoTask?)? = nil,
        onEndScheduled: @escaping (Date?) -> Void = { _ in }
    ) {
        self.init(timer: timer, settings: settings, sessions: sessions, tasks: tasks, lists: lists, timeZone: timeZone,
                  onTimerChange: onTimerChange, onSaveSession: onSaveSession, onSettingsChange: onSettingsChange,
                  onPickTask: onPickTask, onCreateTask: onCreateTask, onEndScheduled: onEndScheduled, clock: millisNow,
                  start: nil)
    }

    init(
        timer: FocusTimer, settings: FocusSettings, sessions: [FocusSession], tasks: [TodoTask], lists: [TaskList],
        timeZone: TimeZone, onTimerChange: @escaping (FocusTimer) -> Void, onSaveSession: @escaping (FocusSession) -> Void,
        onSettingsChange: @escaping (FocusSettings) -> Void, onPickTask: ((@escaping (TodoTask?) -> Void) -> Void)?,
        onCreateTask: ((String) async -> TodoTask?)? = nil,
        onEndScheduled: @escaping (Date?) -> Void, clock: @escaping () -> Int, start: FocusPage?,
        picking: String? = nil, selfTicking: Bool = true
    ) {
        self.selfTicking = selfTicking
        self.timer = timer
        self.settings = settings
        self.sessions = sessions
        self.tasks = tasks
        self.lists = lists
        self.timeZone = timeZone
        self.onTimerChange = onTimerChange
        self.onSaveSession = onSaveSession
        self.onSettingsChange = onSettingsChange
        self.onPickTask = onPickTask
        self.onCreateTask = onCreateTask
        self.onEndScheduled = onEndScheduled
        self.clock = clock
        self.pickText = picking ?? ""
        _pickingTask = State(initialValue: picking != nil)
        var t = timer
        // A running timer keeps the settings it started with.
        if t.phase == .idle { t.settings = settings }
        _current = State(initialValue: t)
        _path = State(initialValue: start.map { [$0] } ?? [])
    }

    private var today: Day { Day(Date(timeIntervalSince1970: Double(clock()) / 1000), in: timeZone) }

    public var body: some View {
        NavigationStack(path: $path) {
            ScrollView {
                VStack(spacing: 24 * s) {
                    Picker("模式", selection: modeBinding) {
                        Text("番茄").tag(FocusKind.pomodoro)
                        Text("正计时").tag(FocusKind.stopwatch)
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .frame(maxWidth: 240 * s)
                    .disabled(current.phase != .idle)

                    SwiftUI.TimelineView(.periodic(from: .now, by: 1)) { context in
                        let now = Int(context.date.timeIntervalSince1970 * 1000)
                        FocusRing(timer: current, now: now, taskTitle: taskTitle, onTask: chooseTask)
                    }
                    .frame(maxWidth: 320 * s)

                    controls
                    if current.mode == .pomodoro { cycleDots }
                    FocusAmbientPanel(settings: settings, focusing: current.phase == .focusing, onChange: changeSettings)
                    summaryTiles(focusSummary(sessions, on: today, in: timeZone))
                    todaySessions
                }
                .padding()
                .frame(maxWidth: 560 * s)
                .frame(maxWidth: .infinity)
            }
            .background(Color.groupedBackground)
            .navigationTitle("专注")
            .efficiencyTitleMenu()
            .toolbar {
                ToolbarItem(placement: .moreActions) {
                    Button("专注记录", systemImage: "list.bullet.rectangle") { path.append(.records) }
                }
                ToolbarItem(placement: .moreActions) {
                    Button("专注设置", systemImage: "gearshape") { path.append(.settings) }
                }
                ToolbarItem(placement: .primaryAction) {
                    Button("统计", systemImage: "chart.bar.xaxis") { path.append(.stats) }
                }
            }
            .navigationDestination(for: FocusPage.self) { page in
                switch page {
                case .stats:
                    FocusStatsView(sessions: sessions, tasks: tasks, lists: lists, today: today, timeZone: timeZone)
                case .records:
                    FocusRecordsView(sessions: sessions, tasks: tasks, today: today, timeZone: timeZone,
                                     onSaveSession: onSaveSession, clock: clock)
                case .settings:
                    FocusSettingsView(settings: settings, onChange: changeSettings)
                }
            }
        }
        .confirmationDialog("放弃这次专注？", isPresented: $confirmingAbandon, titleVisibility: .visible) {
            Button("放弃", role: .destructive) { perform(.abandon) }
        } message: {
            Text(current.elapsed(at: clock()) >= focusMinimumSeconds
                ? "已专注的时间会记下来，但不算一个番茄。"
                : "不足\(focusMinimumSeconds / 60)分钟，不会记录。")
        }
        .sheet(isPresented: $pickingTask) {
            FocusTaskPicker(
                tasks: tasks, lists: lists, selected: current.taskId,
                now: LocalDateTime.now(in: timeZone, now: Date(timeIntervalSince1970: Double(clock()) / 1000)),
                text: pickText, onCreate: onCreateTask
            ) { t in
                setTask(t)
            }
        }
        .task(id: current.isRunning) {
            guard selfTicking else { return }
            catchUp()
            while current.isRunning, !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                catchUp()
            }
        }
        .onChange(of: added.map { a in tasks.contains { $0.id == a.id } } ?? false) { _, arrived in
            if arrived { added = nil }
        }
        .onChange(of: timer) { _, new in
            var t = new
            if t.phase == .idle { t.settings = settings }
            if t != current { current = t }
        }
        .onChange(of: settings) { _, new in
            guard current.phase == .idle else { return }
            current.settings = new
            onTimerChange(current)
        }
    }

    // MARK: Parts

    private var modeBinding: Binding<FocusKind> {
        Binding(get: { current.mode }, set: { m in
            current.setMode(m)
            onTimerChange(current)
        })
    }

    private var controls: some View {
        let cs = focusControls(current)
        return HStack(spacing: 16 * s) {
            ForEach(Array(cs.enumerated()), id: \.element) { i, c in
                if i == 0 {
                    Button {
                        perform(c)
                    } label: {
                        Label(c.title, systemImage: c.symbol)
                            .frame(minWidth: 120 * s)
                    }
                    .buttonStyle(.borderedProminent)
                } else {
                    Button(role: c == .abandon ? .destructive : nil) {
                        if c == .abandon { confirmingAbandon = true } else { perform(c) }
                    } label: {
                        Label(c.title, systemImage: c.symbol)
                            .frame(minWidth: 80 * s)
                    }
                    .buttonStyle(.bordered)
                }
            }
        }
        .controlSize(.large)
        .buttonBorderShape(.capsule)
        .animation(.snappy, value: cs)
    }

    private var cycleDots: some View {
        let (done, total) = focusCycleDots(current)
        return HStack(spacing: 6 * s) {
            ForEach(0..<total, id: \.self) { i in
                Circle()
                    .fill(i < done ? Color.accentColor : Color.secondary.opacity(0.25))
                    .frame(width: 7 * s, height: 7 * s)
            }
        }
        .accessibilityElement()
        .accessibilityLabel(Text("距长休息还有\(total - done)个番茄"))
    }

    private func summaryTiles(_ s: FocusSummary) -> some View {
        Grid(horizontalSpacing: 12) {
            GridRow {
                StatTile(title: "今日专注", value: durationText(s.seconds), unit: "", symbol: "clock.fill", tint: .accentColor)
                StatTile(title: "今日番茄", value: "\(s.pomodoros)", unit: "个", symbol: "timer", tint: .red)
            }
        }
    }

    @ViewBuilder
    private var todaySessions: some View {
        let todays = focusSessions(sessions, from: today, through: today, in: timeZone).sorted { $0.startedAt > $1.startedAt }
        if !todays.isEmpty {
            VStack(alignment: .leading, spacing: 0) {
                HStack {
                    Text("今天的专注").uiFont(.headline)
                    Spacer()
                    Button("全部记录") { path.append(.records) }.uiFont(.subheadline)
                }
                .padding(.bottom, 8 * s)
                ForEach(todays.prefix(5)) { session in
                    FocusSessionRow(session: session, taskTitle: tasks.first { $0.id == session.taskId }?.title, timeZone: timeZone)
                        .padding(.vertical, 6 * s)
                    if session.id != todays.prefix(5).last?.id { Divider() }
                }
            }
            .panel()
        }
    }

    private var taskTitle: String? {
        // A task that isn't among `tasks` (deleted) is no task: the ring
        // offers 选择任务 again.
        current.taskId.flatMap { id in
            tasks.first { $0.id == id }?.title ?? (added?.id == id ? added?.title : nil)
        }
    }

    // MARK: Actions

    private func perform(_ c: FocusControl) {
        // Settings changed while the timer ran take effect from the next start.
        if current.phase == .idle { current.settings = settings }
        if let s = applyFocusControl(c, to: &current, at: clock()) { onSaveSession(s) }
        onTimerChange(current)
        scheduleEnd()
    }

    /// Records whatever ran out since the last look.
    private func catchUp() {
        let was = current
        let recorded = current.tick(at: clock())
        // A break that ran out moves the timer on too (FocusTimerStore).
        guard current != was else { return }
        recorded.forEach(onSaveSession)
        if let ended = focusStretchEnded(was: was.phase, now: current, recorded: !recorded.isEmpty),
           let chime = FocusSounds.chime(after: ended, settings) {
            FocusSoundPlayer.shared.play(chime)
        }
        onTimerChange(current)
        if !recorded.isEmpty || current.isRunning { scheduleEnd() }
    }

    private func scheduleEnd() {
        onEndScheduled(current.endsAt(at: clock()).map { Date(timeIntervalSince1970: Double($0) / 1000) })
    }

    private func chooseTask() {
        if let onPickTask {
            onPickTask { setTask($0) }
        } else {
            pickingTask = true
        }
    }

    private func setTask(_ t: TodoTask?) {
        added = t.flatMap { t in tasks.contains { $0.id == t.id } ? nil : t }
        current.taskId = t?.id
        onTimerChange(current)
    }

    private func changeSettings(_ s: FocusSettings) {
        onSettingsChange(s)
    }
}

/// The pages the focus root pushes.
enum FocusPage: Hashable {
    case stats
    case records
    case settings
}

// MARK: - Ring

struct FocusRing: View {
    @Environment(\.uiScale) private var s
    var timer: FocusTimer
    var now: Int
    var taskTitle: String?
    var onTask: () -> Void

    private var tint: Color {
        if case .resting = timer.phase { return .green }
        return timer.phase == .paused ? .orange : .accentColor
    }

    var body: some View {
        let progress = timer.progress(at: now)
        ZStack {
            Circle().stroke(Color.secondary.opacity(0.14), lineWidth: 14 * s)
            Circle()
                .trim(from: 0, to: progress ?? (timer.phase == .idle ? 0 : 1))
                .stroke(tint, style: StrokeStyle(lineWidth: 14 * s, lineCap: .round))
                .rotationEffect(.degrees(-90))
                .animation(.linear(duration: 1), value: progress)
            VStack(spacing: 10 * s) {
                Text(focusPhaseTitle(timer))
                    .uiFont(.subheadline, weight: .medium)
                    .foregroundStyle(.secondary)
                Text(clockText(focusClockSeconds(timer, at: now)))
                    .uiFont(size: 60, weight: .light, design: .rounded)
                    .monospacedDigit()
                    .contentTransition(.numericText(countsDown: timer.mode == .pomodoro))
                    .minimumScaleFactor(0.5)
                    .lineLimit(1)
                Button(action: onTask) {
                    HStack(spacing: 5 * s) {
                        Label(taskTitle ?? "选择任务", systemImage: taskTitle == nil ? "plus.circle" : "checklist")
                            .lineLimit(1)
                        if taskTitle != nil {
                            Image(systemName: "chevron.down")
                                .uiFont(.caption2, weight: .semibold)
                                .foregroundStyle(.secondary)
                                .accessibilityHidden(true)
                        }
                    }
                    .uiFont(.subheadline)
                    .padding(.horizontal, 12 * s)
                    .padding(.vertical, 6 * s)
                    .background(Color.secondary.opacity(0.12), in: .capsule)
                }
                .buttonStyle(.plain)
                .foregroundStyle(taskTitle == nil ? .secondary : .primary)
                .frame(maxWidth: 200 * s)
                .accessibilityHint(taskTitle == nil ? "" : "更换任务")
                .help(taskTitle == nil ? "" : "更换任务")
            }
            .padding(36 * s)
        }
        .aspectRatio(1, contentMode: .fit)
        .accessibilityElement(children: .contain)
    }
}

// MARK: - Session row

struct FocusSessionRow: View {
    @Environment(\.uiScale) private var s
    var session: FocusSession
    var taskTitle: String?
    var timeZone: TimeZone

    var body: some View {
        HStack(spacing: 12 * s) {
            Image(systemName: session.kind == .stopwatch ? "stopwatch.fill" : (session.completed ? "timer" : "timer.circle"))
                .uiFont(.body)
                .foregroundStyle(session.kind == .pomodoro && session.completed ? Color.red : .secondary)
                .frame(width: 24 * s)
            VStack(alignment: .leading, spacing: 2 * s) {
                Text(taskTitle ?? (session.note.isEmpty ? "专注" : session.note)).lineLimit(1)
                Text(focusTimeRange(session, in: timeZone) + (session.kind == .pomodoro && !session.completed ? " · 未完成" : ""))
                    .uiFont(.footnote)
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
            }
            Spacer()
            Text(durationText(session.duration))
                .uiFont(.callout)
                .foregroundStyle(.secondary)
                .monospacedDigit()
        }
        .accessibilityElement(children: .combine)
    }
}

// MARK: - Task picker

/// The built-in task picker, used when the caller doesn't give its own: the
/// open tasks under one field. Typing narrows them; with `onCreate` it also
/// names a new task, offered in the row right under the field, and Return
/// adds it and picks it (or picks the task already called that).
struct FocusTaskPicker: View {
    @Environment(\.uiScale) private var s
    var tasks: [TodoTask]
    var lists: [TaskList]
    var selected: String?
    var now: LocalDateTime
    var onCreate: ((String) async -> TodoTask?)?
    var onPick: (TodoTask?) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var query: String
    @State private var adding = false
    @FocusState private var typing: Bool

    init(tasks: [TodoTask], lists: [TaskList], selected: String?, now: LocalDateTime, text: String = "",
         onCreate: ((String) async -> TodoTask?)? = nil, onPick: @escaping (TodoTask?) -> Void) {
        self.tasks = tasks
        self.lists = lists
        self.selected = selected
        self.now = now
        self.onCreate = onCreate
        self.onPick = onPick
        _query = State(initialValue: text)
    }

    private var shown: FocusPickList {
        var l = focusPickList(tasks, query: query, now: now)
        if onCreate == nil { l.newTitle = nil }
        return l
    }

    var body: some View {
        let shown = shown
        NavigationStack {
            VStack(spacing: 0) {
                // Above the list, so it stays put while the tasks scroll.
                field
                    .padding(.horizontal, 10 * s)
                    .padding(.vertical, 8 * s)
                    .background(Color.secondary.opacity(0.12), in: .rect(cornerRadius: 10 * s))
                    .padding(.horizontal, 16 * s)
                    .padding(.top, 4 * s)
                    .padding(.bottom, 10 * s)
                List {
                    if let title = shown.newTitle {
                        Section {
                            Button(action: add) {
                                HStack(spacing: 8 * s) {
                                    Image(systemName: "plus.circle.fill")
                                    Text("新建任务“\(title)”").lineLimit(1)
                                    if !shown.newDetail.isEmpty {
                                        Text(shown.newDetail).foregroundStyle(.secondary).lineLimit(1).layoutPriority(-1)
                                    }
                                    Spacer(minLength: 8 * s)
                                    #if os(macOS)
                                    Image(systemName: "return").uiFont(.footnote).foregroundStyle(.tertiary)
                                        .accessibilityHidden(true)
                                    #endif
                                }
                                .foregroundStyle(Color.accentColor)
                                .padding(.vertical, Self.rowPadding * s)
                                .contentShape(.rect)
                            }
                            .buttonStyle(.plain)
                            .disabled(adding)
                            .accessibilityIdentifier("focus.pick.new")
                        }
                    }
                    Section {
                        if selected != nil, query.isEmpty {
                            Button("不关联任务", systemImage: "minus.circle") { pick(nil) }
                                .padding(.vertical, Self.rowPadding * s)
                        }
                        ForEach(shown.tasks) { t in
                            Button {
                                pick(t)
                            } label: {
                                HStack {
                                    VStack(alignment: .leading, spacing: 2 * s) {
                                        Text(t.title.isEmpty ? "无标题" : t.title).foregroundStyle(.primary)
                                        Text(lists.first { $0.id == t.listId }?.name ?? "收集箱").uiFont(.footnote).foregroundStyle(.secondary)
                                    }
                                    Spacer()
                                    if t.id == selected { Image(systemName: "checkmark").foregroundStyle(Color.accentColor) }
                                }
                                .padding(.vertical, Self.rowPadding * s)
                                .contentShape(.rect)
                            }
                            .buttonStyle(.plain)
                        }
                    } footer: {
                        if let hint = hint(shown) { Text(hint).uiDefaultFont(.subheadline) }
                    }
                }
            }
            #if os(iOS)
            // The list's own top margin is for a list that starts the page.
            .contentMargins(.top, 6, for: .scrollContent)
            .background(Color.groupedBackground)
            #endif
            .navigationTitle("专注于")
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
            }
        }
        #if os(macOS)
        .frame(minWidth: 360 * s, minHeight: 420 * s)
        // On a Mac the keyboard is at hand: type straight away. (A phone
        // would cover half the tasks with its keyboard.)
        .onAppear { typing = true }
        #endif
    }

    /// The Mac's list rows are tight for two lines of text.
    #if os(macOS)
    private static let rowPadding: CGFloat = 3
    #else
    private static let rowPadding: CGFloat = 0
    #endif

    private var field: some View {
        HStack(spacing: 8 * s) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
            TextField(onCreate == nil ? "搜索任务" : "搜索或新建任务", text: $query)
                .textFieldStyle(.plain)
                .focused($typing)
                .submitLabel(.done)
                .onSubmit(submit)
                .accessibilityIdentifier("focus.pick.field")
            if !query.isEmpty {
                Button("清除", systemImage: "xmark.circle.fill") { query = "" }
                    .labelStyle(.iconOnly)
                    .buttonStyle(.plain)
                    .foregroundStyle(.tertiary)
            }
        }
    }

    /// Under the list when it has nothing to pick.
    private func hint(_ l: FocusPickList) -> String? {
        guard l.tasks.isEmpty, l.newTitle == nil else { return nil }
        if query.trimmingCharacters(in: .whitespaces).isEmpty {
            return onCreate == nil ? "没有未完成的任务。" : "没有未完成的任务，输入名称新建一个。"
        }
        return "没有找到任务。"
    }

    /// Return: the task called just this, else a new one.
    private func submit() {
        let l = shown
        if let t = l.exact { pick(t) } else if l.newTitle != nil { add() }
    }

    private func pick(_ t: TodoTask?) {
        onPick(t)
        dismiss()
    }

    private func add() {
        guard let onCreate, !adding else { return }
        adding = true
        let text = query
        Task {
            if let t = await onCreate(text) { pick(t) } else { adding = false }
        }
    }
}
