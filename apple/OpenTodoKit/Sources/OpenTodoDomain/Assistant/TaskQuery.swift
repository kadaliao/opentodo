// The AI assistant's `find_tasks`: which tasks match a few conditions, in
// the order they are shown to the model. Built from the app's own pieces,
// so it finds what the person would: keywords match as search does (title,
// notes, subtasks, tags, also in pinyin; `Search.swift`), dates as a
// filter's date condition does (`Filters.swift`: a span counts on every day
// it covers, 已过期 as the list marks it).
//
//     var q = TaskQuery()
//     q.dates = ["thisWeek"]; q.tags = ["工作"]
//     let r = runTaskQuery(q, tasks: data.tasks, checklist: byTask, now: now)
//     r.tasks, r.total
//
// By default tasks in the trash and finished tasks are left out. Open tasks
// come first, then by date (undated last), time, priority (high first),
// the list's own order.

public enum TaskQueryStatus: String, Sendable, Hashable, CaseIterable {
    /// Not finished (`TaskStatus.open`).
    case open
    /// Done or given up.
    case done
    case all
}

public struct TaskQuery: Sendable, Hashable {
    /// Words to search for (as the search field takes them).
    public var keyword: String?
    /// List ids (`inboxListId` for 收集箱); any of them.
    public var listIds: [String]?
    /// Tag names without `#`; any of them. `""` is “no tags”.
    public var tags: [String]?
    /// A filter's date values (`DateChoice` raw values: overdue, today,
    /// tomorrow, thisWeek, next7, nextWeek, thisMonth, none) or a range
    /// `YYYY-MM-DD~YYYY-MM-DD`; any of them.
    public var dates: [String]?
    /// Any of these.
    public var priorities: [Priority]?
    public var status: TaskQueryStatus
    /// Only tasks in the trash (otherwise none of them).
    public var inTrash: Bool
    /// Only among these tasks (the view, the selection).
    public var ids: Set<String>?
    /// How many to return at most.
    public var limit: Int

    public init(keyword: String? = nil, listIds: [String]? = nil, tags: [String]? = nil, dates: [String]? = nil,
                priorities: [Priority]? = nil, status: TaskQueryStatus = .open, inTrash: Bool = false,
                ids: Set<String>? = nil, limit: Int = 20) {
        self.keyword = keyword
        self.listIds = listIds
        self.tags = tags
        self.dates = dates
        self.priorities = priorities
        self.status = status
        self.inTrash = inTrash
        self.ids = ids
        self.limit = limit
    }
}

public struct TaskQueryResult: Sendable, Hashable {
    /// At most `limit`, in order.
    public var tasks: [TodoTask]
    /// How many matched in all.
    public var total: Int

    public init(tasks: [TodoTask] = [], total: Int = 0) {
        self.tasks = tasks
        self.total = total
    }
}

/// The tasks among `tasks` that `query` matches, as of `now`. `checklist`:
/// each task's subtasks, for the keyword.
public func runTaskQuery(
    _ query: TaskQuery,
    tasks: [TodoTask],
    checklist: [String: [ChecklistItem]] = [:],
    now: LocalDateTime
) -> TaskQueryResult {
    // The trash is its own place: matching ignores it, the filter and search
    // functions only look at tasks outside it.
    var pool = tasks.filter { $0.deletedAt == nil && ($0.trashedAt != nil) == query.inTrash }
    if let ids = query.ids { pool = pool.filter { ids.contains($0.id) } }
    switch query.status {
    case .open: pool = pool.filter { $0.status == .open }
    case .done: pool = pool.filter { $0.status != .open }
    case .all: break
    }
    if query.inTrash { pool = pool.map { var t = $0; t.trashedAt = nil; return t } }

    var conditions: [FilterCondition] = []
    if let l = query.listIds, !l.isEmpty { conditions.append(FilterCondition(.list, l)) }
    if let t = query.tags, !t.isEmpty { conditions.append(FilterCondition(.tag, t.map { $0.hasPrefix("#") ? String($0.dropFirst()) : $0 })) }
    if let d = query.dates, !d.isEmpty { conditions.append(FilterCondition(.date, d)) }
    if let p = query.priorities, !p.isEmpty { conditions.append(FilterCondition(.priority, p.map(priorityKey))) }
    if !conditions.isEmpty {
        let matches = FilterRule(conditions: conditions).matcher(now)
        pool = pool.filter(matches)
    }

    if let keyword = query.keyword, !searchTerms(keyword).isEmpty {
        let found = search(keyword, tasks: pool, checklist: checklist, taskLimit: Int.max)
        let ids = Set(found.tasks.map(\.task.id))
        pool = pool.filter { ids.contains($0.id) }
    }

    pool.sort(comparing: compareForQuery)
    let shown = Array(pool.prefix(max(query.limit, 0)))
    let byId = Dictionary(tasks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
    return TaskQueryResult(tasks: shown.map { byId[$0.id] ?? $0 }, total: pool.count)
}

/// Open first; then by day (undated last), time (all day first), priority
/// (high first), the list's order.
private func compareForQuery(_ a: TodoTask, _ b: TodoTask) -> Int {
    let ao = a.status == .open, bo = b.status == .open
    if ao != bo { return ao ? -1 : 1 }
    switch (a.dueDate, b.dueDate) {
    case (nil, nil): break
    case (nil, _): return 1
    case (_, nil): return -1
    case let (x?, y?): if x != y { return x < y ? -1 : 1 }
    }
    let at = a.dueTime ?? -1, bt = b.dueTime ?? -1
    if at != bt { return at < bt ? -1 : 1 }
    if a.priority != b.priority { return a.priority > b.priority ? -1 : 1 }
    return compareByOrder(a, b)
}
