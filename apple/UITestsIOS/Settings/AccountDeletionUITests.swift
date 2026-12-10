// What App Review checks on a phone: 设置 → 账号 has 删除账号, which says what
// goes before it deletes, deletes the account on its server and leaves the
// app signed out and usable; the privacy policy is linked from 关于 and
// from the sign-in form; and the AI assistant asks before its first request
// through the server, sending nothing until 同意.
//
// The deletion test registers a throwaway account on a local server
// (never the hosted one), given by the runner's environment:
//
//     cd server && go run ./cmd/opentodo-server -addr 127.0.0.1:18686 -db /tmp/ot-uitest.db
//     TEST_RUNNER_OT_TEST_SERVER=http://127.0.0.1:18686 xcodebuild test … \
//         -only-testing:OpenTodoUITestsIOS/AccountDeletionUITests
//
// Without it that test is skipped.

import XCTest

final class AccountDeletionUITests: XCTestCase {
    override func setUp() async throws {
        continueAfterFailure = false
    }

    /// The first element of any kind matching `predicate` (a link shows up
    /// as a link, a button or text depending on where it sits).
    @MainActor
    private func anything(_ app: XCUIApplication, _ predicate: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: predicate)).firstMatch
    }

    /// Registers `email` on `server` (`POST /v1/auth/register`).
    private func register(_ email: String, _ password: String, on server: String) throws {
        var request = URLRequest(url: URL(string: server + "/v1/auth/register")!)
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: ["email": email, "password": password, "device": "uitest"])
        let done = expectation(description: "registered")
        nonisolated(unsafe) var status = 0
        URLSession.shared.dataTask(with: request) { _, response, _ in
            status = (response as? HTTPURLResponse)?.statusCode ?? 0
            done.fulfill()
        }.resume()
        wait(for: [done], timeout: 20)
        XCTAssertEqual(status, 201, "register on the local server")
    }

    @MainActor
    func testRegisterThenDeleteTheAccount() throws {
        guard let server = ProcessInfo.processInfo.environment["OT_TEST_SERVER"], !server.isEmpty else {
            throw XCTSkip("OT_TEST_SERVER (a local opentodo-server) not given")
        }
        let email = "uitest-\(UUID().uuidString.prefix(8).lowercased())@example.invalid"
        let app = XCUIApplication.launchOpenTodo(route: "home", seed: nil)
        app.buttons["设置"].firstMatch.tap()
        XCTAssertTrue(app.navigationBars["设置"].waitForExistence(timeout: 10))

        // 关于 links the privacy policy.
        let policy = app.links["privacy-policy"]
        for _ in 0..<8 where !(policy.exists && policy.isHittable) { app.swipeUp() }
        XCTAssertTrue(policy.exists && policy.label.contains("隐私政策"), "privacy policy in 关于")
        for _ in 0..<8 where !app.staticTexts["登录以同步"].isHittable { app.swipeDown() }

        // The account is registered on the local server beforehand (in the
        // form, 注册's password autofill panel swallows typed text); the
        // app signs in to it.
        let password = "throwaway-pass"
        try register(email, password, on: server)

        app.staticTexts["登录以同步"].tap()
        XCTAssertTrue(anything(app, "identifier == 'privacy-policy' OR label CONTAINS '隐私政策'").waitForExistence(timeout: 10), "privacy policy on the sign-in form")
        app.buttons["服务器"].tap()
        let serverField = app.textFields.matching(NSPredicate(format: "label == '服务器地址' OR placeholderValue CONTAINS 'todo.liaoxingyi.com'")).firstMatch
        XCTAssertTrue(serverField.waitForExistence(timeout: 5))
        // It starts with the hosted service's address: replace it (tapped at
        // the far right, the cursor goes after the text).
        serverField.coordinate(withNormalizedOffset: CGVector(dx: 0.98, dy: 0.5)).tap()
        let current = (serverField.value as? String) ?? ""
        serverField.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: current.count + 2) + server)
        // Never the hosted service from a test.
        guard serverField.value as? String == server else {
            XCTFail("server field is \(String(describing: serverField.value)), not \(server)")
            return
        }
        let emailField = app.textFields["邮箱"]
        emailField.tap()
        emailField.typeText(email)
        let passwordField = app.secureTextFields.firstMatch
        passwordField.tap()
        // Return on the password field signs in (.submitLabel(.go)).
        passwordField.typeText(password + "\n")

        // Signed in: 删除账号, and its confirmation says what goes.
        let delete = app.buttons["delete-account"]
        XCTAssertTrue(delete.waitForExistence(timeout: 20), "signed in")
        XCTAssertTrue(app.staticTexts[email].exists)
        for _ in 0..<4 where !delete.isHittable { app.swipeUp() }
        delete.tap()
        let alert = app.alerts["删除账号？"]
        XCTAssertTrue(alert.waitForExistence(timeout: 5))
        let message = alert.staticTexts.allElementsBoundByIndex.map(\.label).joined()
        XCTAssertTrue(message.contains(email) && message.contains("无法恢复"), message)

        // 取消 changes nothing.
        alert.buttons["取消"].tap()
        XCTAssertTrue(delete.waitForExistence(timeout: 5))

        delete.tap()
        XCTAssertTrue(alert.waitForExistence(timeout: 5))
        alert.buttons["删除账号"].tap()

        // Gone: signed out, the form back, the app still usable.
        XCTAssertTrue(app.staticTexts["账号 \(email) 已删除"].waitForExistence(timeout: 20))
        XCTAssertTrue(app.buttons["登录"].exists || app.buttons["注册并登录"].exists)
        XCTAssertFalse(app.buttons["delete-account"].exists)
        print("OT_DELETED_ACCOUNT \(email)")
    }

    @MainActor
    func testAIAsksBeforeItsFirstRequest() {
        // A command typed in the panel, as the server's client would get it.
        let app = XCUIApplication.launchOpenTodo(route: "assistant:consent")
        let agree = app.buttons["ai-consent-agree"]
        XCTAssertTrue(agree.waitForExistence(timeout: 20), "the consent sheet")
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "todo.liaoxingyi.com 转发给 DeepSeek")).firstMatch.exists)

        // 暂不使用: nothing sent, the words back in the field.
        app.buttons["ai-consent-decline"].tap()
        XCTAssertTrue(agree.waitForNonExistence(timeout: 5))
        let field = app.textViews["给 AI 助手的话"].exists ? app.textViews["给 AI 助手的话"] : app.textFields["给 AI 助手的话"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        XCTAssertTrue((field.value as? String)?.contains("设计组开会") == true, "\(String(describing: field.value))")

        // Sent again: asked again; 同意 sends it.
        field.tap()
        field.typeText("\n")
        XCTAssertTrue(agree.waitForExistence(timeout: 10))
        agree.tap()
        XCTAssertTrue(agree.waitForNonExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts.containing(NSPredicate(format: "label CONTAINS %@", "和设计组开会")).firstMatch.waitForExistence(timeout: 20),
                      "the command ran")
    }
}
