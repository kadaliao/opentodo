// The Mac app updating itself, with Sparkle (docs/apple.md, 自动更新): looks
// at the appcast of the latest GitHub Release once a day, shows Sparkle's
// own windows when there's a new version, and replaces the app. 设置 → 关于
// and the app menu drive it through `SoftwareUpdates` (OpenTodoUI).
//
// Info.plist has the rest: the feed and the public key (SUFeedURL,
// SUPublicEDKey, from project.yml) and SUEnableInstallerLauncherService,
// which lets the sandboxed app start Sparkle's installer. Builds without a
// feed (Debug) never start it.
//
// A library of its own, so the rest of the package doesn't depend on
// Sparkle; on iOS it is empty and the app doesn't link it.

#if os(macOS)
import Foundation
import OpenTodoUI
import Sparkle

@MainActor
public final class MacUpdater: NSObject, SoftwareUpdateDriver, SPUUpdaterDelegate {
    public static let shared = MacUpdater()

    private var controller: SPUStandardUpdaterController?
    private var observations: [NSKeyValueObservation] = []

    /// Starts the daily checks, if this build has a feed to check.
    public func start() {
        let feed = Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") as? String
        guard controller == nil, let feed, !feed.isEmpty else { return }
        let controller = SPUStandardUpdaterController(startingUpdater: true, updaterDelegate: self, userDriverDelegate: nil)
        self.controller = controller
        SoftwareUpdates.shared.install(self)
        let changed: @Sendable (SPUUpdater, NSKeyValueObservedChange<Bool>) -> Void = { _, _ in
            MainActor.assumeIsolated { SoftwareUpdates.shared.changed() }
        }
        observations = [
            controller.updater.observe(\.canCheckForUpdates, changeHandler: changed),
            controller.updater.observe(\.automaticallyChecksForUpdates, changeHandler: changed),
            controller.updater.observe(\.automaticallyDownloadsUpdates, changeHandler: changed),
        ]
    }

    // MARK: SoftwareUpdateDriver

    public var state: SoftwareUpdates.State {
        guard let updater = controller?.updater else { return .init(canCheck: false) }
        return .init(
            canCheck: updater.canCheckForUpdates,
            checksAutomatically: updater.automaticallyChecksForUpdates,
            downloadsAutomatically: updater.automaticallyDownloadsUpdates,
            lastCheck: updater.lastUpdateCheckDate
        )
    }

    public func check() { controller?.updater.checkForUpdates() }
    public func setChecksAutomatically(_ on: Bool) { controller?.updater.automaticallyChecksForUpdates = on }
    public func setDownloadsAutomatically(_ on: Bool) { controller?.updater.automaticallyDownloadsUpdates = on }

    // MARK: SPUUpdaterDelegate

    /// `lastUpdateCheckDate` isn't observable: read it again after a check.
    public func updater(_ updater: SPUUpdater, didFinishUpdateCycleFor updateCheck: SPUUpdateCheck, error: (any Error)?) {
        SoftwareUpdates.shared.changed()
    }
}
#endif
