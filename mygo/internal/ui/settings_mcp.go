package ui

// 设置 → AI 助手 › 外部 agent（MCP） (MCPSettings.swift), on desktops: agents
// on this computer may read the tasks (the switch), change them (允许修改),
// and what they need to connect (the address, 复制配置, 重新生成令牌).

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// MCPSettings is the section.
type MCPSettings struct {
	// Values follows what the function reads.
	Values func() MCPValues
	// SetOn is 允许外部 agent 连接, SetCanWrite 允许修改.
	SetOn       func(on bool)
	SetCanWrite func(on bool)
	// CopyConfig puts the configuration on the clipboard, token and all.
	CopyConfig func()
	RenewToken func()
	// Fix is the button beside the problem.
	Fix func()
}

// MCPValues are what the section shows.
type MCPValues struct {
	On, CanWrite bool
	// Running: agents can connect, so there is a configuration to copy.
	Running bool
	// Unsupported: it can't be turned on here (Problem says why).
	Unsupported bool
	Address     string
	// Problem is why it doesn't work, "" when it does; Fix is what the
	// button beside it says, "" for none.
	Problem, Fix string
}

// mcpNote is the footer: what one agrees to.
const mcpNote = "Claude Code、Codex、Cursor 等支持 MCP 的 agent 可以在 OpenTodo 开着时读取这台电脑上的任务。" +
	"只有带着令牌的本机程序连得上，但 agent 读到的内容可能会发给它所用的模型服务。"

// mcpSection is the section, when the model has it.
func mcpSection(x *MCPSettings, m *Metrics) {
	if x == nil {
		return
	}
	v := mui.NewMemoFunc(x.Values, func(a, b MCPValues) bool { return a == b })
	sectionHeader("外部 agent（MCP）", m)
	formCard(m, func() {
		formRow(m, func() {
			mui.Text("允许外部 agent 连接").Style(formTitle(m))
			boolSwitch("允许外部 agent 连接", func() bool { return v.Get().On }, x.SetOn).
				Disabled(func() bool { return v.Get().Unsupported })
		})
		mui.Show(func() bool { return v.Get().On }, func() {
			formSep(m)
			formRow(m, func() {
				mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Padding(6, 0)).Children(func() {
					mui.Text("允许修改").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
					mui.Text("关着时只能读。打开后能新建、修改、完成任务，或放进垃圾桶；不能删除清单").
						Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
				})
				boolSwitch("允许修改", func() bool { return v.Get().CanWrite }, x.SetCanWrite)
			})
			formSep(m)
			formRow(m, func() {
				mui.Text("地址").Style(formTitle(m))
				mui.Text(func() string { return v.Get().Address }).Selectable().
					Style(s.FontSize(m.Body), s.TextColor(TextSecondary), s.NoShrink(true))
			})
			formSep(m)
			formRow(m, func() {
				off := func() bool { return !v.Get().Running }
				aiLink("复制配置", m, x.CopyConfig).Disabled(off)
				mui.Spacer()
				aiLink("重新生成令牌", m, x.RenewToken).Disabled(off).Tooltip("旧的配置马上不能用")
			})
		})
		mui.Show(func() bool { return v.Get().Problem != "" }, func() {
			formSep(m)
			formRow(m, func() {
				mui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					problemLine(func() string { return v.Get().Problem }, m)
				})
				mui.Show(func() bool { return v.Get().Fix != "" }, func() {
					mui.Button(func() string { return v.Get().Fix }).OnClick(x.Fix).Style(s.NoShrink(true))
				})
			})
		})
	})
	formFooter(m, func() { formNote(mcpNote, m) })
}
