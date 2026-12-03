import Testing
@testable import OpenTodoUI

@Test(arguments: SystemDebugState.allCases)
func systemRoutes(_ state: SystemDebugState) {
    #expect(DebugRoute("system:\(state.rawValue)") == .system(state.rawValue))
    #expect(DebugRoute("system:\(state.rawValue)")?.text == "system:\(state.rawValue)")
}

#if os(macOS)
import OpenTodoSystem

@Test func hotKeyProblemsSayWhatWentWrong() {
    #expect(hotKeyProblem(.registered) == nil)
    #expect(hotKeyProblem(.off) == nil)
    #expect(hotKeyProblem(.taken) == "这个快捷键被别的应用占用了，换一个试试")
    #expect(hotKeyProblem(.duplicate) == "和快速添加的快捷键重复，换一个试试")
}
#endif
