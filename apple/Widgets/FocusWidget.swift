// 专注: the focus timer on the home screen / desktop (small, medium) and,
// on iPhone, the lock screen and StandBy (a ring, two lines). Idle it shows
// today's 番茄 and focus time and a 开始专注 button; running, the stage, the
// clock counting by itself (`Text(timerInterval:)`), the task and the bar,
// with 暂停 / 继续 (a break: 跳过休息). The buttons run in the app's process
// on its timer (`Intents/FocusIntents.swift`); the widget only reads the
// timer the app saved (`focus.timer`) and works out the timeline itself
// (`focusWidgetEntries`: an entry at each end of a stretch and at
// midnight). The app reloads it whenever the timer changes (`FocusSystem`).

import AppIntents
import OpenTodoSystem
import SwiftUI
import WidgetKit

struct FocusWidget: Widget {
    static let kind = "focus"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: Self.kind, provider: FocusProvider()) { entry in
            FocusWidgetView(entry: entry)
        }
        .configurationDisplayName("专注")
        .description("番茄计时：今天专注了多少，正在进行的还剩多久，点一下暂停或继续。")
        #if os(iOS)
        .supportedFamilies([.systemSmall, .systemMedium, .accessoryCircular, .accessoryRectangular])
        #else
        .supportedFamilies([.systemSmall, .systemMedium])
        #endif
    }
}

struct FocusEntry: TimelineEntry {
    let date: Date
    let state: FocusWidgetState
}

struct FocusProvider: TimelineProvider {
    static let sample: FocusWidgetState = {
        let now = Date.now
        return FocusWidgetState(
            live: FocusLiveState(stage: .focus, start: now.addingTimeInterval(-7 * 60), end: now.addingTimeInterval(18 * 60),
                                 seconds: 18 * 60, progress: 0.28, taskTitle: "写第四季度工作总结"),
            pomodoros: 3, seconds: 85 * 60)
    }()

    func placeholder(in context: Context) -> FocusEntry { FocusEntry(date: .now, state: Self.sample) }

    func getSnapshot(in context: Context, completion: @escaping @Sendable (FocusEntry) -> Void) {
        let preview = context.isPreview
        Task {
            let entries = await Self.entries()
            let first = entries.first ?? FocusEntry(date: .now, state: FocusWidgetState())
            completion(preview && first.state.live == nil && first.state.seconds == 0 ? FocusEntry(date: .now, state: Self.sample) : first)
        }
    }

    func getTimeline(in context: Context, completion: @escaping @Sendable (WidgetKit.Timeline<FocusEntry>) -> Void) {
        Task { completion(WidgetKit.Timeline(entries: await Self.entries(), policy: .atEnd)) }
    }

    static func entries() async -> [FocusEntry] {
        let db = WidgetStore.open()
        let timer = await WidgetStore.focusTimer(db)
        let sessions = await WidgetStore.focusSessions(db)
        let title = await WidgetStore.taskTitle(db, id: timer.taskId)
        let now = Int((Date.now.timeIntervalSince1970 * 1000).rounded())
        return focusWidgetEntries(timer, sessions: sessions, taskTitle: title, now: now, timeZone: .autoupdatingCurrent)
            .map { FocusEntry(date: $0.date, state: $0.state) }
    }
}

// MARK: - Look

extension FocusStage {
    /// The stage's colour: the accent for focus, blue / indigo for the
    /// breaks, orange for the stopwatch.
    var tint: Color {
        switch self {
        case .focus: WidgetLook.accent
        case .shortBreak: Color(red: 0x3E / 255, green: 0x8B / 255, blue: 0xFF / 255)
        case .longBreak: Color(red: 0x6E / 255, green: 0x5B / 255, blue: 0xE0 / 255)
        case .stopwatch: Color(red: 0xF2 / 255, green: 0x8A / 255, blue: 0x16 / 255)
        }
    }
}

/// The clock: counting by itself while running, standing still paused.
struct FocusClock: View {
    let state: FocusLiveState

    var body: some View {
        Group {
            if state.paused || state.done {
                Text(state.done ? "0:00" : state.clockText)
            } else if let end = state.end {
                Text(timerInterval: state.start...max(end, state.start), countsDown: true)
            } else {
                Text(state.start, style: .timer)
            }
        }
        .monospacedDigit()
    }
}

/// The bar: filling by itself while running.
struct FocusBar: View {
    let state: FocusLiveState

    var body: some View {
        Group {
            if !state.paused, !state.done, let end = state.end, end > state.start {
                ProgressView(timerInterval: state.start...end, countsDown: false) {
                    EmptyView()
                } currentValueLabel: {
                    EmptyView()
                }
            } else {
                ProgressView(value: state.done ? 1 : (state.progress ?? 0))
            }
        }
        .progressViewStyle(.linear)
        .tint(state.stage.tint)
        .labelsHidden()
    }
}

/// A button on the widget: the intent behind `action`.
struct FocusActionButton<Label: View>: View {
    let action: FocusRemoteAction
    @ViewBuilder let label: () -> Label

    var body: some View {
        switch action {
        case .skipBreak: Button(intent: SkipBreakIntent(), label: label)
        case .end: Button(intent: EndFocusIntent(), label: label)
        default: Button(intent: ToggleFocusIntent(), label: label)
        }
    }
}

// MARK: - Views

struct FocusWidgetView: View {
    @Environment(\.widgetFamily) private var family
    let entry: FocusEntry

    private var state: FocusWidgetState { entry.state }

    var body: some View {
        content
            .widgetURL(WidgetLook.url(.focus))
            .widgetBackground()
    }

    @ViewBuilder private var content: some View {
        switch family {
        #if os(iOS)
        case .accessoryCircular: FocusCircular(state: state)
        case .accessoryRectangular: FocusRectangular(state: state)
        #endif
        case .systemMedium: medium
        default: small
        }
    }

    private func header(_ title: String, tint: Color, symbol: String) -> some View {
        HStack(spacing: 4) {
            Image(systemName: symbol)
            Text(title)
            Spacer(minLength: 0)
        }
        .font(.subheadline.weight(.semibold))
        .foregroundStyle(tint)
        .widgetAccentable()
    }

    private func mainButton(_ action: FocusRemoteAction, tint: Color) -> some View {
        FocusActionButton(action: action) {
            Label(action == .resume ? "继续" : action.title, systemImage: action.symbol)
                .font(.caption.weight(.semibold))
                .frame(maxWidth: .infinity)
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.capsule)
        .tint(tint)
        .widgetAccentable()
    }

    // MARK: Small

    @ViewBuilder private var small: some View {
        if let live = state.live {
            VStack(alignment: .leading, spacing: 4) {
                header(live.headline, tint: live.stage.tint, symbol: live.paused ? "pause.circle.fill" : live.stage.symbol)
                FocusClock(state: live)
                    .font(.system(size: 34, weight: .semibold, design: .rounded))
                    .minimumScaleFactor(0.6)
                    .lineLimit(1)
                    .opacity(live.paused ? 0.6 : 1)
                Text(live.taskTitle ?? (live.stage.isBreak ? "放松一下" : "未关联任务"))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                FocusBar(state: live)
                Spacer(minLength: 0)
                mainButton(state.mainAction, tint: live.stage.tint)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        } else {
            VStack(alignment: .leading, spacing: 4) {
                header("专注", tint: WidgetLook.accent, symbol: "timer")
                Spacer(minLength: 0)
                HStack(alignment: .firstTextBaseline, spacing: 2) {
                    Text("\(state.pomodoros)").font(.system(size: 34, weight: .semibold, design: .rounded))
                    Text("个番茄").font(.caption).foregroundStyle(.secondary)
                }
                Text("今日专注 \(state.durationText)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .minimumScaleFactor(0.8)
                Spacer(minLength: 0)
                mainButton(.start, tint: WidgetLook.accent)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        }
    }

    // MARK: Medium

    @ViewBuilder private var medium: some View {
        let tint = state.live?.stage.tint ?? WidgetLook.accent
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                if let live = state.live {
                    header(live.headline, tint: tint, symbol: live.paused ? "pause.circle.fill" : live.stage.symbol)
                } else {
                    header("专注", tint: tint, symbol: "timer")
                }
                Text("今日 \(state.pomodoros) 个番茄 · \(state.durationText)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .layoutPriority(1)
            }
            Spacer(minLength: 0)
            HStack(alignment: .center, spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    if let live = state.live {
                        FocusClock(state: live)
                            .font(.system(size: 40, weight: .semibold, design: .rounded))
                            .minimumScaleFactor(0.6)
                            .lineLimit(1)
                            .opacity(live.paused ? 0.6 : 1)
                        Text(live.taskTitle ?? (live.stage.isBreak ? "放松一下，站起来走走" : "未关联任务"))
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    } else {
                        Text(state.nextMinutes.map { focusClockText($0 * 60) } ?? "0:00")
                            .font(.system(size: 40, weight: .semibold, design: .rounded))
                            .monospacedDigit()
                            .foregroundStyle(.secondary)
                        Text(state.idleTitle == "休息一下" ? "番茄完成，休息一下吧" : "准备好就开始吧")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 0)
                VStack(spacing: 6) {
                    mainButton(state.mainAction, tint: tint)
                    if let live = state.live, live.controls.count > 1 {
                        FocusActionButton(action: .end) {
                            Label(live.endTitle, systemImage: live.stage == .stopwatch ? "stop.fill" : "xmark")
                                .font(.caption.weight(.semibold))
                                .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(.bordered)
                        .buttonBorderShape(.capsule)
                        .tint(.secondary)
                    }
                }
                .frame(width: 104)
            }
            Spacer(minLength: 0)
            if let live = state.live {
                FocusBar(state: live)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

#if os(iOS)
// MARK: - Lock screen and StandBy

/// A ring counting down (or standing, paused); idle, today's 番茄.
private struct FocusCircular: View {
    let state: FocusWidgetState

    var body: some View {
        if let live = state.live {
            if !live.paused, let end = live.end, end > live.start {
                ProgressView(timerInterval: live.start...end, countsDown: true) {
                    Image(systemName: live.stage.symbol)
                } currentValueLabel: {
                    FocusClock(state: live).font(.system(size: 12, weight: .semibold))
                }
                .progressViewStyle(.circular)
                .widgetAccentable()
            } else {
                Gauge(value: live.paused ? (live.progress ?? 0) : 0) {
                    Image(systemName: live.paused ? "pause.fill" : live.stage.symbol)
                } currentValueLabel: {
                    if live.countsDown {
                        Text(live.clockText).font(.system(size: 12, weight: .semibold)).monospacedDigit()
                    } else {
                        FocusClock(state: live).font(.system(size: 11, weight: .semibold))
                    }
                }
                .gaugeStyle(.accessoryCircularCapacity)
                .widgetAccentable()
            }
        } else {
            ZStack {
                AccessoryWidgetBackground()
                VStack(spacing: 0) {
                    Image(systemName: "timer").font(.caption.weight(.semibold)).widgetAccentable()
                    Text("\(state.pomodoros)").font(.system(size: 20, weight: .semibold, design: .rounded))
                }
            }
            .accessibilityLabel("今日 \(state.pomodoros) 个番茄")
        }
    }
}

/// Stage and clock; idle, today's totals.
private struct FocusRectangular: View {
    let state: FocusWidgetState

    var body: some View {
        if let live = state.live {
            VStack(alignment: .leading, spacing: 1) {
                Label(live.headline, systemImage: live.paused ? "pause.fill" : live.stage.symbol)
                    .font(.headline)
                    .widgetAccentable()
                FocusClock(state: live)
                    .font(.system(size: 22, weight: .semibold, design: .rounded))
                    .lineLimit(1)
                if let title = live.taskTitle {
                    Text(title).font(.caption).lineLimit(1)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            VStack(alignment: .leading, spacing: 1) {
                Label("专注", systemImage: "timer").font(.headline).widgetAccentable()
                Text("今日 \(state.pomodoros) 个番茄").font(.body.weight(.semibold))
                Text(state.durationText).font(.caption).lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}
#endif
