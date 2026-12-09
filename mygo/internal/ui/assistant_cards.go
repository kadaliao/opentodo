package ui

// The cards a command leaves in the panel (AssistantCards.swift):
//
//   changeCard       what it changed: each row the task as the app shows
//                    it, with marks (+ 新建 · 日期 周三 → 周五 · ✓ 完成 · → 工作);
//                    a click opens the task, unticking undoes that row,
//                    撤销全部 at the bottom
//   confirmCard      what it would change, every row ticked: 执行 N 项
//                    (Return) / 取消 (Esc)
//   questionCard     its question, the options as buttons
//   suggestionCard   接着做: a few one-click follow-ups, or a list to tick
//   errorCard        why it couldn't, and the words kept in 收集箱

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// aiCard is the rounded box the cards sit in, tinted or not.
func aiCard(tint s.Color, tinted bool) s.Attr {
	if !tinted {
		return s.Of(s.Radius(12), s.NoShrink(true), s.Background(s.LightDark(s.RGBA(0, 0, 0, 0.045), s.RGBA(255, 255, 255, 0.045))),
			s.BorderWidth(1), s.BorderColor(s.LightDark(s.RGBA(0, 0, 0, 0.08), s.RGBA(255, 255, 255, 0.08))))
	}
	return s.Of(s.Radius(12), s.NoShrink(true), s.Background(tint.Alpha(0.08)), s.BorderWidth(1), s.BorderColor(tint.Alpha(0.25)))
}

// aiPrimary is a card's main button: the accent filled, white words.
func aiPrimary(label string, m *Metrics, disabled func() bool, onClick func()) mui.Element {
	b := mui.ButtonBase().Label(label).OnClick(onClick).Style(s.Height(m.Body+13), s.Padding(0, 14), s.Radius(m.Body+13), s.NoShrink(true),
		s.Background(Accent), s.TextColor(TextOnAccent), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.9)), s.Pressed(s.Opacity(0.8)),
		s.Disabled(s.Of(s.Background(FieldFill), s.TextColor(TextTertiary))))
	if disabled != nil {
		b.Disabled(disabled)
	}
	b.Children(func() {
		mui.Text(label).Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	return b
}

// aiBordered is a card's other button: a grey fill.
func aiBordered(label string, m *Metrics, tint s.Color, onClick func(), content func()) mui.Element {
	b := mui.ButtonBase().Label(label).OnClick(onClick).Style(s.Height(m.Body+13), s.Padding(0, 11), s.Radius(7), s.Gap(5), s.NoShrink(true),
		s.Align(s.Center), s.Background(FieldFill), s.TextColor(tint), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.85)),
		s.Pressed(s.Opacity(0.7)), s.Disabled(s.Opacity(0.45)))
	b.Children(func() {
		if content != nil {
			content()
			return
		}
		mui.Text(label).Style(s.FontSize(m.Body), s.NoWrap(true))
	})
	return b
}

// aiLink is a button that is only its words, in the accent.
func aiLink(label string, m *Metrics, onClick func()) mui.Element {
	b := mui.ButtonBase().Label(label).OnClick(onClick).Style(s.TextColor(Accent), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.Hover(s.Opacity(0.75)), s.Disabled(s.TextColor(TextTertiary)))
	b.Children(func() { mui.Text(label).Style(s.FontSize(m.Body), s.NoWrap(true)) })
	return b
}

// tickBox is a row's ☐ / ☑.
func tickBox(on bool, size float32) {
	if on {
		FilledIcon("square-check-big", size, Accent)
	} else {
		Icon("square", size, TextSecondary)
	}
}

// MARK: - Changes

func (p *assistantPanel) changeCard(key string, c ChangeCard) {
	m, a := p.m, p.a
	mui.Column().Style(aiCard(s.Color{}, false)).Label("改动").Children(func() {
		for i, r := range c.Rows {
			if i > 0 {
				mui.Box().Style(s.Height(1), s.Margin(0, 0, 0, 12), s.Background(Separator), s.NoShrink(true))
			}
			p.changeRow(key, c, r)
		}
		mui.Box().Style(s.Height(1), s.Background(Separator), s.NoShrink(true))
		mui.Row().Style(s.Padding(9, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
			if c.Note != "" {
				Icon("circle-alert", m.Body, TintOrange)
				mui.Text(c.Note).Style(s.FontSize(m.Body), s.TextColor(TintOrange), s.Grow(1), s.MinWidth(0))
			} else {
				mui.Text(c.Footer).Style(s.FontSize(m.Body), s.TextColor(TextSecondary), s.Grow(1), s.MinWidth(0))
			}
			if c.Undoing {
				mui.Spinner().Style(s.Width(14), s.Height(14)).Label("正在撤销")
			}
			aiLink("撤销全部", m, func() { a.UndoAll(key) }).Disabled(c.AllUndone || !c.CanUndo || c.Undoing)
		})
	})
}

func (p *assistantPanel) changeRow(key string, c ChangeCard, r ChangeRow) {
	m, a := p.m, p.a
	mui.Row().Style(s.Padding(2, 12, 0, 12), s.Gap(8), s.Align(s.Start), s.NoShrink(true)).Children(func() {
		body := mui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0), s.Padding(0, 0, 6, 0), s.When(r.Undone, s.Opacity(0.45)))
		if r.Opens {
			body.Role(mui.RoleButton).Style(s.Cursor(s.CursorPointer)).OnClick(func() {
				if r.Task != nil {
					p.openTask(r.Task.ID)
				} else {
					a.OpenRecord(key, r.ID)
				}
			})
		}
		body.Children(func() {
			if r.Task != nil {
				TaskRowView(*r.Task, TaskRowProps{Metrics: m, Phone: p.phone})
			} else {
				mui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(m.RowPadTop, 0, m.RowPadBottom, 0)).Children(func() {
					Icon(r.Icon, m.Body+1, TextSecondary)
					mui.Text(r.Title).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
				})
			}
			marks := r.Marks
			if r.Undone {
				marks = []string{"已撤回"}
			}
			pad := float32(0)
			if r.Task != nil {
				pad = m.Check + m.CheckGap
			}
			changeMarks(marks, m, pad)
		})
		label, tip := "保留，点一下撤回这一条", "取消勾选，撤回这一条"
		if r.Undone {
			label, tip = "已撤回", "已撤回"
		}
		PlainButton(label, func() { a.UndoItem(key, r.ID) }, func() {
			if r.Undone {
				Icon("undo-2", m.Body+4, TextTertiary)
			} else {
				size := m.Body + 5
				mui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Background(Accent), s.Align(s.Center), s.Justify(s.Center)).
					Children(func() { Icon("check", size*0.62, TextOnAccent) })
			}
		}).Tooltip(tip).Disabled(r.Undone || !c.CanUndo || c.Undoing).Style(s.Width(28), s.Height(28), s.Margin(4, 0, 0, 0), s.NoShrink(true))
	})
}

// changeMarks are what a change did, as small capsules under its row.
func changeMarks(marks []string, m *Metrics, pad float32) {
	mui.Row().Style(s.Gap(4), s.GapY(4), s.Wrap(true), s.Padding(0, 0, 0, pad), s.NoShrink(true)).Children(func() {
		for _, mk := range marks {
			tint := TextSecondary
			switch {
			case strings.HasPrefix(mk, "+ 新建"), strings.HasPrefix(mk, "✓"):
				tint = Accent
			case strings.HasPrefix(mk, "删除"):
				tint = TintRed
			}
			mui.Box().Style(s.Padding(2, 6), s.Radius(5), s.Background(tint.Alpha(0.12))).Children(func() {
				mui.Text(mk).Style(s.FontSize(m.Caption+1), s.FontWeight(s.Medium), s.TextColor(tint), s.NoWrap(true))
			})
		}
	})
}

// MARK: - Confirmation

func (p *assistantPanel) confirmCard(c ConfirmCard) {
	m, a := p.m, p.a
	mui.Column().Style(aiCard(TintOrange, true)).Label(c.Title).Children(func() {
		mui.Row().Style(s.Padding(9, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
			FilledIcon("hand", m.Body+1, TintOrange)
			mui.Text(c.Title).Style(s.FontSize(m.Body+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Grow(1), s.MinWidth(0))
			mui.Text("先确认再改").Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.NoWrap(true))
		})
		mui.Box().Style(s.Height(1), s.Background(Separator), s.NoShrink(true))
		mui.ScrollView().Style(s.MaxHeight(250), s.Shrink(0)).Children(func() {
			for i, it := range c.Items {
				if i > 0 {
					mui.Box().Style(s.Height(1), s.Margin(0, 0, 0, 40), s.Background(Separator), s.NoShrink(true))
				}
				mui.Row().Style(s.Padding(7, 12), s.Gap(10), s.Align(s.Start), s.NoShrink(true), s.Cursor(s.CursorPointer)).
					Role(mui.RoleCheckBox).Checked(it.Picked).Label(it.Title).OnClick(func() { a.ToggleConfirm(it.ID) }).Children(func() {
					mui.Box().Style(s.Margin(1, 0, 0, 0)).Children(func() { tickBox(it.Picked, m.Body+2) })
					mui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
						color := TextPrimary
						if !it.Picked {
							color = TextSecondary
						}
						mui.Text(it.Title).Style(s.FontSize(m.Body+1), s.TextColor(color), s.MaxLines(2))
						mui.Text(it.Summary).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.MaxLines(2))
					})
				})
			}
		})
		mui.Box().Style(s.Height(1), s.Background(Separator), s.NoShrink(true))
		mui.Row().Style(s.Padding(9, 12), s.Gap(10), s.Align(s.Center)).Children(func() {
			all := c.Picked == len(c.Items)
			label := "全选"
			if all {
				label = "全不选"
			}
			aiLink(label, m, func() { a.PickAllConfirm(!all) })
			mui.Spacer()
			aiBordered("取消", m, TextPrimary, a.Decline, nil)
			aiPrimary("执行 "+strconv.Itoa(c.Picked)+" 项", m, func() bool { return c.Picked == 0 }, a.Confirm)
		})
	})
}

// MARK: - Question

func (p *assistantPanel) questionCard(q QuestionCard) {
	m, a := p.m, p.a
	place := "上面"
	if p.phone {
		place = "下面"
	}
	mui.Column().Style(aiCard(Accent, true), s.Padding(12), s.Gap(10)).Label(q.Question).Children(func() {
		mui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			FilledIcon("circle-question-mark", m.Body+2, Accent)
			mui.Text(q.Question).Style(s.FontSize(m.Body+1), s.FontWeight(s.Medium), s.TextColor(TextPrimary), s.Grow(1), s.MinWidth(0))
		})
		if len(q.Options) == 0 {
			mui.Text("在"+place+"的输入框里回答").Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary))
			return
		}
		mui.Row().Style(s.Gap(8), s.GapY(8), s.Wrap(true)).Children(func() {
			for _, opt := range q.Options {
				aiBordered(opt, m, TextPrimary, func() { a.Answer(opt) }, nil)
			}
		})
		mui.Text("点一个，或者直接输入").Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary))
	})
}

// MARK: - Suggestions

func (p *assistantPanel) suggestionCard(c SuggestionCardView, t TurnView) {
	m, a := p.m, p.a
	running := func() bool { return p.view.Get().Running }
	if c.Quick {
		mui.Column().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
			mui.Text("接着做").Style(s.FontSize(m.Caption+1), s.FontWeight(s.Semibold), s.TextColor(TextSecondary))
			mui.Row().Style(s.Gap(8), s.GapY(8), s.Wrap(true)).Children(func() {
				for _, it := range c.Items {
					tip := it.Reason
					if tip == "" {
						tip = it.Summary
					}
					aiBordered(it.Summary, m, Accent, func() { a.ApplySuggestion(c.ID, []int{it.ID}) }, func() {
						Icon("corner-down-right", m.Body, s.Color{})
						mui.Text(it.Summary).Style(s.FontSize(m.Body), s.NoWrap(true))
					}).Tooltip(tip).Disabled(running)
				}
			})
		})
		return
	}
	title := c.Title
	if title == "" {
		title = "建议"
	}
	mui.Column().Style(aiCard(s.Color{}, false)).Label(title).Children(func() {
		mui.Row().Style(s.Padding(12), s.Gap(6), s.Align(s.Center)).Children(func() {
			FilledIcon("lightbulb", m.Body+1, TintYellow)
			mui.Text(title).Style(s.FontSize(m.Body+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary))
		})
		mui.Box().Style(s.Height(1), s.Background(Separator), s.NoShrink(true))
		for _, it := range c.Items {
			mui.Row().Style(s.Padding(7, 12), s.Gap(10), s.Align(s.Start), s.NoShrink(true), s.Cursor(s.CursorPointer)).
				Role(mui.RoleCheckBox).Checked(it.Picked).Label(it.Summary).OnClick(func() { a.ToggleSuggestion(c.ID, it.ID) }).Children(func() {
				mui.Box().Style(s.Margin(1, 0, 0, 0)).Children(func() { tickBox(it.Picked, m.Body+2) })
				mui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					color := TextPrimary
					if !it.Picked {
						color = TextSecondary
					}
					mui.Text(it.Summary).Style(s.FontSize(m.Body+1), s.TextColor(color))
					if it.Reason != "" {
						mui.Text(it.Reason).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary))
					}
				})
			})
		}
		mui.Box().Style(s.Height(1), s.Background(Separator), s.NoShrink(true))
		mui.Row().Style(s.Padding(9, 12), s.Gap(10), s.Align(s.Center)).Children(func() {
			all := c.Picked == len(c.Items)
			pick, take := "全选", "采纳 "+strconv.Itoa(c.Picked)+" 条"
			if all {
				pick, take = "全不选", "全部采纳"
			}
			aiLink(pick, m, func() { a.PickAllSuggestion(c.ID, !all) })
			mui.Spacer()
			aiBordered("不用了", m, TextPrimary, func() { a.DismissSuggestion(c.ID) }, nil)
			aiPrimary(take, m, func() bool { return c.Picked == 0 || running() }, func() { a.ApplySuggestion(c.ID, nil) })
		})
	})
}

// MARK: - Focus

func (p *assistantPanel) focusCard(f FocusCard) {
	m, a := p.m, p.a
	mui.Row().Style(aiCard(s.Color{}, false), s.Padding(9, 12), s.Gap(10), s.Align(s.Center)).Children(func() {
		tint := TextSecondary
		title := "专注已结束"
		if f.Running {
			tint, title = TintOrange, "正在专注"
		}
		Icon("timer", m.Body+2, tint)
		mui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			mui.Text(title).Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.TextColor(TextPrimary))
			if f.Detail != "" {
				mui.Text(f.Detail).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.SingleLine(true))
			}
		})
		if f.Running {
			aiLink("打开专注", m, a.OpenFocus)
			aiBordered("停止专注", m, TextPrimary, a.StopFocus, nil)
		}
	})
}

// MARK: - Errors

func (p *assistantPanel) errorCard(key string, e ErrorView) {
	m, a := p.m, p.a
	mui.Column().Style(aiCard(TintOrange, true), s.Padding(12), s.Gap(8)).Label(e.Message).Children(func() {
		mui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			Icon(e.Icon, m.Body+2, TintOrange).Style(s.Margin(1, 0, 0, 0))
			mui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
				mui.Text(e.Message).Style(s.FontSize(m.Body+1), s.TextColor(TextPrimary))
				if e.Saved != "" {
					mui.Text(e.Saved).Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
				}
			})
		})
		if t := e.SavedTask; t != nil {
			mui.Box().Style(s.Padding(0, 10), s.Radius(8), s.Background(s.LightDark(s.RGBA(255, 255, 255, 0.6), s.RGBA(0, 0, 0, 0.25))),
				s.Cursor(s.CursorPointer)).Role(mui.RoleButton).Label(t.Title).OnClick(func() { p.openTask(t.ID) }).Children(func() {
				TaskRowView(*t, TaskRowProps{Metrics: m, Phone: p.phone})
			})
		}
		if e.Settings != "" || e.Retry {
			mui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				if e.Retry && a.Retry != nil {
					aiBordered("重试", m, TextPrimary, func() { a.Retry(key) }, nil)
				}
				if e.Settings != "" && a.OpenSettings != nil {
					aiBordered(e.Settings, m, TextPrimary, a.OpenSettings, nil)
				}
			})
		}
	})
}
