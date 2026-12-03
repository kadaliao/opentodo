// A recogniser that "hears" a given text: one character at a time as
// `.partial`, with a speaking level, then silence (level 0) until stopped;
// `stop()` returns the whole text. No microphone, no permissions, no
// model — for tests, screenshots and the `-OTFakeSpeech <文字>` debug
// argument (`VoiceCapture.forLaunch`).
//
//     let capture = VoiceCapture(source: FakeVoiceSource("明天下午三点开会", interval: .milliseconds(1)))
//
// With `finishesByItself`, it ends on its own once the text is out (sends
// `.final` itself, as if the key were let go), so a caller that never calls
// `stop()` still gets the text.

import Foundation

public final class FakeVoiceSource: VoiceSource {
    public let text: String
    public let interval: Duration
    public let finishesByItself: Bool
    /// What the last `start` was asked (tests look).
    public private(set) var lastRequest: VoiceRequest?
    private var typing: Task<Void, Never>?

    public init(_ text: String, interval: Duration = .milliseconds(60), finishesByItself: Bool = false) {
        self.text = text
        self.interval = interval
        self.finishesByItself = finishesByItself
    }

    public func start(_ request: VoiceRequest, send: @escaping (VoiceEvent) -> Void) async throws(VoiceFailure) {
        lastRequest = request
        typing?.cancel()
        let text = self.text, interval = self.interval, finishes = finishesByItself
        typing = Task {
            var heard = ""
            for c in text {
                try? await Task.sleep(for: interval)
                if Task.isCancelled { return }
                heard.append(c)
                send(.level(0.6))
                send(.partial(heard))
            }
            // Then quiet, until stopped (or the silence detector ends it).
            while !Task.isCancelled {
                try? await Task.sleep(for: interval)
                if Task.isCancelled { return }
                send(.level(0))
                if finishes { send(.final(text)); return }
            }
        }
    }

    public func stop() async -> String {
        typing?.cancel()
        typing = nil
        return text
    }

    public func cancel() {
        typing?.cancel()
        typing = nil
    }
}
