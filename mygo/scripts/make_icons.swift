// Draws the MyGo client's icons from the same mark as the Apple apps'
// (apple/scripts/make_icon.swift: three rows of a list, the first ticked,
// white on a teal gradient). Run on a Mac from anywhere:
//
//     swift mygo/scripts/make_icons.swift
//
// It writes, relative to mygo/:
//
//   resources/icon.png                       1024, the rounded tile with its
//                                            shadow (MyGo makes the Windows
//                                            .ico, 16 to 256, and the Linux
//                                            256 and 512 icons from it)
//   internal/app/tray.png                    32, the tile filling the square
//                                            (Windows' and Linux's trays,
//                                            in colour on light and dark)
//   packaging/android/icon-foreground.png    432, the white mark alone in the
//                                            middle of an adaptive icon's
//                                            108 dp, inside its 66 dp safe
//                                            zone; the background is the
//                                            colour in mygo.json
//   resources/linux/share/icons/hicolor/<n>x<n>/apps/opentodo.png
//                                            the hicolor set, 16 to 512, in
//                                            every Linux archive; the AUR
//                                            package installs it. The small
//                                            sizes are drawn, not shrunk
//
// The drawing below is copied from make_icon.swift: change both together.

import AppKit
import CoreGraphics
import Foundation
import ImageIO
import SwiftUI
import UniformTypeIdentifiers

let scriptDir = URL(fileURLWithPath: CommandLine.arguments[0]).deletingLastPathComponent()
let root = scriptDir.appending(path: "..").standardizedFileURL

func rgb(_ hex: Int, _ alpha: CGFloat = 1) -> CGColor {
    CGColor(srgbRed: CGFloat((hex >> 16) & 0xFF) / 255, green: CGFloat((hex >> 8) & 0xFF) / 255,
            blue: CGFloat(hex & 0xFF) / 255, alpha: alpha)
}

struct Palette {
    var top: CGColor
    var bottom: CGColor
    var mark: CGColor
    var markShadow: CGColor?
}

let light = Palette(top: rgb(0x2BC4A6), bottom: rgb(0x0F8E79), mark: rgb(0xFFFFFF), markShadow: rgb(0x064A3F, 0.28))

/// A point of the 1024 design square `box` (y down).
func point(_ box: CGRect, _ x: CGFloat, _ y: CGFloat) -> CGPoint {
    CGPoint(x: box.minX + x * box.width / 1024, y: box.minY + y * box.width / 1024)
}

func drawBackground(_ ctx: CGContext, _ rect: CGRect, _ pal: Palette) {
    let gradient = CGGradient(colorsSpace: CGColorSpace(name: CGColorSpace.sRGB), colors: [pal.top, pal.bottom] as CFArray,
                              locations: [0, 1])!
    ctx.drawLinearGradient(gradient, start: CGPoint(x: rect.midX, y: rect.minY), end: CGPoint(x: rect.midX, y: rect.maxY),
                           options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
}

/// Three rows of a list, each a round checkbox and a line; the first is
/// ticked. Rows are drawn in the 1024 design square `box`.
func drawMark(_ ctx: CGContext, _ box: CGRect, _ pal: Palette) {
    let k = box.width / 1024
    let rows: [(y: CGFloat, end: CGFloat, alpha: CGFloat)] = [(300, 806, 1), (512, 738, 0.82), (724, 664, 0.82)]
    let cx: CGFloat = 300, r: CGFloat = 84, ring: CGFloat = 30, bar: CGFloat = 76, barStart: CGFloat = 438

    ctx.saveGState()
    if let shadow = pal.markShadow {
        ctx.setShadow(offset: CGSize(width: 0, height: 10 * k), blur: 26 * k, color: shadow)
    }
    ctx.beginTransparencyLayer(auxiliaryInfo: nil)
    for (i, row) in rows.enumerated() {
        let color = pal.mark.copy(alpha: pal.mark.alpha * row.alpha)!
        ctx.setFillColor(color)
        let c = point(box, cx, row.y)
        let disc = CGRect(x: c.x - r * k, y: c.y - r * k, width: 2 * r * k, height: 2 * r * k)
        if i == 0 {
            ctx.fillEllipse(in: disc)
            // The tick, cut out of the disc.
            let tick = CGMutablePath()
            tick.move(to: point(box, cx - 40, row.y + 2))
            tick.addLine(to: point(box, cx - 12, row.y + 30))
            tick.addLine(to: point(box, cx + 42, row.y - 30))
            ctx.saveGState()
            ctx.setBlendMode(.clear)
            ctx.addPath(tick.copy(strokingWithWidth: 26 * k, lineCap: .round, lineJoin: .round, miterLimit: 10))
            ctx.fillPath()
            ctx.restoreGState()
        } else {
            ctx.addEllipse(in: disc.insetBy(dx: ring * k / 2, dy: ring * k / 2))
            ctx.setStrokeColor(color)
            ctx.setLineWidth(ring * k)
            ctx.strokePath()
        }
        let line = CGRect(x: point(box, barStart, 0).x, y: c.y - bar * k / 2, width: (row.end - barStart) * k, height: bar * k)
        ctx.addPath(CGPath(roundedRect: line, cornerWidth: bar * k / 2, cornerHeight: bar * k / 2, transform: nil))
        ctx.fillPath()
    }
    ctx.endTransparencyLayer()
    ctx.restoreGState()
}

/// A context with y pointing down, like the path's coordinates.
func makeContext(_ px: Int) -> CGContext {
    let ctx = CGContext(data: nil, width: px, height: px, bitsPerComponent: 8, bytesPerRow: 0,
                        space: CGColorSpace(name: CGColorSpace.sRGB)!,
                        bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
    ctx.translateBy(x: 0, y: CGFloat(px))
    ctx.scaleBy(x: 1, y: -1)
    ctx.interpolationQuality = .high
    ctx.setShouldAntialias(true)
    return ctx
}

/// The rounded tile inside the 1024 grid (an 824 square, 100 margin) with
/// its drop shadow, as the Mac's icon.
func tileIcon(_ px: Int) -> CGImage {
    let ctx = makeContext(px)
    let k = CGFloat(px) / 1024
    ctx.scaleBy(x: k, y: k)
    let tile = CGRect(x: 100, y: 100, width: 824, height: 824)
    let shape = RoundedRectangle(cornerRadius: 185.4, style: .continuous).path(in: tile).cgPath
    ctx.saveGState()
    ctx.setShadow(offset: CGSize(width: 0, height: 10), blur: 28, color: rgb(0x000000, 0.3))
    ctx.addPath(shape)
    ctx.setFillColor(light.bottom)
    ctx.fillPath()
    ctx.restoreGState()
    ctx.saveGState()
    ctx.addPath(shape)
    ctx.clip()
    drawBackground(ctx, tile, light)
    drawMark(ctx, tile.insetBy(dx: -4, dy: -4).offsetBy(dx: 5, dy: 0), light)
    ctx.restoreGState()
    return ctx.makeImage()!
}

/// The tile filling the square but for a pixel, without the shadow: what
/// small sizes (a tray, a 16 px menu icon) can show.
func tightIcon(_ px: Int) -> CGImage {
    let ctx = makeContext(px)
    let n = CGFloat(px)
    let tile = CGRect(x: 0.5, y: 0.5, width: n - 1, height: n - 1)
    let shape = RoundedRectangle(cornerRadius: tile.width * 0.225, style: .continuous).path(in: tile).cgPath
    ctx.saveGState()
    ctx.addPath(shape)
    ctx.clip()
    drawBackground(ctx, tile, light)
    // The mark a little larger than on the big tile, so its rows stay apart.
    var pal = light
    pal.markShadow = nil
    drawMark(ctx, tile.insetBy(dx: -n * 0.06, dy: -n * 0.06).offsetBy(dx: n * 0.006, dy: 0), pal)
    ctx.restoreGState()
    return ctx.makeImage()!
}

/// An adaptive icon's foreground: 108 dp at 4× (432 px), the white mark in
/// the middle at the size it has on the iOS icon once the launcher shows
/// the middle 72 dp, well inside the 66 dp circle that every mask keeps.
func androidForeground() -> CGImage {
    let px = 432
    let ctx = makeContext(px)
    let visible = CGFloat(px) * 72 / 108
    // As make_icon.swift's iosIcon: the mark's square is the tile inset by
    // 4 of 1024, moved right by 6.
    let box = visible * 1016 / 1024
    let origin = (CGFloat(px) - box) / 2
    drawMark(ctx, CGRect(x: origin + visible * 6 / 1024, y: origin, width: box, height: box), light)
    return ctx.makeImage()!
}

func write(_ image: CGImage, to path: String) {
    let url = root.appending(path: path)
    try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    let dest = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil)!
    CGImageDestinationAddImage(dest, image, nil)
    guard CGImageDestinationFinalize(dest) else { fatalError("could not write \(url.path)") }
    print(path)
}

write(tileIcon(1024), to: "resources/icon.png")
write(tightIcon(32), to: "internal/app/tray.png")
write(androidForeground(), to: "packaging/android/icon-foreground.png")
for n in [16, 24, 32, 48, 64, 128, 256, 512] {
    write(n <= 32 ? tightIcon(n) : tileIcon(n), to: "resources/linux/share/icons/hicolor/\(n)x\(n)/apps/opentodo.png")
}
