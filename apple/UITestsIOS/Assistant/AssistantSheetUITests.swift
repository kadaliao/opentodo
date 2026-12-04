// The assistant's sheet on a phone, with the scripted model as slow as a
// real one (`-OTScriptLatency`): the sheet's height follows what it shows.
//
// A plan's suggestions are taller than the fitted height, so the sheet
// goes to full height; 不用了 takes the card away, and the sheet has to
// come down again. It used to stay at full height with the few lines left
// pushed to its bottom: on a phone, a big white sheet that looked empty
// until it was closed and opened again.

import XCTest

final class AssistantSheetUITests: XCTestCase {
    override func setUp() {
        continueAfterFailure = false
    }

    @MainActor
    func testSheetComesDownWhenTheCardGoes() {
        // A larger text size, so the card is taller than the fitted height.
        let app = XCUIApplication.launchOpenTodo(route: "assistant:plan", arguments: ["-OTScriptLatency", "1", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryXXL"])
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
}
