// The focus timer's Live Activity (iPhone): on the lock screen, in the
// Dynamic Island and in StandBy. The app starts, updates and ends it from
// its one timer (OpenTodoUI's `FocusSystem`); what it shows is the content
// state `FocusLiveState` (OpenTodoSystem). The clock and the bar run by
// themselves (`Text(timerInterval:)`, `ProgressView(timerInterval:)`); paused,
// they stand still. The app may be suspended when a stretch runs out: the
// activity goes stale at its end (`staleDate`) and then says 番茄完成 /
// 休息结束 until the app catches up and ends or updates it. Buttons: 暂停 /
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
                            .font(.system(size: 26, weight: .semibold, design: .rounded))
                            .multilineTextAlignment(.trailing)
                            .frame(maxWidth: 110, alignment: .trailing)
                            .opacity(s.paused ? 0.6 : 1)
                            .padding(.trailing, 4)
                    }
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 8) {
                        Text(over ? s.overDetail : (s.taskTitle ?? (s.stage.isBreak ? "放松一下，站起来走走" : "未关联任务")))
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                        if !over {
                            FocusBar(state: s)
                            FocusLiveButtons(state: s)
                        }
                    }
                    .padding(.horizontal, 4)
                }
            } compactLeading: {
                Image(systemName: over ? "checkmark.circle.fill" : (s.paused ? "pause.fill" : s.stage.symbol))
                    .foregroundStyle(s.stage.tint)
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
                if over || s.paused || !s.countsDown {
                    Image(systemName: over ? "checkmark" : (s.paused ? "pause.fill" : s.stage.symbol))
                        .foregroundStyle(s.stage.tint)
                } else if let end = s.end {
                    ProgressView(timerInterval: s.start...max(end, s.start), countsDown: true) {
                        EmptyView()
                    } currentValueLabel: {
                        Image(systemName: s.stage.symbol).font(.system(size: 9))
                    }
                    .progressViewStyle(.circular)
                    .tint(s.stage.tint)
                }
            }
            .widgetURL(WidgetLook.url(.focus))
            .keylineTint(s.stage.tint)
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
                    Text(isOver ? state.overDetail : (state.taskTitle ?? (state.stage.isBreak ? "放松一下，站起来走走" : "未关联任务")))
                        .font(.subheadline)
                        .foregroundStyle(.white.opacity(0.8))
                        .lineLimit(1)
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
