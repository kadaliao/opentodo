// 专注's Live Activity on a phone: starting a pomodoro puts it in the
// Dynamic Island and on the lock screen; its 暂停 button, pressed there
// (in SpringBoard, not in the app), pauses the app's own timer — the
// intent runs in the app's process (`LiveActivityIntent`) — and the
// activity follows: 继续 instead of 暂停. 放弃 ends it.
//
// Each step is kept as a screenshot attachment (Dynamic Island compact and
// expanded, lock screen running and paused): export them with
// `xcrun xcresulttool export attachments --path <result>.xcresult --output-path <dir>`.

import XCTest

final class FocusLiveActivityUITests: XCTestCase {
    private var app: XCUIApplication!
    @MainActor private var springboard: XCUIApplication { XCUIApplication(bundleIdentifier: "com.apple.springboard") }

    override func setUp() async throws {
        continueAfterFailure = false
    }

    @MainActor
    private func keep(_ name: String) {
        let shot = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        shot.name = name
        shot.lifetime = .keepAlways
        add(shot)
    }

    @MainActor
    private func lockAndWake() {
        XCUIDevice.shared.perform(NSSelectorFromString("pressLockButton"))
        sleep(2)
        // Wakes the screen to the lock screen (doesn't unlock: no swipe).
        XCUIDevice.shared.perform(NSSelectorFromString("pressLockButton"))
        sleep(3)
    }

    @MainActor
    func testStartingShowsTheActivityAndItsButtonsReachTheApp() {
        app = XCUIApplication.launchOpenTodo(route: "focus")
        // On a task, so the activity has a title.
        let pick = app.buttons["选择任务"].firstMatch
        XCTAssertTrue(pick.waitForExistence(timeout: 15))
        pick.tap()
        let row = app.staticTexts["写第四季度工作总结"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10))
        row.tap()
        let start = app.buttons["开始专注"].firstMatch
        XCTAssertTrue(start.waitForExistence(timeout: 10))
        start.tap()
        XCTAssertTrue(app.buttons["暂停"].firstMatch.waitForExistence(timeout: 10))
        keep("1-app-running")

        // Home: the Dynamic Island, compact; held, expanded.
        XCUIDevice.shared.press(.home)
        sleep(3)
        keep("2-island-compact")
        springboard.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.025)).press(forDuration: 1.2)
        sleep(2)
        keep("3-island-expanded")
        XCUIDevice.shared.press(.home)
        sleep(1)

        // The lock screen, then its 暂停.
        lockAndWake()
        keep("4-lock-running")
        let pause = springboard.buttons["暂停"].firstMatch
        XCTAssertTrue(pause.waitForExistence(timeout: 10), "the activity's 暂停 on the lock screen")
        pause.tap()
        XCTAssertTrue(springboard.buttons["继续"].firstMatch.waitForExistence(timeout: 15),
                      "paused in the app, the activity offers 继续")
        sleep(1)
        keep("5-lock-paused")

        // 放弃 ends the activity.
        let end = springboard.buttons["放弃"].firstMatch
        XCTAssertTrue(end.exists)
        end.tap()
        let gone = NSPredicate(format: "exists == false")
        expectation(for: gone, evaluatedWith: springboard.buttons["继续"].firstMatch)
        waitForExpectations(timeout: 15)
        keep("6-lock-ended")

        // Back in the app, the timer is idle again.
        app.activate()
        XCTAssertTrue(app.buttons["开始专注"].firstMatch.waitForExistence(timeout: 15))
    }
    /// With a background sound: the opened island and the lock screen say
    /// which one plays, and the focus screen's 背景音 tiles change it.
    @MainActor
    func testTheActivitySaysWhichSoundPlays() {
        app = XCUIApplication.launchOpenTodo(route: "focus:sound")
        let tile = app.buttons["focus.ambient.space"].firstMatch
        XCTAssertTrue(tile.waitForExistence(timeout: 15))
        XCTAssertTrue(app.buttons["focus.ambient.piano"].firstMatch.isSelected)
        XCTAssertTrue(app.staticTexts["正在播放"].firstMatch.exists)
        if !tile.isHittable { app.swipeUp() }
        keep("7-app-sound")
        tile.tap()
        XCTAssertTrue(tile.isSelected)
        sleep(1)

        XCUIDevice.shared.press(.home)
        sleep(3)
        keep("8-island-sound-compact")
        springboard.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.025)).press(forDuration: 1.2)
        sleep(2)
        keep("9-island-sound-expanded")
        XCUIDevice.shared.press(.home)
        sleep(1)
        lockAndWake()
        keep("10-lock-sound")
        let end = springboard.buttons["放弃"].firstMatch
        XCTAssertTrue(end.waitForExistence(timeout: 10))
        end.tap()
    }
}
