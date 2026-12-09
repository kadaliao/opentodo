// Tapping a reminder's notification, the real banner: with the app in
// front, in the background, and not running (the system starts the app
// from the tap), for a task, a habit, a countdown and the weekly review.
// The app books the notification itself a few seconds ahead
// (`-OTOpen notify:<kind>`, Settings/NotifyDebug.swift) on its own
// database and the system's notification centre (no `-OTDatabasePath`:
// that keeps notifications in memory), so the cold launch from the tap
// opens the same data. The first run presses 允许 on the permission alert.
//
// The simulator's notification service can be slow to answer under load
// (docs/apple.md, 踩过的坑); waits are generous.

import XCTest

final class NotificationTapUITests: XCTestCase {
    @MainActor private var springboard: XCUIApplication { XCUIApplication(bundleIdentifier: "com.apple.springboard") }

    override func setUp() async throws {
        continueAfterFailure = false
    }

    // MARK: Helpers

    /// Starts the app, which books a `kind` notification `seconds` ahead.
    @MainActor
    private func launchBooking(_ kind: String, in seconds: Int) -> XCUIApplication {
        let app = XCUIApplication()
        app.launchArguments = ["-OTOpen", "notify:\(kind):\(seconds)"]
        app.launch()
        let allow = springboard.alerts.buttons["允许"]
        if allow.waitForExistence(timeout: 4) { allow.tap() }
        // Another app's UI test on the same simulator can come in front.
        if !app.wait(for: .runningForeground, timeout: 10) { app.activate() }
        XCTAssertTrue(app.wait(for: .runningForeground, timeout: 10))
        return app
    }

    /// The banner, once it shows (the title is 通知测试).
    @MainActor
    private func banner() -> XCUIElement {
        let b = springboard.descendants(matching: .any)
            .matching(NSPredicate(format: "label CONTAINS %@", "通知测试")).firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 40), "no banner: \(springboard.debugDescription)")
        return b
    }

    /// After the tap: the app comes to the front and stays there (a crash
    /// leaves it not running).
    @MainActor
    private func assertOpened(_ app: XCUIApplication, showing text: String?) {
        XCTAssertTrue(app.wait(for: .runningForeground, timeout: 30), "the app didn't come up from the tap")
        if let text {
            let shown = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ OR value CONTAINS %@", text, text)).firstMatch
            XCTAssertTrue(shown.waitForExistence(timeout: 20), "\(text) isn't shown: \(app.debugDescription)")
        }
        // Still running a while later: the old crash came when the system's
        // completion handler ran, up to a few seconds after the app showed
        // the task. A fresh snapshot fails if the app has gone.
        Thread.sleep(forTimeInterval: 8)
        XCTAssertEqual(app.state, .runningForeground, "the app went away after opening the notification")
        XCTAssertTrue(app.windows.firstMatch.exists, "the app went away after opening the notification")
    }

    /// Books, quits the app, taps the banner: the system starts the app.
    @MainActor
    private func coldLaunch(_ kind: String, showing text: String?) {
        let app = launchBooking(kind, in: 12)
        // Booked once the app's print says so; give it the time instead.
        Thread.sleep(forTimeInterval: 3)
        app.terminate()
        XCTAssertTrue(app.wait(for: .notRunning, timeout: 10))
        banner().tap()
        assertOpened(app, showing: text)
    }

    // MARK: Cases

    @MainActor
    func testColdLaunchFromTaskNotificationOpensTheTask() {
        coldLaunch("task", showing: "通知测试")
    }

    @MainActor
    func testColdLaunchFromHabitNotification() {
        coldLaunch("habit", showing: "通知测试")
    }

    @MainActor
    func testColdLaunchFromCountdownNotification() {
        coldLaunch("countdown", showing: "通知测试")
    }

    @MainActor
    func testColdLaunchFromReviewNotification() {
        coldLaunch("review", showing: "回顾")
    }

    @MainActor
    func testTapInTheBackgroundOpensTheTask() {
        let app = launchBooking("task", in: 10)
        XCUIDevice.shared.press(.home)
        XCTAssertTrue(app.wait(for: .runningBackgroundSuspended, timeout: 10) || app.state == .runningBackground)
        banner().tap()
        assertOpened(app, showing: "通知测试")
    }

    @MainActor
    func testTapInTheForegroundOpensTheTask() {
        let app = launchBooking("task", in: 8)
        banner().tap()
        assertOpened(app, showing: "通知测试")
    }
}
