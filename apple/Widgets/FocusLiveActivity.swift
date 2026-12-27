// The focus timer's Live Activity (iPhone): on the lock screen, in the
// Dynamic Island and in StandBy. The app starts, updates and ends it from
// its one timer (OpenTodoUI's `FocusSystem`); what it shows is the content
// state `FocusLiveState` (OpenTodoSystem). The clock and the bar run by
// themselves (`Text(timerInterval:)`, `ProgressView(timerInterval:)`); paused,
// they stand still. The app may be suspended when a stretch runs out: the
// activity goes stale at its end (`staleDate`) and then says 番茄完成 /
// 休息结束 until the app catches up and ends or updates it. In the Dynamic
// Island a ring runs down beside the clock; while a background sound plays,
// the opened island and the lock screen say which. Buttons: 暂停 /
// 继续 and 放弃 (结束 for the stopwatch), 跳过休息 during a break — run in
// the app's process (`LiveActivityIntent`, `Intents/FocusIntents.swift`).

#if os(iOS)
import ActivityKit
import AppIntents
import OpenTodoSystem
import SwiftUI
import WidgetKit

struct FocusLiveActivityWidget: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: FocusActivityAttributes.self) { context in
            FocusLockScreen(state: context.state, over: context.isStale)
                .activityBackgroundTint(Color.black.opacity(0.55))
                .activitySystemActionForegroundColor(.white)
                .widgetURL(WidgetLook.url(.focus))
        } dynamicIsland: { context in
            let s = context.state
            let over = context.isStale || s.done
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    Label {
                        Text(over ? s.overText : s.headline)
                    } icon: {
                        Image(systemName: over ? "checkmark.circle.fill" : (s.paused ? "pause.circle.fill" : s.stage.symbol))
                    }
                    .font(.headline)
                    .foregroundStyle(s.stage.tint)
                    .lineLimit(1)
                    .padding(.leading, 4)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    if !over {
                        FocusClock(state: s)
                            .font(.system(size: 30, weight: .semibold, design: .rounded))
                            .multilineTextAlignment(.trailing)
                            .minimumScaleFactor(0.7)
                            .lineLimit(1)
                            .frame(maxWidth: 130, alignment: .trailing)
                            .opacity(s.paused ? 0.6 : 1)
                            .padding(.trailing, 4)
                    }
                }
                // The system cuts off what is taller than 160 points: a
                // bigger clock or wider gaps take the buttons' lower edge.
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 6) {
                        HStack(spacing: 8) {
                            Text(over ? s.overDetail : (s.taskTitle ?? (s.stage.isBreak ? "放松一下，站起来走走" : "未关联任务")))
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                            Spacer(minLength: 0)
                            if !over { FocusSoundTag(state: s) }
                        }
                        if !over {
                            FocusBar(state: s)
                            FocusLiveButtons(state: s)
                        }
                    }
                    .padding(.horizontal, 4)
                }
            } compactLeading: {
                FocusRingMark(state: s, over: over)
            } compactTrailing: {
                Group {
                    if over {
                        Text(s.stage.isBreak ? "结束" : "完成")
                    } else {
                        FocusClock(state: s)
                    }
                }
                .font(.system(size: 14, weight: .semibold, design: .rounded))
                .foregroundStyle(s.stage.tint)
                .multilineTextAlignment(.trailing)
                .frame(maxWidth: 52, alignment: .trailing)
            } minimal: {
                FocusRingMark(state: s, over: over)
            }
            .widgetURL(WidgetLook.url(.focus))
            .keylineTint(s.stage.tint)
        }
    }
}

/// The island's mark: the stage's symbol in a ring that runs down with the
/// clock; just a symbol when nothing runs down.
struct FocusRingMark: View {
    let state: FocusLiveState
    let over: Bool

    var body: some View {
        if !over, !state.paused, let end = state.end {
            ProgressView(timerInterval: state.start...max(end, state.start), countsDown: true) {
                EmptyView()
            } currentValueLabel: {
                Image(systemName: state.stage.symbol).font(.system(size: 9, weight: .semibold))
            }
            .progressViewStyle(.circular)
            .tint(state.stage.tint)
            .foregroundStyle(state.stage.tint)
        } else {
            Image(systemName: over ? "checkmark.circle.fill" : (state.paused ? "pause.fill" : state.stage.symbol))
                .foregroundStyle(state.stage.tint)
        }
    }
}

/// Which background sound plays; nothing when none does.
struct FocusSoundTag: View {
    let state: FocusLiveState

    var body: some View {
        if let sound = state.sound {
            Label(sound.name, systemImage: sound.symbol)
                .labelStyle(.titleAndIcon)
                .font(.caption.weight(.medium))
                .foregroundStyle(state.stage.tint)
                .padding(.horizontal, 8)
                .padding(.vertical, 2)
                .background(state.stage.tint.opacity(0.22), in: .capsule)
                .fixedSize()
                .accessibilityLabel("正在播放\(sound.name)")
        }
    }
}

/// The lock screen (and the banner on a phone without a Dynamic Island).
struct FocusLockScreen: View {
    let state: FocusLiveState
    /// The stretch ran out while the app was asleep (stale), or ended.
    let over: Bool

    private var isOver: Bool { over || state.done }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .center) {
                VStack(alignment: .leading, spacing: 2) {
                    Label {
                        Text(isOver ? state.overText : state.headline)
                    } icon: {
                        Image(systemName: isOver ? "checkmark.circle.fill" : (state.paused ? "pause.circle.fill" : state.stage.symbol))
                    }
                    .font(.headline)
                    .foregroundStyle(state.stage.tint)
                    HStack(spacing: 8) {
                        Text(isOver ? state.overDetail : (state.taskTitle ?? (state.stage.isBreak ? "放松一下，站起来走走" : "未关联任务")))
                            .font(.subheadline)
                            .foregroundStyle(.white.opacity(0.8))
                            .lineLimit(1)
                        if !isOver { FocusSoundTag(state: state) }
                    }
                }
                Spacer(minLength: 8)
                if !isOver {
                    FocusClock(state: state)
                        .font(.system(size: 40, weight: .semibold, design: .rounded))
                        .foregroundStyle(.white)
                        .multilineTextAlignment(.trailing)
                        .frame(maxWidth: 150, alignment: .trailing)
                        .opacity(state.paused ? 0.6 : 1)
                }
            }
            if !isOver {
                FocusBar(state: state)
                FocusLiveButtons(state: state)
            }
        }
        .padding(16)
    }
}

/// 暂停 / 继续 and 放弃 (结束), or 跳过休息.
struct FocusLiveButtons: View {
    let state: FocusLiveState

    var body: some View {
        HStack(spacing: 10) {
            ForEach(Array(state.controls.enumerated()), id: \.element) { i, action in
                FocusActionButton(action: action) {
                    Label(action == .end ? state.endTitle : action.title,
                          systemImage: action == .end && state.stage == .stopwatch ? "stop.fill" : action.symbol)
                        .font(.subheadline.weight(.semibold))
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                .buttonBorderShape(.capsule)
                .tint(i == 0 ? state.stage.tint : Color.white.opacity(0.22))
                .foregroundStyle(.white)
            }
        }
    }
}
#endif
