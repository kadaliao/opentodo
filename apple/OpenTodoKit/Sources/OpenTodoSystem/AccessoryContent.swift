// What the iPhone's lock-screen and StandBy widgets (the `accessory…`
// families) say: a ring, two lines or one line of text, so the words are
// worked out here (and tested) rather than in the views.
//
//     todayDoneCount(tasks, day: today, timeZone: tz)   // the 今天 ring's done part
//     todayInlineText(content)                          // 今天还有 3 件
//     countdown.inlineText                              // 春节还有 72 天

import Foundation
import OpenTodoData
import OpenTodoDomain

/// How many tasks were finished on `day` (by their completion time in
/// `timeZone`), deleted and trashed ones left out: with what's still open
/// it makes the 今天 ring.
public func todayDoneCount(_ tasks: [TodoTask], day: Day, timeZone: TimeZone) -> Int {
    tasks.count { t in
        guard t.status == .done, t.trashedAt == nil, t.deletedAt == nil, let at = t.completedAt else { return false }
        return Day(Date(timeIntervalSince1970: Double(at) / 1000), in: timeZone) == day
    }
}

/// The 今天 ring: what's done of today's (done + still open), 0…1; 1 when
/// there's nothing at all.
public func todayProgress(open: Int, done: Int) -> Double {
    open + done == 0 ? 1 : Double(done) / Double(open + done)
}

/// One line: 今天还有 3 件 (2 件已过期) / 今天的任务都完成了.
public func todayInlineText(_ w: TodayWidget) -> String {
    guard w.total > 0 else { return "今天的任务都完成了" }
    return w.overdue > 0 ? "今天还有 \(w.total) 件（\(w.overdue) 件过期）" : "今天还有 \(w.total) 件"
}

extension WidgetCountdown {
    /// One line: 春节还有 72 天 / 今天是春节 / 在一起已经 1000 天.
    public var inlineText: String {
        if past { return "\(title)已经 \(days) 天" }
        return days == 0 ? "今天是\(title)" : "\(title)还有 \(days) 天"
    }

    /// The number in a small circle: 72 / 今天.
    public var shortNumber: String { !past && days == 0 ? "今天" : "\(days)" }
}

extension HabitsWidget {
    /// The habits ring, 0…1 (nothing due: 0).
    public var progress: Double { due == 0 ? 0 : min(Double(done) / Double(due), 1) }
}
