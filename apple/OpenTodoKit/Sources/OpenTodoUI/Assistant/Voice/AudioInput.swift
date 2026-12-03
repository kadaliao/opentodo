// The microphone, for `SpeechVoiceSource`: `AVAudioEngine`'s input with a
// tap that converts each buffer to the recogniser's format and measures its
// level.
//
// Not on the main actor, on purpose: OpenTodoUI defaults to `@MainActor`,
// and the tap's block runs on an audio thread — a block inferred to be
// main-actor isolated traps there at once. So this type, its methods and
// the blocks made in them are `nonisolated`; what they hand out goes
// through `@Sendable` callbacks, and the caller hops back to the main
// actor itself. The permission checks are here for the same reason (their
// completion handlers run on other queues).
//
// iOS: the audio session is switched to recording while listening and put
// back as it was afterwards.

import AVFoundation
import Speech

nonisolated final class AudioInput: @unchecked Sendable {
    private let engine = AVAudioEngine()
    // Touched on the audio thread only after `start` set them up.
    private var converter: AVAudioConverter?
    private var target: AVAudioFormat?
    private var running = false
    #if os(iOS)
    private var savedSession: (category: AVAudioSession.Category, mode: AVAudioSession.Mode,
                               options: AVAudioSession.CategoryOptions)?
    #endif

    /// Starts the microphone. Each buffer, converted to `format` (as it
    /// comes when nil), goes to `onInput`; its level (0…1) to `onLevel`.
    /// Both are called on the audio thread.
    func start(format: AVAudioFormat?,
               onInput: @escaping @Sendable (AnalyzerInput) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void) throws(VoiceFailure) {
        #if os(iOS)
        let session = AVAudioSession.sharedInstance()
        savedSession = (session.category, session.mode, session.categoryOptions)
        do {
            try session.setCategory(.record, mode: .default, options: [.duckOthers])
            try session.setActive(true)
        } catch {
            restoreSession()
            throw .audio(error.localizedDescription)
        }
        #endif
        let input = engine.inputNode
        let natural = input.outputFormat(forBus: 0)
        guard natural.sampleRate > 0, natural.channelCount > 0 else {
            restoreSession()
            throw .audio("没有可用的麦克风")
        }
        if let format, format != natural {
            target = format
            converter = AVAudioConverter(from: natural, to: format)
        } else {
            target = nil
            converter = nil
        }
        input.installTap(onBus: 0, bufferSize: 2048, format: natural) { [weak self] buffer, _ in
            guard let self else { return }
            onLevel(Self.level(of: buffer))
            if let converted = self.convert(buffer) { onInput(AnalyzerInput(buffer: converted)) }
        }
        engine.prepare()
        do {
            try engine.start()
        } catch {
            input.removeTap(onBus: 0)
            restoreSession()
            throw .audio(error.localizedDescription)
        }
        running = true
    }

    func stop() {
        guard running else { return }
        running = false
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        restoreSession()
    }

    private func restoreSession() {
        #if os(iOS)
        guard let saved = savedSession else { return }
        savedSession = nil
        let session = AVAudioSession.sharedInstance()
        try? session.setActive(false, options: .notifyOthersOnDeactivation)
        try? session.setCategory(saved.category, mode: saved.mode, options: saved.options)
        #endif
    }

    /// The first channel's level.
    private static func level(of buffer: AVAudioPCMBuffer) -> Double {
        guard let channel = buffer.floatChannelData?[0] else { return 0 }
        return VoiceLevel.level(UnsafeBufferPointer(start: channel, count: Int(buffer.frameLength)))
    }

    private func convert(_ buffer: AVAudioPCMBuffer) -> AVAudioPCMBuffer? {
        guard let converter, let target else { return buffer }
        let ratio = target.sampleRate / buffer.format.sampleRate
        let capacity = AVAudioFrameCount((Double(buffer.frameLength) * ratio).rounded(.up)) + 16
        guard let out = AVAudioPCMBuffer(pcmFormat: target, frameCapacity: capacity) else { return nil }
        let given = Given()
        var error: NSError?
        let status = converter.convert(to: out, error: &error) { _, status in
            if given.done {
                status.pointee = .noDataNow
                return nil
            }
            given.done = true
            status.pointee = .haveData
            return buffer
        }
        guard status != .error, error == nil, out.frameLength > 0 else { return nil }
        return out
    }

    /// Whether the converter has had this buffer yet.
    private final class Given: @unchecked Sendable { var done = false }
}

/// Microphone and speech recognition permissions: what's granted, asking
/// when it hasn't been decided.
nonisolated enum VoicePermissions {
    static func ensure() async throws(VoiceFailure) {
        guard await microphone() else { throw .permissionDenied(.microphone) }
        guard await speechRecognition() else { throw .permissionDenied(.speechRecognition) }
    }

    static func microphone() async -> Bool {
        #if os(macOS)
        switch AVCaptureDevice.authorizationStatus(for: .audio) {
        case .authorized: return true
        case .notDetermined: return await AVCaptureDevice.requestAccess(for: .audio)
        default: return false
        }
        #else
        switch AVAudioApplication.shared.recordPermission {
        case .granted: return true
        case .undetermined: return await AVAudioApplication.requestRecordPermission()
        default: return false
        }
        #endif
    }

    static func speechRecognition() async -> Bool {
        switch SFSpeechRecognizer.authorizationStatus() {
        case .authorized: return true
        case .notDetermined:
            return await withCheckedContinuation { (done: CheckedContinuation<Bool, Never>) in
                SFSpeechRecognizer.requestAuthorization { @Sendable status in done.resume(returning: status == .authorized) }
            }
        default: return false
        }
    }
}
