// The assistant's sheet on a phone, with the scripted model as slow as a
// real one (`-OTScriptLatency`): the sheet's height follows what it shows.
//
// A plan's suggestions are taller than the fitted height, so the sheet
// goes to full height; 不用了 takes the card away, and the sheet has to
// come down again. It used to stay at full height with the few lines left
// pushed to its bottom: on a phone, a big white sheet that looked empty
// until it was closed and opened again.
//
// Where the conversation sits is the panel's own doing (`place` in
// AssistantPanel): shorter than what shows, at the top; taller, its end
// right above the input bar — after the keyboard comes or goes and the
// sheet is pulled up. Left to the scroll view's anchors it stayed scrolled
// to the top under the keyboard, the card's end hidden, and on an iPhone
// (iOS 26) it ended up below the input bar under a blank full-height sheet.
//
// The keyboard cases need the on-screen keyboard, which a simulator with a
// hardware keyboard keeps minimised; they're skipped there. To run them:
//
//     xcrun simctl spawn <simulator> defaults write com.apple.keyboard.preferences AutomaticMinimizationEnabled -bool NO
//     xcrun simctl shutdown <simulator>; xcrun simctl boot <simulator>

import XCTest

final class AssistantSheetUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = false
    }

    @MainActor
    func testSheetComesDownWhenTheCardGoes() {
        // An accessibility text size, so the card is taller than the fitted
        // height (XXL stopped being enough once the plan's reasons got
        // shorter in 0.7.3).
        let app = XCUIApplication.launchOpenTodo(route: "assistant:plan", arguments: ["-OTScriptLatency", "1", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityL"])
        let plan = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "帮我排一下")).firstMatch
        XCTAssertTrue(plan.waitForExistence(timeout: 15), "the 今日计划 card")
        plan.tap()
        let notNow = app.buttons["不用了"].firstMatch
        XCTAssertTrue(notNow.waitForExistence(timeout: 30), "the suggestions")
        sleep(2)  // the answer finishes; the sheet grows for the card
        let title = app.navigationBars["AI 助手"].firstMatch
        let screen = app.windows.firstMatch.frame.height
        XCTAssertLessThan(title.frame.minY, screen * 0.2, "full height for the card")

        notNow.tap()
        sleep(2)
        XCTAssertGreaterThan(title.frame.minY, screen * 0.25, "down to what is left after 不用了")
        // What is left starts at the top of the sheet, right under its title.
        let command = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "帮我排一下")).allElementsBoundByIndex
            .first { $0.frame.minY > title.frame.minY }
        XCTAssertNotNil(command)
        if let command { XCTAssertLessThan(command.frame.minY - title.frame.maxY, 60, "no blank stretch above the conversation") }

        let a = XCTAttachment(screenshot: app.screenshot())
        a.name = "after-not-now"
        a.lifetime = .keepAlways
        add(a)
    }

    /// Tapping the field after an answer: the keyboard takes the bottom of
    /// the sheet, and the end of the card (撤销全部, 接着做) shows above the
    /// input bar rather than under the keyboard.
    @MainActor
    func testTheNewestShowsAboveTheKeyboard() throws {
        let app = XCUIApplication.launchOpenTodo(route: "assistant:result", arguments: ["-OTScriptLatency", "1"])
        let undoAll = app.buttons["撤销全部"].firstMatch
        XCTAssertTrue(undoAll.waitForExistence(timeout: 30), "the change card")
        sleep(5)  // the suggestions and the answer
        let field = inputField(app)
        field.tap()
        sleep(2)
        try requireOnScreenKeyboard(app)
        let last = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "高优先级")).firstMatch
        XCTAssertTrue(last.exists, "the last suggestion")
        XCTAssertLessThan(undoAll.frame.maxY, field.frame.minY, "撤销全部 above the input bar")
        XCTAssertLessThan(last.frame.maxY, field.frame.minY, "the last suggestion above the input bar")
        attach(app, "keyboard-shows-newest")
    }

    /// A short answer in a sheet pulled up to full height sits at the top,
    /// and stays in sight with the keyboard up and after it goes.
    @MainActor
    func testShortConversationStaysInSight() throws {
        let app = XCUIApplication.launchOpenTodo(route: "assistant:single", arguments: ["-OTScriptLatency", "1"])
        let undoAll = app.buttons["撤销全部"].firstMatch
        XCTAssertTrue(undoAll.waitForExistence(timeout: 30), "the change card")
        sleep(3)
        let title = app.navigationBars["AI 助手"].firstMatch
        let screen = app.windows.firstMatch.frame.height
        XCTAssertGreaterThan(title.frame.minY, screen * 0.35, "a short card: a low sheet")

        let origin = app.windows.firstMatch.coordinate(withNormalizedOffset: .zero)
        origin.withOffset(CGVector(dx: 200, dy: title.frame.minY - 6))
            .press(forDuration: 0.1, thenDragTo: origin.withOffset(CGVector(dx: 200, dy: 40)))
        sleep(2)
        XCTAssertLessThan(title.frame.minY, screen * 0.2, "pulled up to full height")
        let field = inputField(app)
        assertInSight(app, title: title, field: field, undoAll: undoAll, "full height")

        field.tap()
        sleep(2)
        try requireOnScreenKeyboard(app)
        assertInSight(app, title: title, field: field, undoAll: undoAll, "keyboard up")
        // Away again with a swipe down the conversation.
        let keyboard = app.keyboards.firstMatch.frame
        origin.withOffset(CGVector(dx: 200, dy: keyboard.minY - 140))
            .press(forDuration: 0.05, thenDragTo: origin.withOffset(CGVector(dx: 200, dy: keyboard.minY + 140)),
                   withVelocity: .slow, thenHoldForDuration: 0.1)
        sleep(2)
        assertInSight(app, title: title, field: field, undoAll: undoAll, "keyboard gone")
        attach(app, "short-after-keyboard")
    }

    @MainActor
    private func inputField(_ app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: "给 AI 助手的话").firstMatch
    }

    @MainActor
    private func requireOnScreenKeyboard(_ app: XCUIApplication) throws {
        let keyboard = app.keyboards.firstMatch
        guard keyboard.exists, keyboard.frame.minY < app.windows.firstMatch.frame.height - 1 else {
            throw XCTSkip("没有屏幕键盘（模拟器接着硬件键盘）：见文件开头怎么打开")
        }
    }

    /// The command right under the title, the card's end above the input bar.
    @MainActor
    private func assertInSight(_ app: XCUIApplication, title: XCUIElement, field: XCUIElement, undoAll: XCUIElement,
                               _ when: String) {
        let command = app.staticTexts.matching(NSPredicate(format: "label == %@", "外星人 美女讲解类视频")).allElementsBoundByIndex
            .first { $0.frame.minY > title.frame.minY }
        XCTAssertNotNil(command, when)
        if let command { XCTAssertLessThan(command.frame.minY - title.frame.maxY, 60, "\(when): at the top") }
        XCTAssertLessThan(undoAll.frame.maxY, field.frame.minY, "\(when): the card above the input bar")
    }

    @MainActor
    private func attach(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: app.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }
}
