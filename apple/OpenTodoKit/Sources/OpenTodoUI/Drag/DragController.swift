// The state of one drag space (a board, a task list): what's dragged, the
// places that take a drop and where they are, where the drag hovers, and
// the scroll views it scrolls when it nears their edges.
//
// The drag itself is the system's (SwiftUI `.draggable`, and one
// `DropDelegate` over the whole space; see DragViews.swift): it lifts the
// card on iOS after a long press (a long press that doesn't move shows the
// context menu instead), drags straight away with the mouse on macOS, and
// reports the pointer as it moves. Everything else is worked out here from
// measured geometry, by the pure functions in DropGeometry.swift.

import CoreGraphics
import Observation
import OpenTodoDomain
import SwiftUI

@MainActor @Observable
public final class DragController {
    /// The name of the coordinate space the geometry is measured in.
    public nonisolated static let space = "OpenTodo.dragSpace"

    /// What's being dragged, from the moment a drag starts in this space.
    public private(set) var item: DragItem?

    /// Where it would land now; nil when nothing under the pointer takes it.
    public private(set) var hover: DropHover?

    /// The drag is over this space.
    public private(set) var inside = false

    /// Gets what a drop comes to.
    @ObservationIgnored public var onDrop: (DropOutcome) -> Void

    /// A row lifted by its sort handle (`SortHandle`): it moves straight up
    /// and down only, kept within its group, and the group's other rows
    /// slide out of its way, as the subtasks do (`StackDrag`). The space
    /// draws all of them over the list (`preview` at `frame` moved by `dy`,
    /// the others from `rows` at `liftPlaces`) and the list's own rows of
    /// the group are hidden meanwhile: a list row moved out of its cell is
    /// cut off. It lands only in the places `allows`.
    public struct Lift {
        /// The lifted row's place now (it follows the list's scrolling).
        public var frame: CGRect
        /// How far its copy is drawn from there, kept within the group.
        public var dy: CGFloat
        var startY: CGFloat
        /// How far the pointer has moved since the handle was pressed.
        var pointerDy: CGFloat = 0
        public var slotId: String
        var allows: (DropSlot) -> Bool
        public var preview: AnyView
        /// What the group's other rows look like, by place id.
        public var rows: [String: AnyView]
        var stack: StackDrag?
        /// Let go and written: the copies stay, in the new order, until the
        /// list shows it (`settle()`), so nothing jumps back for a moment.
        public var settling = false
    }

    public private(set) var lift: Lift?

    /// A row of the lifted row's group, where it is drawn while lifting:
    /// `frame` moved by `shift`.
    public struct LiftPlace: Equatable, Identifiable {
        public var id: String
        public var frame: CGRect
        public var shift: CGFloat
    }

    /// The lifted row's group, in order (the lifted row among them).
    public private(set) var liftPlaces: [LiftPlace] = []

    /// The row (task id) the pointer was last over (macOS), whose ≡ shows.
    /// It stays when the pointer goes into the gap below it, until it's
    /// over another row, a group's header, or out of the list.
    public private(set) var pointerRow: String?

    @ObservationIgnored private var settleToken = 0

    /// Where the space is in the terms places are measured in: its place
    /// in the window (`dragFrame`).
    public internal(set) var origin: CGPoint = .zero

    struct SlotEntry {
        var frame: CGRect
        var kind: DropSlotKind
        var clips: [String]
        /// The view that registered it (`DropSlotModifier`'s own id).
        var owner: UUID?
    }

    struct Region {
        var frame: CGRect
        var axis: Axis
        var clips: [String]
        var scroll: (CGFloat) -> Void
    }

    @ObservationIgnored private var slots: [String: SlotEntry] = [:]
    @ObservationIgnored private var regions: [String: Region] = [:]
    @ObservationIgnored private var location: CGPoint?
    @ObservationIgnored private var scrolling: Task<Void, Never>?

    public init(onDrop: @escaping (DropOutcome) -> Void = { _ in }) {
        self.onDrop = onDrop
    }

    // MARK: The drag

    /// A drag of `item` starts.
    public func begin(_ item: DragItem) {
        self.item = item
        set(hover: nil)
    }

    /// The pointer is at `p` (in the space's coordinates).
    public func move(to p: CGPoint) {
        guard item != nil else { return }
        if !inside { inside = true }
        location = p
        rehover()
        if scrolling == nil, scrollSteps(at: p).contains(where: { $0.1 != 0 }) { startScrolling() }
    }

    /// A sort handle is pressed on the row whose place is `slotId`: `item`
    /// lifts and goes up and down with the pointer, landing only where
    /// `allows` says. The pointer is followed by how far it has moved
    /// (`moveLift(by:)`), from the row's middle: inside a list row a
    /// gesture can't read the space's coordinates.
    public func beginLift(_ item: DragItem, slotId: String, preview: AnyView, rows: [String: AnyView] = [:],
                          allows: @escaping (DropSlot) -> Bool) {
        guard let entry = slots[slotId], !entry.frame.isEmpty else { return }
        if lift?.settling == true { end() }
        lift = Lift(frame: entry.frame, dy: 0, startY: entry.frame.midY, slotId: slotId, allows: allows,
                    preview: preview, rows: rows)
        begin(item)
        move(to: CGPoint(x: entry.frame.midX, y: entry.frame.midY))
    }

    /// The pointer has moved `dy` since the handle was pressed.
    public func moveLift(by dy: CGFloat) {
        guard var l = lift else { return }
        l.pointerDy = dy
        lift = l
        move(to: CGPoint(x: l.frame.midX, y: l.startY + dy))
    }

    /// Let go of the lifted row: it goes into the gap and the drop is
    /// handed on; the copies stay until the list has the new order
    /// (`settle()`), or a second at most.
    public func dropLift() {
        guard let l = lift, !l.settling else { return }
        move(to: CGPoint(x: l.frame.midX, y: l.startY + l.pointerDy))
        // Within its own group it only changes place: a task shown on a day
        // it spans (11月27日-后天 under 今天) keeps its dates.
        let outcome = item.flatMap { hover?.outcome(for: $0) }.map { outcome -> DropOutcome in
            guard case .tasks(var plan) = outcome else { return outcome }
            plan.target = .order
            return .tasks(plan)
        }
        guard var now = lift, let stack = now.stack else { return end() }
        if let outcome {
            onDrop(outcome)
            now.dy = stack.landing
        } else {
            // Back where it was.
            now.dy = 0
            liftPlaces = liftPlaces.map { place in
                var back = place
                back.shift = 0
                return back
            }
        }
        now.settling = true
        lift = now
        item = nil
        leave()
        settleToken += 1
        let token = settleToken
        Task { [weak self] in
            try? await Task.sleep(for: outcome == nil ? .milliseconds(200) : .seconds(1))
            if let self, self.settleToken == token, self.lift?.settling == true { self.end() }
        }
    }

    /// A row is being moved by its handle (not just settling after).
    public var lifting: Bool { lift.map { !$0.settling } ?? false }

    /// The place among its group's rows the lifted row would take if let go
    /// now; nil when none is held (`reorderFeedback`).
    public var liftPosition: Int? {
        guard let lift, !lift.settling else { return nil }
        return lift.stack?.position
    }

    /// The list shows the order the lifted row was let go in: its own rows
    /// can show again.
    public func settle() {
        guard lift?.settling == true else { return }
        settleToken += 1
        let token = settleToken
        Task { [weak self] in
            // A frame for the list to lay the rows out in their new places.
            try? await Task.sleep(for: .milliseconds(50))
            if let self, self.settleToken == token, self.lift?.settling == true { self.end() }
        }
    }

    /// Whether the row whose place is `slotId` is the one lifted.
    public func isLifted(_ slotId: String) -> Bool { lift?.slotId == slotId }

    /// Whether the list's own row whose place is `slotId` is hidden: the
    /// space draws it (or the lifted copy) instead while a row is lifted.
    public func hidesForLift(_ slotId: String) -> Bool {
        guard let lift else { return false }
        return lift.slotId == slotId || liftPlaces.contains { $0.id == slotId }
    }

    /// How far the row whose place is `slotId` moves out of the lifted
    /// row's way.
    public func liftShift(_ slotId: String) -> CGFloat { liftPlaces.first { $0.id == slotId }?.shift ?? 0 }

    /// The pointer is over the row of task `id` (nil: a header, or outside
    /// the list).
    public func pointer(overRow id: String?) {
        if pointerRow != id { pointerRow = id }
    }

    /// The pointer left the space.
    public func leave() {
        if inside { inside = false }
        location = nil
        set(hover: nil)
        stopScrolling()
    }

    /// Let go at `p`: hands what it comes to to `onDrop`. Whether anything
    /// took it.
    @discardableResult
    public func drop(at p: CGPoint) -> Bool {
        move(to: p)
        defer { end() }
        guard let item, let hover, let outcome = hover.outcome(for: item) else { return hover != nil }
        onDrop(outcome)
        return true
    }

    /// The drag is over, wherever it ended.
    public func end() {
        item = nil
        lift = nil
        if !liftPlaces.isEmpty { liftPlaces = [] }
        leave()
    }

    /// Whether the task `id` is among those being dragged over the space.
    public func isDragged(_ taskId: String) -> Bool {
        guard inside, case .tasks(let d) = item else { return false }
        return d.contains(taskId)
    }

    /// Whether the section `id` is being dragged over the space.
    public func isDragged(section id: String) -> Bool {
        guard inside, case .section(let s) = item else { return false }
        return s.id == id
    }

    /// Whether the group `target` lights up as a whole (a drop that only
    /// changes group).
    public func highlights(_ target: GroupTarget) -> Bool {
        hover?.indicator == .group(target)
    }

    /// Whether a section is being dragged (task drop places stay quiet).
    public var draggingSection: Bool {
        if case .section = item { true } else { false }
    }

    // MARK: Geometry

    /// The places that take a drop, their frames cut to what their scroll
    /// views show (while a row is lifted, only those it may land in).
    public var visibleSlots: [DropSlot] {
        slots.compactMap { id, s in
            let frame = clip(s.frame, s.clips)
            let slot = DropSlot(id: id, frame: frame, kind: s.kind)
            return frame.isEmpty || lift.map({ $0.allows(slot) }) == false ? nil : slot
        }
    }

    /// The place `id` is at `frame` and takes what `kind` says. Without a
    /// `frame` it stays where it was measured last — and isn't there at all
    /// until it has been measured once: a place nobody knows the whereabouts
    /// of takes no drop, and a row lifted from one would be drawn nowhere.
    func setSlot(_ id: String, frame: CGRect? = nil, kind: DropSlotKind, clips: [String], owner: UUID? = nil) {
        guard let frame = frame ?? slots[id]?.frame else { return }
        slots[id] = SlotEntry(frame: frame, kind: kind, clips: clips, owner: owner ?? slots[id]?.owner)
    }

    /// Forgets the place `id` — unless another view has taken it over since
    /// (`owner`): when a list rebuilds a row, the new row can register before
    /// the old one says it's gone, and the place would vanish with it.
    func removeSlot(_ id: String, owner: UUID? = nil) {
        if let owner, let current = slots[id]?.owner, current != owner { return }
        slots[id] = nil
    }

    /// The places inside the scroll view `region` that it shows now.
    public func visibleSlotIds(in region: String) -> Set<String> {
        Set(slots.compactMap { id, s in
            s.clips.contains(region) && !clip(s.frame, s.clips).isEmpty ? id : nil
        })
    }

    func setRegion(_ id: String, frame: CGRect, axis: Axis, clips: [String], scroll: @escaping (CGFloat) -> Void) {
        regions[id] = Region(frame: frame, axis: axis, clips: clips, scroll: scroll)
    }

    func removeRegion(_ id: String) { regions[id] = nil }

    private func clip(_ frame: CGRect, _ clips: [String]) -> CGRect {
        clips.reduce(frame) { f, id in regions[id].map { f.intersection($0.frame) } ?? f }
    }

    private func set(hover new: DropHover?) {
        if new != hover { hover = new }
    }

    private func rehover() {
        guard let item, let location else { return set(hover: nil) }
        if lift != nil { return relift(at: location) }
        set(hover: resolveDrop(item, at: location, in: visibleSlots))
    }

    /// Where the lifted row is with the pointer at `p`: its copy kept within
    /// its group's rows, those it has passed moved out of its way, and
    /// letting go puts it where the gap is (no line). The rows are measured
    /// where they'd be without moving (`liftShift` is an offset), so this
    /// follows the list's scrolling.
    private func relift(at p: CGPoint) {
        guard var l = lift, !l.settling else { return }
        if let live = slots[l.slotId] { l.frame = live.frame }
        let run = liftRun(l)
        guard let from = run.firstIndex(where: { $0.id == l.slotId }) else {
            l.stack = nil
            lift = l
            if !liftPlaces.isEmpty { liftPlaces = [] }
            return set(hover: nil)
        }
        let heights = liftPitches(run.map(\.frame))
        let stack = StackDrag(from: from, dy: StackDrag.clamp(p.y - l.frame.midY, from: from, heights: heights), heights: heights)
        l.dy = stack.dy
        l.stack = stack
        lift = l
        let places = run.enumerated().map { i, row in LiftPlace(id: row.id, frame: row.frame, shift: stack.shifts(i)) }
        if places != liftPlaces { liftPlaces = places }
        guard let to = stack.moveIndex else { return set(hover: nil) }
        let index = to < run.count ? run[to].index : run[run.count - 1].index + 1
        set(hover: DropHover(slotId: l.slotId, action: .tasks(run[from].group, index: index), indicator: .none))
    }

    /// The rows of the lifted row's group that are there, in order: the run
    /// of them next to each other around it.
    private func liftRun(_ l: Lift) -> [(id: String, frame: CGRect, group: GroupDrop, index: Int)] {
        guard case let .taskRow(own, _)? = slots[l.slotId]?.kind else { return [] }
        let rows = slots.compactMap { id, s -> (id: String, frame: CGRect, group: GroupDrop, index: Int)? in
            guard case let .taskRow(group, index) = s.kind, group.target == own.target, !s.frame.isEmpty,
                  l.allows(DropSlot(id: id, frame: s.frame, kind: s.kind)) else { return nil }
            return (id, s.frame, group, index)
        }.sorted { $0.index < $1.index }
        guard let at = rows.firstIndex(where: { $0.id == l.slotId }) else { return [] }
        var lo = at, hi = at
        while lo > 0, rows[lo - 1].index == rows[lo].index - 1 { lo -= 1 }
        while hi + 1 < rows.count, rows[hi + 1].index == rows[hi].index + 1 { hi += 1 }
        return Array(rows[lo...hi])
    }

    // MARK: Scrolling at the edges

    private func scrollSteps(at p: CGPoint) -> [(String, CGFloat)] {
        regions.map { id, r in
            let step = edgeScrollStep(p, in: clip(r.frame, r.clips), axis: r.axis)
            // A row lifted by its handle near an edge starts there: only
            // scroll once it's been moved toward that edge.
            if let lift, step != 0, !(abs(lift.pointerDy) > 8 && (lift.pointerDy > 0) == (step > 0)) { return (id, 0) }
            return (id, step)
        }
    }

    private func startScrolling() {
        scrolling = Task { [weak self] in
            while !Task.isCancelled {
                guard let self, self.tick() else { break }
                try? await Task.sleep(for: .milliseconds(16))
            }
            self?.scrolling = nil
        }
    }

    private func stopScrolling() {
        scrolling?.cancel()
        scrolling = nil
    }

    /// One frame of scrolling; false once nothing needs to.
    private func tick() -> Bool {
        guard let location, item != nil else { return false }
        var any = false
        for (id, step) in scrollSteps(at: location) where step != 0 {
            regions[id]?.scroll(step)
            any = true
        }
        rehover()
        return any
    }
}

/// How much room each of rows one under another (`frames`, in order) takes:
/// from its top to the next one's (what lies between, the list's spacing,
/// goes with it); the last one its height and the same spacing.
func liftPitches(_ frames: [CGRect]) -> [CGFloat] {
    guard let first = frames.first else { return [] }
    let gap = frames.count > 1 ? max(0, frames[1].minY - first.maxY) : 0
    return frames.indices.map { i in
        i + 1 < frames.count ? frames[i + 1].minY - frames[i].minY : frames[i].height + gap
    }
}

