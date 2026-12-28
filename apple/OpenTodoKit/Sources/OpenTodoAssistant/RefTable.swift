// Short numbers for what the model talks about: tasks `t1`, `t2` …, lists
// `l1` …, sections `s1` …, filters `f1` …, subtasks `c1` …, habits `h1` …,
// countdowns `d1` …, each standing
// for a UUID. Short ids cost fewer tokens than UUIDs and the model can't
// copy them wrong. A ref stays the same for the whole conversation
// (`AssistantSession`), so “the second one” a turn ago is still `t2`.
// 收集箱 is always `inbox`.
//
//     var refs = RefTable()
//     refs.ref(.task, id)          // "t1" (the same every time)
//     refs.id("t1", .task)         // id
//
// `RefTable(plain: true)`'s refs are the ids themselves: an agent outside
// the app (`ExternalTools.swift`) keeps them longer than any conversation,
// and a short ref handed out before a restart could stand for another task
// after it.

import OpenTodoDomain

public struct RefTable: Sendable, Hashable {
    public enum Kind: String, Sendable, Hashable, CaseIterable {
        case task = "t", list = "l", section = "s", filter = "f", subtask = "c", habit = "h", countdown = "d"
    }

    private var refsById: [String: String] = [:]
    private var idsByRef: [String: String] = [:]
    private var counts: [Kind: Int] = [:]
    /// The refs are the ids themselves.
    private let plain: Bool

    /// `plain`: the refs are the ids themselves. `id` knows none of them,
    /// so whoever looks a ref up falls back to matching ids.
    public init(plain: Bool = false) { self.plain = plain }

    /// `id`'s ref, given one if it has none yet.
    public mutating func ref(_ kind: Kind, _ id: String) -> String {
        if plain || kind == .list && id == inboxListId { return id }
        if let r = refsById[key(kind, id)] { return r }
        let n = (counts[kind] ?? 0) + 1
        counts[kind] = n
        let r = "\(kind.rawValue)\(n)"
        refsById[key(kind, id)] = r
        idsByRef[r] = id
        return r
    }

    /// `id`'s ref if it has one.
    public func existingRef(_ kind: Kind, _ id: String) -> String? {
        if kind == .list && id == inboxListId { return inboxListId }
        return refsById[key(kind, id)]
    }

    /// The id `ref` stands for (`t3`, `T3`, ` t3 `); nil if it isn't one of
    /// `kind`'s refs.
    public func id(_ ref: String, _ kind: Kind) -> String? {
        let r = ref.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if kind == .list && (r == inboxListId || r == "收集箱") { return inboxListId }
        guard r.hasPrefix(kind.rawValue) else { return nil }
        return idsByRef[r]
    }

    public var isEmpty: Bool { idsByRef.isEmpty }

    private func key(_ kind: Kind, _ id: String) -> String { kind.rawValue + ":" + id }
}
