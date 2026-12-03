// The App Shortcuts Siri and the Shortcuts app offer without any setup
// (the intents are in Intents/, shared with the widget extension, and in
// AssistantIntent.swift; this provider belongs to the app alone). A phrase
// can't carry free text, so “用 OpenTodo 记一下” has Siri ask what to note.
// The system allows 10 App Shortcuts and 1,000 phrases in all.

import AppIntents

struct OpenTodoShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: AssistantCommandIntent(),
            phrases: [
                "用\(.applicationName)记一下",
                "用\(.applicationName)记个事",
                "\(.applicationName)记一下",
                "让\(.applicationName)帮我记一下",
                "让\(.applicationName)帮我",
                "告诉\(.applicationName)",
                "和\(.applicationName)说",
            ],
            shortTitle: "记一下",
            systemImageName: "sparkles"
        )
        AppShortcut(
            intent: AddTaskIntent(),
            phrases: [
                "用\(.applicationName)添加任务",
                "在\(.applicationName)里添加任务",
                "\(.applicationName)添加任务",
            ],
            shortTitle: "添加任务",
            systemImageName: "plus.circle"
        )
        AppShortcut(
            intent: OpenListIntent(),
            phrases: [
                "用\(.applicationName)打开\(\.$list)",
                "在\(.applicationName)里打开\(\.$list)",
            ],
            shortTitle: "打开清单",
            systemImageName: "list.bullet"
        )
    }
}
