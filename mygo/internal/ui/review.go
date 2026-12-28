package ui

// 回顾 (ReviewScreen.swift): how a week or a month went, from 已完成 (its
// top line 本周完成 23 件 · 查看回顾), the Sunday reminder, or the
// assistant. On a computer it takes the list's place in 已完成; on a phone
// it is pushed over 已完成.
//
//   - 本周 / 上周 / 本月 / 上月;
//   - the numbers: finished (against the stretches before), on time, new
//     against finished, focus (专注 on), habits (习惯 on);
//   - 工作记录 by day, with the tasks finished; 记一条, 复制为文字
//     (work_logs.go);
//   - charts: by day, by list, by hour;
//   - 一直拖着的: long overdue, or a month in 收集箱, each with 改到今天,
//     清日期 and 删除;
//   - 让 AI 看看: only when pressed, the totals — never a task — to the
//     assistant.

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// ReviewModel is 回顾.
type ReviewModel struct {
	// Shown: 回顾 takes 已完成's place.
	Shown *mui.Signal[bool]
	// Period is the range chosen: "this_week", "last_week", "this_month",
	// "last_month".
	Period *mui.Signal[string]
	View   func() ReviewView
	// Entry is 已完成's top line: 本周完成 23 件.
	Entry func() string
	// Open shows 回顾 (查看回顾).
	Open func()
	// AskAI is 让 AI 看看.
	AskAI func()
	// A task dragging on: 改到今天, 清日期, 删除.
	MoveToToday, ClearDate, Trash func(id string)
}

// ReviewView is what 回顾 shows.
type ReviewView struct {
	Periods []Choice
	// RangeLabel is 12月1日 – 12月7日; Month: the month's chart.
	RangeLabel string
	Month      bool
	Tiles      []ReviewTile
	ByDay      []ReviewBar
	ByList     []ReviewListBar
	// ByHour is 24 counts; Peak the hour with most (-1 none), PeakNote
	// 21 点最多.
	ByHour   []int
	Peak     int
	PeakNote string
	Stale    []ReviewStale
	// StaleMore is 还有 3 件, "" for none.
	StaleMore string
	// AskAI: the assistant is on; AskLabel 让 AI 看看本周; AskBusy: a
	// command runs.
	AskAI    bool
	AskLabel string
	AskBusy  bool
}

// ReviewTile is a number with what it's compared to.
type ReviewTile struct {
	Title, Value, Unit, Icon string
	Tint                     s.Color
	Note                     string
}

// ReviewBar is a day of the by-day chart.
type ReviewBar struct {
	Label     string
	Count     int
	Today     bool
	ShowLabel bool
}

// ReviewListBar is a list of the by-list chart.
type ReviewListBar struct {
	Name  string
	Count int
	Tint  s.Color
}

// ReviewStale is a task dragging on.
type ReviewStale struct {
	ID, Title string
	// Why is 过期 12 天 · 工作.
	Why     string
	HasDate bool
}

// reviewShown reports whether 回顾 takes the list's place.
func reviewShown(m *Model) bool {
	return m.Assistant != nil && m.Assistant.Review != nil && m.Assistant.Review.Shown.Get() && m.Current.Get() == "smart:completed"
}

// taskArea is the list of a view, or 回顾 in 已完成's place.
func (st *shellState) taskArea(p TaskListProps) mui.Element {
	if st.m.Assistant == nil || st.m.Assistant.Review == nil {
		return TaskArea(p)
	}
	r := st.m.Assistant.Review
	box := mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill))
	box.Children(func() {
		mui.Show(func() bool { return reviewShown(st.m) }, func() {
			ReviewPage(r, st.m.WorkLogs, st.d, p.Phone, func(id string) {
				if p.Phone {
					st.m.Selected.Set(id)
					if p.OnOpen != nil {
						p.OnOpen(id)
					}
					return
				}
				st.reveal("task:" + id)
			})
		}, func() { TaskArea(p) })
	})
	return box
}

// reviewEntry is 已完成's top line (ReviewEntryRow): 本周完成 23 件 · 查看回顾.
func reviewEntry(model *Model, page *mui.Memo[TaskPage], m *Metrics) {
	if model == nil || model.Assistant == nil || model.Assistant.Review == nil {
		return
	}
	r := model.Assistant.Review
	mui.Show(func() bool { return page.Get().ID == "smart:completed" }, func() {
		mui.Row().Style(s.Margin(4, 0, 4, 0), s.Padding(8, 12), s.Gap(8), s.Radius(10), s.Align(s.Center), s.NoShrink(true),
			s.Background(AccentFaint), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.85))).Role(mui.RoleButton).
			Label(func() string { return r.Entry() + "，查看回顾" }).OnClick(r.Open).Children(func() {
			Icon("chart-column", m.Body+1, Accent)
			mui.Text(r.Entry).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.NoWrap(true))
			mui.Text("·").Style(s.FontSize(m.Body), s.TextColor(TextTertiary))
			mui.Text("查看回顾").Style(s.FontSize(m.Body), s.TextColor(Accent), s.NoWrap(true))
			Icon("chevron-right", m.Caption+1, TextTertiary)
			mui.Spacer()
		})
	})
}

// ReviewPage is 回顾; w and d are for its 工作记录.
func ReviewPage(r *ReviewModel, w *WorkLogsModel, d *Dialogs, phone bool, openTask func(string)) mui.Element {
	m := metricsOf(phone)
	// Every day of 工作记录 shows; the first few again on another period.
	allDays := mui.NewSignal(false)
	mui.Watch(r.Period.Get, func(string, string) { allDays.Set(false) })
	view := mui.NewMemoFunc(r.View, nil)
	col := effScreen("回顾", phone)
	col.Children(func() {
		back := func() { r.Shown.Set(false) }
		effBar(phone, back, func() {
			if phone {
				pageTitle("回顾", m)
				return
			}
			mui.Column().Style(s.Gap(0), s.MinWidth(0)).Children(func() {
				pageTitle("回顾", m)
				mui.Text(func() string { return view.Get().RangeLabel }).Style(s.FontSize(m.Sub), s.TextColor(TextSecondary), s.NoWrap(true))
			})
		}, nil)
		effPage(phone, 760, func() {
			// On a narrow phone the dates go under the ranges.
			mui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true), s.Wrap(phone), s.Justify(s.SpaceBetween)).Children(func() {
				segments("范围", r.Period, []string{"this_week", "last_week", "this_month", "last_month"},
					[]string{"本周", "上周", "本月", "上月"})
				if phone {
					mui.Text(func() string { return view.Get().RangeLabel }).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary), s.NoWrap(true))
				}
			})
			mui.DynamicOn(versionOf(view.Get), func(int) {
				v := mui.Untrack(view.Get)
				reviewTiles(v.Tiles, phone, m)
				reviewWorkLogs(w, d, allDays, phone, m)
				reviewByDay(v, phone, m)
				if phone {
					reviewByList(v, phone, m)
					reviewByHour(v, phone, m)
				} else {
					mui.Row().Style(s.Gap(16), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
						reviewByList(v, phone, m).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
						reviewByHour(v, phone, m).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
					})
				}
				reviewStale(v, r, phone, m, openTask)
				if v.AskAI {
					reviewAsk(v, r, phone, m)
				}
			})
		})
	})
	return col
}

func reviewTiles(tiles []ReviewTile, phone bool, m *Metrics) {
	per := 3
	if phone {
		per = 2
	}
	for row := 0; row < len(tiles); row += per {
		mui.Row().Style(s.Gap(12), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			for i := row; i < row+per; i++ {
				if i >= len(tiles) {
					mui.Box().Style(s.Grow(1), s.Basis(0))
					continue
				}
				t := tiles[i]
				mui.Column().Style(panel(phone), s.Padding(14), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6)).
					Label(t.Title + " " + t.Value + t.Unit).Children(func() {
					mui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						switch t.Icon {
						case "clock", "timer":
							Icon(t.Icon, m.Sub+2, t.Tint)
						default:
							FilledIcon(t.Icon, m.Sub+2, t.Tint)
						}
						mui.Text(t.Title).Style(s.FontSize(m.Sub+2), s.TextColor(TextSecondary), s.SingleLine(true))
					})
					mui.Row().Style(s.Gap(2), s.Align(s.End)).Children(func() {
						mui.Text(t.Value).Style(s.FontSize(26), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.NoWrap(true))
						if t.Unit != "" {
							mui.Text(t.Unit).Style(s.FontSize(m.Sub+2), s.TextColor(TextSecondary), s.NoWrap(true), s.Margin(0, 0, 4, 0))
						}
					})
					// Two lines kept for every note, so a row's tiles are as tall.
					mui.Text(t.Note+" ").Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.MaxLines(2),
						s.MinHeight((m.Caption+1)*2.6))
				})
			}
		})
	}
}

// reviewPanel is a chart's card with its heading.
func reviewPanel(title string, phone bool, m *Metrics, aside string, fn func()) mui.Element {
	col := mui.Column().Style(panel(phone), s.Gap(10))
	col.Children(func() {
		mui.Row().Style(s.Align(s.Center)).Children(func() {
			panelHeading(title, m)
			mui.Spacer()
			if aside != "" {
				mui.Text(aside).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.NoWrap(true))
			}
		})
		fn()
	})
	return col
}

// bars draws a column chart: counts as bars from the bottom, the largest
// as high as the chart; tint gives a bar's colour.
func bars(counts []int, height float32, gap float32, radius float32, tint func(i int) s.Color) mui.Element {
	top := 0
	for _, c := range counts {
		top = max(top, c)
	}
	return mui.Row().Style(s.Height(height), s.Gap(gap), s.Align(s.End), s.NoShrink(true)).Children(func() {
		for i, c := range counts {
			h := float32(0)
			if top > 0 {
				h = height * float32(c) / float32(top)
			}
			// A slot of its share, the bar no wider than 36 in it.
			mui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.Center), s.Align(s.End)).Children(func() {
				mui.Box().Style(s.Grow(1), s.MaxWidth(36), s.Height(max(h, 0)), s.Radius(radius), s.Background(tint(i)))
			})
		}
	})
}

func reviewByDay(v ReviewView, phone bool, m *Metrics) {
	counts := make([]int, len(v.ByDay))
	for i, d := range v.ByDay {
		counts[i] = d.Count
	}
	top := 0
	for _, c := range counts {
		top = max(top, c)
	}
	gap := float32(10)
	if v.Month {
		gap = 3
	}
	reviewPanel("每天完成", phone, m, "", func() {
		mui.Row().Style(s.Gap(8), s.NoShrink(true)).Label("每天完成的任务数").Children(func() {
			// The scale: the top and the middle.
			mui.Column().Style(s.Height(150), s.Justify(s.SpaceBetween), s.Align(s.End), s.Width(20), s.NoShrink(true)).Children(func() {
				mui.Text(strconv.Itoa(top)).Style(s.FontSize(m.Caption), s.TextColor(TextTertiary))
				mui.Text("0").Style(s.FontSize(m.Caption), s.TextColor(TextTertiary))
			})
			mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				bars(counts, 150, gap, 4, func(i int) s.Color {
					if v.ByDay[i].Today {
						return Accent
					}
					return Accent.Alpha(0.55)
				}).Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(Separator))
				mui.Row().Style(s.Gap(gap), s.NoShrink(true)).Children(func() {
					for _, d := range v.ByDay {
						label := ""
						if d.ShowLabel {
							label = d.Label
						}
						mui.Text(label).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontSize(m.Caption), s.TextColor(TextSecondary),
							s.TextAlign(s.Center), s.NoWrap(true), s.Overflow(s.Visible))
					}
				})
			})
		})
	})
}

func reviewByList(v ReviewView, phone bool, m *Metrics) mui.Element {
	return reviewPanel("按清单", phone, m, "", func() {
		if len(v.ByList) == 0 {
			mui.Box().Style(s.MinHeight(120), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				mui.Text("还没有完成的任务").Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
			})
			return
		}
		top := 0
		for _, b := range v.ByList {
			top = max(top, b.Count)
		}
		mui.Column().Style(s.Gap(8)).Label("按清单的完成数").Children(func() {
			for _, b := range v.ByList {
				mui.Row().Style(s.Gap(8), s.Align(s.Center), s.Height(20)).Children(func() {
					mui.Text(b.Name).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.Width(64), s.SingleLine(true), s.NoShrink(true))
					mui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
						frac := float32(b.Count) / float32(max(top, 1))
						mui.Box().Style(s.Grow(frac), s.Basis(0), s.Height(16), s.Radius(4), s.Background(b.Tint))
						mui.Text(strconv.Itoa(b.Count)).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.NoShrink(true))
						mui.Box().Style(s.Grow(1-frac), s.Basis(0))
					})
				})
			}
		})
	})
}

func reviewByHour(v ReviewView, phone bool, m *Metrics) mui.Element {
	return reviewPanel("一天里的钟点", phone, m, v.PeakNote, func() {
		mui.Column().Style(s.Gap(6)).Label("一天里各个钟点完成的任务数").Children(func() {
			bars(v.ByHour, 120, 2, 2, func(i int) s.Color {
				if i == v.Peak {
					return TintIndigo
				}
				return TintIndigo.Alpha(0.45)
			}).Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(Separator))
			mui.Row().Style(s.NoShrink(true)).Children(func() {
				for _, h := range []string{"0", "6", "12", "18"} {
					mui.Text(h).Style(s.Grow(1), s.Basis(0), s.FontSize(m.Caption), s.TextColor(TextSecondary))
				}
			})
		})
	})
}

func reviewStale(v ReviewView, r *ReviewModel, phone bool, m *Metrics, openTask func(string)) {
	reviewPanel("一直拖着的", phone, m, "过期 7 天以上、收集箱里 30 天以上", func() {
		if len(v.Stale) == 0 {
			mui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(6, 0)).Children(func() {
				Icon("circle-check", m.Body, TextSecondary)
				mui.Text("没有拖着的任务").Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
			})
			return
		}
		for i, t := range v.Stale {
			if i > 0 {
				mui.Box().Style(s.Height(1), s.Background(Separator), s.NoShrink(true))
			}
			mui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(6, 0), s.NoShrink(true)).Children(func() {
				mui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0), s.Cursor(s.CursorPointer)).Role(mui.RoleButton).Label(t.Title).
					OnClick(func() { openTask(t.ID) }).Children(func() {
					mui.Text(t.Title).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
					mui.Text(t.Why).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.SingleLine(true))
				})
				aiLink("改到今天", m, func() { r.MoveToToday(t.ID) })
				if t.HasDate {
					aiLink("清日期", m, func() { r.ClearDate(t.ID) })
				}
				mui.ButtonBase().Label("删除").OnClick(func() { r.Trash(t.ID) }).Style(s.TextColor(TintRed), s.Cursor(s.CursorPointer),
					s.Hover(s.Opacity(0.75))).Children(func() {
					mui.Text("删除").Style(s.FontSize(m.Body), s.NoWrap(true))
				})
			})
		}
		if v.StaleMore != "" {
			mui.Text(v.StaleMore).Style(s.FontSize(m.Caption+1), s.TextColor(TextSecondary), s.Margin(4, 0, 0, 0))
		}
	})
}

func reviewAsk(v ReviewView, r *ReviewModel, phone bool, m *Metrics) {
	mui.Column().Style(panel(phone), s.Gap(8)).Children(func() {
		mui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			FilledIcon("sparkles", m.Body+1, Accent)
			panelHeading("让 AI 看看", m)
		})
		mui.Text("把上面的汇总数字（不是任务明细）发给 AI，回最多三条要注意的和怎么做，能落到任务上的可以一键采纳。用一次 AI。").
			Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
		mui.Row().Children(func() {
			b := mui.ButtonBase().Label(v.AskLabel).OnClick(r.AskAI).Style(s.Height(m.Body+13), s.Padding(0, 14), s.Gap(5),
				s.Radius(m.Body+13), s.Align(s.Center), s.Background(Accent), s.TextColor(TextOnAccent), s.Cursor(s.CursorPointer),
				s.Hover(s.Opacity(0.9)), s.Disabled(s.Opacity(0.5)))
			b.Disabled(v.AskBusy).Children(func() {
				Icon("sparkles", m.Body, s.Color{})
				mui.Text(v.AskLabel).Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.NoWrap(true))
			})
		})
	})
}
