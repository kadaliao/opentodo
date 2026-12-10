import CoreGraphics
import Foundation
import ImageIO
import ScreenCaptureKit
import UniformTypeIdentifiers
// wincap <pid> <window id> <out.png>: the window and the process's other
// windows (the backdrop of -OTBackdrop) composited as the screen shows
// them, cropped to the window. `screencapture -l` draws a window on its
// own, where a material over what is behind the window has nothing to
// show; this draws what is under it too. Built and cached by shot.sh.
let pid = Int32(CommandLine.arguments[1])!
let wid = CGWindowID(UInt32(CommandLine.arguments[2])!)
let out = CommandLine.arguments[3]
let sem = DispatchSemaphore(value: 0)
Task {
  do {
    let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: false)
    let mine = content.windows.filter { $0.owningApplication?.processID == pid && $0.frame.width > 100 }
    guard let main = mine.first(where: { $0.windowID == wid }), let display = content.displays.first(where: { $0.frame.intersects(main.frame) }) ?? content.displays.first else { print("no window"); exit(1) }
    let filter = SCContentFilter(display: display, including: mine)
    let cfg = SCStreamConfiguration()
    let scale = CGFloat(filter.pointPixelScale)
    cfg.sourceRect = CGRect(x: main.frame.minX - display.frame.minX, y: main.frame.minY - display.frame.minY, width: main.frame.width, height: main.frame.height)
    cfg.width = Int(main.frame.width * scale); cfg.height = Int(main.frame.height * scale)
    cfg.showsCursor = false
    let img = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: cfg)
    let d = CGImageDestinationCreateWithURL(URL(fileURLWithPath: out) as CFURL, UTType.png.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(d, img, nil); CGImageDestinationFinalize(d)

  } catch { print("error", error); exit(1) }
  sem.signal()
}
sem.wait()
