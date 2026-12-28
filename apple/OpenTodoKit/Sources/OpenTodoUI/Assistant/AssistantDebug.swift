// `-OTOpen assistant:<state>` (debug builds): the assistant's panel in a
// given state, for screenshots. A scripted model stands in for the real one
// (`ScriptedLLMClient`: no network), on the window's own database (the
// scripts' temporary one, with `-OTSeed demo`), so the cards show real rows.
//
//     assistant:idle        the panel, empty, over 工作 with 3 tasks picked
//                           (what is typed gets the result's answer)
//     assistant:listening   listening, the words coming in (a fake recogniser)
//     assistant:thinking    a step done, waiting for the model
//     assistant:result      tasks made and changed, the card, 接着做
//     assistant:single      one task made in 收集箱: a short card (iOS: a
//                           sheet much lower than full height); what's
//                           typed next makes one more
//     assistant:confirm     moving 工作's tasks: the confirmation card
//     assistant:question    which one did you mean?
//     assistant:error       offline: the words kept in 收集箱
//     assistant:consent     the first command through the server: the
//                           consent sheet (iOS) / box (Mac); 同意 runs the
//                           result's script (agreeing is kept in memory)
//     assistant:bar         (iOS) just the bar above the tab bar
//     assistant:hold        (iOS) the bar while holding to talk
//     assistant:settings    设置 → AI 助手 (macOS: the 设置 window's tab,
//                           as settings:assistant; shoot it with
//                           OT_SHOT_WINDOW=settings OT_MAC_METHOD=app)
//     assistant:plan        今天 with the 今日计划 card
//     assistant:plan-detail the same with 写第四季度工作总结's detail open
//                           (the website's main shot, on a Mac)
//     assistant:planned     帮我排一下's suggestion card
//                           (these two and review[:ai]: Review/ReviewDebug.swift)
//
// The scripted client is also what the tests drive `AssistantModel` with.

import Foundation
import OpenTodoAssistant
import OpenTodoData
import OpenTodoDomain
import Synchronization
import SwiftUI

/// Answers each request with the next step of a script.
public nonisolated final class ScriptedLLMClient: LLMClient {
    public enum Step: Sendable {
        case events([LLMEvent])
        case fail(AssistantError)
        /// Worked out from the request (the refs earlier results gave).
        case respond(@Sendable (LLMRequest) -> [LLMEvent])
        /// Never answers (until cancelled).
        case hang

        var hangs: Bool { if case .hang = self { true } else { false } }
    }

    private let state: Mutex<(steps: [Step], requests: [LLMRequest])>
    private let fallback: Step
    /// Seconds each reply waits before it starts, its words then coming a
    /// few characters at a time, as a real model's do (`-OTScriptLatency`);
    /// 0: all at once.
    private let latency: Double

    public init(_ steps: [Step], fallback: Step = .events([.text("好的。"), .finished("stop")]), latency: Double = 0) {
        state = Mutex((steps, []))
        self.fallback = fallback
        self.latency = latency
    }

    /// `-OTScriptLatency <seconds>` (debug routes): replies as slow as a
    /// real model's, to see the panel while it waits and as words stream.
    static var launchLatency: Double { UserDefaults.standard.double(forKey: "OTScriptLatency") }

    public var requests: [LLMRequest] { state.withLock { $0.requests } }

    public func stream(_ request: LLMRequest) -> AsyncThrowingStream<LLMEvent, Error> {
        let step = state.withLock { s -> Step in
            s.requests.append(request)
            return s.steps.isEmpty ? fallback : s.steps.removeFirst()
        }
        let latency = latency
        return AsyncThrowingStream { continuation in
            if latency > 0, !step.hangs {
                let task = Task {
                    try? await Task.sleep(for: .seconds(latency))
                    let events: [LLMEvent]
                    switch step {
                    case .events(let e): events = e
                    case .respond(let make): events = make(request)
                    case .fail(let error): continuation.finish(throwing: error); return
                    case .hang: return
                    }
                    for e in events {
                        guard case .text(let text) = e else { continuation.yield(e); continue }
                        var rest = Substring(text)
                        while !rest.isEmpty {
                            continuation.yield(.text(String(rest.prefix(3))))
                            rest = rest.dropFirst(3)
                            try? await Task.sleep(for: .milliseconds(40))
                        }
                    }
                    continuation.finish()
                }
                continuation.onTermination = { _ in task.cancel() }
                return
            }
            switch step {
            case .events(let events):
                for e in events { continuation.yield(e) }
                continuation.finish()
            case .fail(let error):
                continuation.finish(throwing: error)
            case .respond(let make):
                for e in make(request) { continuation.yield(e) }
                continuation.finish()
            case .hang:
                let task = Task {
                    while !Task.isCancelled { try? await Task.sleep(for: .seconds(1)) }
                    continuation.finish(throwing: CancellationError())
                }
                continuation.onTermination = { _ in task.cancel() }
            }
        }
    }

    /// A reply calling `tool` with `arguments` (JSON).
    public static func call(_ tool: String, _ arguments: String, id: String? = nil) -> [LLMEvent] {
        [.toolCall(LLMToolCall(id: id ?? "call-\(tool)-\(UUID().uuidString.prefix(4))", name: tool, arguments: arguments))]
    }

    /// A reply that just says `text`.
    public static func say(_ text: String) -> Step { .events([.text(text), .finished("stop")]) }

    /// The `ref` an earlier tool result gave the task titled `title` (in a
    /// list of tasks found, or of changes made).
    public static func ref(titled title: String, in request: LLMRequest) -> String? {
        for message in request.messages.reversed() {
            guard case .tool(_, let content) = message, let json = JSONValue(parsing: content) else { continue }
            for key in ["tasks", "done"] {
                if let hit = (json[key]?.arrayValue ?? []).first(where: { $0["title"]?.stringValue == title }) {
                    return hit["ref"]?.stringValue
                }
            }
        }
        return nil
    }

    /// What this turn's tool results said went wrong.
    public static func toolErrors(in request: LLMRequest) -> [String] {
        turnResults(request).flatMap { json in
            (json["errors"]?.arrayValue ?? []).map { $0["error"]?.stringValue ?? $0.encoded() }
        }
    }

    /// How many changes this turn's tool results made.
    public static func doneCount(in request: LLMRequest) -> Int {
        turnResults(request).reduce(0) { $0 + ($1["done"]?.arrayValue?.count ?? 0) }
    }

    /// The tool results since the person last spoke.
    private static func turnResults(_ request: LLMRequest) -> [JSONValue] {
        var results: [JSONValue] = []
        for message in request.messages.reversed() {
            if case .user = message { break }
            if case .tool(_, let content) = message, let json = JSONValue(parsing: content) { results.append(json) }
        }
        return results
    }

    /// The `ref`s of the tasks the last tool result listed.
    public static func lastTaskRefs(_ request: LLMRequest) -> [String] {
        for message in request.messages.reversed() {
            if case .tool(_, let content) = message {
                return (JSONValue(parsing: content)?["tasks"]?.arrayValue ?? []).compactMap { $0["ref"]?.stringValue }
            }
        }
        return []
    }
}

enum AssistantDebugState: String, CaseIterable {
    case idle, listening, thinking, result, single, confirm, question, error, bar, hold, settings, plan, planned, consent
    case planDetail = "plan-detail"
}

extension AssistantModel {
    /// The scripted conversation a debug state shows, and what to say.
    static func debugScript(_ state: AssistantDebugState) -> (command: String, steps: [ScriptedLLMClient.Step])? {
        typealias C = ScriptedLLMClient
        switch state {
        case .thinking:
            return ("把工作清单里过期的任务都挪到下周五", [
                .events(C.call("find_tasks", #"{"list":["工作"],"date":["overdue"]}"#) + [.finished("tool_calls")]),
                .hang,
            ])
        case .result:
            // 明天、后天 read the same whatever day the demo data starts on,
            // so the answer, the card's rows and the toast agree.
            return ("明天下午3点和设计组开会 #工作，后天交水电费，季度总结推到后天", [
                .events(C.call("find_tasks", #"{"query":"总结"}"#) + [.finished("tool_calls")]),
                .respond { request in
                    let report = C.ref(titled: "写第四季度工作总结", in: request) ?? "t1"
                    return C.call("create_tasks", #"{"tasks":[{"title":"和设计组开会","when":"明天下午3点","tags":["工作"],"list":"工作"},{"title":"交水电费","when":"后天","list":"生活"}]}"#)
                        + C.call("update_tasks", #"{"updates":[{"task":"\#(report)","when":"后天"}]}"#)
                        + [.finished("tool_calls")]
                },
                .respond { request in
                    let meeting = C.ref(titled: "和设计组开会", in: request) ?? "t2"
                    let report = C.ref(titled: "写第四季度工作总结", in: request) ?? "t1"
                    return C.call("suggest_changes", #"""
                    {"title":"接着做","items":[
                      {"summary":"开会前 15 分钟提醒","tool":"update_tasks","arguments":{"updates":[{"task":"\#(meeting)","reminders":["提前15分钟"]}]}},
                      {"summary":"把季度总结设成高优先级","tool":"update_tasks","arguments":{"updates":[{"task":"\#(report)","priority":"high"}]}}
                    ]}
                    """#) + [.finished("tool_calls")]
                },
                .respond { request in
                    // Said from what the tools reported, not assumed.
                    let failed = C.toolErrors(in: request)
                    let text = failed.isEmpty
                        ? "好了：明天下午3点的“和设计组开会”和后天的“交水电费”已经建好，“写第四季度工作总结”推到了后天。"
                        : "有 \(failed.count) 处没改成：\(failed.joined(separator: "；"))"
                    return [.text(text), .finished("stop")]
                },
            ])
        case .single:
            // What's said next (typed in the sheet) gets one more task.
            return ("外星人 美女讲解类视频", [
                .events(C.call("create_tasks", #"{"tasks":[{"title":"外星人 美女讲解类视频"}]}"#) + [.finished("tool_calls")]),
                C.say("建好了，在收集箱。"),
                .events(C.call("create_tasks", #"{"tasks":[{"title":"外星人 美女讲解类视频 第二集"}]}"#) + [.finished("tool_calls")]),
                C.say("又建了一个。"),
            ])
        case .confirm:
            return ("把工作清单里的任务都挪到下周一", [
                .events(C.call("find_tasks", #"{"list":["工作"],"status":"open"}"#) + [.finished("tool_calls")]),
                .respond { request in
                    let updates = C.lastTaskRefs(request).map { #"{"task":"\#($0)","when":"下周一"}"# }.joined(separator: ",")
                    return C.call("update_tasks", #"{"updates":[\#(updates)]}"#) + [.finished("tool_calls")]
                },
                .respond { request in
                    let failed = C.toolErrors(in: request)
                    let moved = C.doneCount(in: request)
                    return [.text(failed.isEmpty ? "好了，\(moved) 个任务挪到了下周一。" : "挪了 \(moved) 个，有 \(failed.count) 个没挪成。"), .finished("stop")]
                },
            ])
        case .question:
            return ("周报改到明天", [
                .events(C.call("find_tasks", #"{"query":"季度"}"#) + [.finished("tool_calls")]),
                .events(C.call("ask_user", #"{"question":"你说的“周报”是哪一个？","options":["写第四季度工作总结","做季度汇报的幻灯片"]}"#)
                    + [.finished("tool_calls")]),
                C.say("好的。"),
            ])
        case .error:
            return ("下午 3:00 给王老师回电话", [.fail(.network)])
        case .idle, .consent:
            // Whatever is typed (or agreed to) gets the result's answer.
            return debugScript(.result)
        case .listening, .bar, .hold, .settings, .plan, .planned, .planDetail:
            return nil
        }
    }

    /// Puts the panel in `state` (debug routes; the window's data is in).
    func runDebug(_ state: AssistantDebugState) {
        guard let app else { return }
        if state == .plan || state == .planned || state == .planDetail {
            Task { await runPlanDebug(planned: state == .planned, detail: state == .planDetail ? "report" : nil) }
            return
        }
        // Over 工作 with three tasks picked: the context chip.
        app.switchTo(.tasks)
        app.select(.list("work"))
        if state == .idle || state == .listening || state == .bar || state == .hold {
            app.selection.replace(with: ["report", "review", "slides"])
        }
        let script = Self.debugScript(state)
        if let script {
            let client = ScriptedLLMClient(script.steps, latency: ScriptedLLMClient.launchLatency)
            if state == .consent {
                // As the server's client: nothing until agreed.
                var agreed = false
                recordConsent = { agreed = $0 }
                makeClient = { _, _ in
                    guard agreed else { throw AssistantError.needsConsent }
                    return client
                }
            } else {
                makeClient = { _, _ in client }
            }
        }
        switch state {
        case .settings:
            #if os(macOS)
            app.present.settings = true
            #endif
            return
        case .bar:
            return
        case .hold:
            makeVoice = { VoiceCapture(source: FakeVoiceSource("明天下午3点和设计组开会 #工作", interval: .milliseconds(15))) }
            startListening(endsBySilence: false)
            return
        default:
            break
        }
        #if os(iOS)
        app.present.assistant = AssistantSheetRequest(typing: state == .idle)
        #else
        isPresented = true
        #endif
        switch state {
        case .idle:
            requestFocus()
        case .listening:
            // Until stopped (the fake recogniser goes quiet, and silence
            // would send it).
            makeVoice = { VoiceCapture(source: FakeVoiceSource("明天下午3点和设计组开会 #工作", interval: .milliseconds(15))) }
            startListening(endsBySilence: false)
        default:
            if let script { send(script.command, fromVoice: state == .result) }
        }
    }
}

/// Opens the debug state once the window's data is in.
struct AssistantDebugPresenter: ViewModifier {
    @Environment(AppModel.self) private var model
    let route: DebugRoute?

    private var state: AssistantDebugState? {
        if case .assistant(let s) = route { AssistantDebugState(rawValue: s) } else { nil }
    }

    private var review: String?? {
        if case .review(let s) = route { s } else { nil }
    }

    func body(content: Content) -> some View {
        if case .quickAdd("guess") = route {
            content
                .task(id: model.loaded) {
                    guard model.loaded else { return }
                    await model.assistant.runQuickAddGuessDebug()
                }
        } else if let review {
            content
                .task(id: model.loaded) {
                    guard model.loaded else { return }
                    try? await Task.sleep(for: .milliseconds(300))
                    await model.assistant.runReviewDebug(ai: review == "ai", log: review == "log")
                }
        } else if let state {
            content
                .task(id: model.loaded) {
                    guard model.loaded else { return }
                    // After the window has settled (and the demo's writes).
                    try? await Task.sleep(for: .milliseconds(300))
                    model.assistant.runDebug(state)
                }
                #if os(iOS)
                .overlay { if state == .settings { NavigationStack { AssistantSettingsScreen(sync: model.services?.sync, settings: model.settings, reminders: model.services?.reminders) } } }
                #endif
        } else {
            content
        }
    }
}
