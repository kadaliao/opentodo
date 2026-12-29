import OpenTodoDomain
import Testing

struct TaskTextTests {
    @Test func theTitleAloneWithoutNotes() {
        #expect(taskText(TodoTask(id: "a", title: "买牛奶", dueDate: Day(2026, 11, 26), tags: ["生活"])) == "买牛奶")
    }

    @Test func theNotesFollowOnTheNextLine() {
        #expect(taskText(TodoTask(id: "a", title: "买牛奶", content: "两盒，低脂")) == "买牛奶\n两盒，低脂")
        #expect(taskText(TodoTask(id: "a", title: "买牛奶", content: "两盒\n\n低脂")) == "买牛奶\n两盒\n\n低脂")
    }

    @Test func noTitleLeavesNoEmptyLine() {
        #expect(taskText(TodoTask(id: "a", title: "", content: "两盒，低脂")) == "两盒，低脂")
        #expect(taskText(TodoTask(id: "a", title: "")) == "")
    }
}
