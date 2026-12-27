// The focus timer's sounds (MyGo's internal/app/focus_sound.go): the chime
// when a pomodoro or a break ends, and the background sound that loops
// while a pomodoro or the stopwatch runs. The files are the app's
// (apple/App/Sounds, made by apple/scripts/sounds.sh); which to play is
// `FocusSounds` (OpenTodoDomain).
//
// One per process, following the process's one timer: `install(_:settings:)`
// once, at launch (the app) or when a focus screen starts with a timer of
// its own (tests, previews).
//
// - The chime sounds when the timer finds a stretch ran out
//   (`FocusTimerStore.onStretchEnded`), unless that was a while ago (the
//   app was asleep: the notification sounded then), and on an iPhone only
//   while the app is in front (otherwise the notification sounds; while it
//   is in front the notification is shown without its sound,
//   `SystemReminderBackend`).
// - The background sound plays while the timer is focusing (a pomodoro's
//   focus, the stopwatch), fading in and out, and goes on with the iPhone
//   locked (`UIBackgroundModes` audio). Each loop is decoded into memory
//   once and looped there, so it has no seam (`FocusLoop`).

import AVFoundation
import Observation
import OpenTodoData
import OpenTodoDomain
#if os(iOS)
import UIKit
#endif

@MainActor
public final class FocusSoundPlayer {
    public static let shared = FocusSoundPlayer()

    /// A chime this long after its stretch ended is not played.
    static let staleAfterMillis = 10_000
    static let fadeIn: Duration = .milliseconds(1500)
    static let fadeOut: Duration = .milliseconds(800)
    static let previewFor: Duration = .seconds(8)

    private weak var store: FocusTimerStore?
    private weak var settings: LocalSettings?
    private var chimes: [String: AVAudioPlayer] = [:]

    // The background sound.
    private let engine = AVAudioEngine()
    private var node: AVAudioPlayerNode?
    private var playing: FocusSound?
    private var volume = 0.5
    /// For the timer (rather than a preview).
    private var live = false
    /// Counts changes, so a fade or a load a later change overtook stops.
    private var generation = 0
    private var observers: [NSObjectProtocol] = []

    private init() {}

    // MARK: - Following the timer

    /// Plays the chimes of `store`'s ends and its background sound, from
    /// now on. Once per store.
    public func install(_ store: FocusTimerStore, settings: LocalSettings) {
        guard self.store !== store else { return }
        self.store = store
        self.settings = settings
        store.onStretchEnded = { [weak self, weak store, weak settings] ended, at in
            guard let self, let store, let settings else { return }
            self.stretchEnded(ended, at: at, now: store.nowMillis, settings: settings.focusSettings)
        }
        watch()
        listenToTheSystem()
    }

    private func watch() {
        guard let store, let settings else { return }
        let wanted = withObservationTracking {
            FocusSounds.ambient(for: store.timer, settings.focusSettings)
        } onChange: { [weak self] in
            Task { @MainActor in self?.watch() }
        }
        if let wanted {
            play(wanted.sound, volume: wanted.volume, live: true)
        } else if live || playing == nil {
            play(nil, volume: 0, live: true)
        }
    }

    func stretchEnded(_ ended: FocusStep, at: Int, now: Int, settings: FocusSettings) {
        guard now - at < Self.staleAfterMillis, let chime = FocusSounds.chime(after: ended, settings) else { return }
        #if os(iOS)
        guard UIApplication.shared.applicationState == .active else { return }
        #endif
        play(chime)
    }

    // MARK: - Chimes

    /// Plays a chime (also to hear it in the settings).
    public func play(_ chime: FocusSound) {
        let name = FocusSounds.fileName(chime: chime)
        let player: AVAudioPlayer
        if let p = chimes[name] {
            player = p
        } else {
            guard let url = Bundle.main.url(forResource: name, withExtension: nil),
                  let p = try? AVAudioPlayer(contentsOf: url) else { return }
            chimes[name] = p
            player = p
        }
        if playing == nil { useSession(forLoop: false) }
        player.currentTime = 0
        player.play()
    }

    // MARK: - The background sound

    /// Plays a few seconds of a background sound to hear it in the
    /// settings; while the timer's plays, the choice takes over at once
    /// (the settings change follows).
    public func preview(_ sound: FocusSound?, volume: Double) {
        if live, playing != nil {
            play(sound, volume: volume, live: true)
            return
        }
        play(sound, volume: volume, live: false)
        let generation = generation
        Task { [weak self] in
            try? await Task.sleep(for: Self.previewFor)
            guard let self, self.generation == generation, !self.live else { return }
            self.play(nil, volume: 0, live: false)
        }
    }

    /// Plays on without a sound (the debug routes: nobody asked to hear).
    func mute() { engine.mainMixerNode.outputVolume = 0 }

    /// A new volume for what plays (the settings' slider), at once.
    public func setVolume(_ v: Double) {
        guard playing != nil else { return }
        volume = v
        node?.volume = Float(v)
    }

    private func play(_ sound: FocusSound?, volume: Double, live: Bool) {
        if !live, self.live, playing != nil { return }
        self.live = live
        if sound == playing, node != nil || sound == nil {
            if volume != self.volume {
                self.volume = volume
                node?.volume = Float(volume)
            }
            return
        }
        generation += 1
        let generation = generation
        self.volume = volume
        if let old = node {
            node = nil
            fade(old, to: 0, over: Self.fadeOut, generation: nil) { [weak self] in
                old.stop()
                self?.engine.detach(old)
                if self?.node == nil { self?.engine.pause(); self?.useSession(forLoop: false) }
            }
        }
        playing = sound
        guard let sound, let url = Bundle.main.url(forResource: FocusSounds.fileName(ambient: sound), withExtension: nil) else { return }
        Task {
            // Decoding a minute takes a moment: off the main thread.
            let decoded = await Task.detached { FocusLoop(url) }.value
            guard let buffer = decoded?.buffer, self.generation == generation else { return }
            self.start(buffer, generation: generation)
        }
    }

    private func start(_ buffer: AVAudioPCMBuffer, generation: Int) {
        useSession(forLoop: true)
        let n = AVAudioPlayerNode()
        engine.attach(n)
        engine.connect(n, to: engine.mainMixerNode, format: buffer.format)
        n.volume = 0
        do {
            if !engine.isRunning { try engine.start() }
        } catch {
            engine.detach(n)
            return
        }
        n.scheduleBuffer(buffer, at: nil, options: .loops)
        n.play()
        node = n
        loaded = buffer
        fade(n, to: volume, over: Self.fadeIn, generation: generation, then: nil)
    }

    /// The loop playing, to start again after an interruption.
    private var loaded: AVAudioPCMBuffer?

    private func fade(_ n: AVAudioPlayerNode, to target: Double, over d: Duration, generation: Int?, then: (() -> Void)?) {
        let from = Double(n.volume)
        Task { [weak self] in
            let steps = 30
            for i in 1...steps {
                try? await Task.sleep(for: d / steps)
                guard let self else { return }
                if let generation, self.generation != generation { return }
                // A volume changed meanwhile is where it fades to.
                let end = generation == nil ? target : self.volume
                let u = Double(i) / Double(steps)
                n.volume = Float(from + (end - from) * u * u)
            }
            then?()
        }
    }

    // MARK: - The system

    private func useSession(forLoop loop: Bool) {
        #if os(iOS)
        let session = AVAudioSession.sharedInstance()
        // Hold to talk owns the session while it listens.
        guard session.category != .playAndRecord else { return }
        // The loop goes on with the phone locked; a chime alone follows the
        // silent switch. Both mix with what else plays.
        if loop {
            try? session.setCategory(.playback, mode: .default, options: [.mixWithOthers])
            try? session.setActive(true)
        } else if session.category != .ambient {
            try? session.setCategory(.ambient, mode: .default, options: [])
        }
        #endif
    }

    /// Starts the loop again after a call or a change of speakers.
    private func listenToTheSystem() {
        guard observers.isEmpty else { return }
        let center = NotificationCenter.default
        let resume: @Sendable (Notification) -> Void = { [weak self] _ in
            Task { @MainActor in self?.resumeIfPlaying() }
        }
        observers.append(center.addObserver(forName: .AVAudioEngineConfigurationChange, object: engine, queue: .main, using: resume))
        #if os(iOS)
        observers.append(center.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: .main) { note in
            let ended = (note.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt).flatMap(AVAudioSession.InterruptionType.init) == .ended
            if ended { resume(note) }
        })
        #endif
    }

    private func resumeIfPlaying() {
        guard let node, let loaded, playing != nil else { return }
        useSession(forLoop: true)
        if !engine.isRunning { try? engine.start() }
        if !node.isPlaying {
            node.scheduleBuffer(loaded, at: nil, options: .loops)
            node.play()
        }
    }
}

/// A background sound read into memory, ready to go round. Nothing changes
/// the buffer after `init`, so it can be handed from the thread that read
/// it to the main one.
nonisolated struct FocusLoop: @unchecked Sendable {
    let buffer: AVAudioPCMBuffer

    /// The file has `margin` frames more of the loop on either side. They
    /// are cut off; first, the loop's end fades into the ones before its
    /// start (the same music, compressed another time), so that what plays
    /// on into the start is what comes before it in the file, with no click.
    init?(_ url: URL, margin: Int = FocusSounds.loopMargin) {
        guard let file = try? AVAudioFile(forReading: url) else { return nil }
        let frames = Int(file.length) - 2 * margin
        guard frames > margin,
              let buffer = AVAudioPCMBuffer(pcmFormat: file.processingFormat, frameCapacity: AVAudioFrameCount(margin + frames)),
              (try? file.read(into: buffer)) != nil, Int(buffer.frameLength) == margin + frames,
              let channels = buffer.floatChannelData
        else { return nil }
        for c in 0..<Int(buffer.format.channelCount) {
            let x = channels[c]
            for i in 0..<margin {
                let u = Float(i + 1) / Float(margin)
                x[frames + i] += (x[i] - x[frames + i]) * u
            }
            memmove(x, x + margin, frames * MemoryLayout<Float>.stride)
        }
        buffer.frameLength = AVAudioFrameCount(frames)
        self.buffer = buffer
    }
}
