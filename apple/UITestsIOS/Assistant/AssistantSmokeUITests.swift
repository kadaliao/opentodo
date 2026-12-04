// The AI assistant end to end on the simulator, against the real server and
// its real model: sign in, say one thing, undo it, then one thing that has
// to be confirmed, then 今日计划's 帮我排一下 (worked out on the device: a
// suggestion card, or “不用调整”). Costs a few of the account's daily requests and writes to
// the account (and takes it back), so it only runs when asked:
//
//     apple/scripts/ai-smoke.sh            (docs/apple.md §10, “端到端”)
//
// which reads the account from ~/.config/opentodo/ai-smoke.env and hands it
// to this runner as OT_SMOKE_EMAIL / OT_SMOKE_PASSWORD (xcodebuild passes
// `TEST_RUNNER_<name>` on as `<name>`), with OT_AI_SMOKE=1 and
// OT_SMOKE_SHOTS (where the screenshots go). Without them every case is
// skipped.
//
// The email and password never go through `typeText`: XCTest writes what it
// types into the log. They're put on the simulator's pasteboard and pasted,
// and the pasteboard is cleared right after. The app runs on a temporary
// database (`launchOpenTodo`), so the sign-in's token stays in it, not in
// the simulator's keychain.

import UIKit
import XCTest

final class AssistantSmokeUITests: XCTestCase {
    private var app: XCUIApplication!
    private var shots: URL!

    /// How long a real model gets for one sentence.
    private let modelTimeout: TimeInterval = 120

    override func setUp() async throws {
        continueAfterFailure = false
        let env = ProcessInfo.processInfo.environment
        guard env["OT_AI_SMOKE"] == "1",
              let email = env["OT_SMOKE_EMAIL"], !email.isEmpty,
              let password = env["OT_SMOKE_PASSWORD"], !password.isEmpty,
              let dir = env["OT_SMOKE_SHOTS"], !dir.isEmpty
        else {
            throw XCTSkip("端到端测试：用 apple/scripts/ai-smoke.sh 跑（要账号，连线上服务器）")
        }
        shots = URL(fileURLWithPath: dir)
        try? FileManager.default.createDirectory(at: shots, withIntermediateDirectories: true)
    }

    // MARK: Steps

    @MainActor
    func testSayUndoAndConfirmWithTheRealModel() throws {
        let env = ProcessInfo.processInfo.environment
        app = .launchOpenTodo(route: "settings:account", seed: nil)
        signIn(email: env["OT_SMOKE_EMAIL"]!, password: env["OT_SMOKE_PASSWORD"]!)

        // 1. One sentence: a task, on the card.
        openAssistant()
        say("明天下午3点和设计组开会 #工作")
        let undoAll = app.buttons["撤销全部"].firstMatch
        XCTAssertTrue(undoAll.waitForExistence(timeout: modelTimeout), "the change card")
        XCTAssertTrue(text(containing: "和设计组开会").exists)
        waitForTurnEnd()
        shot("e2e-1-result")

        // 2. 撤销全部: the card says so, and the task is gone.
        undoAll.tap()
        XCTAssertTrue(text(containing: "已全部撤回").waitForExistence(timeout: 20), "undone")
        shot("e2e-2-undone")
        closeAssistant()
        XCTAssertFalse(tomorrowShows("和设计组开会"), "the task is gone after 撤销全部")

        // 3. Something that has to be confirmed: a list made, then deleted
        //    (deleting a list always asks). The model may ask instead.
        openAssistant()
        app.buttons["新对话"].firstMatch.tapIfHittable()
        say("新建清单“冒烟测试”，里面加两个任务：买纸杯、订会议室")
        waitForTurnEnd()
        say("把冒烟测试清单删掉")
        let execute = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "执行")).firstMatch
        let question = app.staticTexts.matching(NSPredicate(format: "label ENDSWITH %@ OR label ENDSWITH %@", "？", "?")).firstMatch
        let deadline = Date().addingTimeInterval(modelTimeout)
        while Date() < deadline, !execute.exists, !question.exists { _ = execute.waitForExistence(timeout: 1) }
        if execute.exists {
            shot("e2e-3-confirm")
            execute.tap()
            waitForTurnEnd()
            shot("e2e-4-confirmed")
        } else {
            XCTAssertTrue(question.exists, "neither a confirmation nor a question came")
            shot("e2e-3-question")
            app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "冒烟测试")).firstMatch.tapIfHittable()
            waitForTurnEnd()
            shot("e2e-4-answered")
        }
        closeAssistant()

        // 4. 今日计划: three tasks for today (typed, no model), 帮我排一下
        //    on the card at the top of 今天 → a suggestion card (or, when
        //    the account's today needs nothing moved, “不用调整”); 不用了,
        //    then the three go to the trash again.
        let titles = ["冒烟·写周报", "冒烟·回客户邮件", "冒烟·整理桌面"]
        app.open(URL(string: "opentodo-dev://today")!)
        XCTAssertTrue(app.navigationBars["今天"].waitForExistence(timeout: 10), "今天")
        // A run that stopped half-way may have left some in the account.
        for title in titles { trash(title) }
        for title in titles { quickAdd(title) }
        let plan = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "帮我排一下")).firstMatch
        XCTAssertTrue(plan.waitForExistence(timeout: 10), "the 今日计划 card")
        shot("e2e-5-plan-card")
        plan.tap()
        let notNow = app.buttons["不用了"].firstMatch
        let nothingToMove = text(containing: "不用调整")
        let until = Date().addingTimeInterval(modelTimeout)
        while Date() < until, !notNow.exists, !nothingToMove.exists { _ = notNow.waitForExistence(timeout: 1) }
        XCTAssertTrue(notNow.exists || nothingToMove.exists, "帮我排一下 came back with a suggestion card or “不用调整”")
        waitForTurnEnd()
        shot("e2e-6-plan-suggestions")
        notNow.tapIfHittable()
        closeAssistant()
        for title in titles { trash(title) }
    }

    /// 新建任务 → the sheet's field → return (the sheet closes itself).
    @MainActor
    private func quickAdd(_ title: String) {
        let add = app.buttons["新建任务"].firstMatch
        XCTAssertTrue(add.waitForExistence(timeout: 10), "新建任务")
        add.tap()
        let field = app.textFields["添加任务"].firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 10), "the quick-add sheet")
        field.typeText(title + "\n")
        XCTAssertTrue(app.staticTexts[title].firstMatch.waitForExistence(timeout: 10), "\(title) added")
    }

    /// Every row titled `title` to the trash, by its swipe action 删除.
    @MainActor
    private func trash(_ title: String) {
        let rows = app.staticTexts.matching(NSPredicate(format: "label == %@", title))
        var left = 5
        while left > 0, rows.firstMatch.waitForExistence(timeout: 3) {
            left -= 1
            let before = rows.count
            rows.firstMatch.swipeLeft()
            let delete = app.buttons["删除"].firstMatch
            XCTAssertTrue(delete.waitForExistence(timeout: 5), "删除 on \(title)")
            delete.tap()
            let until = Date().addingTimeInterval(10)
            while Date() < until, rows.count >= before { RunLoop.current.run(until: Date().addingTimeInterval(0.3)) }
            XCTAssertLessThan(rows.count, before, "\(title) deleted")
        }
        XCTAssertFalse(rows.firstMatch.exists, "every \(title) deleted")
    }

    // MARK: Signing in

    /// 设置 is open: 登录以同步 → the sign-in form.
    @MainActor
    private func signIn(email: String, password: String) {
        let emailField = app.textFields["邮箱"].firstMatch
        if !emailField.waitForExistence(timeout: 5) {
            let row = app.staticTexts["登录以同步"].firstMatch
            XCTAssertTrue(row.waitForExistence(timeout: 30), "设置's account row")
            row.tap()
        }
        XCTAssertTrue(emailField.waitForExistence(timeout: 15), "the sign-in form")
        paste(email, into: emailField)
        let passwordField = app.secureTextFields["密码"].firstMatch
        paste(password, into: passwordField)
        UIPasteboard.general.items = []
        // Return in the password field submits (the 登录 button shares its
        // name with the 登录 / 注册 switch above).
        passwordField.typeText("\n")
        XCTAssertTrue(app.buttons["立即同步"].firstMatch.waitForExistence(timeout: 60), "signed in")
        // Back to 设置, and closed.
        app.navigationBars.buttons.element(boundBy: 0).tap()
        let done = app.buttons["完成"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 10), "设置's 完成")
        done.tap()
        XCTAssertTrue(done.waitForNonExistence(timeout: 10))
    }

    @MainActor
    private func paste(_ value: String, into field: XCUIElement) {
        UIPasteboard.general.string = value
        field.tap()
        let item = { () -> XCUIElement in
            let byMenu = self.app.menuItems.matching(NSPredicate(format: "label IN %@", ["粘贴", "Paste"])).firstMatch
            return byMenu.exists ? byMenu : self.app.buttons.matching(NSPredicate(format: "label IN %@", ["粘贴", "Paste"])).firstMatch
        }
        for _ in 0..<3 where !item().exists {
            field.tap()
            _ = item().waitForExistence(timeout: 2)
            if !item().exists { field.press(forDuration: 1.0) }
        }
        XCTAssertTrue(item().waitForExistence(timeout: 5), "the edit menu's Paste")
        item().tap()
    }

    // MARK: The assistant

    @MainActor
    private func openAssistant() {
        let bar = app.staticTexts["问点什么…"].firstMatch
        XCTAssertTrue(bar.waitForExistence(timeout: 20), "the bar above the tab bar")
        bar.tap()
        XCTAssertTrue(field.waitForExistence(timeout: 10), "the panel")
    }

    @MainActor
    private func closeAssistant() {
        let close = app.buttons.matching(NSPredicate(format: "label IN %@", ["关闭", "Close"])).firstMatch
        if close.waitForExistence(timeout: 5) { close.tap() }
        _ = field.waitForNonExistence(timeout: 10)
    }

    @MainActor
    private var field: XCUIElement { app.textViews["给 AI 助手的话"].exists ? app.textViews["给 AI 助手的话"] : app.textFields["给 AI 助手的话"] }

    @MainActor
    private func say(_ words: String) {
        let f = field
        XCTAssertTrue(f.waitForExistence(timeout: 10))
        f.tap()
        f.typeText(words)
        let send = app.buttons["发送"].firstMatch
        XCTAssertTrue(send.waitForExistence(timeout: 5))
        send.tap()
    }

    /// Until the line's button is the microphone again (not 停止).
    @MainActor
    private func waitForTurnEnd() {
        let stop = app.buttons["停止"].firstMatch
        _ = stop.waitForExistence(timeout: 3)
        XCTAssertTrue(stop.waitForNonExistence(timeout: modelTimeout), "the model answered")
        XCTAssertTrue(app.buttons["说话"].firstMatch.waitForExistence(timeout: 10))
    }

    @MainActor
    private func text(containing s: String) -> XCUIElement {
        app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", s)).firstMatch
    }

    /// Whether 明天 (where a task due tomorrow is, whatever its list) shows
    /// a task titled `title`; opened by the debug build's link.
    @MainActor
    private func tomorrowShows(_ title: String) -> Bool {
        app.open(URL(string: "opentodo-dev://view/tomorrow")!)
        XCTAssertTrue(app.navigationBars["明天"].waitForExistence(timeout: 10), "明天")
        return app.staticTexts.matching(NSPredicate(format: "label == %@", title)).firstMatch.waitForExistence(timeout: 3)
    }

    @MainActor
    private func shot(_ name: String) {
        // Let the card finish moving.
        Thread.sleep(forTimeInterval: 0.8)
        let png = XCUIScreen.main.screenshot().pngRepresentation
        do {
            try png.write(to: shots.appendingPathComponent("\(name).png"))
        } catch {
            XCTFail("couldn't write \(name).png: \(error)")
        }
        let attachment = XCTAttachment(data: png, uniformTypeIdentifier: "public.png")
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}

private extension XCUIElement {
    @MainActor
    func tapIfHittable() {
        if waitForExistence(timeout: 2), isHittable { tap() }
    }
}
