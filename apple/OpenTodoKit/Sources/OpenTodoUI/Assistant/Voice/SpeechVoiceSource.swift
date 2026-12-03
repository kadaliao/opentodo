// The real recogniser: the microphone (`AudioInput`) into the on-device
// `SpeechAnalyzer` (iOS 26 / macOS 26). Audio never leaves the device and
// no network is needed once the language's model is installed.
//
// Starting:
// 1. permissions — the microphone and speech recognition, asked for the
//    first time; refused → `.permissionDenied` (with where to turn them on);
// 2. the recogniser — `SpeechTranscriber` when it is available on this
//    device and has the language (zh-CN for Chinese), else
//    `DictationTranscriber`; neither → `.unsupportedLanguage`;
// 3. the model — not installed yet: `AssetInventory` downloads it,
//    reported as `.downloading(0…1)`;
// 4. the analyzer, with the list and tag names as contextual strings, fed
//    the microphone's buffers converted to its preferred format.
//
// Results come in phrase by phrase: a phrase is guessed at (volatile) and
// then finished; `.partial` carries the finished phrases plus the current
// guess. `stop()` ends the input, lets the analyzer finish the last phrase
// and returns everything.

import AVFoundation
import Foundation
import Speech

public final class SpeechVoiceSource: VoiceSource {
    private enum Recognizer {
        case speech(SpeechTranscriber)
        case dictation(DictationTranscriber)

        var module: any SpeechModule {
            switch self {
            case .speech(let m): m
            case .dictation(let m): m
            }
        }
    }

    private var send: ((VoiceEvent) -> Void)?
    private var audio: AudioInput?
    private var analyzer: SpeechAnalyzer?
    private var inputs: AsyncStream<AnalyzerInput>.Continuation?
    private var results: Task<Void, Never>?
    private var resultsDone = true
    private var finished = ""
    private var volatile = ""
    /// Bumped by `cancel` / `stop`; a `start` from before gives up.
    private var generation = 0
    private var stopping = false

    public init() {}

    public func start(_ request: VoiceRequest, send: @escaping (VoiceEvent) -> Void) async throws(VoiceFailure) {
        tearDown()
        generation += 1
        let mine = generation
        self.send = send
        finished = ""
        volatile = ""
        stopping = false

        try await VoicePermissions.ensure()
        guard mine == generation else { return }
        let recognizer = try await Self.recognizer(for: request.locale)
        guard mine == generation else { return }
        try await install(recognizer.module, generation: mine)
        guard mine == generation else { return }

        let modules = [recognizer.module]
        let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: modules)
        let analyzer = SpeechAnalyzer(modules: modules)
        if !request.contextualStrings.isEmpty {
            let context = AnalysisContext()
            context.contextualStrings[.general] = request.contextualStrings
            try? await analyzer.setContext(context)
        }
        let (stream, inputs) = AsyncStream<AnalyzerInput>.makeStream()
        do {
            try await analyzer.prepareToAnalyze(in: format)
            try await analyzer.start(inputSequence: stream)
        } catch {
            inputs.finish()
            await analyzer.cancelAndFinishNow()
            throw .recognizer(error.localizedDescription)
        }
        guard mine == generation else {
            inputs.finish()
            await analyzer.cancelAndFinishNow()
            return
        }
        self.analyzer = analyzer
        self.inputs = inputs
        results = consume(recognizer, generation: mine)

        let audio = AudioInput()
        do {
            try audio.start(format: format,
                            onInput: { inputs.yield($0) },
                            onLevel: { [weak self] level in
                                Task { @MainActor in self?.report(.level(level), generation: mine) }
                            })
        } catch {
            tearDown()
            throw error
        }
        self.audio = audio
    }

    public func stop() async -> String {
        generation += 1
        stopping = true
        audio?.stop()
        audio = nil
        inputs?.finish()
        inputs = nil
        if let analyzer { try? await analyzer.finalizeAndFinishThroughEndOfInput() }
        // The results run out once the analyzer is through; don't hang on
        // them for ever.
        for _ in 0..<300 where !resultsDone { try? await Task.sleep(for: .milliseconds(10)) }
        let text = VoiceText.join(finished, volatile)
        tearDown()
        return text
    }

    public func cancel() {
        generation += 1
        tearDown()
    }

    // MARK: -

    private func tearDown() {
        audio?.stop()
        audio = nil
        inputs?.finish()
        inputs = nil
        results?.cancel()
        results = nil
        resultsDone = true
        if let analyzer { Task { await analyzer.cancelAndFinishNow() } }
        analyzer = nil
        send = nil
    }

    private func report(_ event: VoiceEvent, generation: Int) {
        guard generation == self.generation else { return }
        send?(event)
    }

    private static func recognizer(for locale: Locale) async throws(VoiceFailure) -> Recognizer {
        if SpeechTranscriber.isAvailable, let l = await SpeechTranscriber.supportedLocale(equivalentTo: locale) {
            return .speech(SpeechTranscriber(locale: l, preset: .progressiveTranscription))
        }
        if let l = await DictationTranscriber.supportedLocale(equivalentTo: locale) {
            return .dictation(DictationTranscriber(locale: l, preset: .progressiveShortDictation))
        }
        throw .unsupportedLanguage(locale.identifier)
    }

    /// Downloads the model when it isn't installed, reporting progress.
    private func install(_ module: any SpeechModule, generation: Int) async throws(VoiceFailure) {
        let modules = [module]
        switch await AssetInventory.status(forModules: modules) {
        case .installed: return
        case .unsupported: throw .unsupportedLanguage((module as? any LocaleDependentSpeechModule)?.selectedLocales.first?.identifier ?? "")
        default: break
        }
        do {
            guard let request = try await AssetInventory.assetInstallationRequest(supporting: modules) else { return }
            report(.downloading(0), generation: generation)
            let progress = Task { [weak self] in
                while !Task.isCancelled {
                    self?.report(.downloading(request.progress.fractionCompleted), generation: generation)
                    try? await Task.sleep(for: .milliseconds(250))
                }
            }
            defer { progress.cancel() }
            try await request.downloadAndInstall()
            report(.downloading(1), generation: generation)
        } catch {
            throw .modelUnavailable(error.localizedDescription)
        }
    }

    /// Reads the results as they come.
    private func consume(_ recognizer: Recognizer, generation: Int) -> Task<Void, Never> {
        resultsDone = false
        return Task { [weak self] in
            do {
                switch recognizer {
                case .speech(let m):
                    for try await r in m.results { self?.heard(String(r.text.characters), isFinal: r.isFinal, generation: generation) }
                case .dictation(let m):
                    for try await r in m.results { self?.heard(String(r.text.characters), isFinal: r.isFinal, generation: generation) }
                }
            } catch {
                if let self, !Task.isCancelled, !self.stopping {
                    self.report(.failed(.recognizer(error.localizedDescription)), generation: generation)
                }
            }
            self?.resultsDone = true
        }
    }

    private func heard(_ text: String, isFinal: Bool, generation: Int) {
        // Kept while stopping (generation moved on) so stop() gets the last phrase.
        guard generation == self.generation || stopping else { return }
        if isFinal {
            finished = VoiceText.join(finished, text)
            volatile = ""
        } else {
            volatile = text
        }
        report(.partial(VoiceText.join(finished, volatile)), generation: generation)
    }
}
