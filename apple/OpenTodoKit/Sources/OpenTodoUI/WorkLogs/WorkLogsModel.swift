// `model.workLogs`: the work logs (工作记录) in a window — read from the
// database (`AppDatabase.observeWorkLogs()`, started the first time a
// task's detail or 回顾 needs them) — and what's done to them. Each write
// goes through `TaskRepo`; the editor is `WorkLogEditorSheet`, asked for
// with `model.present.workLog`.

import Foundation
import Observation
import OpenTodoData
import OpenTodoDomain

@Observable
public final class WorkLogsModel {
    /// Not deleted, by day, then in the order written.
    public private(set) var logs: [WorkLog] = []
    /// Each task's, newest day first.
    private var byTask: [String: [WorkLog]] = [:]

    @ObservationIgnored private weak var app: AppModel?
    @ObservationIgnored private var handle: ObservationHandle?

    public init() {}

    /// Starts reading (once).
    public func start(_ app: AppModel) {
        guard handle == nil else { return }
        self.app = app
        handle = app.database.observeWorkLogs().start(onError: { [weak app] error in
            app?.notices.show("读取数据出错：\(error.localizedDescription)")
        }, onChange: { [weak self] logs in
            self?.logs = logs
            self?.byTask = Dictionary(grouping: logs.reversed().filter { $0.taskId != nil }, by: { $0.taskId! })
        })
    }

    /// A task's progress, newest day first.
    public func logs(of taskId: String) -> [WorkLog] { byTask[taskId] ?? [] }

    /// Said where the logs are listed while the server can't take them.
    public var serverNote: String? {
        app?.services?.sync.workLogsUnsupported == true
            ? "当前同步服务版本较旧，不支持同步工作记录，记录只保存在本机，请升级服务端。" : nil
    }

    // MARK: Writing

    /// Writes down `content` on `day`; says so when that isn't today (the
    /// entry may land outside what's on screen).
    public func add(day: Day, content: String, taskId: String?) async {
        guard let app else { return }
        await app.attempt {
            guard try await app.repo.addWorkLog(day: day, content: content, taskId: taskId) != nil else { return }
            if day != app.today { app.notices.show("已记到\(dateLabel(day, today: app.today))") }
        }
    }

    public func update(_ log: WorkLog, day: Day, content: String) async {
        guard let app else { return }
        await app.attempt { try await app.repo.updateWorkLog(log.id, day: day, content: content) }
    }

    /// Deletes it, with an undo.
    public func delete(_ log: WorkLog) async {
        guard let app else { return }
        await app.attempt {
            try await app.repo.deleteWorkLog(log.id)
            let repo = app.repo
            app.notices.show("已删除工作记录", undoName: "删除") { try? await repo.restoreWorkLog(log) }
        }
    }
}
