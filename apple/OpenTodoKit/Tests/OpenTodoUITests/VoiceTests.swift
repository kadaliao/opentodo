// Listening without a microphone: the level and silence arithmetic, the
// language choice, and `VoiceCapture` driven by `FakeVoiceSource` (what
// `-OTFakeSpeech` uses).

import Foundation
import Testing
@testable import OpenTodoUI

@Suite struct VoiceLevels {
    @Test func rms() {
        #expect(VoiceLevel.rms([Float]()) == 0)
        #expect(VoiceLevel.rms([Float](repeating: 0.5, count: 8)) == 0.5)
        #expect(abs(VoiceLevel.rms([1, -1, 1, -1]) - 1) < 1e-6)
    }

    @Test func decibelsMapOntoZeroToOne() {
        #expect(VoiceLevel.level(rms: 0) == 0)
        #expect(VoiceLevel.level(rms: .nan) == 0)
        #expect(VoiceLevel.level(rms: 0.001) == 0)              // -60 dB
        #expect(VoiceLevel.level(rms: 1) == 1)                  // 0 dB
        #expect(abs(VoiceLevel.level(rms: 0.1) - 0.75) < 1e-6)  // -20 dB
        #expect(abs(VoiceLevel.level(rms: 0.01) - 0.25) < 1e-6) // -40 dB
        #expect(VoiceLevel.level([Float](repeating: 0.1, count: 100)) > VoiceLevel.level([Float](repeating: 0.01, count: 100)))
    }
}

/// Feeds (level, time) pairs; what the detector said after each.
private func feed(_ rule: SilenceRule, _ steps: [(Double, TimeInterval)]) -> [Bool] {
    var d = SilenceDetector(rule)
    return steps.map { d.feed($0.0, at: $0.1) }
}

@Suite struct SilenceDetection {
    let rule = SilenceRule(threshold: 0.25, silence: 1.5, noSpeech: 8)

    @Test func endsAfterSpeechThenQuiet() {
        // quiet, speech, then quiet from 1.0: ends 1.5 s later
        #expect(feed(rule, [(0.05, 0), (0.6, 0.5), (0.1, 1.0), (0.1, 2.4), (0.1, 2.5)])
                == [false, false, false, false, true])
    }

    @Test func speakingAgainStartsTheQuietOver() {
        #expect(feed(rule, [(0.6, 0), (0, 1), (0.5, 2), (0, 2.1), (0, 3.5), (0, 3.6)])
                == [false, false, false, false, false, true])
    }

    @Test func quietBeforeSpeakingWaitsLonger() {
        // Not 1.5 s: nothing was said yet; gives up waiting at 8 s.
        #expect(feed(rule, [(0, 0), (0, 3), (0, 7.9), (0, 8)]) == [false, false, false, true])
    }

    @Test func withoutANoSpeechLimitItWaits() {
        #expect(feed(SilenceRule(noSpeech: nil), [(0, 0), (0, 100)]) == [false, false])
    }

    @Test func theThresholdCounts() {
        var d = SilenceDetector(rule)
        let ended = d.feed(0.25, at: 0) // at the threshold: speech
        #expect(!ended)
        #expect(d.heardSpeech)
    }
}

@Suite struct VoiceLocales {
    @Test func storedWins() {
        #expect(VoiceLocale.resolve(stored: "en-US", preferred: ["zh-Hans-CN"]).identifier == "en-US")
        #expect(VoiceLocale.resolve(stored: " ", preferred: ["en-GB"]).identifier == "en-GB")
    }

    @Test func chineseIsZhCN() {
        for p in ["zh-Hans-CN", "zh-Hans", "zh-CN", "zh"] {
            #expect(VoiceLocale.resolve(stored: nil, preferred: [p, "en-US"]).identifier == "zh-CN", "\(p)")
        }
        #expect(VoiceLocale.resolve(stored: nil, preferred: ["zh-Hant-TW"]).identifier == "zh-TW")
        #expect(VoiceLocale.resolve(stored: nil, preferred: ["zh-Hant-HK"]).identifier == "zh-HK")
    }

    @Test func otherwiseTheSystemsFirstLanguage() {
        #expect(VoiceLocale.resolve(stored: nil, preferred: ["ja-JP", "zh-Hans"]).identifier == "ja-JP")
        #expect(VoiceLocale.resolve(stored: nil, preferred: []).identifier == "zh-CN")
    }
}

@Test func phrasesJoin() {
    #expect(VoiceText.join("", "明天开会") == "明天开会")
    #expect(VoiceText.join("明天开会", "下午三点") == "明天开会下午三点")
    #expect(VoiceText.join("call mom", "tomorrow") == "call mom tomorrow")
    #expect(VoiceText.join("call mom ", "tomorrow") == "call mom tomorrow")
    #expect(VoiceText.join("买 iPhone", "充电器") == "买 iPhone充电器")
    #expect(VoiceText.join("", " hi") == "hi")
    #expect(VoiceText.join("a", "") == "a")
}

@Test func downloadingText() {
    #expect(VoiceCapture.downloadingText(0.424) == "正在下载语音模型（42%）")
    #expect(VoiceCapture.downloadingText(1.2) == "正在下载语音模型（100%）")
}

// MARK: - VoiceCapture with the fake recogniser

private func collect(_ stream: AsyncStream<VoiceEvent>) async -> [VoiceEvent] {
    var events: [VoiceEvent] = []
    for await e in stream { events.append(e) }
    return events
}

private func waitUntil(_ condition: () -> Bool) async {
    for _ in 0..<500 where !condition() { try? await Task.sleep(for: .milliseconds(5)) }
}

@Suite struct VoiceCaptureFlow {
    @Test func holdToTalk() async {
        let fake = FakeVoiceSource("明天开会", interval: .milliseconds(2))
        let voice = VoiceCapture(source: fake, locale: Locale(identifier: "zh-CN"))
        let stream = voice.start(contextualStrings: ["工作", "购物"])
        await waitUntil { voice.transcript == "明天开会" }
        #expect(voice.phase == .listening)
        #expect(fake.lastRequest == VoiceRequest(locale: Locale(identifier: "zh-CN"), contextualStrings: ["工作", "购物"]))
        let text = await voice.stop()
        #expect(text == "明天开会")
        #expect(voice.phase == .finished)
        let events = await collect(stream)
        let partials = events.compactMap { if case .partial(let t) = $0 { t } else { nil } }
        #expect(partials == ["明", "明天", "明天开", "明天开会"])
        #expect(events.contains(.level(0.6)))
        #expect(events.last == .final("明天开会"))
    }

    @Test func aTapEndsBySilence() async {
        let fake = FakeVoiceSource("买牛奶", interval: .milliseconds(2))
        let voice = VoiceCapture(source: fake, silence: SilenceRule(threshold: 0.25, silence: 0.03, noSpeech: nil))
        let events = await collect(voice.start(endsBySilence: true))
        #expect(events.last == .final("买牛奶"))
        #expect(voice.phase == .finished && voice.transcript == "买牛奶")
        #expect(await voice.stop() == "买牛奶") // stopping afterwards just gives the text
    }

    @Test func aSourceThatEndsByItself() async {
        let voice = VoiceCapture(source: FakeVoiceSource("好", interval: .milliseconds(2), finishesByItself: true))
        let events = await collect(voice.start())
        #expect(events.last == .final("好"))
    }

    @Test func cancelEndsTheStreamWithoutAFinal() async {
        let voice = VoiceCapture(source: FakeVoiceSource("很长的一段话", interval: .milliseconds(20)))
        let stream = voice.start()
        voice.cancel()
        let events = await collect(stream)
        #expect(!events.contains { if case .final = $0 { true } else { false } })
        #expect(voice.phase == .idle)
        #expect(await voice.stop() == nil)
    }

    @Test func startingAgainCancelsTheOneBefore() async {
        let voice = VoiceCapture(source: FakeVoiceSource("第一", interval: .milliseconds(2)))
        let first = voice.start()
        let second = voice.start()
        #expect(!(await collect(first)).contains { if case .final = $0 { true } else { false } })
        await waitUntil { voice.transcript == "第一" }
        #expect(await voice.stop() == "第一")
        #expect(await collect(second).last == .final("第一"))
    }

    @Test func aFailureIsTheLastEvent() async {
        let voice = VoiceCapture(source: FailingSource())
        let events = await collect(voice.start())
        #expect(events == [.failed(.permissionDenied(.microphone))])
        #expect(voice.phase == .failed(.permissionDenied(.microphone)))
        #expect(VoiceFailure.permissionDenied(.microphone).message.contains("系统设置"))
        #expect(await voice.stop() == nil)
    }

    @Test func stoppedBeforeItGotGoing() async {
        let voice = VoiceCapture(source: SlowSource())
        let stream = voice.start()
        #expect(voice.phase == .preparing)
        #expect(await voice.stop() == "")
        #expect(await collect(stream) == [.final("")])
    }
}

@Test func fakeSpeechFromTheLaunchArguments() {
    let launch = DebugLaunch(arguments: ["app", "-OTFakeSpeech", "明天下午三点开会 #工作", "-OTOpen", "home"])
    #expect(launch.fakeSpeech == "明天下午三点开会 #工作")
    #expect(launch.problems.isEmpty)
    let fake = VoiceCapture.forLaunch(launch).source as? FakeVoiceSource
    #expect(fake?.text == "明天下午三点开会 #工作")
    #expect(VoiceCapture.forLaunch(DebugLaunch(arguments: ["app"])).source is SpeechVoiceSource)
    #expect(DebugLaunch(arguments: ["app", "-OTFakeSpeech"]).problems.count == 1)
}

private final class FailingSource: VoiceSource {
    func start(_ request: VoiceRequest, send: @escaping (VoiceEvent) -> Void) async throws(VoiceFailure) {
        throw .permissionDenied(.microphone)
    }
    func stop() async -> String { "" }
    func cancel() {}
}

/// Never gets going (a model download that takes for ever).
private final class SlowSource: VoiceSource {
    func start(_ request: VoiceRequest, send: @escaping (VoiceEvent) -> Void) async throws(VoiceFailure) {
        try? await Task.sleep(for: .seconds(60))
    }
    func stop() async -> String { "" }
    func cancel() {}
}
