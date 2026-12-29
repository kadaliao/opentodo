// `-OTSnapshot <file.png>` (debug builds, macOS): once the window has
// settled, the app captures it — title bar, toolbar, its sheets and popovers
// included — into a PNG and quits. `-OTSnapshotWindow settings` captures the
// Settings window instead of the main one. Unlike `screencapture` it needs no
// screen recording permission: an app may always capture its own windows. On
// iOS `xcrun simctl io … screenshot` is used instead and this does nothing.

import OpenTodoDomain
import SwiftUI
#if os(macOS)
import AppKit
#endif

struct SnapshotOnAppear: ViewModifier {
    let url: URL?
    @Environment(AppModel.self) private var model

    func body(content: Content) -> some View {
        #if os(macOS)
        content.task {
            guard let url else { return }
            // Seeding the demo can take a while on a busy machine; routes
            // wait for the data, so the picture does too (20 s at most).
            for _ in 0..<200 where !model.loaded { try? await Task.sleep(for: .milliseconds(100)) }
            try? await Task.sleep(for: .seconds(1.5))
            await Snapshot.write(to: url)
            exit(0) // `terminate` does nothing while a sheet is open
        }
        #else
        content
        #endif
    }
}

#if os(macOS)
@MainActor
enum Snapshot {
    /// Captures until two pictures in a row are the same (15 at most), so
    /// that loading and animations have finished, as shot.sh does.
    static func write(to url: URL) async {
        guard let window = target() else { return complain("no window") }
        var last: Data?
        for _ in 0..<15 {
            guard let png = png(of: window) else { return complain("no picture") }
            if png == last { break }
            last = png
            try? await Task.sleep(for: .seconds(1))
        }
        do {
            try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try last?.write(to: url)
        } catch {
            complain("\(error)")
        }
    }

    private static func complain(_ message: String) {
        FileHandle.standardError.write(Data("OTSnapshot: \(message)\n".utf8))
    }

    /// The main window is the largest titled one, the Settings window the
    /// smallest (as in scripts/windowid.swift).
    private static func target() -> NSWindow? {
        let bySize = NSApplication.shared.windows
            .filter { $0.isVisible && $0.styleMask.contains(.titled) && $0.sheetParent == nil && $0.frame.height > 100 }
            .sorted { $0.frame.width * $0.frame.height < $1.frame.width * $1.frame.height }
        return UserDefaults.standard.string(forKey: "OTSnapshotWindow") == "settings" ? bySize.first : bySize.last
    }

    private static func png(of window: NSWindow) -> Data? {
        if let image = capture(window) {
            return NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:])
        }
        complain("the window can't be captured; drew it instead (lists and materials come out empty)")
        return redraw(window.attachedSheet ?? window)
    }

    /// The window with its sheets and popovers over it, put together by the
    /// window server, so that their glass shows what is under it.
    ///
    /// Looked up at run time: the SDK marks `CGWindowListCreateImageFromArray`
    /// unavailable, and its replacement, ScreenCaptureKit, wants the
    /// permission even for the app's own windows.
    private static func capture(_ base: NSWindow) -> CGImage? {
        typealias Create = @convention(c) (CGRect, CFArray, CGWindowImageOption) -> Unmanaged<CGImage>?
        let anyImage = UnsafeMutableRawPointer(bitPattern: -2) // RTLD_DEFAULT
        guard let symbol = dlsym(anyImage, "CGWindowListCreateImageFromArray") else { return nil }
        // Front to back; an array of the numbers themselves, not of objects.
        var numbers = ([base] + attached(to: base)).reversed().map { UnsafeRawPointer(bitPattern: $0.windowNumber) }
        guard let windows = CFArrayCreate(nil, &numbers, numbers.count, nil) else { return nil }
        let create = unsafeBitCast(symbol, to: Create.self)
        return create(.null, windows, .boundsIgnoreFraming)?.takeRetainedValue()
    }

    private static func attached(to window: NSWindow) -> [NSWindow] {
        var found: [NSWindow] = []
        for child in (window.childWindows ?? []) + window.sheets where child.isVisible && !found.contains(child) {
            found += [child] + attached(to: child)
        }
        return found
    }

    /// AppKit's own drawing of the window, when it can't be captured: Liquid
    /// Glass and other materials, lists and forms come out empty.
    private static func redraw(_ window: NSWindow) -> Data? {
        guard let frameView = window.contentView?.superview else { return nil }
        let bounds = frameView.bounds
        guard let drawn = frameView.bitmapImageRepForCachingDisplay(in: bounds),
              let rep = frameView.bitmapImageRepForCachingDisplay(in: bounds),
              let context = NSGraphicsContext(bitmapImageRep: rep)
        else { return nil }
        frameView.cacheDisplay(in: bounds, to: drawn)
        // Glass and other materials draw nothing here: put the window's
        // background under the drawing so they come out as a plain surface.
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        frameView.effectiveAppearance.performAsCurrentDrawingAppearance {
            NSColor.windowBackgroundColor.setFill()
            bounds.fill()
        }
        drawn.draw(in: bounds, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: false, hints: nil)
        NSGraphicsContext.restoreGraphicsState()
        return rep.representation(using: .png, properties: [:])
    }
}
#endif

#if os(macOS)
/// `-OTWindowSize`: sets its window's content size once it has one, over
/// the size the window was restored to.
struct DebugWindowSizer: NSViewRepresentable {
    let size: DebugWindowSize

    func makeNSView(context: Context) -> NSView { Probe(size: size) }
    func updateNSView(_ nsView: NSView, context: Context) {}

    private final class Probe: NSView {
        let size: DebugWindowSize
        private var done = false

        init(size: DebugWindowSize) {
            self.size = size
            super.init(frame: .zero)
        }

        required init?(coder: NSCoder) { fatalError() }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            guard let window, !done else { return }
            done = true
            DispatchQueue.main.async { [size] in
                let top = window.frame.maxY
                window.setContentSize(NSSize(width: size.width, height: size.height))
                window.setFrameTopLeftPoint(NSPoint(x: window.frame.minX, y: top))
                // Scripts start the app in the background while someone may
                // be using the machine: keep the window behind theirs
                // (`screencapture -l` captures it there all the same).
                window.orderBack(nil)
            }
        }
    }
}
#endif

#if os(macOS)
/// `-OTHiddenWindows yes`: every window goes one level below the desktop
/// picture as it's ordered in, so nobody sees it come and go, while it is
/// still on a screen, drawn and capturable (`screencapture -l`,
/// ScreenCaptureKit), like a window covered by others. (Off the screens
/// altogether neither of them could capture it.) Debug builds started by
/// scripts only.
@MainActor
enum DebugHiddenWindows {
    static let level = NSWindow.Level(rawValue: Int(CGWindowLevelForKey(.desktopWindow)) - 1)
    private static var installed = false

    static func install() {
        guard !installed else { return }
        installed = true
        swap(#selector(NSWindow.order(_:relativeTo:)), #selector(NSWindow.ot_order(_:relativeTo:)))
        drawTitledWindowsActive()
    }

    /// Behind the desktop no window is key, and switches and default buttons
    /// draw grey as in an inactive window. AppKit asks the window these
    /// (private, so each only if it's there); the app's titled windows
    /// answer yes, so they're drawn as the person sees them in front.
    private static func drawTitledWindowsActive() {
        for name in ["_hasActiveControls", "_hasActiveAppearance", "_hasActiveAppearanceIgnoringKeyFocus",
                     "_hasKeyAppearance", "hasKeyAppearance"] {
            let sel = NSSelectorFromString(name)
            guard let m = class_getInstanceMethod(NSWindow.self, sel) else { continue }
            typealias Get = @convention(c) (NSWindow, Selector) -> Bool
            let original = unsafeBitCast(method_getImplementation(m), to: Get.self)
            let block: @convention(block) (NSWindow) -> Bool = { w in
                w.styleMask.contains(.titled) ? true : original(w, sel)
            }
            method_setImplementation(m, imp_implementationWithBlock(block))
        }
    }

    private static func swap(_ original: Selector, _ replacement: Selector) {
        guard let a = class_getInstanceMethod(NSWindow.self, original),
              let b = class_getInstanceMethod(NSWindow.self, replacement) else { return }
        method_exchangeImplementations(a, b)
    }
}

extension NSWindow {
    /// Swapped with `order(_:relativeTo:)`: this name then runs the original.
    @objc fileprivate func ot_order(_ place: NSWindow.OrderingMode, relativeTo other: Int) {
        if place != .out && level != DebugHiddenWindows.level { level = DebugHiddenWindows.level }
        ot_order(place, relativeTo: other)
    }
}
#endif
