// Settings kept on this device (never synced), as JSON in `key_values`, in
// the same shape the Flutter version writes:
//
// - `AppSettings` (`Keys.settings`, from state/settings_providers.dart):
//   `{"defaults":{"timedReminders":[0],"allDayReminders":[],"spanMinutes":60},"snoozeMinutes":15}`
//   plus (Swift version only) the modules turned on or off:
//   `"modules":{"matrix":false,"habits":true}`
// - `ViewPrefs` per view (`Keys.listPrefs`, from state/providers.dart):
//   `{"list:work":{"layout":"board","sort":"due","group":"tag"},"smart:today":{"layout":"list"}}`;
//   the first version stored just the layout name (`"board"`), still read.
// - `TimelinePrefs` (`Keys.timelinePrefs`, from state/timeline_providers.dart):
//   `{"scale":"week","showDone":false,"trayOpen":true}`.
//
// Readers never fail: missing, unknown or damaged values take the defaults.
// `LocalSettings` holds them all for the UI, with the domain's own:
// `CalendarPrefs`, and the efficiency module's `MatrixPrefs`,
// `FocusSettings` and the running `FocusTimer` (Swift version only).

import Foundation
import Observation
import Synchronization

// MARK: - AppSettings

public struct AppSettings: Sendable, Hashable {
    public var defaults: TaskDefaults
    /// How long 稍后提醒 on a notification puts the reminder off.
    public var snoozeMinutes: Int
    /// The modules turned on or off, by the person or by `adoptModules`.
    /// One that isn't here has never been chosen: see `isOn`.
    public var modules: [FeatureModule: Bool]
    /// Whether `adoptModules` has looked at this device before: the stored
    /// JSON has a `modules` key, even an empty one.
    public var modulesResolved: Bool
    /// 设置 → AI 助手 → 今日计划卡片: the card on top of 今天 (Swift
    /// version only; while the assistant is off it never shows).
    public var planCard: Bool
    /// 设置 → AI 助手 → 周日晚上的回顾提醒: a notification on Sunday at
    /// 20:00, “上周回顾已经准备好” (Swift version only).
    public var weeklyReview: Bool

    public init(defaults: TaskDefaults = .standard, snoozeMinutes: Int = 15,
                modules: [FeatureModule: Bool] = [:], modulesResolved: Bool = false,
                planCard: Bool = true, weeklyReview: Bool = false) {
        self.defaults = defaults
        self.snoozeMinutes = snoozeMinutes
        self.modules = modules
        self.modulesResolved = modulesResolved
        self.planCard = planCard
        self.weeklyReview = weeklyReview
    }

    /// Whether a module shows and reminds. Until chosen, only 专注 does.
    public func isOn(_ module: FeatureModule) -> Bool {
        modules[module] ?? (module == .focus)
    }

    public mutating func setModule(_ module: FeatureModule, _ on: Bool) {
        modules[module] = on
        modulesResolved = true
    }

    /// Turns on the modules already in use that were never chosen; never
    /// turns one off, nor on again once it was turned off. 习惯 and 倒数日
    /// when they have records, whenever those arrive (an update, or the
    /// first sync on a new device). 四象限 has no records of its own: only
    /// the first time, if there are tasks, so it stays for someone updating
    /// from a version that always had it and not for a new install.
    public mutating func adoptModules(hasTasks: Bool, hasHabits: Bool, hasCountdowns: Bool) {
        func adopt(_ module: FeatureModule, _ used: Bool) {
            if used && modules[module] == nil { modules[module] = true }
        }
        adopt(.matrix, hasTasks && !modulesResolved)
        adopt(.habits, hasHabits)
        adopt(.countdowns, hasCountdowns)
        modulesResolved = true
    }

    public var json: JSONValue {
        var pairs: [(String, JSONValue)] = [
            ("defaults", .fields([
                ("timedReminders", .array(defaults.timedReminders.map(JSONValue.int))),
                ("allDayReminders", .array(defaults.allDayReminders.map(JSONValue.int))),
                ("spanMinutes", .int(defaults.spanMinutes)),
            ])),
            ("snoozeMinutes", .int(snoozeMinutes)),
        ]
        // Left out until `adoptModules` has run, so saving another setting
        // before that doesn't pass for it.
        if modulesResolved || !modules.isEmpty {
            pairs.append(("modules", .fields(FeatureModule.allCases.compactMap { m in
                modules[m].map { (m.rawValue, .bool($0)) }
            })))
        }
        // Only when changed from the default, so the JSON stays the
        // Flutter version's shape otherwise.
        if !planCard { pairs.append(("planCard", .bool(false))) }
        if weeklyReview { pairs.append(("weeklyReview", .bool(true))) }
        return .fields(pairs)
    }

    /// Unknown or missing values fall back to the defaults.
    public init(json: JSONValue) {
        var defaults = TaskDefaults.standard
        if let d = json["defaults"], d.isObject,
           let decoded = try? JSONDecoder().decode(TaskDefaults.self, from: d.encodedData) {
            defaults = decoded
        }
        let snooze = json["snoozeMinutes"]?.doubleValue
        var modules: [FeatureModule: Bool] = [:]
        for m in FeatureModule.allCases { modules[m] = json["modules"]?[m.rawValue]?.boolValue }
        self.init(defaults: defaults, snoozeMinutes: snooze.flatMap { $0 > 0 ? Int($0) : nil } ?? 15,
                  modules: modules, modulesResolved: json["modules"] != nil,
                  planCard: json["planCard"]?.boolValue ?? true, weeklyReview: json["weeklyReview"]?.boolValue ?? false)
    }

    /// The settings as stored (`loadSettings`).
    public static func load(_ db: AppDatabase) throws -> AppSettings {
        guard let raw = try db.getValueNow(Keys.settings), let json = JSONValue.parse(raw), json.isObject else { return AppSettings() }
        return AppSettings(json: json)
    }

    public func save(_ db: AppDatabase) throws {
        try db.setValueNow(Keys.settings, json.encoded())
    }
}

// MARK: - ViewPrefs

/// How a list is laid out on this device. A version that doesn't know a
/// layout shows the list.
public enum ListLayout: String, Sendable, Hashable, CaseIterable {
    case list, board, timeline
}

/// The key a view's `ViewPrefs` are kept under: a list's id (the inbox's
/// too), or the view's name for the rest.
public func viewPrefsKey(_ view: ViewRef) -> String {
    arrangedListId(view) ?? view.description
}

/// How a view shows on this device: a list as a list, a board or a
/// timeline, and how the open tasks are grouped and ordered. A phone may
/// want the list where the computer shows the board.
public struct ViewPrefs: Sendable, Hashable {
    public var layout: ListLayout
    /// Nil: the view's default.
    public var sort: TaskSort?
    public var grouping: TaskGrouping?

    public init(layout: ListLayout = .list, sort: TaskSort? = nil, grouping: TaskGrouping? = nil) {
        self.layout = layout
        self.sort = sort
        self.grouping = grouping
    }

    public var isDefault: Bool { layout == .list && sort == nil && grouping == nil }

    /// The order `view` uses: `sort` if it offers it, else its default.
    public func sortIn(_ view: ViewRef) -> TaskSort? {
        let sorts = sortsFor(view)
        return sort.map(sorts.contains) == true ? sort : sorts.first
    }

    /// The grouping `view` uses: `grouping` if it offers it, else its
    /// default.
    public func groupingIn(_ view: ViewRef) -> TaskGrouping? {
        let groupings = groupingsFor(view)
        return grouping.map(groupings.contains) == true ? grouping : groupings.first
    }

    /// The grouping of `view`'s timeline lanes: `grouping` if the timeline
    /// offers it, else its default (never by date).
    public func timelineGroupingIn(_ view: ViewRef) -> TaskGrouping? {
        let groupings = timelineGroupingsFor(view)
        return grouping.map(groupings.contains) == true ? grouping : groupings.first
    }

    /// What `view` shows as: a board only for a list (the inbox too), a
    /// timeline for any view whose tasks can be arranged (not 已完成 or
    /// 垃圾桶), else a list.
    public func layoutIn(_ view: ViewRef) -> ListLayout {
        switch layout {
        case .board where arrangedListId(view) != nil: .board
        case .timeline where !groupingsFor(view).isEmpty: .timeline
        default: .list
        }
    }

    public var json: JSONValue {
        var pairs: [(String, JSONValue)] = [("layout", .string(layout.rawValue))]
        if let sort { pairs.append(("sort", .string(sort.rawValue))) }
        if let grouping { pairs.append(("group", .string(grouping.rawValue))) }
        return .fields(pairs)
    }

    /// Also reads the bare layout name the first version stored.
    public init(json: JSONValue) {
        if let name = json.stringValue {
            self.init(layout: ListLayout(rawValue: name) ?? .list)
            return
        }
        guard json.isObject else {
            self.init()
            return
        }
        self.init(
            layout: json["layout"]?.stringValue.flatMap(ListLayout.init(rawValue:)) ?? .list,
            sort: json["sort"]?.stringValue.flatMap(TaskSort.init(rawValue:)),
            grouping: json["group"]?.stringValue.flatMap(TaskGrouping.init(rawValue:))
        )
    }

    /// Every view's prefs, by `viewPrefsKey`; nothing when damaged.
    public static func loadAll(_ db: AppDatabase) throws -> [String: ViewPrefs] {
        guard let raw = try db.getValueNow(Keys.listPrefs), let pairs = JSONValue.parse(raw)?.pairs else { return [:] }
        var out: [String: ViewPrefs] = [:]
        for (k, v) in pairs { out[k] = ViewPrefs(json: v) }
        return out
    }

    /// Stores them, the default ones left out, keys in a stable order.
    public static func saveAll(_ all: [String: ViewPrefs], to db: AppDatabase) throws {
        let pairs = all.filter { !$0.value.isDefault }.sorted { $0.key < $1.key }.map { ($0.key, $0.value.json) }
        try db.setValueNow(Keys.listPrefs, JSONValue.fields(pairs).encoded())
    }
}

// MARK: - TimelinePrefs

/// How the timeline looks, the same for every list.
public struct TimelinePrefs: Sendable, Hashable {
    public var scale: TimelineScale
    /// Finished tasks stay on the days they were due, faded.
    public var showDone: Bool
    /// Whether the tasks without a date (无日期) show beside the timeline;
    /// nil until the person chooses: open where there's room.
    public var trayOpen: Bool?

    public init(scale: TimelineScale = .day, showDone: Bool = false, trayOpen: Bool? = nil) {
        self.scale = scale
        self.showDone = showDone
        self.trayOpen = trayOpen
    }

    public var json: JSONValue {
        var pairs: [(String, JSONValue)] = [("scale", .string(scale.rawValue)), ("showDone", .bool(showDone))]
        if let trayOpen { pairs.append(("trayOpen", .bool(trayOpen))) }
        return .fields(pairs)
    }

    /// Unknown or missing values fall back to the defaults.
    public init(json: JSONValue) {
        self.init(
            scale: json["scale"]?.stringValue.flatMap(TimelineScale.init(rawValue:)) ?? .day,
            showDone: json["showDone"]?.boolValue ?? false,
            trayOpen: json["trayOpen"]?.boolValue
        )
    }

    public static func load(_ db: AppDatabase) throws -> TimelinePrefs {
        guard let raw = try db.getValueNow(Keys.timelinePrefs), let json = JSONValue.parse(raw), json.isObject else { return TimelinePrefs() }
        return TimelinePrefs(json: json)
    }

    public func save(_ db: AppDatabase) throws {
        try db.setValueNow(Keys.timelinePrefs, json.encoded())
    }
}

// MARK: - The store

/// The settings for the UI to watch and change: read once when made,
/// written through on every change. `defaultsProvider` hands the current
/// task defaults to `TaskRepo` from any thread.
@MainActor @Observable
public final class LocalSettings {
    public let database: AppDatabase

    public private(set) var settings: AppSettings
    public private(set) var viewPrefs: [String: ViewPrefs]
    public private(set) var timelinePrefs: TimelinePrefs
    public private(set) var calendarPrefs: CalendarPrefs
    public private(set) var matrixPrefs: MatrixPrefs
    public private(set) var focusSettings: FocusSettings
    /// The day the 今日计划 card was last closed: it stays away that day.
    public private(set) var planCardClosed: Day?
    /// The timer as last saved; read back at launch and `tick(at:)` it to
    /// catch up on what happened while the app was gone.
    public private(set) var focusTimer: FocusTimer?

    /// The last error writing a change (the change still shows).
    public private(set) var saveError: (any Error)?

    @ObservationIgnored private let snapshot: Snapshot

    private final class Snapshot: Sendable {
        let value: Mutex<AppSettings>
        init(_ s: AppSettings) { value = Mutex(s) }
    }

    public init(_ database: AppDatabase) {
        self.database = database
        let settings = (try? AppSettings.load(database)) ?? AppSettings()
        self.settings = settings
        viewPrefs = (try? ViewPrefs.loadAll(database)) ?? [:]
        timelinePrefs = (try? TimelinePrefs.load(database)) ?? TimelinePrefs()
        planCardClosed = (try? database.getValueNow(Keys.planCardClosed)).flatMap { $0 }.flatMap { Day($0) }
        calendarPrefs = (try? database.getValueNow(CalendarPrefs.storageKey))
            .flatMap { $0 }
            .flatMap { try? JSONDecoder().decode(CalendarPrefs.self, from: Data($0.utf8)) } ?? CalendarPrefs()
        matrixPrefs = MatrixPrefs.decode((try? database.getValueNow(Keys.matrixPrefs)).flatMap { $0 })
        focusSettings = FocusSettings.decode((try? database.getValueNow(Keys.focusSettings)).flatMap { $0 })
        focusTimer = (try? database.getValueNow(Keys.focusTimer)).flatMap { $0 }
            .flatMap { try? JSONDecoder().decode(FocusTimer.self, from: Data($0.utf8)) }
        snapshot = Snapshot(settings)
    }

    /// For `TaskRepo(defaults:)` and the reminder controller.
    public nonisolated var defaultsProvider: @Sendable () -> TaskDefaults {
        let snapshot = self.snapshot
        return { snapshot.value.withLock { $0.defaults } }
    }

    /// The settings now, for `ReminderController(settings:)`.
    public nonisolated var snapshotProvider: @Sendable () -> AppSettings {
        let snapshot = self.snapshot
        return { snapshot.value.withLock { $0 } }
    }

    /// The settings now, from any thread.
    public nonisolated var current: AppSettings { snapshot.value.withLock { $0 } }

    private func save(_ body: () throws -> Void) {
        do {
            try body()
            saveError = nil
        } catch {
            saveError = error
        }
    }

    // MARK: AppSettings

    public func set(_ settings: AppSettings) {
        self.settings = settings
        snapshot.value.withLock { $0 = settings }
        save { try settings.save(database) }
    }

    public func setDefaults(_ defaults: TaskDefaults) {
        var s = settings
        s.defaults = defaults
        set(s)
    }

    public func setSnoozeMinutes(_ minutes: Int) {
        var s = settings
        s.snoozeMinutes = minutes
        set(s)
    }

    /// Reminders depend on it too: follow with
    /// `ReminderController.settingsChanged()`.
    public func setModule(_ module: FeatureModule, _ on: Bool) {
        var s = settings
        s.setModule(module, on)
        set(s)
    }

    public func setPlanCard(_ on: Bool) {
        var s = settings
        s.planCard = on
        set(s)
    }

    /// Reminders depend on it: follow with
    /// `ReminderController.settingsChanged()`.
    public func setWeeklyReview(_ on: Bool) {
        var s = settings
        s.weeklyReview = on
        set(s)
    }

    /// The day the 今日计划 card was closed (it stays away that day).
    public func closePlanCard(_ day: Day) {
        planCardClosed = day
        save { try database.setValueNow(Keys.planCardClosed, day.key) }
    }

    /// `AppSettings.adoptModules`, saved if it changed anything. (Only then:
    /// signing out clears the stored settings, and the next launch should
    /// find them gone.)
    public func adoptModules(hasTasks: Bool, hasHabits: Bool, hasCountdowns: Bool) {
        var s = settings
        s.adoptModules(hasTasks: hasTasks, hasHabits: hasHabits, hasCountdowns: hasCountdowns)
        if s != settings { set(s) }
    }

    // MARK: ViewPrefs

    public func viewPrefs(for view: ViewRef) -> ViewPrefs {
        viewPrefs[viewPrefsKey(view)] ?? ViewPrefs()
    }

    public func setLayout(_ view: ViewRef, _ layout: ListLayout) {
        var p = viewPrefs(for: view)
        p.layout = layout
        setViewPrefs(view, p)
    }

    /// The view's default is stored as no choice, so a later change of
    /// default reaches it.
    public func setSort(_ view: ViewRef, _ sort: TaskSort) {
        var p = viewPrefs(for: view)
        p.sort = sort == sortsFor(view).first ? nil : sort
        setViewPrefs(view, p)
    }

    public func setGrouping(_ view: ViewRef, _ grouping: TaskGrouping) {
        var p = viewPrefs(for: view)
        p.grouping = grouping == groupingsFor(view).first ? nil : grouping
        setViewPrefs(view, p)
    }

    private func setViewPrefs(_ view: ViewRef, _ prefs: ViewPrefs) {
        var all = viewPrefs
        all[viewPrefsKey(view)] = prefs
        all = all.filter { !$0.value.isDefault }
        viewPrefs = all
        save { try ViewPrefs.saveAll(all, to: database) }
    }

    /// Moves `tag:<old>`'s view prefs to `tag:<new>` after renaming a tag,
    /// and updates any matrix quadrant rules referencing `old`. When
    /// `tag:<new>` already has prefs (merging into an existing tag), its
    /// prefs win and the old key is removed.
    public func renameTag(_ old: String, to new: String) {
        guard !old.isEmpty, !new.isEmpty, old != new else { return }
        let oldKey = viewPrefsKey(.tag(old))
        let newKey = viewPrefsKey(.tag(new))
        if let prefs = viewPrefs[oldKey] {
            var all = viewPrefs
            all.removeValue(forKey: oldKey)
            if all[newKey] == nil && !prefs.isDefault {
                all[newKey] = prefs
            }
            viewPrefs = all
            save { try ViewPrefs.saveAll(all, to: database) }
        }
        var matrix = matrixPrefs
        var matrixChanged = false
        for i in matrix.quadrants.indices {
            let rule = matrix.quadrants[i].filterRule
            let next = rule.renamingTag(old, to: new)
            if next != rule {
                matrix.quadrants[i].rule = next.encode()
                matrixChanged = true
            }
        }
        if matrixChanged { setMatrixPrefs(matrix) }
    }

    // MARK: Timeline and calendar

    public func setTimelinePrefs(_ prefs: TimelinePrefs) {
        timelinePrefs = prefs
        save { try prefs.save(database) }
    }

    public func setCalendarPrefs(_ prefs: CalendarPrefs) {
        calendarPrefs = prefs
        save {
            let data = try JSONEncoder().encode(prefs)
            try database.setValueNow(CalendarPrefs.storageKey, String(decoding: data, as: UTF8.self))
        }
    }

    // MARK: The efficiency module

    public func setMatrixPrefs(_ prefs: MatrixPrefs) {
        matrixPrefs = prefs
        save { try database.setValueNow(Keys.matrixPrefs, prefs.json) }
    }

    public func setFocusSettings(_ settings: FocusSettings) {
        focusSettings = settings
        save { try database.setValueNow(Keys.focusSettings, settings.json) }
    }

    /// Saves the timer after every change the person makes (start, pause,
    /// a finished stretch); nil forgets it.
    public func setFocusTimer(_ timer: FocusTimer?) {
        focusTimer = timer
        save {
            let text = try timer.map { t -> String in
                let e = JSONEncoder()
                e.outputFormatting = .sortedKeys
                return String(decoding: try e.encode(t), as: UTF8.self)
            }
            try database.setValueNow(Keys.focusTimer, text)
        }
    }
}
