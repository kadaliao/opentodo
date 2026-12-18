// What was typed into 添加标签 / 新标签: one tag or several at once
// ("工作 紧急", "#工作 #紧急", "工作，紧急、家"). Spaces, commas, 、, ;
// and # all separate tags (a tag can't hold a space: quick add's `#tag`
// ends at one too). A tag typed like one already in use but in other case
// (`opentodo` for OpenTodo) is taken as that one; each tag once, in the
// order typed. (MyGo's domain.TagsTyped.)

import Foundation

public func tagsTyped(_ text: String, known: [String] = []) -> [String] {
    let separators = CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "#,，、;；"))
    var out: [String] = []
    for part in text.components(separatedBy: separators) where !part.isEmpty {
        let tag = known.first { $0.caseInsensitiveCompare(part) == .orderedSame } ?? part
        if !out.contains(tag) { out.append(tag) }
    }
    return out
}
