// What a drag over the calendar itself does, not on a task: sideways with a
// finger it turns the page, over the empty hours it takes a stretch of the
// day for a new task.
//
// On iOS both are UIKit's recognizers. A SwiftUI DragGesture around the
// hours, or a LongPressGesture and a drag on them, kept the hours from
// scrolling: always up, now and then down. Of UIKit's, the scroll view's own
// and these, only one goes on: the pan starts for a finger going sideways
// alone, and the long press fails when the finger moves before it held.

import OpenTodoDomain
import SwiftUI

// MARK: - Turning the page

extension View {
    /// A finger moving sideways here turns the calendar's page (on a phone:
    /// the small month, the hours of 日 and 3天). Up and down still scrolls,
    /// and what it began on isn't tapped.
    @ViewBuilder func calendarSwipe(_ ctx: CalendarContext) -> some View {
        #if os(iOS)
        if ctx.compact {
            gesture(SidewaysPan { translation in
                guard let page = CalendarLogic.swipeTurn(translation) else { return }
                withAnimation(.snappy) { ctx.model.perform(.page(page), today: ctx.today) }
            })
        } else {
            self
        }
        #else
        self
        #endif
    }
}

#if os(iOS)
/// A finger that starts out sideways; `onEnded` gets how far it went.
private struct SidewaysPan: UIGestureRecognizerRepresentable {
    let onEnded: (CGSize) -> Void

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

    func makeUIGestureRecognizer(context: Context) -> UIPanGestureRecognizer {
        let pan = UIPanGestureRecognizer()
        pan.maximumNumberOfTouches = 1
        pan.delegate = context.coordinator
        return pan
    }

    func handleUIGestureRecognizerAction(_ pan: UIPanGestureRecognizer, context: Context) {
        guard pan.state == .ended else { return }
        let to = pan.translation(in: pan.view)
        onEnded(CGSize(width: to.x, height: to.y))
    }

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        func gestureRecognizerShouldBegin(_ recognizer: UIGestureRecognizer) -> Bool {
            guard let pan = recognizer as? UIPanGestureRecognizer else { return true }
            let by = pan.translation(in: pan.view)
            return abs(by.x) > abs(by.y)
        }
    }
}
#endif

// MARK: - A stretch of the hours

/// A drag up or down over the empty hours of `day`: with a mouse straight
/// away, with a finger once it held still. The stretch shows as it goes
/// (`CalendarModel.slot`); letting go starts a task as long as that, or
/// `tap` where it went down when it hardly moved.
struct SlotDrag: ViewModifier {
    let ctx: CalendarContext
    let day: Day
    /// A coordinate space whose y are the day's.
    let space: String
    let tap: (CGFloat) -> Void

    @State private var pressY: CGFloat = 0
    @State private var held = false

    func body(content: Content) -> some View {
        #if os(iOS)
        content
            .gesture(HoldDrag { phase, y in
                switch phase {
                case .began:
                    held = true
                    pressY = y
                case .changed: move(to: y)
                case .ended:
                    held = false
                    end()
                default:
                    held = false
                    ctx.model.slot = nil
                }
            })
            .sensoryFeedback(.selection, trigger: held) { _, now in now }
        #else
        content.modifier(PressDrag(
            enabled: true, space: space,
            onBegan: { pressY = $0.y },
            onChanged: { move(to: $0.y) },
            onEnded: { _ in end() },
            onCancelled: { ctx.model.slot = nil }
        ))
        #endif
    }

    private func move(to y: CGFloat) {
        // Not yet for a hand that shakes a little.
        guard ctx.model.slot != nil || abs(y - pressY) >= CalendarMetrics.inPlaceDistance else { return }
        ctx.model.slot = CalendarSlot(day: day, minutes: CalendarLogic.draggedSlot(y: pressY, to: y))
    }

    private func end() {
        let slot = ctx.model.slot
        ctx.model.slot = nil
        guard let slot else { return tap(pressY) }
        ctx.tapEmpty(day, time: slot.minutes.lowerBound, duration: slot.minutes.count,
                     place: .grid(day, slot.minutes.lowerBound))
    }
}

#if os(iOS)
/// A finger that held still, and where it goes from there: its y in the view.
private struct HoldDrag: UIGestureRecognizerRepresentable {
    let onChange: (UIGestureRecognizer.State, CGFloat) -> Void

    func makeUIGestureRecognizer(context: Context) -> UILongPressGestureRecognizer {
        let press = UILongPressGestureRecognizer()
        press.minimumPressDuration = 0.35 // as PressDrag
        return press
    }

    func handleUIGestureRecognizerAction(_ press: UILongPressGestureRecognizer, context: Context) {
        onChange(press.state, context.converter.localLocation.y)
    }
}
#endif
