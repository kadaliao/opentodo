// `-OTOpen notify:<kind>[:<seconds>]` (debug builds): makes a task, habit
// or countdown named 通知测试 and books its reminder's notification with
// the system a few seconds ahead (default 6), exactly as the scheduler
// would, so a UI test can tap the real banner: with the app in front, in
// the background, or not running (`UITestsIOS/Notifications/`). `kind`:
// task, habit, countdown, review. Asks for permission first (the test
// presses 允许). Needs the system's notifications: run without
// `-OTDatabasePath`, which keeps them in memory.
//
// The notification has its own id (`debug.notify`): the reminder scheduler
// only touches numeric ones.

import Foundation
import OpenTodoData
import OpenTodoDomain
import UserNotifications

enum NotifyDebug {
    static let identifier = "debug.notify"
    static let title = "通知测试"

    static func schedule(_ arg: String, services: AppServices) async {
        let parts = arg.split(separator: ":").map(String.init)
        guard let kind = parts.first.flatMap(ReminderKind.init(rawValue:)) else { return }
        let seconds = parts.count > 1 ? Double(parts[1]) ?? 6 : 6
        let center = UNUserNotificationCenter.current()
        guard (try? await center.requestAuthorization(options: [.alert, .sound, .badge])) == true else {
            print("OpenTodo: notify: notifications not allowed")
            return
        }
        let id: String
        do {
            switch kind {
            case .task: id = try await services.repo.addTask(title: title)
            case .habit:
                services.settings.setModule(.habits, true)
                id = try await services.efficiency.addHabit(name: title)
            case .countdown:
                services.settings.setModule(.countdowns, true)
                id = try await services.efficiency.addCountdown(title: title, date: Day.today() + 3)
            case .review: id = "review"
            }
        } catch {
            print("OpenTodo: notify: \(error)")
            return
        }
        let reminder = ScheduledReminder(id: 0, taskId: id, at: Date(), title: title, body: kind.rawValue, kind: kind)
        let trigger = UNTimeIntervalNotificationTrigger(timeInterval: max(seconds, 1), repeats: false)
        let request = UNNotificationRequest(identifier: identifier, content: SystemReminderBackend.content(reminder), trigger: trigger)
        try? await center.add(request)
        print("OpenTodo: notify: \(kind.rawValue) \(id) in \(seconds) s")
    }
}
