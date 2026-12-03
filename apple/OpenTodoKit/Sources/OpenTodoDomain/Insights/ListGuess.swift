// Guessing the list and tags of a task typed into 收集箱 from the words of
// its title (自动归类: “买橙子” → 购物), on the device, without a model.
// Build an index from past tasks once (it takes a few milliseconds for
// thousands), then each guess is a handful of dictionary lookups.
//
//     let index = ListGuessIndex(data.tasks)
//     if let g = index.guess("买橙子"), let list = g.list { … list.id, list.confidence … }
//     g.tags        // [ScoredKey(key: "购物", confidence: 0.8)]
//
// Words: Chinese is cut into overlapping pairs of characters (二元组:
// 买牛奶 → 买牛、牛奶), each character also counting as a weaker word on its
// own (so 买橙子 still finds 买 when no pair was seen); letters and digits
// are cut into words (lowercased).
//
// Each word votes for the lists (tags) of the past tasks it appears in:
// the share of those tasks in each list, smoothed toward the overall
// shares, weighted by how rare the word is (common words say little). The
// confidence of a list is its share of the votes (0…1). No guess below
// `threshold`, for lists or tags with fewer than `minimumSamples` past
// tasks, or for 收集箱 itself (the place it is already going). A title and
// list seen many times (a repeating task's finished copies) counts once.

import Foundation

public struct ScoredKey: Sendable, Hashable {
    /// A list id, or a tag.
    public var key: String
    public var confidence: Double

    public init(key: String, confidence: Double) {
        self.key = key
        self.confidence = confidence
    }
}

public struct ListGuessResult: Sendable, Hashable {
    /// The list, when sure enough.
    public var list: ScoredKey?
    /// Tags sure enough, most sure first.
    public var tags: [ScoredKey]

    public var isEmpty: Bool { list == nil && tags.isEmpty }
}

public struct ListGuessIndex: Sendable {
    struct WordStats: Sendable {
        var tasks = 0
        var lists: [String: Int] = [:]
        var tags: [String: Int] = [:]
    }

    /// Words of a single character count this much of a pair.
    static let characterWeight = 0.3
    /// Pseudo-count pulling a word's shares toward the overall shares.
    static let smoothing = 1.0

    private(set) var words: [String: WordStats] = [:]
    private(set) var listCounts: [String: Int] = [:]
    private(set) var tagCounts: [String: Int] = [:]
    /// Lowercased tag → as first written.
    private(set) var tagNames: [String: String] = [:]
    private(set) var total = 0
    public let minimumSamples: Int

    /// From `tasks`: every task not deleted (finished and trashed ones
    /// too: they still say where such tasks go), each title-and-list once.
    public init(_ tasks: [TodoTask], minimumSamples: Int = 5) {
        self.minimumSamples = minimumSamples
        var seen = Set<String>()
        for t in tasks where t.deletedAt == nil {
            let title = t.title.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            guard !title.isEmpty, seen.insert(t.listId + "\u{1}" + title).inserted else { continue }
            total += 1
            listCounts[t.listId, default: 0] += 1
            let tags = Set(t.tags.map { $0.lowercased() })
            for tag in t.tags where tagNames[tag.lowercased()] == nil { tagNames[tag.lowercased()] = tag }
            for tag in tags { tagCounts[tag, default: 0] += 1 }
            for w in Set(guessWords(title).map(\.word)) {
                var s = words[w] ?? WordStats()
                s.tasks += 1
                s.lists[t.listId, default: 0] += 1
                for tag in tags { s.tags[tag, default: 0] += 1 }
                words[w] = s
            }
        }
    }

    /// The list and tags for a new task called `title`; empty when nothing
    /// is sure enough.
    public func guess(_ title: String, threshold: Double = 0.6) -> ListGuessResult {
        let found = guessWords(title.lowercased()).compactMap { w in words[w.word].map { (w.weight, $0) } }
        guard total > 0, !found.isEmpty else { return ListGuessResult(list: nil, tags: []) }

        var listVotes: [String: Double] = [:]
        var tagVotes: [String: Double] = [:]
        var weightSum = 0.0
        let n = Double(total)
        for (wordWeight, s) in found {
            let idf = log((n + 1) / (Double(s.tasks) + 0.5))
            guard idf > 0 else { continue }
            let w = wordWeight * idf
            weightSum += w
            let df = Double(s.tasks)
            for (list, all) in listCounts {
                let p = (Double(s.lists[list] ?? 0) + Self.smoothing * Double(all) / n) / (df + Self.smoothing)
                listVotes[list, default: 0] += w * p
            }
            for (tag, all) in tagCounts where all >= minimumSamples {
                let p = (Double(s.tags[tag] ?? 0) + Self.smoothing * Double(all) / n) / (df + Self.smoothing)
                tagVotes[tag, default: 0] += w * p
            }
        }
        guard weightSum > 0 else { return ListGuessResult(list: nil, tags: []) }

        var list: ScoredKey?
        if let best = listVotes.max(by: { a, b in a.value != b.value ? a.value < b.value : a.key > b.key }) {
            let confidence = best.value / weightSum
            if best.key != inboxListId, (listCounts[best.key] ?? 0) >= minimumSamples, confidence >= threshold {
                list = ScoredKey(key: best.key, confidence: confidence)
            }
        }
        var tags: [ScoredKey] = []
        for (tag, votes) in tagVotes where votes / weightSum >= threshold {
            tags.append(ScoredKey(key: tagNames[tag] ?? tag, confidence: votes / weightSum))
        }
        tags.sort { a, b in a.confidence != b.confidence ? a.confidence > b.confidence : a.key < b.key }
        return ListGuessResult(list: list, tags: tags)
    }
}

/// The words of `text` (already lowercased) with their weights: pairs of
/// Chinese characters (1), single Chinese characters (`characterWeight`),
/// runs of letters or digits (1).
func guessWords(_ text: String) -> [(word: String, weight: Double)] {
    var out: [(String, Double)] = []
    var han: [Character] = []
    var latin = ""
    func flushHan() {
        for c in han { out.append((String(c), ListGuessIndex.characterWeight)) }
        if han.count >= 2 { for i in 0..<(han.count - 1) { out.append((String(han[i...i + 1]), 1)) } }
        han = []
    }
    func flushLatin() {
        // Numbers (dates, amounts) say nothing about where a task goes.
        if !latin.isEmpty, !latin.allSatisfy(\.isNumber) { out.append((latin, 1)) }
        latin = ""
    }
    for c in text {
        if isHan(c) {
            flushLatin()
            han.append(c)
        } else if c.isLetter || c.isNumber {
            flushHan()
            latin.append(c)
        } else {
            flushHan()
            flushLatin()
        }
    }
    flushHan()
    flushLatin()
    return out
}

private func isHan(_ c: Character) -> Bool {
    guard let s = c.unicodeScalars.first else { return false }
    switch s.value {
    case 0x3400...0x4DBF, 0x4E00...0x9FFF, 0xF900...0xFAFF, 0x20000...0x2FA1F: return true
    default: return false
    }
}
