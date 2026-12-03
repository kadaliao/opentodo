// Hold-to-talk on one key (the AI assistant's global shortcut): a tap
// opens the command bar, a hold records while the key is down. A plain
// value; the caller passes the time (seconds on any steady clock, e.g.
// `ProcessInfo.systemUptime`) so tests can drive it.
//
//     var ptt = PushToTalk()
//     ptt.press(at: t)                  // key down: schedule a timer for ptt.holdDeadline
//     ptt.timerFired(at: t + 0.3)       // → .holdBegan: start recording
//     ptt.release(at: t + 2)            // → .holdEnded: stop and send
//     // or, released before the timer:  ptt.release(at: t + 0.1) → .tap
//
// - A press while the key is already down (keyboard auto-repeat, or a
//   second press event without a release) is ignored.
// - A release with no press before it (the key was down when the shortcut
//   was registered) is ignored.
// - A timer from an earlier press finds the key released, or pressed again
//   too recently, and does nothing.
// - Released after the threshold but before the timer ran (the main
//   thread was busy): nothing was recorded yet, so it counts as a tap.

import Foundation

public struct PushToTalk: Hashable, Sendable {
    /// Held longer than this is a hold; shorter, a tap.
    public static let holdThreshold: TimeInterval = 0.3
    /// Timers may fire a hair early; within this, it counts.
    static let slack: TimeInterval = 0.005

    public enum Event: Hashable, Sendable {
        /// Pressed and let go quickly: open the command bar.
        case tap
        /// Still held at the threshold: start listening.
        case holdBegan
        /// Let go after a hold began: stop listening and send.
        case holdEnded
    }

    enum Phase: Hashable, Sendable {
        case idle
        case pressed(at: TimeInterval)
        case holding
    }

    private(set) var phase: Phase = .idle

    public init() {}

    /// The key is down (pressed or holding).
    public var isDown: Bool { phase != .idle }

    /// A hold is under way.
    public var isHolding: Bool { phase == .holding }

    /// When to call `timerFired(at:)`: the threshold after the press;
    /// nil when nothing is waiting.
    public var holdDeadline: TimeInterval? {
        if case .pressed(let t) = phase { t + Self.holdThreshold } else { nil }
    }

    /// Key down. Never an event by itself.
    public mutating func press(at time: TimeInterval) {
        guard phase == .idle else { return } // auto-repeat
        phase = .pressed(at: time)
    }

    /// The timer set for `holdDeadline` ran: `.holdBegan` if the key is
    /// still down from that press.
    public mutating func timerFired(at time: TimeInterval) -> Event? {
        guard case .pressed(let t) = phase, time - t >= Self.holdThreshold - Self.slack else { return nil }
        phase = .holding
        return .holdBegan
    }

    /// Key up.
    public mutating func release(at time: TimeInterval) -> Event? {
        switch phase {
        case .idle:
            return nil
        case .pressed:
            phase = .idle
            return .tap
        case .holding:
            phase = .idle
            return .holdEnded
        }
    }

    /// Forgets a press in progress (the shortcut was unregistered); no
    /// event, the caller tidies up a recording itself.
    public mutating func reset() { phase = .idle }
}
