// Listening, for the assistant's panel: start, watch the text come in,
// stop and take the text. Wraps a `VoiceSource` (the real recogniser, or
// the fake one in tests and with `-OTFakeSpeech`) and adds the state the
// panel draws and the end-by-itself mode.
//
//     let voice = VoiceCapture.forLaunch(debug)               // one per panel
//     let events = voice.start(contextualStrings: listAndTagNames)
//     for await e in events { … .partial / .level / .downloading / .final / .failed … }
//     // hold to talk: on key up
//     let text = await voice.stop()                           // nil if it failed or was cancelled
//     // tap: start(…, endsBySilence: true) ends 1.5 s after the person stops talking
//     voice.cancel()                                          // drop it (Esc, 上滑取消)
//
// The stream ends after `.final` or `.failed`, or on `cancel()`. The same
// state is also on the object (`phase`, `transcript`, `level`) for views
// that would rather observe it. Starting again while listening cancels the
// one before.

import Foundation
import Observation

@Observable
public final class VoiceCapture {
    nonisolated public enum Phase: Hashable, Sendable {
        case idle
        /// Asking for permissions, preparing the recogniser.
        case preparing
        /// Downloading the recognition model, 0…1.
        case downloading(Double)
        case listening
        /// Stopped; waiting for the last words.
        case finishing
        /// Ended with this text (`transcript`).
        case finished
        case failed(VoiceFailure)
    }

    public private(set) var phase: Phase = .idle
    /// Everything heard so far.
    public private(set) var transcript = ""
    /// The microphone's level, 0…1.
    public private(set) var level = 0.0
    /// The language listened for (the stored choice or the system's).
    public var locale: Locale

    /// The status line for `downloading`: 正在下载语音模型（42%）.
    public static func downloadingText(_ progress: Double) -> String {
        "正在下载语音模型（\(Int((min(max(progress, 0), 1) * 100).rounded()))%）"
    }

    @ObservationIgnored public let source: any VoiceSource
    @ObservationIgnored private let silence: SilenceRule
    @ObservationIgnored private let clock: () -> TimeInterval
    @ObservationIgnored private var continuation: AsyncStream<VoiceEvent>.Continuation?
    @ObservationIgnored private var detector: SilenceDetector?
    @ObservationIgnored private var session = 0
    @ObservationIgnored private var starting: Task<Void, Never>?

    public init(source: any VoiceSource, locale: Locale = VoiceLocale.current(), silence: SilenceRule = .standard,
                clock: @escaping () -> TimeInterval = { ProcessInfo.processInfo.systemUptime }) {
        self.source = source
        self.locale = locale
        self.silence = silence
        self.clock = clock
    }

    /// The real recogniser, or the fake one when the debug launch has
    /// `-OTFakeSpeech <文字>`.
    public static func forLaunch(_ debug: DebugLaunch?) -> VoiceCapture {
        if let text = debug?.fakeSpeech { return VoiceCapture(source: FakeVoiceSource(text)) }
        return VoiceCapture(source: SpeechVoiceSource())
    }

    /// Listening is under way (or about to be).
    public var isActive: Bool {
        switch phase {
        case .preparing, .downloading, .listening, .finishing: true
        case .idle, .finished, .failed: false
        }
    }

    /// Starts listening. With `endsBySilence`, it ends by itself once the
    /// person has said something and then been quiet for 1.5 s (or said
    /// nothing for 8 s): what a tap starts. Without it, it runs until
    /// `stop()` (hold to talk).
    @discardableResult
    public func start(contextualStrings: [String] = [], endsBySilence: Bool = false) -> AsyncStream<VoiceEvent> {
        if isActive { cancel() }
        session += 1
        let id = session
        phase = .preparing
        transcript = ""
        level = 0
        detector = endsBySilence ? SilenceDetector(silence) : nil
        let (stream, continuation) = AsyncStream<VoiceEvent>.makeStream()
        self.continuation = continuation
        let request = VoiceRequest(locale: locale, contextualStrings: contextualStrings)
        // One start at a time on the source: wait for the one before to
        // give up (it was cancelled) before starting this one.
        let previous = starting
        starting = Task { [weak self] in
            await previous?.value
            guard let self, id == self.session else { return }
            do {
                try await self.source.start(request) { [weak self] event in self?.received(event, in: id) }
                // Cancelled, stopped or started again meanwhile: the source
                // got going all the same, so stop it.
                guard id == self.session else { self.source.cancel(); return }
                if self.phase == .preparing || self.isDownloading { self.phase = .listening }
            } catch {
                self.received(.failed(error as? VoiceFailure ?? .recognizer(error.localizedDescription)), in: id)
            }
        }
        return stream
    }

    /// Stops listening and returns the whole text; nil when it had already
    /// failed or been cancelled. Stopped before it got going (still
    /// preparing or downloading), the text is empty.
    @discardableResult
    public func stop() async -> String? {
        switch phase {
        case .listening:
            let id = session
            phase = .finishing
            let text = await source.stop()
            guard id == session, phase == .finishing else { return phase == .finished ? transcript : nil }
            finish(with: text)
            return text
        case .preparing, .downloading:
            finish(with: "")
            session += 1
            starting?.cancel()
            source.cancel()
            return ""
        case .finishing:
            // Already stopping (silence): wait for that.
            let id = session
            while id == session && phase == .finishing { try? await Task.sleep(for: .milliseconds(10)) }
            return phase == .finished ? transcript : nil
        case .finished:
            return transcript
        case .idle, .failed:
            return nil
        }
    }

    /// Stops listening and drops it: no `.final`, the stream just ends.
    public func cancel() {
        guard isActive else { return }
        session += 1
        starting?.cancel()
        source.cancel()
        phase = .idle
        level = 0
        continuation?.finish()
        continuation = nil
    }

    private var isDownloading: Bool {
        if case .downloading = phase { true } else { false }
    }

    private func received(_ event: VoiceEvent, in id: Int) {
        guard id == session, isActive else { return }
        switch event {
        case .partial(let text):
            transcript = text
            if phase == .preparing || isDownloading { phase = .listening }
            continuation?.yield(event)
        case .level(let value):
            level = value
            continuation?.yield(event)
            if phase == .listening, var d = detector {
                let done = d.feed(value, at: clock())
                detector = d
                if done { Task { await self.stop() } }
            }
        case .downloading(let progress):
            phase = .downloading(progress)
            continuation?.yield(event)
        case .final(let text):
            // The source ended by itself.
            finish(with: text)
        case .failed(let failure):
            phase = .failed(failure)
            level = 0
            source.cancel() // lets go of the microphone
            continuation?.yield(event)
            continuation?.finish()
            continuation = nil
        }
    }

    private func finish(with text: String) {
        transcript = text
        phase = .finished
        level = 0
        continuation?.yield(.final(text))
        continuation?.finish()
        continuation = nil
    }
}
