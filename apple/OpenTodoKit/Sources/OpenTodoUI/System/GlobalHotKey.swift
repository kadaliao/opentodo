// System-wide keyboard shortcuts through Carbon's `RegisterEventHotKey`:
// it works in the sandbox and needs no accessibility permission (it only
// hears its own combinations, unlike an event tap).
//
// Each shortcut is registered under its own id (`HotKeyRole`: 快速添加 1,
// AI 助手 2) with the app's signature 'OTqa'. One event handler, installed
// with the first shortcut, hears both key down and key up
// (`kEventHotKeyPressed` / `kEventHotKeyReleased`), reads which shortcut
// it was (`kEventParamDirectObject` → `EventHotKeyID`) and calls that
// one's callbacks; anything else (another signature, an id with nothing
// registered) it passes on with `eventNotHandledErr`.
//
//     let key = GlobalHotKey(.quickAddDefault, role: .quickAdd, onPress: { … })
//     key?.invalidate()          // before letting it go
//
// `init` fails (nil) when the system refuses the combination — another app
// has it, or this app already registered it under the other role.

#if os(macOS)
import Carbon.HIToolbox
import OpenTodoSystem

@MainActor
final class GlobalHotKey {
    let role: HotKeyRole
    private var hotKeyRef: EventHotKeyRef?
    private let onPress: @MainActor () -> Void
    private let onRelease: @MainActor () -> Void

    /// 'OTqa'
    nonisolated static let signature: OSType = 0x4F54_7161

    /// What's registered, by role (= the Carbon id).
    private static var live: [UInt32: GlobalHotKey] = [:]
    private static var handlerRef: EventHandlerRef?

    init?(_ key: HotKey, role: HotKeyRole,
          onPress: @escaping @MainActor () -> Void,
          onRelease: @escaping @MainActor () -> Void = {}) {
        self.role = role
        self.onPress = onPress
        self.onRelease = onRelease
        guard Self.installHandler() else { return nil }
        Self.live[role.rawValue]?.invalidate()
        let id = EventHotKeyID(signature: Self.signature, id: role.rawValue)
        let status = RegisterEventHotKey(key.keyCode, key.carbonModifiers, id, GetApplicationEventTarget(),
                                         OptionBits(0), &hotKeyRef)
        guard status == noErr, hotKeyRef != nil else { return nil }
        Self.live[role.rawValue] = self
    }

    /// Unregisters; call before letting it go.
    func invalidate() {
        if let hotKeyRef { UnregisterEventHotKey(hotKeyRef) }
        hotKeyRef = nil
        if Self.live[role.rawValue] === self { Self.live[role.rawValue] = nil }
    }

    /// The one handler for every shortcut, installed once for the app's
    /// lifetime.
    private static func installHandler() -> Bool {
        if handlerRef != nil { return true }
        var specs = [
            EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed)),
            EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyReleased)),
        ]
        let status = InstallEventHandler(GetApplicationEventTarget(), { _, event, _ in
            guard let event else { return OSStatus(eventNotHandledErr) }
            var id = EventHotKeyID()
            let read = GetEventParameter(event, EventParamName(kEventParamDirectObject), EventParamType(typeEventHotKeyID),
                                         nil, MemoryLayout<EventHotKeyID>.size, nil, &id)
            guard read == noErr, id.signature == GlobalHotKey.signature else { return OSStatus(eventNotHandledErr) }
            let kind = GetEventKind(event)
            // Carbon delivers application events on the main thread.
            return MainActor.assumeIsolated {
                guard let key = GlobalHotKey.live[id.id] else { return OSStatus(eventNotHandledErr) }
                switch Int(kind) {
                case kEventHotKeyPressed: key.onPress()
                case kEventHotKeyReleased: key.onRelease()
                default: return OSStatus(eventNotHandledErr)
                }
                return noErr
            }
        }, specs.count, &specs, nil, &handlerRef)
        return status == noErr
    }
}
#endif
