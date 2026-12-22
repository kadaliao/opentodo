import Foundation
import Testing
@testable import OpenTodoUI
import OpenTodoData
import OpenTodoDomain

@Suite struct AttachmentsUITests {
    @Test("AppModel adds, lists, prepares and deletes task attachments and reports errors via notices")
    func modelAttachmentFlow() async throws {
        let db = try AppDatabase.inMemory()
        let repo = TaskRepo(db)
        let model = AppModel(repo: repo)
        let taskId = try await repo.addTask(title: "整理会议材料")

        let data = Data("会议纪要内容".utf8)
        await model.addAttachmentData(to: taskId, data: data, filename: "纪要.txt")
        let snap = try await db.readTaskData()
        model.receive(snap)

        #expect(model.attachmentCount(of: taskId) == 1)
        let att = try #require(model.attachments(of: taskId).first)
        #expect(att.filename == "纪要.txt")
        #expect(att.size == data.count)
        #expect(model.isAttachmentLocal(att))

        let staged = try #require(await model.prepareAttachmentFile(att))
        #expect(staged.lastPathComponent == "纪要.txt")
        #expect(try Data(contentsOf: staged) == data)

        await model.deleteAttachment(att)
        model.receive(try await db.readTaskData())
        #expect(model.attachmentCount(of: taskId) == 0)
        #expect(!model.isAttachmentLocal(att))
    }

    @Test("AppModel surfaces size-limit error in notices without crashing")
    func oversizedFileShowsNotice() async throws {
        let db = try AppDatabase.inMemory()
        let repo = TaskRepo(db)
        let model = AppModel(repo: repo)
        let taskId = try await repo.addTask(title: "测试上限")
        let tooBig = Data(repeating: 0, count: defaultMaxAttachmentBytes + 1)

        await model.addAttachmentData(to: taskId, data: tooBig, filename: "huge.bin")
        model.receive(try await db.readTaskData())
        #expect(model.attachmentCount(of: taskId) == 0)
        #expect(model.notices.current != nil)
    }
}
