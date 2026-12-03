// The pure parts of listening, tested in OpenTodoUITests (VoiceTests):
//
//   VoiceLevel      microphone samples → a 0…1 level for the waveform
//   SilenceRule /   "the person stopped talking": after some speech, 1.5 s
//   SilenceDetector below the threshold ends a listening started by a tap
//   VoiceLocale     which language to listen for (stored choice, else the
//                   system's; Chinese is zh-CN)
//   VoiceText       joins the recogniser's finished phrases
//
// Nonisolated: the level is computed on the audio thread.

import Foundation

nonisolated public enum VoiceLevel {
    /// Root mean square of the samples (0 for none).
    public static func rms<C: Collection>(_ samples: C) -> Float where C.Element == Float {
        guard !samples.isEmpty else { return 0 }
        var sum: Float = 0
        for s in samples { sum += s * s }
        return (sum / Float(samples.count)).squareRoot()
    }

    /// Quieter than this (dBFS) is 0.
    public static let floor: Float = -50
    /// Louder than this is 1.
    public static let ceiling: Float = -10

    /// A loudness 0…1 from an RMS amplitude: decibels, -50 dB → 0, -10 dB → 1,
    /// straight in between (what a speaking voice moves through).
    public static func level(rms: Float) -> Double {
        guard rms > 0, rms.isFinite else { return 0 }
        let db = 20 * log10(rms)
        return Double(min(max((db - floor) / (ceiling - floor), 0), 1))
    }

    public static func level<C: Collection>(_ samples: C) -> Double where C.Element == Float {
        level(rms: rms(samples))
    }
}

/// When a listening that ends by itself (started with a tap) ends.
nonisolated public struct SilenceRule: Hashable, Sendable {
    /// A level at or above this is speech.
    public var threshold: Double
    /// After speech, this long below the threshold ends it.
    public var silence: TimeInterval
    /// No speech at all for this long ends it too (nil: wait for ever).
    public var noSpeech: TimeInterval?

    public init(threshold: Double = 0.25, silence: TimeInterval = 1.5, noSpeech: TimeInterval? = 8) {
        self.threshold = threshold
        self.silence = silence
        self.noSpeech = noSpeech
    }

    public static let standard = SilenceRule()
}

/// Fed the levels as they come; says when to stop. Time is the caller's,
/// in seconds on a steady clock.
nonisolated public struct SilenceDetector: Hashable, Sendable {
    public let rule: SilenceRule
    public private(set) var heardSpeech = false
    private var startedAt: TimeInterval?
    private var quietSince: TimeInterval?

    public init(_ rule: SilenceRule = .standard) { self.rule = rule }

    /// True once listening should end.
    public mutating func feed(_ level: Double, at time: TimeInterval) -> Bool {
        if startedAt == nil { startedAt = time }
        if level >= rule.threshold {
            heardSpeech = true
            quietSince = nil
            return false
        }
        guard heardSpeech else {
            if let limit = rule.noSpeech, let start = startedAt { return time - start >= limit }
            return false
        }
        if quietSince == nil { quietSince = time }
        return time - quietSince! >= rule.silence
    }
}

nonisolated public enum VoiceLocale {
    /// UserDefaults: the locale identifier to listen for (`zh-CN`, `en-US`);
    /// missing or empty: the system's language.
    public static let defaultsKey = "OTVoiceLocale"

    /// The language to listen for: the stored choice, else the first
    /// preferred language. Chinese is zh-CN (traditional: zh-TW, Hong Kong:
    /// zh-HK).
    public static func resolve(stored: String?, preferred: [String]) -> Locale {
        if let stored = stored?.trimmingCharacters(in: .whitespaces), !stored.isEmpty {
            return Locale(identifier: stored)
        }
        guard let first = preferred.first else { return Locale(identifier: "zh-CN") }
        let language = Locale(identifier: first).language
        if language.languageCode == .chinese {
            if language.region == .hongKong || language.region == .macao { return Locale(identifier: "zh-HK") }
            if language.script == .hanTraditional || language.region == .taiwan { return Locale(identifier: "zh-TW") }
            return Locale(identifier: "zh-CN")
        }
        return Locale(identifier: first)
    }

    /// This Mac's or iPhone's choice.
    public static func current(_ defaults: UserDefaults = .standard) -> Locale {
        resolve(stored: defaults.string(forKey: defaultsKey), preferred: Locale.preferredLanguages)
    }
}

nonisolated public enum VoiceText {
    /// `a` then `b`: a space between two words of a spaced script
    /// (letters or digits on both sides), nothing between Chinese.
    public static func join(_ a: String, _ b: String) -> String {
        let b = a.isEmpty ? b.trimmingCharacters(in: .whitespaces) : b
        guard let last = a.last, let first = b.first else { return a + b }
        if last.isWhitespace || first.isWhitespace { return a + b }
        func spaced(_ c: Character) -> Bool { c.isASCII && (c.isLetter || c.isNumber) }
        return spaced(last) && spaced(first) ? a + " " + b : a + b
    }
}
