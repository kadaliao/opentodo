// Tag input and renaming:
// - `tagsTyped`: one tag or several at once ("工作 紧急", "#工作 #紧急",
//   "工作，紧急、家") for 添加标签 / 新标签. Spaces, commas, 、, ; and #
//   all separate tags (a tag can't hold a space: quick add's `#tag` ends at
//   one too). A tag typed like one already in use but in other case
//   (`opentodo` for OpenTodo) is taken as that one; each tag once, in the
//   order typed.
// - `replacingTag` and `resolveTagRename`: renaming a tag across tasks and
//   filters, merging when the target matches another existing tag.
// (MyGo's domain/tag_input.go.)

import Foundation

private let tagSeparators = CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "#,，、;；"))

public func tagsTyped(_ text: String, known: [String] = []) -> [String] {
    var out: [String] = []
    for part in text.components(separatedBy: tagSeparators) where !part.isEmpty {
        let tag = known.first { $0.caseInsensitiveCompare(part) == .orderedSame } ?? part
        if !out.contains(tag) { out.append(tag) }
    }
    return out
}

/// Replaces `old` with `new` in `tags`, keeping its place and dropping any
/// duplicate that results (merging `old` into `new` when a task has both).
/// Leaves `tags` untouched when `old` isn't there, is empty, or equals `new`.
public func replacingTag(_ tags: [String], _ old: String, with new: String) -> [String] {
    guard !old.isEmpty, !new.isEmpty, old != new, tags.contains(old) else { return tags }
    var out: [String] = []
    for tag in tags {
        let next = tag == old ? new : tag
        if !out.contains(next) { out.append(next) }
    }
    return out
}

/// What renaming a tag to what the person typed resolves to.
public enum TagRename: Sendable, Hashable {
    /// Blank, or contains a separator (space, comma, 、, ;, #).
    case invalid
    /// The same name as before: nothing to do.
    case unchanged
    /// Rename to `to` (`merged`: `to` is another existing tag, adopting its
    /// casing if it differed only in case).
    case rename(to: String, merged: Bool)
}

/// Validates and resolves `text` when renaming `old`, given the tags
/// already in use (`known`). Trims surrounding whitespace and a leading `#`,
/// requires a single tag without separators, allows changing `old`'s own
/// case, and adopts another existing tag's casing when only case differs.
public func resolveTagRename(_ text: String, from old: String, known: [String] = []) -> TagRename {
    guard !old.isEmpty else { return .invalid }
    let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
    let candidate = trimmed.hasPrefix("#") ? String(trimmed.dropFirst()) : trimmed
    guard !candidate.isEmpty, candidate.rangeOfCharacter(from: tagSeparators) == nil else { return .invalid }
    if candidate == old { return .unchanged }
    if let existing = known.first(where: { $0 != old && $0 == candidate })
        ?? known.first(where: { $0 != old && $0.caseInsensitiveCompare(candidate) == .orderedSame }) {
        return .rename(to: existing, merged: true)
    }
    return .rename(to: candidate, merged: false)
}
