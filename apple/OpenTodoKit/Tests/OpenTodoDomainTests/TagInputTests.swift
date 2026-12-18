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
}
