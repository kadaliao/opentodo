// 设置 → 功能模块 on a phone: the tab bar follows the switches at once,
// under the open settings sheet, and the sheet stays. A fresh install has
// 专注 alone; one more module gets a tab of its own, a third folds them
// into 效率. Starts on an empty database (the demo seed turns every module
// on).

import XCTest

final class ModuleSwitchUITests: XCTestCase {
    private var app: XCUIApplication!

    override func setUp() async throws {
        continueAfterFailure = false
    }

    @MainActor
    private func tab(_ name: String) -> XCUIElement { app.tabBars.buttons[name] }

    /// Flips the switch of the row that starts with `name` (the row's label
    /// is its name and a line about it). A tap on the row's middle lands on
    /// the text, so this taps where the switch is.
    @MainActor
    private func flip(_ name: String) {
        let row = app.switches.matching(NSPredicate(format: "label BEGINSWITH %@", name)).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 10), "switch \(name)")
        row.coordinate(withNormalizedOffset: CGVector(dx: 0.92, dy: 0.5)).tap()
    }

    @MainActor
    func testTabsFollowTheSwitchesWhileSettingsStaysOpen() {
        app = .launchOpenTodo(route: "home", seed: nil)
        XCTAssertTrue(tab("专注").waitForExistence(timeout: 20))
        XCTAssertFalse(tab("效率").exists)
        XCTAssertFalse(tab("习惯").exists)

        app.buttons["设置"].firstMatch.tap()
        let settings = app.navigationBars["设置"]
        XCTAssertTrue(settings.waitForExistence(timeout: 10))

        // Two on: a tab each.
        flip("习惯")
        XCTAssertTrue(tab("习惯").waitForExistence(timeout: 10))
        XCTAssertTrue(tab("专注").exists)
        XCTAssertTrue(settings.exists, "the sheet stays open")

        // Three on: one tab for them all.
        flip("四象限")
        XCTAssertTrue(tab("效率").waitForExistence(timeout: 10))
        XCTAssertFalse(tab("专注").exists)
        XCTAssertFalse(tab("习惯").exists)
        XCTAssertTrue(settings.exists, "the sheet stays open")

        // Back to two.
        flip("四象限")
        XCTAssertTrue(tab("习惯").waitForExistence(timeout: 10))
        XCTAssertFalse(tab("效率").exists)

        // 专注 off: its tab and its settings go.
        flip("专注")
        XCTAssertTrue(tab("专注").waitForNonExistence(timeout: 10))
        XCTAssertTrue(settings.exists, "the sheet stays open")

        app.buttons["完成"].firstMatch.tap()
        XCTAssertTrue(settings.waitForNonExistence(timeout: 10))
        tab("习惯").tap()
        XCTAssertTrue(app.staticTexts["还没有习惯"].waitForExistence(timeout: 10))
    }
}
