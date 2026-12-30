package ui

// 设置 → AI 助手 (AssistantSettings.swift): a tab of the desktop sheet, a
// page of the phone's 设置.
//
//   - the switch;
//   - the service: the OpenTodo server (today's requests left), or an
//     OpenAI-compatible address of one's own — the address, a fast and a
//     smart model, the key (a password field; what is kept never comes
//     back into it) and, folded away, extra request fields;
//   - when to ask before changing several tasks;
//   - 今日计划卡片 and 周日晚上的回顾提醒;
//   - on desktops, 外部 agent（MCP） (settings_mcp.go).
//
// No voice here: this client doesn't listen.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// settingsAI is the desktop sheet's AI 助手 tab, phoneAI the phone's page
// (after the others: their numbers stay).
const (
	settingsAI = 20
	phoneAI    = 20
)

// assistantSettingsOn: the model has 设置 → AI 助手.
func (h *settingsHost) assistantSettingsOn() bool {
	return h.m.Assistant != nil && h.m.Assistant.Settings != nil
}

// assistantSettingsRow is the phone's 设置 row that opens AI 助手.
func (h *settingsHost) assistantSettingsRow(m *Metrics) {
	if !h.assistantSettingsOn() {
		return
	}
	formSpace(m)
	formCard(m, func() {
		formButtonRow(m, "AI 助手", func() { h.phone.Set(phoneAI) }, func() {
			FilledIcon("sparkles", m.Icon, Accent)
			mui.Text("AI 助手").Style(formTitle(m), s.MarginLeft(10))
			Icon("chevron-right", 16, TextTertiary)
		})
	})
}

// assistantPhoneScreen is the phone's AI 助手 page, over 设置.
func (h *settingsHost) assistantPhoneScreen() {
	if !h.assistantSettingsOn() {
		return
	}
	mui.Show(func() bool { return h.phone.Get() == phoneAI }, func() {
		h.phoneScreen("AI 助手", func() { h.phone.Set(phoneSettings) }, func() {
			AssistantSettingsPane(h.m.Assistant.Settings, Phone)
		})
	})
}

// AssistantSettingsPane is the page's sections.
func AssistantSettingsPane(a *AssistantSettingsModel, m *Metrics) {
	v := mui.NewMemoFunc(a.Values, nil)
	enabled := func() bool { return v.Get().Enabled }
	custom := func() bool { return v.Get().Enabled && v.Get().Provider == "custom" }
	if a.Refresh != nil {
		a.Refresh()
	}
	formSpace(m)
	formCard(m, func() {
		formRow(m, func() {
			FilledIcon("sparkles", m.Icon, Accent)
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Padding(6, 0)).Children(func() {
				mui.Text("使用 AI 助手").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
				mui.Text("一句话建任务、改日期、整理清单").Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
			})
			boolSwitch("使用 AI 助手", enabled, a.SetEnabled)
		})
	})
	formFooter(m, func() {
		formNote("只在你使用时，把相关的任务发给模型；服务器不保存内容。", m)
	})

	mui.Show(enabled, func() {
		sectionHeader("服务", m)
		formCard(m, func() {
			formRow(m, func() {
				mui.Text("服务").Style(formTitle(m))
				choiceSelect("服务", func() []Choice {
					p := v.Get().Provider
					return []Choice{{ID: "server", Title: "OpenTodo 服务器", Checked: p != "custom"}, {ID: "custom", Title: "自定义（OpenAI 兼容）", Checked: p == "custom"}}
				}, a.SetProvider)
			})
			mui.Show(func() bool { return !custom() }, func() {
				formSep(m)
				formRow(m, func() {
					mui.Text("今天").Style(formTitle(m))
					mui.Show(func() bool { return v.Get().Status == "" }, func() {
						mui.Spinner().Label("正在查询")
					}, func() {
						mui.Text(func() string { return v.Get().Status }).Style(s.FontSize(m.Body), s.MaxLines(2), s.TextColor(func() s.Color {
							if v.Get().StatusWarn {
								return TintOrange
							}
							return TextSecondary
						}))
					})
				})
			})
		})
		formFooter(m, func() {
			noteOf(func() string {
				if custom() {
					return "直接连你自己的服务（DeepSeek、通义、Kimi 等 OpenAI 兼容的接口），不占次数。"
				}
				return "经 OpenTodo 的服务器调用模型，用同步的账号，每天有次数限制。"
			}, m)
		})
		mui.Show(custom, func() { customSection(a, v, m) })

		sectionHeader("确认", m)
		formCard(m, func() {
			formRow(m, func() {
				mui.Text("改动多个已有任务前先确认").Style(formTitle(m))
				choiceSelect("改动多个已有任务前先确认", func() []Choice { return v.Get().Thresholds }, a.SetThreshold)
			})
		})
		formFooter(m, func() {
			formNote("新建任务、改几个任务直接做，结果卡片上可以撤销；删除清单、分组、过滤器总是先确认。", m)
		})
	})

	sectionHeader("今日计划和回顾", m)
	formCard(m, func() {
		formRow(m, func() {
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Padding(6, 0), s.When(func() bool { return !enabled() }, s.Opacity(0.5))).
				Children(func() {
					mui.Text("今日计划卡片").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
					mui.Text("每天第一次打开“今天”时在顶上出现，关掉后当天不再出现").Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
				})
			boolSwitch("今日计划卡片", func() bool { return v.Get().PlanCard }, a.SetPlanCard).Disabled(func() bool { return !enabled() })
		})
		formSep(m)
		formRow(m, func() {
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Padding(6, 0)).Children(func() {
				mui.Text("周日晚上的回顾提醒").Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
				mui.Text("周日 20:00 提醒“上周回顾已经准备好”，点开是回顾页").Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
			})
			boolSwitch("周日晚上的回顾提醒", func() bool { return v.Get().WeeklyReview }, a.SetWeeklyReview)
		})
	})
	formFooter(m, func() {
		formNote("回顾页的数字都在这台设备上算；只有点“让 AI 看看”时，才把汇总的数字（不是任务明细）发给模型。", m)
	})
	mcpSection(a.MCP, m)
}

// customSection is 自定义服务.
func customSection(a *AssistantSettingsModel, v *mui.Memo[AssistantSettingsValues], m *Metrics) {
	phone := m == Phone
	// The fields edit their own text; a change goes to the config.
	field := func(id, title, prompt string, get func(AssistantSettingsValues) string, url bool) {
		text := mui.NewSignal(get(mui.Untrack(v.Get)))
		mui.Watch(text.Get, func(t, _ string) {
			if t != get(v.Peek()) {
				a.SetField(id, t)
			}
		})
		formRow(m, func() {
			if !phone {
				formLabel(title, m)
			}
			in := mui.TextInputBase(text).Placeholder(prompt).Capitalize(mui.CapitalizeNone).Autocorrect(false)
			if url {
				in.Keyboard(mui.KeyboardURL)
			}
			in.Label(title).Style(fieldStyle(m, phone))
		})
	}
	sectionHeader("自定义服务", m)
	formCard(m, func() {
		field("url", "地址", "https://api.deepseek.com/v1", func(x AssistantSettingsValues) string { return x.URL }, true)
		formSep(m)
		field("fast", "快模型", "deepseek-flash", func(x AssistantSettingsValues) string { return x.Fast }, false)
		formSep(m)
		field("smart", "强模型", "可不填，用快模型", func(x AssistantSettingsValues) string { return x.Smart }, false)
		formSep(m)
		// The key: typed here, kept in the credential store; what is kept
		// never comes back (the field says 已保存 then).
		key := mui.NewSignal("")
		mui.Watch(key.Get, func(k, _ string) {
			if strings.TrimSpace(k) != "" {
				a.SetKey(k)
			}
		})
		formRow(m, func() {
			if !phone {
				formLabel("密钥", m)
			}
			mui.TextInputBase(key).Password(true).Placeholder(func() string {
				if a.KeyStored() {
					return "已保存，输入新的替换"
				}
				return "sk-…"
			}).Autocorrect(false).Label("密钥").Disabled(func() bool { return !v.Get().KeysAvailable }).Style(fieldStyle(m, phone))
			mui.Show(a.KeyStored, func() {
				aiLink("清除", m, func() {
					key.Set("")
					a.SetKey("")
				}).Tooltip("从这台设备上删掉密钥")
			})
		})
		formSep(m)
		open := mui.NewSignal(false)
		mui.Collapsible("高级：额外参数", open, func() {
			extra := func(id, title string, get func(AssistantSettingsValues) string, bad func(AssistantSettingsValues) bool) {
				text := mui.NewSignal(get(mui.Untrack(v.Get)))
				mui.Watch(text.Get, func(t, _ string) {
					if t != get(v.Peek()) {
						a.SetField(id, t)
					}
				})
				mui.Column().Style(s.Gap(4), s.Padding(4, 0), s.NoShrink(true)).Children(func() {
					formRow(m, func() {
						if !phone {
							formLabel(title, m)
						}
						mui.TextInputBase(text).Placeholder(`{"temperature": 0.3}`).Autocorrect(false).Label(title+"的额外参数").
							Style(fieldStyle(m, phone), s.FontSize(12), s.Font("monospace"))
					})
					mui.Show(func() bool { return bad(v.Get()) }, func() {
						mui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
							Icon("triangle-alert", m.Caption+1, TintOrange)
							mui.Text("不是 JSON 对象，不会生效").Style(s.FontSize(m.Caption+1), s.TextColor(TintOrange))
						})
					})
				})
			}
			extra("fastExtra", "快模型", func(x AssistantSettingsValues) string { return x.FastExtra },
				func(x AssistantSettingsValues) bool { return x.FastExtraBad })
			extra("smartExtra", "强模型", func(x AssistantSettingsValues) string { return x.SmartExtra },
				func(x AssistantSettingsValues) bool { return x.SmartExtraBad })
		}).Style(s.Padding(8, 0), s.FontSize(m.Body))
	})
	formFooter(m, func() { noteOf(func() string { return v.Get().CustomNote }, m) })
}

// noteOf is a footer's words that change.
func noteOf(text func() string, m *Metrics) {
	mui.Text(text).Style(s.FontSize(footerSize(m)), s.TextColor(TextSecondary))
}
