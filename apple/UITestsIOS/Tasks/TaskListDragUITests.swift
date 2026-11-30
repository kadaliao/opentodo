// The task list with a finger: a long press on a row's right end turns
// 排序 on (each row of a group in manual order gets a ≡ handle; dragging
// one moves the task straight up or down within the group; 完成 turns it
// off); a long press
// elsewhere on the row opens the task's menu; a tap opens the task. On the
// demo list 工作 (`-OTOpen list:work`), section 进行中: 做季度汇报的幻灯片
// (pinned, on top), 写第四季度工作总结, 部门周会, 评审设计稿的第二版,
// 报销十一月的差旅费. A row's label is “完成、<title>、<details>” (the
// checkbox's label comes first).

import XCTest

final class TaskListDragUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() async throws {
        continueAfterFailure = false
        app = await XCUIApplication.launchOpenTodo(route: "list:work")
    }

    @MainActor
    private func row(_ title: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "完成、" + title + "、")).firstMatch
    }

    @MainActor
    private var done: XCUIElement { app.navigationBars.buttons["完成"] }

    /// A row's ≡ while sorting (`SortHandle`), by the task's id.
    @MainActor
    private func handle(_ id: String) -> XCUIElement {
        app.descendants(matching: .any)["sort-handle-\(id)"].firstMatch
    }

    /// The right end of a row (the grip is the last 64 points of it).
    @MainActor
    private func rightEnd(of r: XCUIElement) -> XCUICoordinate {
        r.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5))
    }

    @MainActor
    func testLongPressOnTheRightEndSortsAndTheHandleReorders() {
        let target = row("部门周会")
        let dragged = row("报销十一月的差旅费")
        XCTAssertTrue(target.waitForExistence(timeout: 15))
        XCTAssertTrue(dragged.waitForExistence(timeout: 5))
        XCTAssertLessThan(target.frame.minY, dragged.frame.minY)
        XCTAssertFalse(handle("standup").exists)
        rightEnd(of: dragged).press(forDuration: 0.8)
        // 排序: handles, 完成, and no menu.
        XCTAssertTrue(done.waitForExistence(timeout: 5))
        XCTAssertTrue(handle("invoice").waitForExistence(timeout: 5))
        XCTAssertFalse(app.buttons["开始专注"].exists)
        // The last of the section onto the top half of 部门周会: before it.
        handle("invoice").coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
            .press(forDuration: 0.2, thenDragTo: target.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.25)),
                   withVelocity: .slow, thenHoldForDuration: 0.5)
        done.tap()
        XCTAssertFalse(handle("invoice").waitForExistence(timeout: 2))
        // Out and back in: the list is drawn again from what was saved.
        app.navigationBars.buttons["BackButton"].tap()
        app.buttons["工作"].firstMatch.tap()
        XCTAssertTrue(row("报销十一月的差旅费").waitForExistence(timeout: 5))
        XCTAssertLessThan(row("报销十一月的差旅费").frame.minY, row("部门周会").frame.minY)
        XCTAssertGreaterThan(row("报销十一月的差旅费").frame.minY, row("写第四季度工作总结").frame.minY)
        // A tap opens the task again.
        row("部门周会").tap()
        XCTAssertTrue(app.textFields["添加子任务"].waitForExistence(timeout: 5))
    }

    /// 今天 sorts by time; dragging a task by its handle switches it to
    /// 自定义, keeping the order shown, and the task stays where it's put.
    @MainActor
    func testTodaySortedByTimeCanBeSortedByHand() {
        app.terminate()
        app = XCUIApplication.launchOpenTodo(route: "smart:today")
        let early = row("部门周会")          // 10:00
        let late = row("写第四季度工作总结")   // 15:00
        XCTAssertTrue(early.waitForExistence(timeout: 15))
        XCTAssertLessThan(early.frame.minY, late.frame.minY)
        // How many rows are above it depends on the day and the hour (what's
        // overdue): under the tab bar the press would land on 搜索.
        let tabs = app.tabBars.firstMatch
        for _ in 0..<3 where tabs.exists && late.frame.maxY > tabs.frame.minY - 8 {
            app.swipeUp(velocity: .slow)
        }
        rightEnd(of: late).press(forDuration: 0.8)
        XCTAssertTrue(done.waitForExistence(timeout: 5))
        XCTAssertTrue(handle("report").waitForExistence(timeout: 5))
        handle("report").coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
            .press(forDuration: 0.2, thenDragTo: early.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.2)),
                   withVelocity: .slow, thenHoldForDuration: 0.5)
        done.tap()
        XCTAssertTrue(late.waitForExistence(timeout: 5))
        XCTAssertLessThan(row("写第四季度工作总结").frame.minY, row("部门周会").frame.minY)
    }

    @MainActor
    func testLongPressElsewhereOpensTheMenu() {
        let r = row("部门周会")
        XCTAssertTrue(r.waitForExistence(timeout: 15))
        r.press(forDuration: 1.0)
        XCTAssertTrue(app.buttons["开始专注"].waitForExistence(timeout: 5))
        XCTAssertFalse(done.exists)
    }

    @MainActor
    func testTapOpensTheTask() {
        let r = row("部门周会")
        XCTAssertTrue(r.waitForExistence(timeout: 15))
        r.tap()
        XCTAssertTrue(app.textFields["添加子任务"].waitForExistence(timeout: 5))
    }

    @MainActor
    func testTapOnTheRightEndOpensTheTask() {
        let r = row("部门周会")
        XCTAssertTrue(r.waitForExistence(timeout: 15))
        rightEnd(of: r).tap()
        XCTAssertTrue(app.textFields["添加子任务"].waitForExistence(timeout: 5))
    }
}
