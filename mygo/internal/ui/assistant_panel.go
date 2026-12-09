package ui

// The assistant's panel (AssistantPanel.swift): a command line, and under
// it, once there is something to show, what the last commands did.
//
//   ┌──────────────────────────────────────────────────────────┐
//   │ ✦  明天下午3点开会 #工作             (正在看：工作 ×)    ⬆ │   the input line
//   ├──────────────────────────────────────────────────────────┤
//   │ 💬 明天下午3点开会 #工作                                │   the words, dates and #tags tinted
//   │ (+ 新建 · 1 个任务)                                      │   step chips
//   │ ┌ ○ 开会            明天 15:00 · #工作            ✓ ┐     │   the change card
//   │ │   + 新建  明天 下午3:00  #工作                    │     │
//   │ └ 新建 1 个任务                         撤销全部 ┘     │
//   │ 接着做  (↳ 提前 30 分钟提醒)                             │   suggestions
//   └──────────────────────────────────────────────────────────┘
//
// On a computer it floats near the top of the window (Ctrl+K, the list's
// ✦ button); a click outside or Esc closes it, the conversation stays for
// the next time. On a phone it is a screen of its own over the tabs: the
// conversation above, the line at the bottom (the window keeps it above
// the keyboard). The conversation shorter than the screen sits at its
// top; taller, it shows its end, the newest, right above the line.

import (
	"math"
	"reflect"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// AssistantRoute asks the window to show something (the assistant's
// `navigate`, 回顾's links): "smart:today", "list:<id>", "task:<id>",
// "module:calendar", "review". Seq tells one request from the next.
type AssistantRoute struct {
	ID  string
	Seq int
}

// The examples under the empty line (desktop) and on the empty screen
// (phone).
var (
	assistantExamples      = []string{"明天下午3点开会 #工作", "把今天没做完的挪到明天", "打开最近7天"}
	assistantPhoneExamples = []string{"明天下午3点开会 #工作", "把今天没做完的挪到明天", "买牛奶、交电费、周五前写完周报", "打开最近7天"}
)

// assistantPanel is the desktop panel or the phone screen's content.
type assistantPanel struct {
	a      *AssistantModel
	phone  bool
	m      *Metrics
	input  *mui.TextInputElement
	scroll *mui.ScrollState
	view   *mui.Memo[AssistantView]
	// openTask opens a task of a card where it lives.
	openTask func(id string)
}

func newAssistantPanel(a *AssistantModel, phone bool, openTask func(string)) *assistantPanel {
	p := &assistantPanel{a: a, phone: phone, m: metricsOf(phone), scroll: mui.NewScrollState(), openTask: openTask}
	p.view = mui.NewMemoFunc(a.View, func(x, y AssistantView) bool { return reflect.DeepEqual(x, y) })
	return p
}

// MARK: - Desktop

// desktop is the floating panel: in a dialog without a backdrop, 12% down
// the window.
func (p *assistantPanel) desktop(backdrop, panel mui.Element) {
	size := mui.Current().Size()
	backdrop.Style(s.Justify(s.Start), s.Padding(0, 24, 24, 24), s.PaddingTop(func() float32 { return size.Get().Height * 0.12 }))
	panel.Style(s.Width(func() float32 { return min(640, size.Get().Width-48) }), s.Radius(22), s.Overflow(s.Clip),
		s.Background(s.LightDark(s.Hex("#FBFBFB"), s.Hex("#2E2E2E"))), s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.RGBA(0, 0, 0, 0.12), s.RGBA(255, 255, 255, 0.16))),
		s.Shadow(s.BoxShadow{Y: 18, Blur: 48, Color: s.RGBA(0, 0, 0, 0.22)})).Label("AI 助手")
	mui.Row().Style(s.MinHeight(56), s.Padding(12, 16), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		p.inputLine(18)
	})
	mui.Show(func() bool { v := p.view.Get(); return len(v.Turns) == 0 && p.a.Input.Get() == "" }, func() {
		Hairline()
		mui.Row().Style(s.Gap(8), s.Padding(10, 16), s.Align(s.Center), s.NoShrink(true), s.Overflow(s.ClipX)).Children(func() {
			mui.Text("试试").Style(s.FontSize(p.m.Body), s.TextColor(TextSecondary), s.NoWrap(true))
			for _, ex := range assistantExamples {
				mui.ButtonBase().Label(ex).Tooltip("填进输入框").OnClick(func() { p.fill(ex) }).
					Style(s.Height(24), s.Padding(0, 10), s.Radius(12), s.Background(FieldFill), s.NoShrink(true),
						s.Hover(s.Opacity(0.8)), s.Cursor(s.CursorPointer)).Children(func() {
					mui.Text(ex).Style(s.FontSize(p.m.Body), s.NoWrap(true), s.TextColor(TextPrimary))
				})
			}
		})
	})
	mui.Show(func() bool { return len(p.view.Get().Turns) > 0 }, func() {
		Hairline()
		mui.ScrollView().TrackScroll(p.scroll).Style(s.Padding(14), s.Grow(1), s.Shrink(1),
			s.MaxHeight(func() float32 { return max(260, size.Get().Height*0.88-110) })).Children(func() {
			p.conversation()
		})
	})
}

// MARK: - Phone

// phoneScreen is the phone's screen: a bar with ×, 新对话, the
// conversation, the line at the bottom.
func (p *assistantPanel) phoneScreen(backdrop, panel mui.Element) {
	backdrop.Style(s.Align(s.Stretch), s.Justify(s.Stretch))
	panel.Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(PhoneBackground)).Label("AI 助手")
	// Above the view, the page keeps out from under the status bar, the
	// gesture bar and the keyboard itself (Context.SafeArea).
	safe := mui.Current().SafeArea()
	panel.Style(s.Dynamic(func() s.Attr { in := safe.Get(); return s.Padding(in.Top, in.Right, in.Bottom, in.Left) }))
	m := p.m
	mui.Row().Style(s.Height(60), s.Padding(8, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		RoundButton("关闭", func() { p.a.Shown.Set(false) }, func() { Icon("x", 20, s.Color{}) }).
			Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
		mui.Text("AI 助手").Style(s.FontSize(m.Title), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Grow(1),
			s.TextAlign(s.Center)).Role(mui.RoleHeading)
		newChat := RoundButton("新对话", func() { p.a.NewConversation() }, func() { Icon("square-pen", 19, s.Color{}) }).
			Style(s.Width(44), s.Height(44), s.Radius(22), s.Padding(0))
		newChat.Disabled(func() bool { v := p.view.Get(); return v.Running || len(v.Turns) == 0 })
	})
	mui.ScrollView().TrackScroll(p.scroll).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Padding(12, 16)).Children(func() {
		mui.Show(func() bool { return len(p.view.Get().Turns) == 0 }, func() {
			mui.Column().Style(s.Gap(10), s.Padding(8, 0, 0, 0), s.NoShrink(true)).Children(func() {
				mui.Text("说一句要做的事，或者问一个问题").Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary))
				for _, ex := range assistantPhoneExamples {
					mui.Row().Style(s.Padding(11, 14), s.Radius(12), s.Background(FieldFill), s.Gap(8), s.Align(s.Center),
						s.Pressed(s.Opacity(0.7)), s.NoShrink(true)).Role(mui.RoleButton).Label(ex).OnClick(func() { p.fill(ex) }).Children(func() {
						mui.Text(ex).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.Grow(1))
						Icon("arrow-up-left", 16, TextTertiary)
					})
				}
			})
		}, p.conversation)
	})
	mui.Column().Style(s.Padding(6, 12, 10, 12), s.Gap(8), s.NoShrink(true)).Children(func() {
		mui.Show(func() bool { return p.view.Get().Context != "" }, func() {
			mui.Row().Children(func() { p.contextChip() })
		})
		mui.Row().Style(s.MinHeight(48), s.Padding(6, 6, 6, 14), s.Gap(10), s.Align(s.Center), s.Radius(24),
			s.Background(FieldFill)).Children(func() {
			p.inputLine(0)
		})
	})
	// Where the conversation sits: shorter than what shows, at its top;
	// taller, its end right above the line (each time it changes, the
	// keyboard comes or goes).
	mui.WatchFunc(func() AssistantView { return p.view.Get() }, func(AssistantView, AssistantView) {
		p.scroll.ScrollTo(0, math.MaxFloat32)
	}, func(x, y AssistantView) bool { return reflect.DeepEqual(x, y) })
	size := mui.Current().Size()
	mui.Watch(func() float32 { return size.Get().Height }, func(float32, float32) {
		p.scroll.ScrollTo(0, math.MaxFloat32)
	})
}

// fill puts an example in the field.
func (p *assistantPanel) fill(text string) {
	p.a.Input.Set(text)
	if p.input != nil {
		p.input.Focus()
		p.input.SetTextSelection(utf8.RuneCountInString(text), utf8.RuneCountInString(text))
	}
}

// MARK: - The input line

// inputLine is ✦, the field, the context chip (desktop) and the button;
// font 0 is the body's.
func (p *assistantPanel) inputLine(font float32) {
	m, a := p.m, p.a
	if font == 0 {
		font = m.Body
	}
	icon := float32(16)
	if font > m.Body {
		icon = 20
	}
	FilledIcon("sparkles", icon, Accent)
	preview := mui.NewMemoFunc(func() QuickAddPreview {
		if a.Preview == nil {
			return QuickAddPreview{}
		}
		return a.Preview(a.Input.Get())
	}, func(x, y QuickAddPreview) bool { return reflect.DeepEqual(x, y) })
	p.input = mui.TextInputBase(a.Input)
	// The return key and 发送 take a word still being composed (ime.go).
	submitOn(p.input.Placeholder(func() string { return p.view.Get().Placeholder }), a.Submit).TextRanges(func() []mui.TextRange {
		var out []mui.TextRange
		for _, mk := range preview.Get().Marks {
			out = append(out, mui.TextRange{Start: mk.Start, End: mk.End, Color: Accent, Background: Accent.Alpha(0.12), Radius: 3})
		}
		return out
	}).Label("给 AI 助手的话").Style(s.Grow(1), s.MinWidth(0), s.FontSize(font), s.Background(s.Transparent), s.BorderWidth(0),
		s.Padding(0), s.TextColor(TextPrimary))
	p.input.ReturnKey(mui.ReturnSend)
	if a.typing {
		// Opened from the phone's bar: to type (assistant_bar.go).
		a.typing = false
		p.input.AutoFocus()
	}
	if !p.phone {
		mui.Show(func() bool { return p.view.Get().Context != "" }, p.contextChip)
	}
	size := float32(26)
	if p.phone {
		size = 30
	}
	mui.DynamicOn(func() string {
		v := p.view.Get()
		typed := hasText(a.Input.Get(), p.input)
		if v.Action == "send" && !typed {
			return ""
		}
		if v.Action == "" && typed && !v.Running {
			return "send"
		}
		return v.Action
	}, func(action string) {
		switch action {
		case "stop":
			PlainButton("停止", a.Stop, func() { Icon("circle-stop", size, TextSecondary) }).Tooltip("停止").
				Style(s.Width(size+4), s.Height(size+4), s.NoShrink(true))
		case "send":
			b := PlainButton("发送", nil, func() { FilledIcon("circle-arrow-up", size, Accent) })
			b.OnClick(committing(b, a.Submit)).Tooltip("发送").Style(s.Width(size+4), s.Height(size+4), s.NoShrink(true))
		default:
			mui.Box().Style(s.Width(size+4), s.Height(size+4), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("circle-arrow-up", size, TextTertiary)
			})
		}
	})
}

// contextChip is 👁 正在看：工作 ×.
func (p *assistantPanel) contextChip() {
	m := p.m
	mui.Row().Style(s.Gap(4), s.Padding(3, 4, 3, 8), s.Radius(12), s.Background(FieldFill), s.Align(s.Center), s.NoShrink(true),
		s.MaxWidth(240)).Tooltip("AI 会把当前视图、打开和选中的任务当作“这个”“这些”").Children(func() {
		Icon("eye", m.Caption+1, TextSecondary)
		mui.Text(func() string { return p.view.Get().Context }).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary),
			s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		PlainButton("去掉当前视图", func() { p.a.DismissContext() }, func() { Icon("x", m.Caption, TextSecondary) }).
			Tooltip("不带上当前视图和所选任务").Style(s.Width(16), s.Height(16))
	})
}

// MARK: - The conversation

func (p *assistantPanel) conversation() {
	a, m := p.a, p.m
	mui.Column().Style(s.Gap(14), s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		if !p.phone {
			mui.Show(func() bool { return !p.view.Get().Running }, func() {
				mui.Row().Style(s.Justify(s.End), s.Margin(0, 0, -8, 0), s.NoShrink(true)).Children(func() {
					mui.ButtonBase().Label("新对话").Tooltip("清空上下文，开始新的对话").OnClick(func() { a.NewConversation() }).
						Style(s.Gap(4), s.Align(s.Center), s.TextColor(Accent), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.7))).Children(func() {
						Icon("square-pen", m.Caption+1, s.Color{})
						mui.Text("新对话").Style(s.FontSize(m.Caption+1), s.NoWrap(true))
					})
				})
			})
		}
		previous := mui.NewMemoFunc(func() []TurnView {
			ts := p.view.Get().Turns
			if len(ts) <= 1 {
				return nil
			}
			return ts[:len(ts)-1]
		}, func(x, y []TurnView) bool { return reflect.DeepEqual(x, y) })
		mui.For(previous.Get, func(t TurnView) string { return t.Key }, func(t TurnView) {
			p.previousLine(t)
		})
		current := mui.NewMemoFunc(func() TurnView {
			ts := p.view.Get().Turns
			if len(ts) == 0 {
				return TurnView{}
			}
			return ts[len(ts)-1]
		}, func(x, y TurnView) bool { return reflect.DeepEqual(x, y) })
		mui.DynamicOn(func() string { return current.Get().Key }, func(key string) {
			if key == "" {
				return
			}
			el := mui.Column().Style(s.Gap(10), s.Width(s.Fill), s.NoShrink(true)).Label("这一句")
			el.Children(func() {
				mui.DynamicOn(versionOf(current.Get), func(int) { p.turn(mui.Untrack(current.Get)) })
			})
			if !p.phone && len(mui.Untrack(previous.Get)) > 0 {
				// The command being worked on at the top: a long card shows
				// its command and header first.
				el.ScrollIntoView(mui.ScrollIntoViewOptions{Align: s.Start})
			}
		})
	})
}

// previousLine is an earlier command, in one line.
func (p *assistantPanel) previousLine(t TurnView) {
	m := p.m
	mui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		Icon("message-square", m.Body, TextTertiary)
		mui.Text(t.Command).Style(s.FontSize(m.Body), s.TextColor(TextSecondary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		mui.Spacer()
		mui.Text(t.Outcome).Style(s.FontSize(m.Body), s.TextColor(TextTertiary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
	})
}

// commandSpans are the words, what quick add reads in them tinted (tags
// stop at punctuation, as a sentence goes on after them).
func commandSpans(text string, marks []Mark) []mui.Span {
	runes := []rune(text)
	var out []mui.Span
	pos := 0
	for _, mk := range marks {
		start, end := mk.Start, mk.End
		if start < pos || end > len(runes) || start >= end {
			continue
		}
		if runes[start] == '#' {
			for i := start + 1; i < end; i++ {
				if strings.ContainsRune("，。、；！？,;!?", runes[i]) {
					end = i
					break
				}
			}
		}
		if start > pos {
			out = append(out, mui.Span{Text: string(runes[pos:start])})
		}
		out = append(out, mui.Span{Text: string(runes[start:end]), Style: s.Of(s.TextColor(Accent), s.Background(Accent.Alpha(0.12)))})
		pos = end
	}
	if pos < len(runes) {
		out = append(out, mui.Span{Text: string(runes[pos:])})
	}
	return out
}

// turn is the current command: its words, steps, cards and answer.
func (p *assistantPanel) turn(t TurnView) {
	m := p.m
	mui.Row().Style(s.Gap(8), s.Align(s.Start), s.NoShrink(true)).Children(func() {
		FilledIcon("message-square", m.Body, TextTertiary).Style(s.Margin(2, 0, 0, 0)).Label("输入的是")
		mui.Spans(commandSpans(t.Command, t.Marks)).Style(s.FontSize(m.Body+1), s.TextColor(TextPrimary), s.Grow(1), s.MinWidth(0)).
			Label(t.Command)
	})
	for _, x := range t.Exchanges {
		mui.Column().Style(s.Gap(2), s.Padding(0, 0, 0, 24), s.NoShrink(true)).Children(func() {
			mui.Text(x.Question).Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
			mui.Text("→ "+x.Answer).Style(s.FontSize(m.Body), s.TextColor(TextPrimary))
		})
	}
	if len(t.Steps) > 0 {
		stepChips(t.Steps, m)
	}
	if t.Thinking != "" {
		mui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mui.Spinner().Style(s.Width(14), s.Height(14)).Label(t.Thinking)
			mui.Text(t.Thinking).Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
		})
	}
	if c := t.Confirmation; c != nil {
		p.confirmCard(*c)
	}
	if q := t.Question; q != nil {
		p.questionCard(*q)
	}
	if t.Answer != "" {
		mui.Text(t.Answer).Style(s.FontSize(m.Body+1), s.TextColor(TextPrimary), s.LineHeight(1.4), s.NoShrink(true)).Selectable()
	}
	if c := t.Changes; c != nil {
		p.changeCard(t.Key, *c)
	}
	if f := t.Focus; f != nil {
		p.focusCard(*f)
	}
	for _, c := range t.Suggestions {
		p.suggestionCard(c, t)
	}
	if e := t.Error; e != nil {
		if e.Card {
			p.errorCard(t.Key, *e)
		} else {
			color, icon := TintOrange, "circle-alert"
			if e.Cancelled {
				color, icon = TextSecondary, "circle-stop"
			}
			mui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				Icon(icon, m.Body, color)
				mui.Text(e.Message).Style(s.FontSize(m.Body), s.TextColor(color), s.Shrink(1))
				if e.Retry && p.a.Retry != nil {
					aiLink("重试", m, func() { p.a.Retry(t.Key) })
				}
			})
		}
	}
	if t.Nothing {
		mui.Text("没有需要改的。").Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
	}
	if t.Remaining != "" {
		mui.Text(t.Remaining).Style(s.FontSize(m.Caption+1), s.TextColor(TextTertiary))
	}
}

// stepChips are the tool calls, a spinner on the running one, red when
// failed.
func stepChips(steps []StepChip, m *Metrics) {
	mui.Row().Style(s.Gap(6), s.Wrap(true), s.GapY(6), s.NoShrink(true)).Children(func() {
		for _, st := range steps {
			color := TextSecondary
			if st.Failed {
				color = TintRed
			}
			label := st.Label
			if st.Running {
				label = "正在" + st.Label
			}
			mui.Row().Style(s.Gap(5), s.Height(22), s.Padding(0, 8), s.Radius(11), s.Align(s.Center), s.Background(FieldFill),
				s.MaxWidth(420)).Label(label).Children(func() {
				if st.Running {
					mui.Spinner().Style(s.Width(11), s.Height(11), s.TextColor(color))
				} else {
					Icon(st.Icon, m.Caption+1, color)
				}
				mui.Text(st.Label).Style(s.FontSize(m.Caption+1), s.TextColor(color), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			})
		}
	})
}

// versionOf counts the changes of get's value (compared deeply): a key for
// DynamicOn over a value that isn't comparable.
func versionOf[T any](get func() T) func() int {
	n := mui.NewSignal(0)
	mui.WatchFunc(get, func(T, T) { n.Set(n.Peek() + 1) }, func(x, y T) bool { return reflect.DeepEqual(x, y) })
	return n.Get
}
