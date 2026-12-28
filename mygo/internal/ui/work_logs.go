package ui

// 工作记录 (WorkLogs/WorkLogViews.swift, WorkLogEditor.swift): what was
// done, by day. 进度记录 in a task's detail lists the task's, newest day
// first; 工作记录 in 回顾 lists the period's days, each with the tasks
// finished; the editor (记进度, 记一条, 编辑记录) takes the text and the
// day, 今天, 昨天 and 前天 one click, for what wasn't written down at the
// time.

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// WorkLogsModel is the work logs: what the screens read and do.
type WorkLogsModel struct {
	// Today is today's key (2026-12-07).
	Today func() string
	// Draft is what the editor starts from: a log's (id), or a new one on
	// a task (taskID, "" for none), today.
	Draft func(id, taskID string) WorkLogDraft
	// Save keeps the editor's: a new log (id ""), or the log's new day and
	// text.
	Save func(id string, d WorkLogDraft)
	// Delete deletes a log, with an undo; Copy puts its text on the
	// clipboard.
	Delete, Copy func(id string)
	// Notice says that the server can't take them, "" while it can.
	Notice func() string
	// Review are the days of 回顾's period with something to show, newest
	// first; CopyReview is 复制为文字; CopyHint its tooltip.
	Review     func() []WorkLogDay
	CopyReview func()
	CopyHint   func() string
}

// WorkLogDraft is what the editor edits.
type WorkLogDraft struct {
	// Day is the day's key.
	Day     string
	Content string
	// TaskID is the task it is progress on, "" for none; TaskTitle its
	// title, "" when it's gone.
	TaskID, TaskTitle string
}

// WorkLogItem is a log as it is listed: its text, and under it what isn't
// clear from where it's listed (its day, or its task).
type WorkLogItem struct {
	ID, Content, Note string
}

// WorkLogDay is a day of 回顾's 工作记录.
type WorkLogDay struct {
	// Title is 今天, 周一 / 12月1日, 周二.
	Title string
	Logs  []WorkLogItem
	// Finished is 完成 2 件：a、b, "" for none.
	Finished string
}

// workLogEdit is the log the editor is open on: id "" writes a new one, on
// a task or on its own.
type workLogEdit struct {
	open       bool
	id, taskID string
}

// EditWorkLog opens the editor on a log; AddWorkLog on a new one, on a task
// ("" for none).
func (d *Dialogs) EditWorkLog() func(id string) {
	if d == nil || d.m.WorkLogs == nil {
		return nil
	}
	return func(id string) { d.workLog.Set(workLogEdit{open: true, id: id}) }
}

func (d *Dialogs) AddWorkLog() func(taskID string) {
	if d == nil || d.m.WorkLogs == nil {
		return nil
	}
	return func(taskID string) { d.workLog.Set(workLogEdit{open: true, taskID: taskID}) }
}

// The most entries (detail) and days (回顾: a week's) listed until asked
// for all.
const (
	workLogsShort    = 5
	workLogDaysShort = 7
)

// workLogsSection is 进度记录 of a task's detail.
func workLogsSection(id string, get func() TaskDetail, trashed func() bool, model *Model, d *Dialogs, m *Metrics) {
	w := model.WorkLogs
	add, edit := d.AddWorkLog(), d.EditWorkLog()
	if w == nil || add == nil {
		return
	}
	all := mui.NewSignal(false)
	logs := func() []WorkLogItem { return get().WorkLogs }
	mui.Show(func() bool { return !trashed() || len(logs()) > 0 }, func() {
		mui.Text(func() string {
			if n := len(logs()); n > 0 {
				return "进度记录 " + strconv.Itoa(n)
			}
			return "进度记录"
		}).Style(s.FontSize(m.Body), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.Margin(20, 10, -4, 10)).Role(mui.RoleHeading)
		mui.Column().Style(card).Children(func() {
			mui.Show(func() bool { return w.Notice() != "" }, func() {
				workLogNotice(w, m)
				Hairline()
			})
			mui.Show(func() bool { return !trashed() }, func() {
				mui.Row().Style(cardRow, s.Height(m.CardRow+1), s.Gap(8)).Children(func() {
					PlainButton("记一下进展", func() { add(id) }, func() {
						mui.Box().Style(s.Width(m.Check), s.Align(s.Center), s.NoShrink(true)).Children(func() { Icon("plus", 16, Accent) })
						mui.Text("记一下进展").Style(s.FontSize(m.Body), s.TextColor(Accent), s.NoWrap(true))
					}).Style(s.Gap(8), s.Grow(1), s.Justify(s.Start)) // the whole row, not just the words
				})
			})
			mui.For(func() []WorkLogItem {
				if l := logs(); !all.Get() && len(l) > workLogsShort {
					return l[:workLogsShort]
				}
				return logs()
			}, func(l WorkLogItem) WorkLogItem { return l }, func(l WorkLogItem) {
				first := func() bool {
					x := logs()
					return trashed() && len(x) > 0 && x[0].ID == l.ID
				}
				mui.Box().Style(s.Height(1), s.Background(Separator), s.NoShrink(true), s.Invisible(first))
				workLogRow(l, w, edit, trashed, m).Style(s.Padding(8, 0))
			})
			mui.Show(func() bool { return !all.Get() && len(logs()) > workLogsShort }, func() {
				Hairline()
				mui.Row().Style(cardRow, s.Height(m.CardRow)).Children(func() {
					showAll(func() string { return "显示全部 " + strconv.Itoa(len(logs())) + " 条" }, all, m)
				})
			})
		})
	})
}

// showAll is 显示全部 N 条 / 天.
func showAll(text func() string, all *mui.Signal[bool], m *Metrics) {
	mui.ButtonBase().Label(text).OnClick(func() { all.Set(true) }).
		Style(s.TextColor(Accent), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.75)), s.AlignSelf(s.Start)).
		Children(func() { mui.Text(text).Style(s.FontSize(m.Body), s.NoWrap(true)) })
}

// workLogNotice says that the server can't take the logs.
func workLogNotice(w *WorkLogsModel, m *Metrics) {
	mui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(8, 0), s.NoShrink(true)).Children(func() {
		Icon("triangle-alert", 14, TextSecondary)
		mui.Text(w.Notice).Style(s.FontSize(m.Caption), s.TextColor(TextSecondary), s.Grow(1), s.MinWidth(0))
	})
}

// workLogRow is an entry; a click edits it.
func workLogRow(l WorkLogItem, w *WorkLogsModel, edit func(id string), readOnly func() bool, m *Metrics) mui.Element {
	row := mui.ButtonBase().Label("工作记录 "+l.Content).OnClick(func() { edit(l.ID) }).Disabled(readOnly).DimDisabled(false).
		Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(2), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7)))
	row.ContextMenu(func(menu *mui.Menu) {
		menu.Item("拷贝").OnClick(func() { w.Copy(l.ID) })
		if !mui.Untrack(readOnly) {
			menu.Item("编辑…").OnClick(func() { edit(l.ID) })
			menu.Separator()
			menu.Item("删除").OnClick(func() { w.Delete(l.ID) })
		}
	})
	return row.Children(func() {
		mui.Text(l.Content).Style(s.FontSize(m.Body), s.TextColor(TextPrimary), s.LineHeight(1.3))
		if l.Note != "" {
			mui.Text(l.Note).Style(s.FontSize(m.Caption), s.TextColor(TextSecondary), s.SingleLine(true))
		}
	})
}

// reviewWorkLogs is 工作记录 of 回顾; all is whether every day shows, kept
// by the page (this is made again as the numbers change).
func reviewWorkLogs(w *WorkLogsModel, d *Dialogs, all *mui.Signal[bool], phone bool, m *Metrics) {
	add, edit := d.AddWorkLog(), d.EditWorkLog()
	if w == nil || add == nil {
		return
	}
	mui.Column().Style(panel(phone), s.Gap(10)).Children(func() {
		mui.Row().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
			panelHeading("工作记录", m)
			mui.Spacer()
			aiLink("复制为文字", m, w.CopyReview).Tooltip(w.CopyHint).Disabled(func() bool { return len(w.Review()) == 0 })
			aiLink("记一条", m, func() { add("") })
		})
		mui.Show(func() bool { return w.Notice() != "" }, func() { workLogNotice(w, m) })
		mui.DynamicOn(versionOf(w.Review), func(int) {
			days := mui.Untrack(w.Review)
			if len(days) == 0 {
				mui.Text("这段时间还没有记录。下班前记一条今天做了什么，忘了的话之后可以补。").Style(s.FontSize(m.Body), s.TextColor(TextSecondary))
				return
			}
			mui.DynamicOn(all.Get, func(on bool) {
				shown := days
				if !on && len(days) > workLogDaysShort {
					shown = days[:workLogDaysShort]
				}
				mui.Column().Style(s.Gap(10), s.NoShrink(true)).Children(func() {
					for i, day := range shown {
						if i > 0 {
							Hairline()
						}
						workLogDay(day, w, edit, m)
					}
					if len(shown) < len(days) {
						showAll(func() string { return "显示全部 " + strconv.Itoa(len(days)) + " 天" }, all, m)
					}
				})
			})
		})
	})
}

func workLogDay(day WorkLogDay, w *WorkLogsModel, edit func(id string), m *Metrics) {
	mui.Column().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		mui.Text(day.Title).Style(s.FontSize(m.Sub+1), s.FontWeight(s.Semibold), s.TextColor(TextSecondary), s.SingleLine(true))
		for _, l := range day.Logs {
			workLogRow(l, w, edit, func() bool { return false }, m)
		}
		if day.Finished != "" {
			mui.Row().Style(s.Gap(6), s.Align(s.Start), s.NoShrink(true)).Children(func() {
				mui.Box().Style(s.Height((m.Sub+1)*1.3), s.Justify(s.Center), s.NoShrink(true)).Children(func() { Icon("circle-check", m.Sub+1, Accent) })
				mui.Text(day.Finished).Style(s.FontSize(m.Sub+1), s.TextColor(TextSecondary), s.LineHeight(1.3), s.Grow(1), s.MinWidth(0))
			})
		}
	})
}

// workLogEditor is 记进度, 记一条 and 编辑记录 (WorkLogEditorSheet).
func workLogEditor(p mui.Element, e workLogEdit, w *WorkLogsModel, phone bool, close func()) {
	start := mui.Untrack(func() WorkLogDraft { return w.Draft(e.id, e.taskID) })
	content := mui.NewSignal(start.Content)
	day := mui.NewSignal(start.Day)
	today := dayTime(mui.Untrack(w.Today))
	title, blank := "记一条", "做了什么？"
	switch {
	case e.id != "":
		title = "编辑记录"
	case e.taskID != "":
		title = "记进度"
	}
	if start.TaskID != "" {
		blank = "有什么进展？"
	}
	var area *mui.TextAreaElement
	// Words an input method still composes count: 保存 commits them first.
	ok := func() bool { return strings.TrimSpace(content.Get()) != "" || area != nil && area.Composing() }
	save := func() {
		if strings.TrimSpace(content.Peek()) == "" {
			return
		}
		d := start
		d.Day, d.Content = day.Peek(), content.Peek()
		close()
		w.Save(e.id, d)
	}
	sheet(p, func() string { return title }, 420, "保存", ok, close, save, func() {
		if start.TaskTitle != "" {
			mui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(0, 4), s.NoShrink(true)).Children(func() {
				Icon("list-checks", 14, TextSecondary)
				mui.Text(start.TaskTitle).Style(s.FontSize(13), s.TextColor(TextSecondary), s.SingleLine(true), s.MinWidth(0))
			})
		}
		sheetSection("", "", func() {
			area = mui.TextAreaBase(content)
			area.Lines(5, 12).Placeholder(blank).OnSubmit(func() {
				commitIn(area, func(a, b int) { area.SetTextSelection(a, b) })
				save()
			})
			typedArea(area, nil)
			area.Label("内容").Style(s.Margin(10, 0), s.MinHeight(0), s.FontSize(14), s.LineHeight(1.3), s.TextColor(TextPrimary),
				s.PlaceholderColor(TextTertiary))
			if e.id == "" || !phone {
				area.AutoFocus()
			}
		})
		sheetSection("", "", func() {
			mui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinHeight(44), s.NoShrink(true)).Children(func() {
				for back, name := range []string{"今天", "昨天", "前天"} {
					key := timeDay(today.AddDate(0, 0, -back))
					on := func() bool { return day.Get() == key }
					// The cursor stays in the text.
					mui.ButtonBase().Label(name).Checked(on).KeepFocus().OnClick(func() { day.Set(key) }).
						Style(s.Height(26), s.Padding(0, 10), s.Radius(6), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7)),
							s.Background(func() s.Color {
								if on() {
									return AccentSoft
								}
								return FieldFill
							}), s.TextColor(func() s.Color {
								if on() {
									return Accent
								}
								return TextPrimary
							})).
						Children(func() { mui.Text(name).Style(s.FontSize(13), s.NoWrap(true)) })
				}
				mui.Spacer()
				dayInput("日期", day)
			})
		})
		if e.id != "" {
			sheetSection("", "", func() {
				mui.ButtonBase().Label("删除记录").OnClick(func() {
					close()
					w.Delete(e.id)
				}).Style(s.Height(40), s.Align(s.Center), s.TextColor(TintRed), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.75)), s.AlignSelf(s.Start)).
					Children(func() { mui.Text("删除记录").Style(s.FontSize(13), s.NoWrap(true)) })
			})
		}
	})
}
