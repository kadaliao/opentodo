// ListGuess (自动归类 in 收集箱's quick add). New in the Swift version.

import Foundation
import Testing
@testable import OpenTodoDomain

@Suite("ListGuess")
struct ListGuessTests {
    /// 购物 and 工作 with enough history; 读书 with too little.
    static let history: [TodoTask] = {
        var tasks: [TodoTask] = []
        func add(_ list: String, _ titles: [String], tags: [String] = []) {
            for t in titles { tasks.append(TodoTask(id: "\(list)-\(t)", listId: list, title: t, tags: tags)) }
        }
        add("L-shop", ["买牛奶", "买鸡蛋", "买面包", "买苹果", "买酸奶", "买洗衣液", "超市买纸巾"], tags: ["购物"])
        add("L-work", ["写周报", "开周会", "回复客户邮件", "准备周会材料", "写季度总结", "整理会议纪要", "Review PR"], tags: ["工作"])
        add("L-read", ["读三体", "读算法导论"])
        add(inboxListId, ["随便记一下", "想想周末去哪", "打电话给妈妈"])
        return tasks
    }()

    @Test func words() {
        #expect(guessWords("买牛奶").map(\.word) == ["买", "牛", "奶", "买牛", "牛奶"])
        #expect(guessWords("review pr 2026").map(\.word) == ["review", "pr"])
        #expect(guessWords("周报 v2").map(\.word) == ["周", "报", "周报", "v2"])
        #expect(guessWords("买牛奶").first?.weight == ListGuessIndex.characterWeight)
    }

    @Test func guesses() {
        let index = ListGuessIndex(Self.history)
        let milk = index.guess("买橙子")
        #expect(milk.list?.key == "L-shop")
        #expect((milk.list?.confidence ?? 0) >= 0.6)
        #expect(milk.tags.map(\.key) == ["购物"])
        #expect(index.guess("写下周的周报").list?.key == "L-work")
        #expect(index.guess("周会议程").list?.key == "L-work")
        #expect(index.guess("Review the PR").list?.key == "L-work")
    }

    @Test("no guess: unknown words, too few samples, 收集箱, or not sure enough")
    func noGuess() {
        let index = ListGuessIndex(Self.history)
        #expect(index.guess("学吉他").isEmpty)
        // 读书 has only 2 tasks.
        #expect(index.guess("读红楼梦").list == nil)
        // Most like 收集箱's own tasks: no list.
        #expect(index.guess("打电话给爸爸").list == nil)
        // An impossible threshold.
        #expect(index.guess("买橙子", threshold: 1.01).isEmpty)
        #expect(ListGuessIndex([]).guess("买橙子").isEmpty)
        #expect(index.guess("").isEmpty)
    }

    @Test("a repeating task's copies count once; deleted tasks not at all")
    func dedupe() {
        var tasks = Self.history
        for i in 0..<50 { tasks.append(TodoTask(id: "copy\(i)", listId: "L-read", title: "背单词", status: .done)) }
        tasks.append(TodoTask(id: "gone", listId: "L-read", title: "买书", deletedAt: 1))
        let index = ListGuessIndex(tasks)
        // 读书 has 3 distinct tasks now: still too few.
        #expect(index.guess("背单词").list == nil)
        #expect(index.guess("买书").list?.key == "L-shop")
    }

    @Test("fast: thousands of tasks, a guess well under a millisecond")
    func fast() {
        var tasks: [TodoTask] = []
        let words = ["报告", "会议", "邮件", "客户", "代码", "测试", "超市", "水果", "蔬菜", "运动", "跑步", "医院", "孩子", "学校"]
        for i in 0..<5000 {
            let title = words[i % words.count] + words[(i * 7) % words.count] + "\(i)"
            tasks.append(TodoTask(id: "t\(i)", listId: "L\(i % 12)", title: title, tags: ["tag\(i % 9)"]))
        }
        let clock = ContinuousClock()
        var index: ListGuessIndex?
        let build = clock.measure { index = ListGuessIndex(tasks) }
        let guesses = clock.measure { for _ in 0..<1000 { _ = index!.guess("客户会议报告整理") } }
        #expect(build < .seconds(2))
        // 1000 guesses: well under a second even in a debug build.
        #expect(guesses < .seconds(1))
    }
}
