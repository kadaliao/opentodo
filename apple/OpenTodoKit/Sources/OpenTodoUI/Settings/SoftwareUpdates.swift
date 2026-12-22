// 软件更新 (macOS): what 设置 → 关于 and the app menu's 检查更新… show and
// do. The updater itself is Sparkle, in a library of its own
// (OpenTodoUpdates/MacUpdater.swift), so this one doesn't depend on it:
//
//     SoftwareUpdates.shared.install(driver)   // MacUpdater, at launch
//     SoftwareUpdates.shared.changed()         // MacUpdater, when its state moved
//
// Without a driver (iOS, development builds) `state` is nil and neither the
// section nor the menu item is there.

import Observation
import SwiftUI

/// What updates the app: Sparkle on the Mac, a stand-in for debug routes
/// and tests.
@MainActor public protocol SoftwareUpdateDriver: AnyObject {
    var state: SoftwareUpdates.State { get }
    /// Looks for a new version now, and shows what comes of it.
    func check()
    func setChecksAutomatically(_ on: Bool)
    func setDownloadsAutomatically(_ on: Bool)
}

@MainActor @Observable
public final class SoftwareUpdates {
    public struct State: Hashable, Sendable {
        /// Off while a check or a download is already going on.
        public var canCheck: Bool
        public var checksAutomatically: Bool
        /// Downloads what it finds and installs it when the app quits.
        public var downloadsAutomatically: Bool
        public var lastCheck: Date?

        public init(canCheck: Bool = true, checksAutomatically: Bool = true, downloadsAutomatically: Bool = false, lastCheck: Date? = nil) {
            self.canCheck = canCheck
            self.checksAutomatically = checksAutomatically
            self.downloadsAutomatically = downloadsAutomatically
            self.lastCheck = lastCheck
        }
    }

    /// The app's.
    public static let shared = SoftwareUpdates()

    /// Nil: this build doesn't update itself.
    public private(set) var state: State?
    @ObservationIgnored private var driver: (any SoftwareUpdateDriver)?

    public init() {}

    /// Keeps `driver` and shows its state from now on.
    public func install(_ driver: any SoftwareUpdateDriver) {
        self.driver = driver
        changed()
    }

    /// The driver's state moved.
    public func changed() {
        let now = driver?.state
        if state != now { state = now }
    }

    public func check() {
        guard state?.canCheck == true else { return }
        driver?.check()
        changed()
    }

    public func setChecksAutomatically(_ on: Bool) {
        driver?.setChecksAutomatically(on)
        changed()
    }

    public func setDownloadsAutomatically(_ on: Bool) {
        driver?.setDownloadsAutomatically(on)
        changed()
    }

    /// “上次检查：5 分钟前”.
    static func line(_ state: State, now: Date, timeZone: TimeZone = .current) -> String {
        guard let last = state.lastCheck else { return "还没有检查过更新" }
        return "上次检查：" + agoText(last, now: now, timeZone: timeZone).trimmingCharacters(in: .whitespaces)
    }
}

/// 软件更新, in 关于.
struct SoftwareUpdateSection: View {
    let updates: SoftwareUpdates

    var body: some View {
        if let state = updates.state {
            Section {
                SwiftUI.TimelineView(.periodic(from: .now, by: 30)) { context in
                    LabeledContent(SoftwareUpdates.line(state, now: context.date)) {
                        Button("检查更新…") { updates.check() }
                            .disabled(!state.canCheck)
                    }
                }
                Toggle("自动检查更新", isOn: Binding(get: { state.checksAutomatically }, set: { updates.setChecksAutomatically($0) }))
                Toggle(isOn: Binding(get: { state.downloadsAutomatically }, set: { updates.setDownloadsAutomatically($0) })) {
                    Text("自动下载并安装")
                    Text("新版本在后台下载，退出 OpenTodo 时装上")
                }
                .disabled(!state.checksAutomatically)
            } header: {
                Text("软件更新").uiDefaultFont(.headline)
            }
        }
    }
}

/// An updater that only remembers what it's told (debug routes, tests).
@MainActor final class MemoryUpdateDriver: SoftwareUpdateDriver {
    var state: SoftwareUpdates.State
    private(set) var checks = 0

    init(_ state: SoftwareUpdates.State = .init()) { self.state = state }

    func check() { checks += 1 }
    func setChecksAutomatically(_ on: Bool) { state.checksAutomatically = on }
    func setDownloadsAutomatically(_ on: Bool) { state.downloadsAutomatically = on }
}
