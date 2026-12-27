// The focus timer's sounds: which there are, what they're called and which
// file each is in the app (apple/App/Sounds). The sounds themselves are
// made in code, by the same code that makes them for the MyGo version
// (mygo/internal/sounds; apple/scripts/sounds.sh writes the files), so
// the IDs, names and order here are that package's.

import Foundation

public struct FocusSound: Sendable, Hashable, Identifiable {
    /// What the settings keep.
    public let id: String
    /// What the settings show.
    public let name: String
    /// Its SF Symbol, where it is picked and while it plays.
    public var symbol = "bell"
}

public enum FocusSounds {
    /// The chime that is silence: that end makes no sound.
    public static let none = "none"

    /// The end chimes, in the order the settings list them.
    public static let chimes: [FocusSound] = [
        .init(id: "bowl", name: "颂钵"),
        .init(id: "marimba", name: "木琴"),
        .init(id: "harp", name: "竖琴"),
        .init(id: "musicbox", name: "八音盒"),
        .init(id: "chime", name: "风铃"),
        .init(id: "droplet", name: "水滴"),
    ]

    /// The background sounds, in the order the settings list them: the
    /// first four are music, slow and without a tune to follow.
    public static let ambients: [FocusSound] = [
        .init(id: "chords", name: "和弦", symbol: "music.note"),
        .init(id: "piano", name: "琴声", symbol: "pianokeys"),
        .init(id: "rainynight", name: "雨夜", symbol: "cloud.moon.rain"),
        .init(id: "space", name: "深空", symbol: "moon.stars"),
        .init(id: "rain", name: "雨声", symbol: "cloud.rain"),
        .init(id: "stream", name: "溪流", symbol: "drop"),
        .init(id: "waves", name: "海浪", symbol: "water.waves"),
        .init(id: "fire", name: "篝火", symbol: "flame"),
        .init(id: "brown", name: "棕噪音", symbol: "waveform"),
        .init(id: "clock", name: "时钟", symbol: "clock"),
    ]

    /// The bowl settles into the break; the marimba's rising notes call
    /// back to work.
    public static let defaultFocusEnd = "bowl"
    public static let defaultBreakEnd = "marimba"
    public static let defaultAmbientVolume = 60

    /// The chime `id` names, or `fallback`'s if this version has no such
    /// chime; nil for `none`.
    public static func chime(_ id: String, fallback: String) -> FocusSound? {
        if id == none { return nil }
        return chimes.first { $0.id == id } ?? chimes.first { $0.id == fallback }
    }

    /// The chime that sounds when `ended` ends, per the settings; nil when
    /// it makes no sound (结束提示音 off, or 无).
    public static func chime(after ended: FocusStep, _ s: FocusSettings) -> FocusSound? {
        guard s.endSound else { return nil }
        return ended == .focus ? chime(s.focusEndSound, fallback: defaultFocusEnd)
                               : chime(s.breakEndSound, fallback: defaultBreakEnd)
    }

    public static func ambient(_ id: String) -> FocusSound? { ambients.first { $0.id == id } }

    /// The background sound the timer calls for, and its volume (0 to 1):
    /// the chosen one while a pomodoro's focus or the stopwatch runs.
    public static func ambient(for t: FocusTimer, _ s: FocusSettings) -> (sound: FocusSound, volume: Double)? {
        guard t.phase == .focusing, let a = ambient(s.ambientSound) else { return nil }
        return (a, Double(max(1, min(100, s.ambientVolume))) / 100)
    }

    /// The chime's file in the app's bundle (a notification plays it too).
    public static func fileName(chime: FocusSound) -> String { "focus-chime-\(chime.id).caf" }
    /// How many frames more of the loop a background sound's file has before
    /// its start and after its end (apple/scripts/sounds.sh says why).
    public static let loopMargin = 8192
    /// The background sound's file in the app's bundle.
    public static func fileName(ambient: FocusSound) -> String { "focus-ambient-\(ambient.id).m4a" }
}
