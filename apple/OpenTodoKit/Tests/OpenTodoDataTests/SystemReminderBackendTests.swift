// The notification centre's delegate (`SystemReminderBackend`) through its
// Objective-C entry point, as the system calls it: the completion handler
// comes back on the main thread, and only once the response is handled.
// On iOS the handler for a tap updates the app's snapshot, which UIKit
// allows only on the main thread; called from the cooperative pool (the
// `async` form of the delegate method did that) it killed the app on every
// tap ("Call must be made on main thread", 0.7.4 and before).
//
// There's no notification centre under `swift test` (no app bundle): the
// delegate methods don't use it, so a stand-in object takes its place, and
// the notification and response are made with the classes' own factory
// methods (not public, but stable since iOS 10).

import Foundation
import Synchronization
import Testing
@preconcurrency import UserNotifications
@testable import OpenTodoData

private func response(userInfo: [String: String], action: String = UNNotificationDefaultActionIdentifier) throws -> UNNotificationResponse {
    let content = UNMutableNotificationContent()
    content.title = "提醒"
    content.userInfo = userInfo
    let request = UNNotificationRequest(identifier: "1", content: content, trigger: nil)
    let notification = try #require(
        (UNNotification.self as AnyObject).perform(NSSelectorFromString("notificationWithRequest:date:"), with: request, with: Date())?
            .takeUnretainedValue() as? UNNotification
    )
    return try #require(
        (UNNotificationResponse.self as AnyObject).perform(NSSelectorFromString("responseWithNotification:actionIdentifier:"), with: notification, with: action)?
            .takeUnretainedValue() as? UNNotificationResponse
    )
}

/// What the system's completion handler saw.
private final class Completion: Sendable {
    private let state = Mutex<(calls: Int, onMain: Bool, handledBefore: Bool)>((0, false, false))
    var calls: Int { state.withLock { $0.calls } }
    var onMain: Bool { state.withLock { $0.onMain } }
    var handledBefore: Bool { state.withLock { $0.handledBefore } }
    func record(handled: Bool) {
        let main = Thread.isMainThread
        state.withLock { $0 = ($0.calls + 1, main, handled) }
    }
}

private final class Handled: Sendable {
    private let list = Mutex<[ReminderResponse]>([])
    var all: [ReminderResponse] { list.withLock { $0 } }
    func add(_ r: ReminderResponse) { list.withLock { $0.append(r) } }
}

/// Calls the delegate as the system does, from a thread that isn't the main
/// one, and waits (up to 5 s) for the completion handler.
private func tap(_ backend: SystemReminderBackend, _ response: UNNotificationResponse, handled: Handled) async -> Completion {
    let completion = Completion()
    // Never used by the delegate methods; `current()` needs an app bundle.
    let center = unsafeBitCast(NSObject(), to: UNUserNotificationCenter.self)
    let delegate: any UNUserNotificationCenterDelegate = backend
    nonisolated(unsafe) let response = response
    DispatchQueue.global().async {
        delegate.userNotificationCenter?(center, didReceive: response) {
            completion.record(handled: !handled.all.isEmpty)
        }
    }
    for _ in 0 ..< 250 where completion.calls == 0 {
        try? await Task.sleep(for: .milliseconds(20))
    }
    return completion
}

@Suite struct SystemReminderBackendTests {
    @Test("a tap on a reminder: handled, then the system's completion handler is called once, on the main thread")
    func tapCompletesOnMain() async throws {
        let backend = SystemReminderBackend()
        let handled = Handled()
        backend.listen { r in
            try? await Task.sleep(for: .milliseconds(50))
            handled.add(r)
        }
        let r = try response(userInfo: [ReminderIdentifiers.taskId: "t1", ReminderIdentifiers.kind: "task"])
        let completion = await tap(backend, r, handled: handled)
        #expect(handled.all == [ReminderResponse(taskId: "t1", action: .open)])
        #expect(completion.calls == 1)
        #expect(completion.onMain)
        #expect(completion.handledBefore)
    }

    @Test("a button (完成) the same way")
    func buttonCompletesOnMain() async throws {
        let backend = SystemReminderBackend()
        let handled = Handled()
        backend.listen { handled.add($0) }
        let r = try response(userInfo: [ReminderIdentifiers.taskId: "t1"], action: ReminderIdentifiers.done)
        let completion = await tap(backend, r, handled: handled)
        #expect(handled.all == [ReminderResponse(taskId: "t1", action: .done)])
        #expect(completion.calls == 1 && completion.onMain && completion.handledBefore)
    }

    @Test("a notification that isn't a reminder (专注 ends) completes on the main thread too, handling nothing")
    func otherNotificationCompletesOnMain() async throws {
        let backend = SystemReminderBackend()
        let handled = Handled()
        backend.listen { handled.add($0) }
        let completion = await tap(backend, try response(userInfo: [:]), handled: handled)
        #expect(handled.all.isEmpty)
        #expect(completion.calls == 1)
        #expect(completion.onMain)
    }

    @Test("the tap the app was launched from waits for the handler, then completes on the main thread")
    func launchTapWaitsForStart() async throws {
        let backend = SystemReminderBackend()
        let handled = Handled()
        let r = try response(userInfo: [ReminderIdentifiers.taskId: "h1", ReminderIdentifiers.kind: "habit"])
        let completion = Completion()
        let center = unsafeBitCast(NSObject(), to: UNUserNotificationCenter.self)
        let delegate: any UNUserNotificationCenterDelegate = backend
        nonisolated(unsafe) let response = r
        DispatchQueue.global().async {
            delegate.userNotificationCenter?(center, didReceive: response) {
                completion.record(handled: !handled.all.isEmpty)
            }
        }
        try await Task.sleep(for: .milliseconds(200))
        #expect(completion.calls == 0)
        backend.listen { handled.add($0) }
        for _ in 0 ..< 250 where completion.calls == 0 {
            try await Task.sleep(for: .milliseconds(20))
        }
        #expect(handled.all == [ReminderResponse(taskId: "h1", action: .open, kind: .habit)])
        #expect(completion.calls == 1 && completion.onMain && completion.handledBefore)
    }
}
