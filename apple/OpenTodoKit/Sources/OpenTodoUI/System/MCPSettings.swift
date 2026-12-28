// 设置 → AI 助手 › 外部 agent（MCP） (macOS): agents on this Mac may read the
// tasks (the switch), change them (允许修改), and what they need to connect
// (the address, 复制配置, 重新生成令牌). Bound to `MCPService`.

#if os(macOS)
import AppKit
import SwiftUI

struct MCPSettingsSection: View {
    let service: MCPService
    /// What came of the last button.
    @State private var said: String?

    var body: some View {
        Section {
            Toggle("允许外部 agent 连接", isOn: Binding(get: { service.choices.isOn }, set: { said = nil; service.setOn($0) }))
            if service.choices.isOn {
                Toggle(isOn: Binding(get: { service.choices.canWrite }, set: { service.setCanWrite($0) })) {
                    Text("允许修改")
                    Text("关着时只能读。打开后能新建、修改、完成任务，或放进垃圾桶；不能删除清单")
                }
                LabeledContent("地址") {
                    Text(service.url).textSelection(.enabled)
                }
                HStack {
                    Button("复制配置", action: copy)
                    Spacer()
                    Button("重新生成令牌") { Task { said = await service.renewToken() ? "令牌已更换，旧的配置不能用了，请重新复制" : "没能更换令牌" } }
                        .help("旧的配置马上不能用")
                }
                .disabled(!service.isRunning)
                if let said { Text(said).foregroundStyle(.secondary) }
            }
            if let problem = service.problem {
                LabeledContent {
                    Button(problem.fix, action: fix)
                } label: {
                    Label(problem.text, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                }
            }
        } header: {
            Text("外部 agent（MCP）").uiDefaultFont(.headline)
        } footer: {
            Text("Claude Code、Codex、Cursor 等支持 MCP 的 agent 可以在 OpenTodo 开着时读取这台电脑上的任务。只有带着令牌的本机程序连得上，但 agent 读到的内容可能会发给它所用的模型服务。")
                .uiDefaultFont(.subheadline)
        }
    }

    private func copy() {
        guard let config = service.config else { return }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(config, forType: .string)
        said = "配置已复制，里面有令牌，不要发给别人"
    }

    private func fix() {
        Task {
            let before = service.choices.port
            await service.fix()
            said = service.isRunning && service.choices.port != before ? "换成了端口 \(service.choices.port)，请重新复制配置" : nil
        }
    }
}
#endif
