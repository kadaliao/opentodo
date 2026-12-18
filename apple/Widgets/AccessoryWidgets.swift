// The lock screen's and StandBy's sizes (iPhone only: macOS has no
// `accessory…` families) of 今天, 习惯 and 倒数日; 专注's are in
// `FocusWidget.swift`. The words come from `OpenTodoSystem`
// (`AccessoryContent.swift`).
//
// The lock screen draws these in one colour (`widgetRenderingMode ==
// .vibrant`): what carries meaning is shape and weight, not colour, and
// circles sit on `AccessoryWidgetBackground()`. Parts marked
// `widgetAccentable()` take the tint where the system tints (`.accented`,
// e.g. a tinted Home Screen or watch face); in full colour (StandBy's
// larger sizes) the accent shows as is.

#if os(iOS)
import OpenTodoSystem
import SwiftUI
import WidgetKit

// MARK: - 今天

struct TodayAccessory: View {
    @Environment(\.widgetFamily) private var family
    @Environment(\.widgetRenderingMode) private var mode
    let content: TodayWidget
    let done: Int

    var body: some View {
        switch family {
        case .accessoryCircular: circular
        case .accessoryInline: inline
        default: rectangular
        }
    }

    /// What's left in a ring that fills as the day's tasks get done.
    private var circular: some View {
        Gauge(value: todayProgress(open: content.total, done: done)) {
            Image(systemName: "checklist")
        } currentValueLabel: {
            if content.total == 0 {
                Image(systemName: "checkmark").font(.system(size: 18, weight: .bold))
            } else {
                Text("\(content.total)").font(.system(size: 20, weight: .semibold, design: .rounded))
            }
        }
        .gaugeStyle(.accessoryCircularCapacity)
        .tint(mode == .fullColor ? (content.overdue > 0 ? Color.red : WidgetLook.accent) : Color.primary)
        .widgetAccentable()
        .accessibilityLabel(todayInlineText(content))
    }

    /// 今天 · 3 件, then the next two.
    private var rectangular: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 4) {
                Image(systemName: "checklist")
                Text(content.total == 0 ? "今天" : "今天 · \(content.total) 件")
            }
            .font(.headline)
            .widgetAccentable()
            if content.tasks.isEmpty {
                Text("都完成了").font(.body)
            }
            ForEach(content.tasks.prefix(2)) { t in
                HStack(spacing: 4) {
                    Image(systemName: t.overdue ? "exclamationmark.circle" : "circle")
                        .font(.caption2.weight(.semibold))
                    Text(t.title).lineLimit(1)
                    Spacer(minLength: 2)
                    if let time = t.timeText {
                        Text(time).font(.caption2).lineLimit(1).layoutPriority(-1)
                    }
                }
                .font(.subheadline)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var inline: some View {
        Label(todayInlineText(content), systemImage: "checklist")
    }
}

// MARK: - 习惯

struct HabitsAccessory: View {
    @Environment(\.widgetRenderingMode) private var mode
    let content: HabitsWidget

    var body: some View {
        Gauge(value: content.progress) {
            Image(systemName: "leaf.fill")
        } currentValueLabel: {
            if content.due > 0 && content.done >= content.due {
                Image(systemName: "checkmark").font(.system(size: 18, weight: .bold))
            } else {
                Text("\(content.done)/\(content.due)").font(.system(size: 15, weight: .semibold, design: .rounded))
                    .minimumScaleFactor(0.6)
            }
        }
        .gaugeStyle(.accessoryCircularCapacity)
        .tint(mode == .fullColor ? WidgetLook.accent : Color.primary)
        .widgetAccentable()
        .accessibilityLabel("习惯 已打卡 \(content.done) / \(content.due)")
    }
}

// MARK: - 倒数日

struct CountdownAccessory: View {
    @Environment(\.widgetFamily) private var family
    let countdown: WidgetCountdown?

    var body: some View {
        if let c = countdown {
            switch family {
            case .accessoryCircular: circular(c)
            case .accessoryInline: Label(c.inlineText, systemImage: "hourglass")
            default: rectangular(c)
            }
        } else {
            switch family {
            case .accessoryInline: Label("还没有倒数日", systemImage: "hourglass")
            case .accessoryCircular:
                ZStack {
                    AccessoryWidgetBackground()
                    Image(systemName: "hourglass").font(.title3)
                }
            default:
                Label("还没有倒数日", systemImage: "hourglass").font(.headline)
            }
        }
    }

    /// The number (今天) with 天 under it, the emoji or 天 as the lead.
    private func circular(_ c: WidgetCountdown) -> some View {
        ZStack {
            AccessoryWidgetBackground()
            VStack(spacing: -2) {
                Text(c.emoji ?? c.lead).font(.system(size: 11, weight: .semibold)).widgetAccentable()
                Text(c.shortNumber)
                    .font(.system(size: c.shortNumber.count > 3 ? 15 : 20, weight: .bold, design: .rounded))
                    .minimumScaleFactor(0.5)
                    .lineLimit(1)
                if c.shortNumber != "今天" {
                    Text("天").font(.system(size: 10, weight: .medium))
                }
            }
            .padding(4)
        }
        .accessibilityLabel(c.inlineText)
    }

    private func rectangular(_ c: WidgetCountdown) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("\(c.emoji.map { "\($0) " } ?? "")\(c.title)")
                .font(.headline)
                .lineLimit(1)
                .widgetAccentable()
            HStack(alignment: .firstTextBaseline, spacing: 3) {
                if c.shortNumber == "今天" {
                    Text("就是今天").font(.system(size: 24, weight: .bold, design: .rounded))
                } else {
                    Text(c.lead).font(.caption)
                    Text("\(c.days)").font(.system(size: 26, weight: .bold, design: .rounded)).monospacedDigit()
                    Text("天").font(.caption)
                }
            }
            .lineLimit(1)
            .minimumScaleFactor(0.6)
            Text(c.dateText).font(.caption2).lineLimit(1)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
#endif
