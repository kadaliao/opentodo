// 专注 on a phone: the task picker's field also names a new task. Typing a
// name nothing has and pressing Return adds the task and puts it on the
// ring; the same name again finds that task instead of adding another.
// Deleting the task the ring is on leaves the ring with no task.

import XCTest

final class FocusPickUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() async throws {
        continueAfterFailure = false
        app = await XCUIApplication.launchOpenTodo(route: "focus")
    }

    @MainActor
    private func type(_ text: String) {
        let field = app.textFields["focus.pick.field"]
        XCTAssertTrue(field.waitForExistence(timeout: 10))
        field.tap()
        field.typeText(text)
    }

    @MainActor
    func testTypingANewNameAddsTheTaskAndPicksIt() {
        let pick = app.buttons["选择任务"].firstMatch
        XCTAssertTrue(pick.waitForExistence(timeout: 15))
        pick.tap()
        type("Buy stamps")
        XCTAssertTrue(app.buttons["focus.pick.new"].waitForExistence(timeout: 5))
        app.typeText("\n")
        // The sheet is gone and the ring says the task.
        let ring = app.buttons["Buy stamps"].firstMatch
        XCTAssertTrue(ring.waitForExistence(timeout: 10))
        XCTAssertFalse(app.textFields["focus.pick.field"].exists)

        // Again: the task is there to pick, nothing new is offered.
        ring.tap()
        type("buy stamps")
        XCTAssertTrue(app.staticTexts["Buy stamps"].waitForExistence(timeout: 5))
        XCTAssertFalse(app.buttons["focus.pick.new"].exists)
        app.typeText("\n")
        XCTAssertTrue(app.buttons["Buy stamps"].waitForExistence(timeout: 10))
        XCTAssertFalse(app.textFields["focus.pick.field"].exists)
    }

    @MainActor
    func testTheNewTaskRowAddsIt() {
        let pick = app.buttons["选择任务"].firstMatch
        XCTAssertTrue(pick.waitForExistence(timeout: 15))
        pick.tap()
        type("Call the bank")
        let row = app.buttons["focus.pick.new"]
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.tap()
        XCTAssertTrue(app.buttons["Call the bank"].waitForExistence(timeout: 10))
    }

    @MainActor
    func testDeletingTheTaskTakesItOffTheRing() {
        let pick = app.buttons["选择任务"].firstMatch
        XCTAssertTrue(pick.waitForExistence(timeout: 15))
        pick.tap()
        type("Buy stamps")
        app.typeText("\n")
        XCTAssertTrue(app.buttons["Buy stamps"].waitForExistence(timeout: 10))

        // Delete it in 今天 (where a task made here goes), from its page.
        app.tabBars.buttons["任务"].tap()
        let today = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "今天")).firstMatch
        XCTAssertTrue(today.waitForExistence(timeout: 10), app.debugDescription)
        today.tap()
        let row = app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "Buy stamps")).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10), app.debugDescription)
        row.tap()
        let more = app.buttons["更多"]
        XCTAssertTrue(more.waitForExistence(timeout: 5))
        more.tap()
        let delete = app.buttons["删除"]
        XCTAssertTrue(delete.waitForExistence(timeout: 5), app.debugDescription)
        delete.tap()

        // Back on 专注 (the demo has all four modules on: the 效率 tab).
        app.tabBars.buttons["效率"].tap()
        XCTAssertTrue(app.buttons["选择任务"].waitForExistence(timeout: 10), app.debugDescription)
        XCTAssertFalse(app.buttons["Buy stamps"].exists)
    }
}
