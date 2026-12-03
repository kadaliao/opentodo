// What listening produces, and the seam that lets the recogniser be swapped
// (docs/apple.md, 系统集成 → 语音). `VoiceCapture` is what the assistant's
// panel talks to; underneath it is a `VoiceSource`: `SpeechVoiceSource`
// (the microphone and the on-device `SpeechAnalyzer`) or `FakeVoiceSource`
// (types out a given text; tests and `-OTFakeSpeech`).
//
// A source reports `.partial`, `.level`, `.downloading` and `.failed`
// through the `send` it is started with; the final text is what its
// `stop()` returns, and `VoiceCapture` turns it into `.final`. A source
// that ends on its own (the fake one, with `finishesByItself`) sends
// `.final` itself, and isn't stopped after that.

import Foundation

/// One thing that happened while listening.
nonisolated public enum VoiceEvent: Hashable, Sendable {
    /// Everything heard so far (finished phrases and the one still being
    /// guessed at), replacing the previous `.partial`.
    case partial(String)
    /// The whole text, once listening ended. The last event but for none.
    case final(String)
    /// How loud the microphone is, 0…1 (for the waveform), many times a
    /// second.
    case level(Double)
    /// The recognition model for the language is being downloaded, 0…1;
    /// listening starts once it's in.
    case downloading(Double)
    /// Listening couldn't start or broke off. The last event.
    case failed(VoiceFailure)
}

/// Why listening failed; `message` is what to show.
nonisolated public enum VoiceFailure: Error, Hashable, Sendable {
    /// The person said no (or a profile forbids it).
    case permissionDenied(VoicePermission)
    /// Neither recogniser handles the language.
    case unsupportedLanguage(String)
    /// The recognition model couldn't be downloaded or installed.
    case modelUnavailable(String)
    /// The microphone couldn't be started.
    case audio(String)
    /// The recogniser stopped with an error.
    case recognizer(String)

    public var message: String {
        switch self {
        case .permissionDenied(.microphone):
            "没有麦克风权限。去系统设置的“隐私与安全性 → 麦克风”里开启 OpenTodo。"
        case .permissionDenied(.speechRecognition):
            "没有语音识别权限。去系统设置的“隐私与安全性 → 语音识别”里开启 OpenTodo。"
        case .unsupportedLanguage(let id):
            "这台设备不支持用 \(id) 识别语音，换一种识别语言试试。"
        case .modelUnavailable(let why):
            "语音模型没能下载：\(why)"
        case .audio(let why):
            "麦克风没能打开：\(why)"
        case .recognizer(let why):
            "语音识别出错了：\(why)"
        }
    }
}

nonisolated public enum VoicePermission: Hashable, Sendable {
    case microphone
    case speechRecognition
}

/// What a recogniser needs to start.
nonisolated public struct VoiceRequest: Hashable, Sendable {
    /// The language to listen for.
    public var locale: Locale
    /// Words to listen out for: list and tag names, which the recogniser
    /// wouldn't otherwise know (`AnalysisContext.contextualStrings`).
    public var contextualStrings: [String]

    public init(locale: Locale, contextualStrings: [String] = []) {
        self.locale = locale
        self.contextualStrings = contextualStrings
    }
}

/// A recogniser `VoiceCapture` drives. One listening at a time: `start`,
/// then `stop` or `cancel`, then maybe `start` again.
public protocol VoiceSource: AnyObject {
    /// Starts listening (asking for permissions, downloading the model
    /// first if needed); returns once it is listening, or throws why it
    /// can't. Meanwhile and afterwards, reports through `send`.
    func start(_ request: VoiceRequest, send: @escaping (VoiceEvent) -> Void) async throws(VoiceFailure)
    /// Stops listening and returns the whole text heard.
    func stop() async -> String
    /// Stops listening and drops what was heard; no more events.
    func cancel()
}
