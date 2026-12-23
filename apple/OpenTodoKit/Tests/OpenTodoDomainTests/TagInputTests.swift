import OpenTodoDomain
import Testing

struct TagInputTests {
    @Test func oneOrSeveral() {
        #expect(tagsTyped("工作") == ["工作"])
        #expect(tagsTyped("  #工作  ") == ["工作"])
        #expect(tagsTyped("工作 紧急") == ["工作", "紧急"])
        #expect(tagsTyped("#工作 #紧急") == ["工作", "紧急"])
        #expect(tagsTyped("#工作#紧急") == ["工作", "紧急"])
        #expect(tagsTyped("工作，紧急、家;读书,运动；出行") == ["工作", "紧急", "家", "读书", "运动", "出行"])
        #expect(tagsTyped("工作\n紧急\t家") == ["工作", "紧急", "家"])
    }

    @Test func nothingTyped() {
        #expect(tagsTyped("") == [])
        #expect(tagsTyped(" # ，、 ") == [])
    }

    @Test func knownTagsKeepTheirCaseAndEachComesOnce() {
        #expect(tagsTyped("opentodo 工作 OPENTODO", known: ["OpenTodo"]) == ["OpenTodo", "工作"])
        #expect(tagsTyped("工作 工作 #工作") == ["工作"])
    }

    @Test func replacingTagKeepsPositionAndDeduplicates() {
        #expect(replacingTag(["工作", "出行"], "工作", with: "公司") == ["公司", "出行"])
        #expect(replacingTag(["出行", "工作"], "工作", with: "公司") == ["出行", "公司"])
        #expect(replacingTag(["工作", "公司"], "工作", with: "公司") == ["公司"])
        #expect(replacingTag(["公司", "工作"], "工作", with: "公司") == ["公司"])
        #expect(replacingTag(["出行", "工作", "生活", "公司"], "工作", with: "公司") == ["出行", "公司", "生活"])
        #expect(replacingTag(["出行", "公司", "生活", "工作"], "工作", with: "公司") == ["出行", "公司", "生活"])
        #expect(replacingTag(["work", "home"], "work", with: "Work") == ["Work", "home"])
        #expect(replacingTag(["出行"], "工作", with: "公司") == ["出行"])
        #expect(replacingTag([], "工作", with: "公司") == [])
        #expect(replacingTag(["工作", "出行"], "工作", with: "工作") == ["工作", "出行"])
    }

    @Test func resolveTagRenameValidatesAndDetectsMerge() {
        let known = ["work", "Home", "出行"]
        // Plain rename, trimming whitespace and a leading #.
        #expect(resolveTagRename("公司", from: "work", known: known) == .rename(to: "公司", merged: false))
        #expect(resolveTagRename("  #公司  ", from: "work", known: known) == .rename(to: "公司", merged: false))
        // Changing its own case is allowed and is not a merge.
        #expect(resolveTagRename("Work", from: "work", known: known) == .rename(to: "Work", merged: false))
        #expect(resolveTagRename("#WORK", from: "work", known: known) == .rename(to: "WORK", merged: false))
        // Matching another existing tag (exact or differing only in case) adopts its casing and merges.
        #expect(resolveTagRename("Home", from: "work", known: known) == .rename(to: "Home", merged: true))
        #expect(resolveTagRename("home", from: "work", known: known) == .rename(to: "Home", merged: true))
        #expect(resolveTagRename(" #HOME ", from: "work", known: known) == .rename(to: "Home", merged: true))
        // Unchanged does nothing, even if another case variant also exists.
        #expect(resolveTagRename("work", from: "work", known: known) == .unchanged)
        #expect(resolveTagRename(" #work ", from: "work", known: ["work", "Work"]) == .unchanged)
        #expect(resolveTagRename("Work", from: "work", known: ["work", "Work"]) == .rename(to: "Work", merged: true))
        // Blank or containing any separator is invalid.
        for bad in ["", "   ", "#", " # ", "##工作", "# 工作", "工作 紧急", "工作,紧急", "工作，紧急", "工作、紧急", "工作;紧急", "工作；紧急", "工作#紧急", "工作#", "工作\n紧急", "工作\t紧急"] {
            #expect(resolveTagRename(bad, from: "work", known: known) == .invalid, "expected invalid for \(bad)")
        }
    }
}
