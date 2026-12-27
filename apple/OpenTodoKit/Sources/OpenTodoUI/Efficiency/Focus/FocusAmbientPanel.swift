// 背景音 on the focus screen itself: a tile for each background sound, the
// one chosen lit, and its volume. A tile plays its sound at once: a few
// seconds while the timer isn't running, for good while it is
// (`FocusSoundPlayer.preview`). The choice is the settings', the same one
// 专注设置 shows.

import OpenTodoDomain
import SwiftUI

struct FocusAmbientPanel: View {
    @Environment(\.uiScale) private var s
    @Environment(\.accessibilityReduceMotion) private var still
    var settings: FocusSettings
    /// A pomodoro's focus or the stopwatch runs: what is chosen plays.
    var focusing: Bool
    var onChange: (FocusSettings) -> Void

    private var chosen: FocusSound? { FocusSounds.ambient(settings.ambientSound) }
    private var playing: Bool { focusing && chosen != nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 12 * s) {
            HStack(spacing: 6 * s) {
                Text("背景音").uiFont(.headline)
                Spacer(minLength: 8 * s)
                if playing {
                    Image(systemName: "waveform")
                        .symbolEffect(.variableColor.iterative, isActive: !still)
                        .foregroundStyle(Color.accentColor)
                        .accessibilityHidden(true)
                }
                Text(playing ? "正在播放" : "专注时循环播放").foregroundStyle(.secondary)
            }
            .uiFont(.subheadline)
            // One row where there is room (a Mac, an iPad), two on a phone.
            ViewThatFits(in: .horizontal) {
                tiles(across: sounds.count, size: 36)
                tiles(across: (sounds.count + 1) / 2, size: 42)
            }
            if chosen != nil {
                Slider(value: volume, in: 0.05...1) {
                    Text("背景音音量")
                } minimumValueLabel: {
                    Image(systemName: "speaker.fill")
                } maximumValueLabel: {
                    Image(systemName: "speaker.wave.3.fill")
                }
                .labelsHidden()
                .foregroundStyle(.secondary)
            }
        }
        .panel()
        .animation(.snappy, value: chosen)
    }

    /// 无, then the sounds.
    private var sounds: [FocusSound?] { [nil] + FocusSounds.ambients }

    private func tiles(across: Int, size: Double) -> some View {
        VStack(spacing: 10 * s) {
            ForEach(Array(stride(from: 0, to: sounds.count, by: across)), id: \.self) { from in
                HStack(alignment: .top, spacing: 4 * s) {
                    ForEach(sounds[from..<min(from + across, sounds.count)], id: \.self) { tile($0, size: size) }
                    // The last row's tiles stay under the ones above.
                    ForEach(Array(sounds.count..<max(from + across, sounds.count)), id: \.self) { _ in
                        Color.clear.frame(minWidth: (size + 4) * s, idealWidth: (size + 4) * s, maxWidth: .infinity, maxHeight: 1)
                    }
                }
            }
        }
    }

    private func tile(_ sound: FocusSound?, size: Double) -> some View {
        let on = sound == chosen
        return Button {
            pick(sound)
        } label: {
            VStack(spacing: 5 * s) {
                Image(systemName: sound?.symbol ?? "speaker.slash")
                    .uiFont(size: 17)
                    .foregroundStyle(on ? AnyShapeStyle(.white) : AnyShapeStyle(.secondary))
                    .frame(width: size * s, height: size * s)
                    .background(on ? Color.accentColor : Color.secondary.opacity(0.12), in: .circle)
                Text(sound?.name ?? "无")
                    .uiFont(.caption, weight: on ? .medium : .regular)
                    .foregroundStyle(on ? .primary : .secondary)
                    .lineLimit(1)
                    .fixedSize()
            }
            .frame(minWidth: (size + 4) * s, idealWidth: (size + 4) * s, maxWidth: .infinity)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel("背景音 \(sound?.name ?? "无")")
        .accessibilityAddTraits(on ? .isSelected : [])
        .accessibilityIdentifier("focus.ambient.\(sound?.id ?? "none")")
    }

    private func pick(_ sound: FocusSound?) {
        if sound != chosen {
            var new = settings
            new.ambientSound = sound?.id ?? ""
            onChange(new)
        }
        FocusSoundPlayer.shared.preview(sound, volume: Double(settings.ambientVolume) / 100)
    }

    private var volume: Binding<Double> {
        Binding(
            get: { Double(settings.ambientVolume) / 100 },
            set: {
                var new = settings
                new.ambientVolume = max(1, min(100, Int(($0 * 100).rounded())))
                guard new != settings else { return }
                onChange(new)
                FocusSoundPlayer.shared.setVolume(Double(new.ambientVolume) / 100)
            })
    }
}
