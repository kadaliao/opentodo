// A task's right-click (macOS) / long-press (iOS) menu and its swipe
// actions, as `showTaskMenu` in task_actions.dart: 完成, 开始专注, 拆成子任务
// (the AI assistant), the date shortcuts (今天 / 明天 / 下周一 / 选择日期… /
// 清除日期 / 跳过此次), the priorities, 置顶, 移到清单, 标签, 复制 (its text), 创建副本,
// 删除. A trashed task offers 恢复 and 永久删除 only. The same menu is the detail's “更多”.
//
// On a task that is one of several picked (多选), the menu is
// `PickedTasksMenu`: what it sets, it sets for all of them.

import OpenTodoAssistant
import OpenTodoDomain
import SwiftUI

struct TaskMenu: View {
    @Environment(AppModel.self) private var model
    var task: TodoTask
    /// The detail's 更多: this task's own menu, whatever is picked.
    var alone = false

    var body: some View {
        if !alone, let picked = model.picked(with: task) {
            PickedTasksMenu(picked: picked)
        } else if task.trashedAt != nil {
            Button("恢复", systemImage: "arrow.uturn.backward") { model.run { await model.restore(task) } }
            Button("永久删除", systemImage: "trash.slash", role: .destructive) { model.run { await model.purge(task) } }
        } else {
            let open = task.status == .open
            Button(open ? "完成" : "标记为未完成", systemImage: open ? "checkmark.circle" : "circle") {
                model.run { await model.setDone(task, open) }
            }
            StartFocusButton(task: task)
            SplitTaskButton(task: task)
            Section {
                ControlGroup {
                    Button("今天", systemImage: "sun.max") { model.run { await model.setQuickDate(task, .today) } }
                    Button("明天", systemImage: "sunrise") { model.run { await model.setQuickDate(task, .tomorrow) } }
                    Button("下周一", systemImage: "calendar.badge.plus") { model.run { await model.setQuickDate(task, .nextWeek) } }
                }
                Button("选择日期…", systemImage: "calendar") { model.present.schedule = ScheduleRequest(taskId: task.id) }
                if task.dueDate != nil {
                    Button("清除日期", systemImage: "calendar.badge.minus") { model.run { await model.setQuickDate(task, .none) } }
                }
                if task.repeatRule != nil && task.dueDate != nil && open {
                    Button("跳过此次", systemImage: "forward.end") { model.run { await model.skip(task) } }
                }
            }
            Section {
                Menu("优先级", systemImage: "flag") {
                    Picker("优先级", selection: Binding(get: { task.priority }, set: { p in
                        model.run { try await model.repo.setPriority(task.id, p) }
                    })) {
                        ForEach(Priority.allCases.reversed(), id: \.self) { p in
                            Text(priorityName(p)).tag(p)
                        }
                    }
                    .pickerStyle(.inline)
                }
                Menu("移到清单", systemImage: "folder") {
                    Picker("移到清单", selection: Binding(get: { task.listId }, set: { id in
                        model.run { try await model.repo.moveToList(task.id, id) }
                    })) {
                        Text("📥 收集箱").tag(inboxListId)
                        ForEach(model.lists) { l in
                            listMenuLabel(l).tag(l.id)
                        }
                    }
                    .pickerStyle(.inline)
                }
                Menu("标签", systemImage: "number") {
                    ForEach(Array(Set(model.tags + task.tags)).sorted(), id: \.self) { tag in
                        Toggle(tag, isOn: Binding(get: { task.tags.contains(tag) }, set: { _ in
                            model.run { await model.toggleTag(task, tag) }
                        }))
                    }
                    Divider()
                    Button("新标签…", systemImage: "plus") { model.askNewTag(task) }
                }
                if open {
                    Button(task.pinnedAt == nil ? "置顶" : "取消置顶", systemImage: task.pinnedAt == nil ? "pin" : "pin.slash") {
                        model.run { try await model.repo.setPinned(task.id, task.pinnedAt == nil) }
                    }
                }
            }
            Section {
                Button("多选", systemImage: "checklist") { model.selection.start(task.id) }
                Button("复制", systemImage: "doc.on.doc") { model.copy(task) }
                Button("创建副本", systemImage: "plus.square.on.square") { model.run { await model.duplicate(task) } }
                Button("删除", systemImage: "trash", role: .destructive) { model.run { await model.trash(task) } }
            }
        }
    }
}

/// The menu of a picked task while several are picked: each item does to
/// all of them what the batch panel's does (`BatchSelection`, run by
/// `performBatch`) — a date keeps each task's own time, a tick is shown
/// only for what they all share, tags show a dash when only some have
/// them. What is one task's own business (开始专注, 拆成子任务, 跳过此次,
/// 创建副本) isn't here.
struct PickedTasksMenu: View {
    @Environment(AppModel.self) private var model
    var picked: BatchSelection

    private func perform(_ action: BatchAction) {
        model.run { await model.performBatch(action) }
    }

    var body: some View {
        Section("已选择 \(picked.count) 项") {
            Button("完成", systemImage: "checkmark.circle") { perform(picked.complete) }
                .disabled(picked.open.isEmpty)
        }
        Section {
            ControlGroup {
                Button("今天", systemImage: "sun.max") { perform(picked.setDue(.today, today: model.today)) }
                Button("明天", systemImage: "sunrise") { perform(picked.setDue(.tomorrow, today: model.today)) }
                Button("下周一", systemImage: "calendar.badge.plus") { perform(picked.setDue(.nextWeek, today: model.today)) }
            }
            Button("选择日期…", systemImage: "calendar") {
                model.present.batchDay = BatchDayRequest(taskIds: Set(picked.ids))
            }
            if picked.hasDue {
                Button("清除日期", systemImage: "calendar.badge.minus") { perform(picked.setDue(.none, today: model.today)) }
            }
        }
        Section {
            Menu("优先级", systemImage: "flag") {
                ForEach(Priority.allCases.reversed(), id: \.self) { p in
                    Toggle(priorityName(p), isOn: Binding(get: { picked.priority == p }, set: { _ in
                        perform(picked.setPriority(p))
                    }))
                }
            }
            Menu("移到清单", systemImage: "folder") {
                Toggle("📥 收集箱", isOn: inList(inboxListId))
                ForEach(model.lists) { l in
                    Toggle(isOn: inList(l.id)) { listMenuLabel(l) }
                }
            }
            Menu("标签", systemImage: "number") {
                ForEach(Array(Set(model.tags + picked.tags)).sorted(), id: \.self) { tag in
                    // One switch per task: ticked when all have the tag, a
                    // dash when some do; a click puts it on all, or takes
                    // it off all when all had it.
                    Toggle(tag, sources: picked.tasks.map { has(tag, $0) }, isOn: \.self)
                }
                Divider()
                Button("新标签…", systemImage: "plus") { model.askNewTag(picked.tasks) }
            }
            if !picked.open.isEmpty {
                Button(picked.allPinned ? "取消置顶" : "置顶", systemImage: picked.allPinned ? "pin.slash" : "pin") {
                    perform(picked.togglePin)
                }
            }
        }
        Section {
            Button("取消选择", systemImage: "xmark") { model.selection.clear() }
            Button("复制标题", systemImage: "doc.on.doc") {
                copyText(picked.titlesText)
                perform(.copiedTitles(count: picked.tasks.count))
            }
            Button("删除", systemImage: "trash", role: .destructive) { perform(picked.trash) }
        }
    }

    private func inList(_ id: String) -> Binding<Bool> {
        Binding(get: { picked.listId == id }, set: { _ in perform(picked.move(to: id)) })
    }

    private func has(_ tag: String, _ task: TodoTask) -> Binding<Bool> {
        Binding(get: { task.tags.contains(tag) }, set: { on in
            if on != task.tags.contains(tag) { model.run { await model.toggleTag(task, tag) } }
        })
    }
}

/// 拆成子任务: the assistant (fast model), on this task, gives the steps
/// as a suggestion card. Not while the assistant is off.
struct SplitTaskButton: View {
    @Environment(AppModel.self) private var model
    @AppStorage(AIPrefs.enabled) private var assistantOn = true
    var task: TodoTask

    var body: some View {
        if assistantOn && task.status == .open {
            Button("拆成子任务", systemImage: "list.bullet.indent") {
                let request = PlanRequests.split(task.title)
                model.assistant.ask(request.sent, shown: request.shown, taskId: task.id)
            }
        }
    }
}

/// iOS swipes: from the leading edge 完成 (or 恢复 in the trash); from the
/// trailing edge 删除 (永久删除), 置顶 and 明天.
struct TaskSwipeActions: ViewModifier {
    @Environment(AppModel.self) private var model
    var task: TodoTask

    func body(content: Content) -> some View {
        #if os(iOS)
        content
            .swipeActions(edge: .leading) {
                if task.trashedAt != nil {
                    Button("恢复", systemImage: "arrow.uturn.backward") { model.run { await model.restore(task) } }
                        .tint(Palette.accent)
                } else {
                    let open = task.status == .open
                    Button(open ? "完成" : "未完成", systemImage: open ? "checkmark" : "arrow.uturn.backward") {
                        model.run { await model.setDone(task, open) }
                    }
                    .tint(Palette.accent)
                }
            }
            .swipeActions(edge: .trailing) {
                if task.trashedAt != nil {
                    Button("永久删除", systemImage: "trash.slash", role: .destructive) { model.run { await model.purge(task) } }
                } else {
                    Button("删除", systemImage: "trash", role: .destructive) { model.run { await model.trash(task) } }
                    if task.status == .open {
                        Button(task.pinnedAt == nil ? "置顶" : "取消置顶", systemImage: task.pinnedAt == nil ? "pin" : "pin.slash") {
                            model.run { try await model.repo.setPinned(task.id, task.pinnedAt == nil) }
                        }
                        .tint(.orange)
                        Button("明天", systemImage: "sunrise") { model.run { await model.setQuickDate(task, .tomorrow) } }
                            .tint(.indigo)
                    }
                }
            }
        #else
        content
        #endif
    }
}
