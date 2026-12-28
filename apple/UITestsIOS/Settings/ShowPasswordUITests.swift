// The eye in the sign-in form's password field (issue #20): it shows what
// was typed and hides it again, the field under it swapped for one of the
// other kind, and typing goes on without another tap.

import XCTest

final class ShowPasswordUITests: XCTestCase {
    override func setUp() async throws {
        continueAfterFailure = false
    }

    @MainActor
    private func shot(_ app: XCUIApplication, _ name: String) {
        let a = XCTAttachment(screenshot: app.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    @MainActor
    func testShowsAndHidesThePassword() {
        let app = XCUIApplication.launchOpenTodo(route: "account:signedOut", seed: nil)
        let hidden = app.secureTextFields["密码"]
        XCTAssertTrue(hidden.waitForExistence(timeout: 10))
        hidden.tap()
        hidden.typeText("wrong-hors")
        XCTAssertFalse(app.textFields["密码"].exists, "hidden to begin with")
        shot(app, "hidden")

        // A finger's size: a tap beside the icon counts.
        let eye = app.buttons["显示密码"]
        XCTAssertGreaterThanOrEqual(eye.frame.width, 44)
        XCTAssertGreaterThanOrEqual(eye.frame.height, 44)
        eye.coordinate(withNormalizedOffset: CGVector(dx: 0.1, dy: 0.5)).tap()
        let shown = app.textFields["密码"]
        XCTAssertTrue(shown.waitForExistence(timeout: 5))
        XCTAssertEqual(shown.value as? String, "wrong-hors")
        // The focus came along: no tap before typing.
        XCTAssertTrue(app.keyboards.firstMatch.waitForExistence(timeout: 5))
        app.typeText("e")
        XCTAssertEqual(shown.value as? String, "wrong-horse")
        shot(app, "shown")

        app.buttons["隐藏密码"].tap()
        XCTAssertTrue(hidden.waitForExistence(timeout: 5))
        XCTAssertFalse(shown.exists)
        // Dots, as many as before.
        XCTAssertEqual((hidden.value as? String)?.count, "wrong-horse".count)
        app.buttons["显示密码"].tap()
        XCTAssertTrue(shown.waitForExistence(timeout: 5))
        XCTAssertEqual(shown.value as? String, "wrong-horse")
    }
}
