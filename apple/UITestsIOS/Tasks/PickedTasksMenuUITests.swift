// The menu of a picked task while several are picked (多选) is for all of
// them: on the demo list 工作 (`-OTOpen list:work`), 多选 from 评审设计稿的第二版's
// long-press menu, a tap picks 报销十一月的差旅费 too, and 明天 in the
// long-press menu of either moves both (部门周会, not picked, stays).

import XCTest

final class PickedTasksMenuUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() async throws {
        continueAfterFailure = false
        app = await XCUIApplication.launchOpenTodo(route: "list:work")
    }

    /// A row by its title, wherever the title is in its label (while
    /// picking, the system puts the row's selected state first).
    @MainActor
    private func row(_ title: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "、" + title + "、")).firstMatch
    }

    @MainActor
    private func longPress(_ r: XCUIElement) {
        r.coordinate(withNormalizedOffset: CGVector(dx: 0.35, dy: 0.5)).press(forDuration: 0.9)
    }

    @MainActor
    func testADateFromAPickedTasksMenuIsForAllThePickedOnes() {
        let review = row("评审设计稿的第二版"), invoice = row("报销十一月的差旅费"), standup = row("部门周会")
        XCTAssertTrue(review.waitForExistence(timeout: 15))
        XCTAssertFalse(review.label.contains("明天"))
        XCTAssertFalse(invoice.label.contains("明天"))
        longPress(review)
        let pick = app.buttons["多选"]
        XCTAssertTrue(pick.waitForExistence(timeout: 5))
        pick.tap()
        XCTAssertTrue(app.navigationBars.buttons["完成"].waitForExistence(timeout: 5))
        invoice.tap()
        XCTAssertTrue(app.staticTexts["2 项"].waitForExistence(timeout: 5))
        // One of the two picked: the menu says so and has no 开始专注.
        longPress(invoice)
        let tomorrow = app.buttons["明天"]
        XCTAssertTrue(tomorrow.waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["已选择 2 项"].exists)
        XCTAssertFalse(app.buttons["开始专注"].exists)
        tomorrow.tap()
        let moved = NSPredicate(format: "label CONTAINS %@", "明天")
        wait(for: [expectation(for: moved, evaluatedWith: review), expectation(for: moved, evaluatedWith: invoice)], timeout: 5)
        XCTAssertFalse(standup.label.contains("明天"))
    }
}
