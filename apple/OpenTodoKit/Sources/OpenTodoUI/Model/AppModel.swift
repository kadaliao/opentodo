// The state of one window: where we are (module, view, open task, layout
// width), the data (the latest `TaskData` snapshot from the database) and
// the clock, plus one sub-model per feature, each in its own file:
//
//     model.selection   SelectionModel  tasks picked together (多选)
//     model.notices     Notices         the undo banner (and ⌘Z)
//     model.present     Presentation    dialogs and sheets to show
//     model.search      SearchState     the search field
//     model.taskList    TaskListState   folded groups, 显示已完成, quick add focus
//     model.assistant   AssistantModel  the AI assistant's panel (Assistant/)
//     model.workLogs    WorkLogsModel   work logs by day and by task (WorkLogs/)
//
// A new feature adds its own `@Observable` class in its own file and one
// `let` here, so features don't step on each other.
//
// Reading: views take `@Environment(AppModel.self)` and use the derived
// values below (`sections(for:)`, `count(of:)`, `task(_:)` …): plain
// functions of `data` and `now`, recomputed when either changes.
// Writing: `model.repo` (TaskRepo) directly, or the actions in
// `AppModel+Actions.swift` where a write also shows something (an undo, a
// note). Changes come back through the observation; nothing is refreshed
// by hand.

import Foundation
import Observation
import OpenTodoData
import OpenTodoDomain
import SwiftUI

/// How much room the window has: one column (iPhone, a narrow iPad window)
/// or several side by side.
public enum WidthClass: Sendable, Hashable {
    case compact, regular
}

/// A screen pushed in the one-column (phone) layout: the tasks module's
/// `NavigationStack` path is a list of these.
public enum PhoneRoute: Sendable, Hashable {
    case view(ViewRef)
    case task(String)
    /// 回顾, pushed from 已完成.
    case review
}

@Observable
public final class AppModel {
    // MARK: Services

    /// Everything the app runs on (reminders, sync, the efficiency repo …),
    /// shared by all windows; nil in tests that make a model on a bare repo.
    public let services: AppServices?
    public let database: AppDatabase
    /// Every write goes through here.
    public let repo: TaskRepo
    /// Settings and per-view preferences (grouping, sort, layout), kept in
    /// `key_values`.
    public let settings: LocalSettings
    /// Local content-addressed blob storage for task attachments.
    public let attachmentStore: AttachmentStore
    /// Background uploader and on-demand downloader when running on `AppServices`.
    public var attachmentsTransfer: AttachmentTransfer? { services?.attachments }
    /// Bumped on local-only attachment changes when `services` is nil (tests / previews).
    public private(set) var localAttachmentVersion = 0

    // MARK: Feature state

    public let selection = SelectionModel()
    /// What this window is dragging, for the sidebar (`Drag/SidebarDrop.swift`).
    public let dragHandoff = DragHandoff()
    public let notices = Notices()
    public let present = Presentation()
    public let search = SearchState()
    public let taskList = TaskListState()
    public let calendar = CalendarModel(anchor: .today())
    /// Habits, focus, countdowns, the matrix (Efficiency/App/EfficiencyModel.swift).
    public let efficiency = EfficiencyModel()
    /// The AI assistant: its conversation, panel and voice (Assistant/AssistantModel.swift).
    public let assistant = AssistantModel()
    /// 工作记录: what was done by day, on its own or as a task's progress
    /// (WorkLogs/WorkLogsModel.swift).
    public let workLogs = WorkLogsModel()

    // MARK: Where we are

    public var module: AppModule = .tasks
    /// The sidebar's selection.
    public private(set) var view: ViewRef = .smart(.today)
    public var width: WidthClass = .regular
    /// The tasks module's navigation stack in the compact layout.
    public var phonePath: [PhoneRoute] = []

    /// The task open in the detail (or pushed on a phone).
    public var selectedTaskId: String?
    /// 回顾 is showing: a page of the tasks module under 已完成 (in place of
    /// the list on the Mac and iPad, pushed on a phone). Picking a view
    /// leaves it.
    public var reviewShown = false

    // MARK: Data

    public private(set) var data: TaskData = .empty
    /// Whether the first snapshot has come in.
    public private(set) var loaded = false
    /// The wall clock, a minute at a time. Tests set it; `start()` keeps it
    /// current.
    public var now: LocalDateTime
    public var today: Day { now.day }
    public var timeZone: TimeZone { repo.timeZone }

    /// Values worked out from `data` (and `now`), kept until they change.
    @ObservationIgnored let derived = DerivedCache()
    /// Quick add's guess of list and tags in 收集箱 (`QuickAddGuess.swift`):
    /// built off the main thread once a field asks, rebuilt as data changes.
    public internal(set) var listGuess: ListGuessIndex? { didSet { listGuessVersion += 1 } }
    /// Goes up with each new index, so open fields guess again.
    public private(set) var listGuessVersion = 0
    @ObservationIgnored var listGuessWanted = false
    @ObservationIgnored var listGuessBuild: Task<Void, Never>?
    @ObservationIgnored private var pendingRoute: DebugRoute?
    /// Whether a view was picked (by the person or a route) rather than
    /// being the default: a phone then opens straight into it.
    @ObservationIgnored private var viewPicked = false
    @ObservationIgnored private var started = false
    /// Started but still preparing (seeding) or waiting for its first
    /// snapshot: snapshots from outside must wait for its own.
    var awaitingFirstSnapshot: Bool { started && !loaded }
    @ObservationIgnored private var observation: ObservationHandle?
    /// `now` stays as it was given (`-OTTime`): `start` runs no clock.
    @ObservationIgnored public var clockPinned = false
    /// Run once before the data is watched (seeding the database).
    @ObservationIgnored private var prepare: (() async -> Void)?

    public init(repo: TaskRepo, settings: LocalSettings? = nil, services: AppServices? = nil,
                now: LocalDateTime? = nil, prepare: (() async -> Void)? = nil) {
        self.services = services
        self.database = repo.database
        self.repo = repo
        self.settings = settings ?? LocalSettings(repo.database)
        self.attachmentStore = services?.attachmentStore ?? AttachmentStore.forDatabase(at: repo.database.url)
        self.now = now ?? LocalDateTime.now(in: repo.timeZone)
        self.prepare = prepare
        assistant.app = self
    }

    /// Prepares the database, starts watching it and keeps `now` current.
    /// Idempotent; the root view calls it in `.task`.
    public func start(clock: Bool = true) async {
        guard !started else { return }
        started = true
        if let prepare {
            self.prepare = nil
            await prepare()
        }
        observation = database.observeTaskData().start(onError: { [weak self] error in
            self?.notices.show("读取数据出错：\(error.localizedDescription)")
        }, onChange: { [weak self] data in
            self?.receive(data)
        })
        guard clock, !clockPinned else { return }
        Task { [weak self] in
            while !Task.isCancelled {
                let seconds = 60 - Calendar.current.component(.second, from: .now)
                try? await Task.sleep(for: .seconds(seconds) + .milliseconds(50))
                guard let self else { return }
                let current = LocalDateTime.now(in: self.timeZone)
                if current != self.now { self.now = current }
            }
        }
    }

    /// Takes in a new snapshot. Public for tests, which can feed data
    /// without a database.
    public func receive(_ snapshot: TaskData) {
        derived.clear()
        data = snapshot
        loaded = true
        if listGuessWanted { rebuildListGuess() }
        if let route = pendingRoute {
            pendingRoute = nil
            apply(route)
        }
        if let id = selectedTaskId, task(id) == nil { selectedTaskId = nil }
        // A filter deleted elsewhere while on screen.
        if case .filter(let id) = view, filtersById[id] == nil { select(.smart(.today)) }
        if case .list(let id) = view, listsById[id] == nil { select(.smart(.inbox)) }
    }

    // MARK: Derived

    public var lists: [TaskList] { data.lists }
    public var listsById: [String: TaskList] {
        let d = data
        return derived.memo(\.listsById) { Dictionary(d.lists.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a }) }
    }
    public var filters: [TaskFilter] { data.filters }
    public var filtersById: [String: TaskFilter] {
        let d = data
        return derived.memo(\.filtersById) { Dictionary(d.filters.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a }) }
    }
    /// Each saved filter's rule, read from its JSON.
    public var filterRules: [String: FilterRule] {
        let d = data
        return derived.memo(\.filterRules) {
            Dictionary(d.filters.map { ($0.id, FilterRule.parse($0.rule)) }, uniquingKeysWith: { a, _ in a })
        }
    }
    public var sectionsByList: [String: [ListSection]] {
        let d = data
        return derived.memo(\.sectionsByList) { Dictionary(grouping: d.sections, by: \.listId) }
    }

    /// Every tag on a task that isn't in the trash, sorted (`tagsProvider`).
    public var tags: [String] {
        let d = data
        return derived.memo(\.tags) { Set(d.tasks.filter { $0.trashedAt == nil }.flatMap(\.tags)).sorted() }
    }

    public func task(_ id: String) -> TodoTask? {
        let d = data
        return derived.memo(\.tasksById) { Dictionary(d.tasks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a }) }[id]
    }

    public var selectedTask: TodoTask? { selectedTaskId.flatMap(task) }

    public func checklist(of taskId: String) -> [ChecklistItem] { checklistsByTask[taskId] ?? [] }

    /// Every task's checklist, in the snapshot's order.
    var checklistsByTask: [String: [ChecklistItem]] {
        let d = data
        return derived.memo(\.checklists) { Dictionary(grouping: d.checklistItems, by: \.taskId) }
    }

    /// (done, all) of a task's checklist, for the row's 2/5.
    public func checklistProgress(of taskId: String) -> (done: Int, total: Int) {
        let items = checklist(of: taskId)
        return (items.count(where: \.done), items.count)
    }

    public func attachments(of taskId: String) -> [TaskAttachment] { attachmentsByTask[taskId] ?? [] }

    var attachmentsByTask: [String: [TaskAttachment]] {
        let d = data
        return derived.memo(\.attachments) { Dictionary(grouping: d.attachments, by: \.taskId) }
    }

    public func attachmentCount(of taskId: String) -> Int {
        attachments(of: taskId).count
    }

    public func isAttachmentLocal(_ attachment: TaskAttachment) -> Bool {
        if let transfer = attachmentsTransfer {
            return transfer.isLocal(attachment)
        }
        _ = localAttachmentVersion
        return attachmentStore.hasBlob(sha256: attachment.sha256)
    }

    public func addAttachmentFile(to taskId: String, from url: URL) async {
        do {
            if let transfer = attachmentsTransfer {
                _ = try await transfer.addFile(to: taskId, from: url)
            } else {
                let imported = try attachmentStore.importFile(from: url)
                _ = try await repo.addAttachment(
                    taskId: taskId, filename: imported.filename, mimeType: imported.mimeType,
                    size: imported.size, sha256: imported.sha256
                )
                localAttachmentVersion += 1
            }
        } catch {
            notices.show(error.localizedDescription)
        }
    }

    public func addAttachmentData(to taskId: String, data: Data, filename: String, mimeType: String? = nil) async {
        do {
            if let transfer = attachmentsTransfer {
                _ = try await transfer.addData(to: taskId, data: data, filename: filename, mimeType: mimeType)
            } else {
                let imported = try attachmentStore.importData(data, filename: filename, mimeType: mimeType)
                _ = try await repo.addAttachment(
                    taskId: taskId, filename: imported.filename, mimeType: imported.mimeType,
                    size: imported.size, sha256: imported.sha256
                )
                localAttachmentVersion += 1
            }
        } catch {
            notices.show(error.localizedDescription)
        }
    }

    public func deleteAttachment(_ attachment: TaskAttachment) async {
        do {
            if let transfer = attachmentsTransfer {
                try await transfer.deleteAttachment(attachment)
            } else {
                try await repo.deleteAttachment(attachment.id)
                let keep = try await repo.referencedAttachmentSHA256s()
                attachmentStore.pruneUnreferenced(keeping: keep)
                localAttachmentVersion += 1
            }
        } catch {
            notices.show(error.localizedDescription)
        }
    }

    public func prepareAttachmentFile(_ attachment: TaskAttachment) async -> URL? {
        do {
            if let transfer = attachmentsTransfer {
                return try await transfer.ensureLocal(attachment)
            }
            return try attachmentStore.stagingURL(for: attachment)
        } catch {
            notices.show(error.localizedDescription)
            return nil
        }
    }

    public func retryAttachmentUpload(_ attachment: TaskAttachment) {
        attachmentsTransfer?.retryUpload(attachment.id)
    }

    public func title(of view: ViewRef) -> String { viewTitle(view, listsById, filtersById) }

    /// The number beside a view in the sidebar: its open tasks.
    public func count(of view: ViewRef) -> Int {
        let tasks = data.tasks
        let now = self.now
        derived.clocked(at: now)
        // All of them at once: the sidebar asks for every view's.
        if derived.counts == nil { derived.counts = openCounts(tasks, now, filterRules) }
        return derived.counts![view]
    }

    /// How `view` is shown on this device (layout, grouping, sort).
    public func prefs(for view: ViewRef) -> ViewPrefs { settings.viewPrefs(for: view) }

    /// `view`'s groups of tasks, as its grouping and sort say; without
    /// 已完成 when the person hid it.
    public func sections(for view: ViewRef) -> [TaskSection] {
        let p = prefs(for: view)
        let showsDone = taskList.showsDone(view)
        let tasks = data.tasks
        let now = self.now
        derived.clocked(at: now)
        let key = DerivedCache.SectionsKey(view: view, prefs: p, showsDone: showsDone)
        if let cached = derived.sections[key] { return cached }
        var out = buildSections(view: view, tasks: tasks, lists: listsById, now: now, filters: filterRules,
                                sectionsByList: sectionsByList, grouping: p.grouping, sort: p.sort, timeZone: timeZone)
        if !showsDone { out = out.filter { !($0.finished && $0.id == "done") } }
        derived.sections[key] = out
        return out
    }

    /// Whether rows in `view` name their list: views that gather several
    /// lists, unless the groups already are lists.
    public func showsList(in view: ViewRef) -> Bool {
        switch view {
        case .smart, .tag, .filter: prefs(for: view).groupingIn(view) != .list
        case .list: false
        }
    }

    // MARK: Modules

    /// Whether a module is on (设置 → 功能模块); 任务 and 日历 always are.
    public func isOn(_ module: AppModule) -> Bool { module.isOn(settings.settings) }

    /// The modules that are on, in order: what the tabs, the Mac sidebar
    /// and the 显示 menu list.
    public var enabledModules: [AppModule] { AppModule.enabled(settings.settings) }

    /// After modules were turned on or off: leaves one that's off now.
    public func modulesChanged() {
        if !isOn(module) { switchTo(.tasks) }
        if !isOn(efficiency.lastModule), let first = enabledModules.first(where: \.isEfficiency) {
            efficiency.lastModule = first
        }
    }

    // MARK: Navigation

    /// Shows `view` (what the sidebar does). Picking another view closes the
    /// open task, as in the Flutter version.
    public func select(_ view: ViewRef) {
        reviewShown = false
        if view != self.view {
            self.view = view
            selectedTaskId = nil
            selection.clear()
        }
        viewPicked = true
        if width == .compact { phonePath = [.view(view)] }
    }

    /// Updates the open view (and the phone's navigation stack) after a tag
    /// is renamed or merged. Leaves the phone at its root when no tag screen
    /// is pushed.
    public func replaceTagView(_ old: String, with new: String) {
        if view == .tag(old) { view = .tag(new) }
        if phonePath.contains(.view(.tag(old))) {
            phonePath = phonePath.map { $0 == .view(.tag(old)) ? .view(.tag(new)) : $0 }
        }
    }

    /// Shows 回顾 (its link, the notification, 已完成's 查看回顾, the
    /// assistant's `navigate`).
    public func openReview() {
        switchTo(.tasks)
        if view != .smart(.completed) {
            view = .smart(.completed)
            selectedTaskId = nil
            selection.clear()
        }
        viewPicked = true
        reviewShown = true
        if width == .compact { phonePath = [.view(.smart(.completed)), .review] }
    }

    /// Opens a task in the current view (what a row does).
    public func open(taskId: String) {
        selectedTaskId = taskId
        guard width == .compact else { return }
        // Over the view (and 回顾, when the task was opened from there).
        let base = phonePath.filter { if case .task = $0 { false } else { true } }
        phonePath = base + [.task(taskId)]
    }

    /// Shows a task from anywhere — search, the calendar, a notification:
    /// in the current view if it lists the task, else where it belongs
    /// (`viewForTask`), switching to the tasks module.
    public func revealTask(_ id: String) {
        guard let t = task(id) else {
            if !loaded { pendingRoute = .task(id) }
            return
        }
        switchTo(.tasks)
        select(viewForTask(t, view, now, filterRules))
        open(taskId: id)
    }

    /// Moves to the layout of `width`, keeping what's open.
    public func setWidth(_ width: WidthClass) {
        guard width != self.width else { return }
        self.width = width
        if width == .compact {
            phonePath = (viewPicked ? [.view(view)] : []) + (reviewShown ? [.review] : [])
                + (selectedTaskId.map { [.task($0)] } ?? [])
        }
    }

    /// Keeps `view` / the open task in step with the phone's stack when the
    /// person goes back.
    public func phonePathChanged() {
        var v: ViewRef?
        var t: String?
        var review = false
        for r in phonePath {
            switch r {
            case .view(let x): v = x
            case .task(let x): t = x
            case .review: review = true
            }
        }
        reviewShown = review
        // Another view starts picking afresh (as `select`, and Flutter's TaskSelection).
        if let v, v != view { self.view = v; viewPicked = true; selection.clear() }
        if t != selectedTaskId { selectedTaskId = t }
    }

    /// Changes module. As in the Flutter version this drops the picked
    /// tasks and closes the open one — on a wide window; a phone keeps each
    /// tab's own pages. One that's off isn't shown: a link, a restored
    /// window or an old notification leaves things as they are.
    public func switchTo(_ module: AppModule) {
        guard isOn(module) else { return }
        if module != self.module {
            selection.clear()
            if width == .regular { selectedTaskId = nil }
        }
        self.module = module
    }

    /// What the Mac sidebar shows selected: the view while in the tasks
    /// module, else the module.
    public var sidebarSelection: SidebarItem {
        module == .tasks ? .view(view) : .module(module)
    }

    /// A click on a sidebar row: a view (back in the tasks module if it was
    /// another), or a module.
    public func choose(_ item: SidebarItem) {
        switch item {
        case .view(let v): switchTo(.tasks); select(v)
        case .module(let m): switchTo(m)
        }
    }

    /// 新建任务 (⌘N): focus the field heading the list or timeline, or the
    /// sheet on a phone and on a board (whose columns have their own fields).
    public func requestQuickAdd() {
        switchTo(.tasks)
        if width == .compact || prefs(for: view).layoutIn(view) == .board {
            present.quickAdd = true
        } else {
            taskList.focusQuickAdd()
        }
    }

    /// 搜索 (⌘F).
    public func requestSearch() { search.focus() }

    /// Opens a `-OTOpen` route. Routes naming a task wait for the data.
    public func apply(_ route: DebugRoute) {
        switch route {
        case .home:
            break
        case .smart(let k):
            if let kind = SmartKind(rawValue: k) { switchTo(.tasks); select(.smart(kind)) }
        case .list(let id):
            switchTo(.tasks); select(id == inboxListId ? .smart(.inbox) : .list(id))
        case .tag(let tag):
            switchTo(.tasks); select(.tag(tag))
        case .filter(let id):
            switchTo(.tasks); select(.filter(id))
        case .task(let id):
            revealTask(id)
        case .calendar(let mode):
            openCalendar(mode: mode)
        case .timeline:
            switchTo(.tasks)
            settings.setLayout(view, .timeline)
        case .settings:
            present.settings = true
        case .review:
            openReview()
        case .notify(let arg):
            if let services { Task { await NotifyDebug.schedule(arg, services: services) } }
        case .attachmentsDemo:
            Task { await seedDemoAttachmentsAndOpen() }
        case .listEditor(let arg):
            let parts = arg.split(separator: ":").map(String.init)
            present.listEditor = ListEditorRequest(list: lists.first { $0.id == parts.first },
                                                   tab: parts.count > 1 ? ListEditorSheet.Tab(rawValue: parts[1]) : nil)
        default:
            // Routes that open one feature's own screens (the schedule dialog,
            // the timeline…) are handled by that feature's debug presenter.
            break
        }
    }

    /// Shows what was opened from a notification (`ReminderController
    /// .openRequest`). Habits and countdowns are the efficiency modules'.
    public func handle(_ request: ReminderOpenRequest) {
        switch request {
        case .task(let id): revealTask(id)
        case .habit(let id): efficiency.open(.habits, detail: id, in: self)
        case .countdown(let id): efficiency.open(.countdowns, detail: id, in: self)
        case .review: openReview()
        }
    }

    /// Applies `route` once the first snapshot is in.
    public func applyWhenLoaded(_ route: DebugRoute) {
        if loaded { apply(route) } else { pendingRoute = route }
    }

    private func seedDemoAttachmentsAndOpen() async {
        let targetId = task("review")?.id ?? task("report")?.id ?? data.tasks.first?.id
        guard let targetId else { return }
        if attachments(of: targetId).isEmpty {
            // 1) Local 24x24 teal chart PNG thumbnail
            let png = Data(base64Encoded: "iVBORw0KGgoAAAANSUhEUgAAABgAAAAYCAYAAADgdz34AAAAMUlEQVR4nGMQWdz9n5aYYdSCoW8BOhjBFuAyaNSCIWgBqQaNWjBqwQBYQG08agFBDADw5/3k6enmXgAAAABJRU5ErkJggg==") ?? Data()
            if let img = try? attachmentStore.importData(png, filename: "上线数据截图.png", mimeType: "image/png") {
                _ = try? await repo.addAttachment(
                    taskId: targetId, filename: img.filename, mimeType: img.mimeType,
                    size: 1_840_000, sha256: img.sha256, uploaded: true
                )
            }
            // 2) Local PDF not yet uploaded
            if let pdf = try? attachmentStore.importData(Data("%PDF-1.4\n".utf8), filename: "第四季度项目总结.pdf", mimeType: "application/pdf") {
                _ = try? await repo.addAttachment(
                    taskId: targetId, filename: pdf.filename, mimeType: pdf.mimeType,
                    size: 3_420_000, sha256: pdf.sha256, uploaded: false
                )
            }
            // 3) Synced cloud-only spreadsheet (not downloaded locally)
            _ = try? await repo.addAttachment(
                taskId: targetId, filename: "年度指标核对表.xlsx",
                mimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
                size: 518_400, sha256: String(repeating: "e", count: 64), uploaded: true
            )
            localAttachmentVersion += 1
        }
        revealTask(targetId)
    }
}
