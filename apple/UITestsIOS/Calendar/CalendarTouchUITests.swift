// The calendar with a finger, on an iPhone: a swipe sideways turns the page,
// up and down scrolls the hours, a tap starts a task at that half hour, and
// a finger held first drags a stretch out for one. On the demo data with the
// clock at 10:30, so the hours open at 8:00.

import XCTest

final class CalendarTouchUITests: XCTestCase {
    private var app: XCUIApplication!

    @MainActor
    private func open(_ route: String) {
        continueAfterFailure = false
        app = XCUIApplication.launchOpenTodo(route: route, arguments: ["-OTTime", "10:30"])
        XCTAssertTrue(hour(12).waitForExistence(timeout: 15))
    }

    /// The label of an hour down the left, on its line.
    @MainActor
    private func hour(_ h: Int) -> XCUIElement { app.staticTexts[String(format: "%02d:00", h)].firstMatch }

    /// A point of the hours at `h` o'clock and `minutes`, `x` across the window.
    @MainActor
    private func point(_ h: Int, _ minutes: Double = 0, x: Double = 0.6) -> XCUICoordinate {
        let y = hour(h).frame.midY + minutes / 60 * 48
        return app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: app.frame.width * x, dy: y))
    }

    /// A finger that goes from `at` by `dx`, `dy` straight away.
    @MainActor
    private func swipe(_ at: XCUICoordinate, _ dx: Double, _ dy: Double) {
        at.press(forDuration: 0.02, thenDragTo: at.withOffset(CGVector(dx: dx, dy: dy)))
    }

    /// A finger held at `from`, then dragged to `to`.
    @MainActor
    private func hold(_ from: XCUICoordinate, thenDragTo to: XCUICoordinate) {
        from.press(forDuration: 0.8, thenDragTo: to, withVelocity: .slow, thenHoldForDuration: 0.3)
    }

    /// A day's heading: 今天, 周三.
    @MainActor
    private func heading(_ start: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", start + ",")).firstMatch
    }

    /// What the new task's sheet says it is for ends with `text`.
    @MainActor
    private func sheet(_ text: String) -> XCUIElement {
        app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH '今天' AND label ENDSWITH %@", text)).firstMatch
    }

    @MainActor
    func testSwipesTurnThePage() {
        open("calendar:day")
        XCTAssertTrue(heading("今天").exists)
        swipe(point(13), -160, 10)
        XCTAssertTrue(heading("明天").waitForExistence(timeout: 5))
        XCTAssertFalse(sheet("").exists)
        swipe(point(13), 160, 10)
        XCTAssertTrue(heading("今天").waitForExistence(timeout: 5))
        // From a task: it doesn't open.
        swipe(point(10, 20), -160, 0)
        XCTAssertTrue(heading("明天").waitForExistence(timeout: 5))
    }

    @MainActor
    func testSwipesTurnThreeDays() {
        open("calendar:threeDays")
        XCTAssertTrue(heading("今天").exists)
        swipe(point(13), -160, 10)
        XCTAssertTrue(heading("今天").waitForNonExistence(timeout: 5))
        swipe(point(13), 160, 10)
        XCTAssertTrue(heading("今天").waitForExistence(timeout: 5))
    }

    @MainActor
    func testSwipesTurnTheMonth() {
        continueAfterFailure = false
        app = XCUIApplication.launchOpenTodo(route: "calendar:month", arguments: ["-OTTime", "10:30"])
        func month(_ offset: Int) -> XCUIElement {
            let c = Calendar(identifier: .gregorian)
            let first = c.date(from: c.dateComponents([.year, .month], from: Date()))!
            let d = c.dateComponents([.year, .month], from: c.date(byAdding: .month, value: offset, to: first)!)
            return app.descendants(matching: .any)
                .matching(NSPredicate(format: "label CONTAINS %@", "\(d.year!)年\(d.month!)月")).firstMatch
        }
        XCTAssertTrue(month(0).waitForExistence(timeout: 15))
        let at = app.coordinate(withNormalizedOffset: CGVector(dx: 0.6, dy: 0.3))
        swipe(at, -160, 5)
        XCTAssertTrue(month(1).waitForExistence(timeout: 5))
        swipe(at, 160, 5)
        XCTAssertTrue(month(0).waitForExistence(timeout: 5))
    }

    /// From the empty hours and from a task, up and down: SwiftUI's gestures
    /// had kept some of these from scrolling.
    @MainActor
    func testUpAndDownScrollsAndATapStartsATask() {
        open("calendar:day")
        // One up, one down: a fling may reach the end of the day.
        for (h, minutes, dy) in [(14, 0.0, -100.0), (15, 10.0, 120.0), (15, 10.0, -80.0), (17, 0.0, 100.0)] {
            let was = hour(13).frame.midY
            swipe(point(h, minutes), 0, dy)
            let now = hour(13).frame.midY
            XCTAssertGreaterThan((now - was) / dy, 0.4, "from \(h):00 by \(dy): 13:00 went from \(was) to \(now)")
        }
        XCTAssertTrue(heading("今天").exists)
        XCTAssertFalse(sheet("").exists)
        point(13, 10).tap()
        XCTAssertTrue(sheet("下午1:00").waitForExistence(timeout: 5))
    }

    @MainActor
    func testHeldThenDraggedTakesAStretch() {
        open("calendar:day")
        let was = hour(12).frame.midY
        hold(point(12, 4), thenDragTo: point(13, 30))
        XCTAssertTrue(sheet("下午12:00-1:30").waitForExistence(timeout: 5))
        let shot = XCTAttachment(screenshot: app.screenshot())
        shot.name = "slot"
        shot.lifetime = .keepAlways
        add(shot)
        XCTAssertEqual(hour(12).frame.midY, was, accuracy: 1) // the hours stayed
    }

    @MainActor
    func testHeldThenDraggedUp() {
        open("calendar:day")
        hold(point(14, 4), thenDragTo: point(12, 30))
        XCTAssertTrue(sheet("下午12:30-2:15").waitForExistence(timeout: 5))
    }

    /// More sideways than down: still the stretch, the page doesn't turn.
    @MainActor
    func testHeldThenDraggedAside() {
        open("calendar:day")
        hold(point(12, 4, x: 0.7), thenDragTo: point(13, 0, x: 0.3))
        XCTAssertTrue(sheet("下午12:00-1:00").waitForExistence(timeout: 5))
    }

    /// Held and let go where it was: as a tap.
    @MainActor
    func testHeldStill() {
        open("calendar:day")
        point(12, 40).press(forDuration: 0.8)
        XCTAssertTrue(sheet("下午12:30").waitForExistence(timeout: 5))
    }
}
