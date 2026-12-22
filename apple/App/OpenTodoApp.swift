import OpenTodoData
import OpenTodoUI
#if os(macOS)
import OpenTodoUpdates
#endif
import SwiftUI

@main
struct OpenTodoApp: App {
    #if DEBUG
    private let debug: DebugLaunch? = DebugLaunch.current
    #else
    private let debug: DebugLaunch? = nil
    #endif
    /// Made once: every window and the Settings window share it.
    @State private var services: AppServices

    init() {
        let services = AppModel.launchServices(debug)
        _services = State(initialValue: services)
        // Outside writes, widgets and Spotlight, for the whole process.
        SystemSync.shared.start(database: services.database)
        // “用 OpenTodo 记一下” (Siri, Shortcuts) runs in this process on these.
        BackgroundAssistant.register(services)
        // The focus timer's chimes and background sound, whatever screen
        // (or none, or the menu bar) started it.
        FocusSoundPlayer.shared.install(services.focusTimer, settings: services.settings)
        // The focus timer outside the windows: Live Activity, the 专注 widget
        // and control, and their buttons (run in this process).
        FocusSystem.shared.start(services: services)
        #if os(macOS)
        // The global quick-add shortcut, and the model the menu bar window
        // and the quick-add panel share.
        SystemServices.shared.start(services: services, debug: debug)
        // The daily look for a new version (release builds).
        MacUpdater.shared.start()
        // ⌘= for 显示 › 放大 (its menu item is ⌘+).
        InterfaceSizeKeys.install()
        #endif
    }

    var body: some Scene {
        WindowGroup {
            RootView(services: services, debug: debug)
        }
        #if os(macOS)
        .defaultSize(width: 1180, height: 760)
        .windowResizability(.contentMinSize)
        .commands {
            SidebarCommands()
            AppCommands(settings: services.settings)
        }
        #endif

        #if os(macOS)
        Settings {
            SettingsView(services: services, tab: debug?.open?.settingsTab)
                // -OTAppearance for this window too (screenshots).
                .preferredColorScheme(debug?.appearance.map { $0 == .dark ? .dark : .light })
        }
        MenuBarScene()
        #endif
    }
}
