// The text the model gets with every command about where the person is:
// today's date and weekday, holidays in the next 30 days, what they are
// looking at, the open and selected tasks, the lists (with sections and how
// many open tasks), the tags they use most, the saved filters, the modules
// turned on. The UI takes an `AssistantContext` snapshot on the main actor
// and hands it over; the text is put together off it (`build` is
// `@concurrent`).
//
//     let (text, refs) = await ContextBuilder.build(context, refs: refs)
//
// The same input always gives the same text (lists in their order, tags by
// how often they are used, then by name), and every part has a cap, so a
// big database doesn't make a big prompt.

import Foundation
import OpenTodoData
import OpenTodoDomain

/// Where the person is when they give a command, as the UI sees it.
public struct AssistantContext: Sendable, Hashable {
    public var data: TaskData
    /// The app's now (`AppModel.now`, so `-OTTime` works).
    public var now: LocalDateTime
    public var timeZone: TimeZone
    /// What the window shows, in words (`今天`, `日历 · 12月`); nil: nothing
    /// in particular (Siri, the menu bar).
    public var viewName: String?
    public var view: ViewRef?
    /// The task open in the detail pane.
    public var openTaskId: String?
    /// The tasks picked together (多选).
    public var selectedTaskIds: [String]
    /// The modules turned on.
    public var modules: [FeatureModule]

    public init(data: TaskData, now: LocalDateTime, timeZone: TimeZone = .current, viewName: String? = nil, view: ViewRef? = nil,
                openTaskId: String? = nil, selectedTaskIds: [String] = [], modules: [FeatureModule] = []) {
        self.data = data
        self.now = now
        self.timeZone = timeZone
        self.viewName = viewName
        self.view = view
        self.openTaskId = openTaskId
        self.selectedTaskIds = selectedTaskIds
        self.modules = modules
    }
}

public enum ContextBuilder {
    public static let maxLists = 40
    public static let maxSectionsPerList = 12
    public static let maxTags = 40
    public static let maxFilters = 20
    public static let maxSelected = 20
    /// Days of holidays to mention.
    public static let holidayDays = 30

    /// The context text, off the main actor; `refs` with the refs it gave out.
    @concurrent
    public static func build(_ context: AssistantContext, refs: RefTable) async -> (text: String, refs: RefTable) {
        var refs = refs
        let text = text(context, refs: &refs)
        return (text, refs)
    }

    public static func text(_ c: AssistantContext, refs: inout RefTable) -> String {
        let today = c.now.day
        let lists = c.data.lists
        let listsById = Dictionary(lists.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let tasksById = Dictionary(c.data.tasks.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        var out: [String] = ["【当前情况】"]

        out.append("现在：\(today.key) \(weekdayName(today)) \(clock(c.now.minuteOfDay))，时区 \(c.timeZone.identifier)")
        let holidays = holidayRuns(from: today, days: holidayDays)
        if !holidays.isEmpty { out.append("接下来 \(holidayDays) 天的节假日：" + holidays.joined(separator: "；")) }

        if let where_ = viewDescription(c, listsById, &refs) { out.append("正在看：\(where_)") }
        if let id = c.openTaskId, let t = tasksById[id] {
            out.append("打开的任务：\(refs.ref(.task, id)) \(t.title)")
        }
        let picked = c.selectedTaskIds.compactMap { tasksById[$0] }
        if !picked.isEmpty {
            let shown = picked.prefix(maxSelected).map { "\(refs.ref(.task, $0.id)) \($0.title)" }
            let more = picked.count > maxSelected ? "等" : ""
            out.append("已选中 \(picked.count) 个任务：" + shown.joined(separator: "；") + more)
        }

        // Lists, with their sections and open tasks.
        let (open, tags) = openCounts(c.data.tasks)
        let sectionsByList = Dictionary(grouping: c.data.sections, by: \.listId)
        func listLine(_ id: String, _ name: String) -> String {
            var line = "- \(refs.ref(.list, id)) \(name) \(open[id] ?? 0)"
            let sections = sectionsByList[id] ?? []
            if !sections.isEmpty {
                let names = sections.prefix(maxSectionsPerList).map { "\(refs.ref(.section, $0.id)) \($0.name)" }
                line += "；分组：" + names.joined(separator: "、") + (sections.count > maxSectionsPerList ? "等" : "")
            }
            return line
        }
        out.append("清单（短号 名字 未完成数）：")
        out.append(listLine(inboxListId, "收集箱"))
        for l in lists.prefix(maxLists) { out.append(listLine(l.id, l.name)) }
        if lists.count > maxLists { out.append("- 还有 \(lists.count - maxLists) 个清单没列出") }

        if !tags.isEmpty {
            out.append("常用标签（未完成数）：" + tags.prefix(maxTags).map { "\($0.tag)(\($0.count))" }.joined(separator: "、"))
        }
        if !c.data.filters.isEmpty {
            out.append("过滤器：" + c.data.filters.prefix(maxFilters).map { "\(refs.ref(.filter, $0.id)) \($0.name)" }.joined(separator: "、"))
        }
        let modules = c.modules.map(moduleName)
        out.append("打开的模块：" + (modules.isEmpty ? "无" : modules.joined(separator: "、")))
        return out.joined(separator: "\n")
    }

    /// How many open tasks each list has, and the tags they use with how
    /// many each: the most used first.
    static func openCounts(_ tasks: [TodoTask]) -> (byList: [String: Int], tags: [(tag: String, count: Int)]) {
        var byList: [String: Int] = [:], byTag: [String: Int] = [:]
        for t in tasks where isOpen(t) && t.deletedAt == nil {
            byList[t.listId, default: 0] += 1
            for tag in t.tags { byTag[tag, default: 0] += 1 }
        }
        let tags = byTag.sorted { a, b in a.value != b.value ? a.value > b.value : compareUTF16(a.key, b.key) < 0 }
        return (byList, tags.map { ($0.key, $0.value) })
    }

    private static func viewDescription(_ c: AssistantContext, _ lists: [String: TaskList], _ refs: inout RefTable) -> String? {
        guard let view = c.view else { return c.viewName }
        let described: String = switch view {
        case .smart(let k): viewTitle(.smart(k), lists)
        case .list(let id): "清单“\(listName(id, lists))”（\(refs.ref(.list, id))）"
        case .tag(let tag): "标签 #\(tag)"
        case .filter(let id):
            "过滤器“\(c.data.filters.first { $0.id == id }?.name ?? "过滤器")”（\(refs.ref(.filter, id))）"
        }
        if let name = c.viewName, name != described, !described.contains(name) { return "\(name)（\(described)）" }
        return described
    }

    private static func clock(_ minute: Int) -> String {
        let h = minute / 60, m = minute % 60
        return (h < 10 ? "0" : "") + "\(h):" + (m < 10 ? "0" : "") + "\(m)"
    }

    static func moduleName(_ m: FeatureModule) -> String {
        switch m {
        case .matrix: "四象限"
        case .focus: "专注"
        case .habits: "习惯"
        case .countdowns: "倒数日"
        }
    }

    /// 元旦 2027-01-01 至 2027-01-03 放假；2027-01-04 周日 调休上班.
    static func holidayRuns(from start: Day, days: Int) -> [String] {
        var runs: [(name: String, off: Bool, first: Day, last: Day)] = []
        for d in start..<(start + days) {
            guard let h = holidayOn(d) else { continue }
            if let last = runs.last, last.name == h.name, last.off == h.off, last.last + 1 == d {
                runs[runs.count - 1].last = d
            } else {
                runs.append((h.name, h.off, d, d))
            }
        }
        return runs.map { r in
            let when = r.first == r.last ? "\(r.first.key) \(weekdayName(r.first))" : "\(r.first.key) 至 \(r.last.key)"
            return r.off ? "\(r.name) \(when) 放假" : "\(when) 调休上班（\(r.name)）"
        }
    }
}
