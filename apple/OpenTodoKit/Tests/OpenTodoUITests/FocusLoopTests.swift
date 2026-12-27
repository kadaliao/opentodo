import AVFoundation
import Foundation
import OpenTodoDomain
import Testing
@testable import OpenTodoUI

/// The app's own sound files (apple/App/Sounds), read as the app reads them.
@Suite struct FocusLoopTests {
    private static let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        .appending(path: "../../../App/Sounds").standardized

    /// Each loop is as long as it was made, and where its end runs into its
    /// start there is no kink a click would be: the bend of the wave there
    /// is one the sound has all along.
    @Test(arguments: FocusSounds.ambients) func goesRoundWithoutAClick(_ sound: FocusSound) throws {
        let loop = try #require(FocusLoop(Self.dir.appending(path: FocusSounds.fileName(ambient: sound))))
        let n = Int(loop.buffer.frameLength)
        let seconds = Double(n) / loop.buffer.format.sampleRate
        #expect(seconds == seconds.rounded() && seconds >= 4, "\(sound.id) lasts \(seconds)s")
        #expect(loop.buffer.format.channelCount == 2)
        let channels = try #require(loop.buffer.floatChannelData)
        for c in 0..<2 {
            let x = channels[c]
            func bend(_ i: Int) -> Float { abs(x[(i + 1) % n] - 2 * x[i % n] + x[(i + n - 1) % n]) }
            let usual = stride(from: 1, to: n - 1, by: 7).map(bend).sorted()
            let join = (n - 4..<n + 4).map(bend).max() ?? 0
            #expect(join <= usual[usual.count * 999 / 1000] * 1.5, "\(sound.id), channel \(c)")
        }
    }

    @Test func aFileTooShortForItsMarginsIsNoLoop() {
        #expect(FocusLoop(Self.dir.appending(path: "focus-chime-bowl.caf"), margin: 1_000_000) == nil)
        #expect(FocusLoop(Self.dir.appending(path: "nope.m4a")) == nil)
    }
}
