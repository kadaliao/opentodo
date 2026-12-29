package ui

// What the screens ask over the window (DialogHost.swift): the date dialog
// for a task from its menu, a line to type (添加标签, 添加分组), the list
// editor (添加清单, 编辑清单), and the questions before what can't be undone
// (删除清单, 删除过滤器, 清空垃圾桶). The shell makes them once; the screens
// open them through Dialogs.

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/ui/icons"
)

// Dialogs opens the window's dialogs. A screen given a nil *Dialogs draws
// no control that would open one.
type Dialogs struct {
	m *Model
	// schedule is the task whose date dialog shows.
	schedule *mui.Signal[string]
	// tag is the task 添加标签 is for; section the view 添加分组 is for;
	// renameTag is the tag 重命名标签 is for.
	tag       *mui.Signal[string]
	section   *mui.Signal[string]
	renameTag *mui.Signal[string]
	// list is the list editor: open, and the list it edits ("" adds one).
	list *mui.Signal[listEdit]
	// The questions: the list or filter to delete, the trash to empty.
	deleteList   *mui.Signal[string]
	deleteFilter *mui.Signal[string]
	emptyTrash   *mui.Signal[bool]
	// filter is the filter editor: the filter it edits, newFilter to add
	// one, "" shut.
	filter *mui.Signal[string]
	// sections are a list section's 重命名分组 and 删除分组 (section_menu.go).
	sections *sectionDialogs
	// picked are the picked tasks' 选择日期… and 新标签… (taskmenu_picked.go).
	picked *pickedDialogs
	// workLog is the work log editor (work_logs.go).
	workLog *mui.Signal[workLogEdit]
}

// newFilter is what Dialogs.filter holds while adding a filter.
const newFilter = "\x00new"

type listEdit struct {
	open bool
	id   string
}

// newDialogs is the dialogs of m; make puts them in the window.
func newDialogs(m *Model) *Dialogs {
	d := &Dialogs{
		m:            m,
		schedule:     mui.NewSignal(""),
		tag:          mui.NewSignal(""),
		section:      mui.NewSignal(""),
		renameTag:    mui.NewSignal(""),
		list:         mui.NewSignal(listEdit{}),
		deleteList:   mui.NewSignal(""),
		deleteFilter: mui.NewSignal(""),
		emptyTrash:   mui.NewSignal(false),
		filter:       mui.NewSignal(""),
		sections:     newSectionDialogs(),
		picked:       newPickedDialogs(),
		workLog:      mui.NewSignal(workLogEdit{}),
	}
	return d
}

// The ways to open them; each is nil when the model can't do what the
// dialog would.

func (d *Dialogs) EditSchedule() func(taskID string) {
	if d == nil || d.m.SetSchedule == nil || d.m.EditSchedule == nil {
		return nil
	}
	return d.schedule.Set
}

// AddFilter opens the filter editor on a new filter; EditFilter on one.
func (d *Dialogs) AddFilter() func() {
	if d == nil || d.m.EditFilter == nil {
		return nil
	}
	return func() { d.filter.Set(newFilter) }
}

func (d *Dialogs) EditFilter() func(filterID string) {
	if d == nil || d.m.EditFilter == nil {
		return nil
	}
	return d.filter.Set
}

func (d *Dialogs) AskTag() func(taskID string) {
	if d == nil || d.m.AddTag == nil {
		return nil
	}
	return d.tag.Set
}

func (d *Dialogs) AskRenameTag() func(tag string) {
	if d == nil || d.m.RenameTag == nil {
		return nil
	}
	return d.renameTag.Set
}

func (d *Dialogs) AskSection() func(viewID string) {
	if d == nil || d.m.AddSection == nil {
		return nil
	}
	return d.section.Set
}

func (d *Dialogs) AddList() func() {
	if d == nil || d.m.AddList == nil {
		return nil
	}
	return func() { d.list.Set(listEdit{open: true}) }
}

func (d *Dialogs) EditList() func(listID string) {
	if d == nil || d.m.UpdateList == nil {
		return nil
	}
	return func(id string) { d.list.Set(listEdit{open: true, id: id}) }
}

func (d *Dialogs) AskDeleteList() func(listID string) {
	if d == nil || d.m.DeleteList == nil {
		return nil
	}
	return d.deleteList.Set
}

func (d *Dialogs) AskDeleteFilter() func(filterID string) {
	if d == nil || d.m.DeleteFilter == nil {
		return nil
	}
	return d.deleteFilter.Set
}

func (d *Dialogs) AskEmptyTrash() func() {
	if d == nil || d.m.EmptyTrash == nil {
		return nil
	}
	return func() { d.emptyTrash.Set(true) }
}

var (
	dialogPanel = s.Of(s.Padding(0), s.Gap(0))
	dialogTitle = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.TextAlign(s.Center), s.Padding(16, 16, 10, 16), s.NoShrink(true))
	dialogField = s.Of(s.Height(32), s.Padding(0, 10), s.Radius(8), s.Background(FieldFill), s.FontSize(14), s.TextColor(TextPrimary), s.PlaceholderColor(TextSecondary))
	dialogFoot  = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Padding(12, 16, 16, 16), s.Justify(s.End), s.NoShrink(true))
	formHeader  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Margin(14, 0, 6, 0), s.NoShrink(true))
)

// width is a dialog's width, narrower in a narrow window.
func dialogWidth(w float32) func() float32 {
	size := mui.Current().Size()
	return func() float32 { return min(w, size.Get().Width-32) }
}

func (d *Dialogs) make() {
	m := d.m

	// The date dialog, from a task's menu (and a phone's detail): a panel
	// in the window's middle, a sheet from the bottom on a phone.
	size := mui.Current().Size()
	mui.DialogFor(d.schedule, func(id string, panel mui.Element) {
		start := Schedule{Time: -1, Duration: -1}
		if t := mui.Untrack(func() *TaskDetail { return detailOf(m, id) }); t != nil {
			start = t.Schedule
		} else if m.ScheduleOf != nil {
			start = m.ScheduleOf(id)
		}
		props := ScheduleEditorProps{
			Start: start,
			Edit:  m.EditSchedule,
			OnCommit: func(sc Schedule) {
				d.schedule.Set("")
				m.SetSchedule(id, sc)
			},
			OnCancel: func() { d.schedule.Set("") },
		}
		if mui.Untrack(size.Get).Width < PhoneWidth {
			props.Phone, props.Metrics = true, Phone
			panel.Style(dialogPanel, s.Width(s.Fill), s.MaxWidth(10000), s.Height(func() float32 { return size.Get().Height - 48 }),
				s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(14, 14, 0, 0), s.Overflow(s.Clip))
			ScheduleEditor(props)
			return
		}
		panel.Style(dialogPanel, s.Width(320), s.MinHeight(0))
		mui.Text("日期").Style(dialogTitle, s.Padding(14, 16, 0, 16))
		ScheduleEditor(props)
	})

	d.makeSectionDialogs()
	d.makePickedDialogs()

	// The filter editor.
	mui.DialogFor(d.filter, func(id string, panel mui.Element) {
		if id == newFilter {
			id = ""
		}
		sess := mui.Untrack(func() FilterSession { return m.EditFilter(id) })
		filterEditor(panel, sess, func() { d.filter.Set("") }, mui.Untrack(size.Get).Width < PhoneWidth)
	})

	// 添加标签: the tags in use the task hasn't, narrowed as it's typed;
	// a click takes one.
	mui.DialogFor(d.tag, func(id string, panel mui.Element) {
		var suggest func(typed string) []string
		if m.TagSuggestions != nil {
			suggest = func(typed string) []string { return m.TagSuggestions(id, typed) }
		}
		textPrompt(panel, d.tag, "添加标签", tagPlaceholder, "确定", suggest, func(text string) { m.AddTag(id, text) })
	})

	// 添加分组.
	mui.DialogFor(d.section, func(viewID string, panel mui.Element) {
		textPrompt(panel, d.section, "添加分组", "分组名称，比如“进行中”", "确定", nil, func(text string) { m.AddSection(viewID, text) })
	})

	// 重命名标签.
	mui.DialogFor(d.renameTag, func(old string, panel mui.Element) {
		panel.Style(dialogPanel, s.Width(dialogWidth(360)))
		text := mui.NewSignal(old)
		check := func(v string) (string, bool) {
			if m.CheckRenameTag != nil {
				return m.CheckRenameTag(old, v)
			}
			return "", strings.TrimSpace(v) != ""
		}
		submit := func() {
			v := text.Peek()
			if _, ok := check(v); !ok {
				return
			}
			d.renameTag.Set("")
			m.RenameTag(old, v)
		}
		mui.Text("重命名标签").Style(dialogTitle).Role(mui.RoleHeading)
		var in *mui.TextInputElement
		mui.Column().Style(s.Padding(0, 16), s.Gap(0)).Children(func() {
			in = submitOn(mui.TextInputBase(text).Placeholder("标签名称"), submit)
			in.Label("标签名称").Style(dialogField).AutoFocus()
			mui.Show(func() bool {
				note, _ := check(text.Get())
				return note != ""
			}, func() {
				mui.Text(func() string {
					note, _ := check(text.Get())
					return note
				}).Style(s.FontSize(12), s.TextColor(TextSecondary), s.Margin(6, 0, 0, 2))
			})
		})
		mui.Row().Style(dialogFoot).Children(func() {
			mui.Button("取消").OnClick(func() { d.renameTag.Set("") })
			b := mui.PrimaryButton("确定")
			b.OnClick(committing(b, submit)).Disabled(func() bool {
				v := text.Get()
				if strings.TrimSpace(v) == "" {
					return in == nil || !in.Composing()
				}
				_, ok := check(v)
				return !ok
			})
		})
	})

	// 添加清单 / 编辑清单.
	mui.DialogFor(d.list, func(e listEdit, panel mui.Element) {
		var list *ListChoice
		if e.id != "" && m.Lists != nil {
			for _, l := range mui.Untrack(m.Lists) {
				if l.ID == e.id {
					list = &l
				}
			}
		}
		listEditor(panel, list, m, func() { d.list.Set(listEdit{}) })
	})

	// 记进度 / 记一条 / 编辑记录.
	mui.DialogFor(d.workLog, func(e workLogEdit, panel mui.Element) {
		workLogEditor(panel, e, m.WorkLogs, mui.Untrack(size.Get).Width < PhoneWidth, func() { d.workLog.Set(workLogEdit{}) })
	})

	// The questions.
	listName := func(id string) string {
		if m.Lists != nil {
			for _, l := range mui.Untrack(m.Lists) {
				if l.ID == id {
					return l.Name
				}
			}
		}
		return ""
	}
	filterName := func(id string) string {
		if m.Sidebar != nil {
			if it, ok := mui.Untrack(m.Sidebar).Find("filter:" + id); ok {
				return it.Title
			}
		}
		return ""
	}
	confirm(d.deleteList, func(id string) string { return "删除清单“" + listName(id) + "”？" },
		"清单里的任务会移到垃圾桶，可以从那里恢复。", "删除", func(id string) { m.DeleteList(id) })
	confirm(d.deleteFilter, func(id string) string { return "删除过滤器“" + filterName(id) + "”？" },
		"只删除过滤器，里面的任务不受影响。", "删除", func(id string) { m.DeleteFilter(id) })
	mui.AlertDialog(d.emptyTrash, "清空垃圾桶？", "垃圾桶里的任务会被永久删除，无法恢复。",
		mui.AlertButton{Label: "取消"},
		mui.AlertButton{Label: "清空", Destructive: true, OnClick: func() { m.EmptyTrash() }})
}

// detailOf is the task's detail if it is the one open, for the date dialog
// to start from; else nil.
func detailOf(m *Model, id string) *TaskDetail {
	if m.Detail == nil {
		return nil
	}
	if t := m.Detail(); t != nil && t.ID == id {
		return t
	}
	return nil
}

// confirm asks before deleting the item item holds.
func confirm(item *mui.Signal[string], title func(id string) string, message, action string, onConfirm func(id string)) {
	open := mui.NewSignal(false)
	asked := ""
	mui.Watch(item.Get, func(id, _ string) {
		if id != "" {
			asked = id
			open.Set(true)
		}
	})
	mui.Watch(open.Get, func(on, _ bool) {
		if !on {
			item.Set("")
		}
	})
	mui.AlertDialog(open, func() string {
		if id := item.Get(); id != "" {
			return title(id)
		}
		return title(asked)
	}, message,
		mui.AlertButton{Label: "取消"},
		mui.AlertButton{Label: action, Destructive: true, OnClick: func() { onConfirm(asked) }})
}

// textPrompt is a one-line prompt (TextPromptSheet): its title, the field,
// suggestions under it when given, 取消 and the action.
func textPrompt(panel mui.Element, item *mui.Signal[string], title, placeholder, action string,
	suggest func(typed string) []string, onSubmit func(text string)) {
	panel.Style(dialogPanel, s.Width(dialogWidth(360)))
	text := mui.NewSignal("")
	submit := func(v string) {
		if strings.TrimSpace(v) == "" {
			return
		}
		item.Set("")
		onSubmit(v)
	}
	mui.Text(title).Style(dialogTitle).Role(mui.RoleHeading)
	var in *mui.TextInputElement
	mui.Column().Style(s.Padding(0, 16), s.Gap(0)).Children(func() {
		in = mui.TextInputBase(text)
		submitOn(in.Placeholder(placeholder), func() { submit(text.Peek()) }).Label(placeholder).Style(dialogField).AutoFocus()
		if suggest == nil {
			return
		}
		matches := tagMatches(suggest, text)
		mui.Show(func() bool { return len(suggest("")) > 0 }, func() {
			mui.Text(func() string {
				if strings.TrimSpace(text.Get()) == "" {
					return "已有标签"
				}
				return "匹配的标签"
			}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(TextSecondary), s.Margin(14, 0, 4, 2))
			mui.Column().Style(s.Radius(8), s.Background(CardFill), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
				mui.For(matches.Get, func(t string) string { return t }, func(tag string) {
					mui.Row().Style(s.Height(32), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
						s.Cursor(s.CursorPointer), s.Hover(s.Background(RowHover))).
						Role(mui.RoleButton).Label(tag).OnClick(func() { submit(tag) }).Children(func() {
						Icon("hash", 14, TextSecondary)
						mui.Text(tag).Style(s.FontSize(14), s.TextColor(TextPrimary), s.SingleLine(true))
					})
				})
			})
			mui.Show(func() bool { return len(matches.Get()) == 0 }, func() {
				mui.Text(func() string {
					return "没有匹配的标签，按回车新建“" + strings.TrimSpace(text.Get()) + "”。"
				}).
					Style(s.FontSize(12), s.TextColor(TextSecondary), s.Margin(6, 0, 0, 2))
			})
		})
	})
	mui.Row().Style(dialogFoot).Children(func() {
		mui.Button("取消").OnClick(func() { item.Set("") })
		// A word still being composed counts: the button commits it
		// first (ime.go).
		b := mui.PrimaryButton(action)
		b.OnClick(committing(b, func() { submit(text.Peek()) })).
			Disabled(func() bool { return strings.TrimSpace(text.Get()) == "" && !in.Composing() })
	})
}

// tagPlaceholder is in the fields tags are typed in, and names them.
const tagPlaceholder = "标签名称，多个用空格隔开"

// tagMatches are what suggest gives for text as it is typed: at most eight
// show, as typing narrows them.
func tagMatches(suggest func(typed string) []string, text *mui.Signal[string]) *mui.Memo[[]string] {
	return mui.NewMemoFunc(func() []string {
		out := suggest(text.Get())
		if len(out) > 8 {
			out = out[:8]
		}
		return out
	}, func(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") })
}

// listEditor is 添加清单 / 编辑清单 (ListEditor.swift): the name, the icon
// (符号 or Emoji by category, or one typed in), the colour.
func listEditor(panel mui.Element, list *ListChoice, m *Model, close func()) {
	panel.Style(dialogPanel, s.Width(dialogWidth(440)))
	const (
		tabSymbol = iota
		tabEmoji
		tabCustom
	)
	// Where the editor starts: the list's, or 📋 for a new one, on the tab
	// and the category holding its icon.
	start := ListChoice{Stored: "📋"}
	if list != nil {
		start = *list
	}
	startTab, startSymbol, startEmoji, startTyped := tabEmoji, icons.SymbolCatalog[0].Name, icons.EmojiCatalog[0].Name, ""
	if sym, ok := strings.CutPrefix(start.Stored, "sf:"); ok {
		startTab = tabSymbol
		for _, c := range icons.SymbolCatalog {
			if slices.Contains(c.Items, sym) {
				startSymbol = c.Name
			}
		}
	} else if e := start.Stored; e != "" {
		found := false
		for _, c := range icons.EmojiCatalog {
			if slices.Contains(c.Items, e) {
				startEmoji, found = c.Name, true
			}
		}
		if !found && m.CustomListIcon != nil {
			startTab, startTyped = tabCustom, e
		}
	}
	name := mui.NewSignal(start.Name)
	// The icon as stored: an emoji, sf:<name>, "" for none.
	stored := mui.NewSignal(start.Stored)
	color := mui.NewSignal(start.Color)
	tab := mui.NewSignal(startTab)
	symbolCat := mui.NewSignal(startSymbol)
	emojiCat := mui.NewSignal(startEmoji)
	typed := mui.NewSignal(startTyped)
	submit := func() {
		n := strings.TrimSpace(name.Peek())
		if n == "" {
			return
		}
		close()
		c := ListChoice{Name: n, Stored: stored.Peek(), Color: color.Peek()}
		if list != nil {
			c.ID = list.ID
			m.UpdateList(c)
		} else {
			m.AddList(c)
		}
	}
	tint := func() s.Color { return ListTint(color.Get(), color.Get() != 0) }

	title := "添加清单"
	if list != nil {
		title = "编辑清单"
	}
	mui.Text(title).Style(dialogTitle).Role(mui.RoleHeading)
	var nameIn *mui.TextInputElement
	mui.ScrollView().Style(s.Padding(0, 16), s.MaxHeight(460)).Children(func() {
		mui.Row().Style(s.Gap(12), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			mui.Box().Style(s.Width(40), s.Height(40), s.Radius(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
				s.Background(func() s.Color { return tint().Alpha(0.16) })).Children(func() {
				mui.DynamicOn(stored.Get, func(v string) { listGlyph(v, tint, 22) })
			})
			in := mui.TextInputBase(name)
			nameIn = in
			submitOn(in.Placeholder("清单名称"), submit).Label("清单名称").Style(dialogField, s.Grow(1), s.MinWidth(0))
			if list == nil {
				in.AutoFocus()
			}
		})

		mui.Row().Style(formHeader).Children(func() {
			mui.Text("图标").Style(s.Grow(1), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(TextPrimary))
			mui.Show(func() bool { return stored.Get() != "" }, func() {
				PlainButton("不用图标", func() { stored.Set("") }, func() {
					mui.Text("不用图标").Style(s.FontSize(12), s.TextColor(Accent))
				})
			})
		})
		labels := []string{"符号", "Emoji"}
		if m.CustomListIcon != nil {
			labels = append(labels, "自定义")
		}
		mui.Segmented(tab, labels...).FillEqually().Label("图标")
		mui.DynamicOn(tab.Get, func(t int) {
			switch t {
			case tabSymbol:
				categoryChips(icons.SymbolCatalog, symbolCat)
				iconGrid(func() []string { return catalogItems(icons.SymbolCatalog, symbolCat.Get()) }, "sf:", stored, tint)
			case tabEmoji:
				categoryChips(icons.EmojiCatalog, emojiCat)
				iconGrid(func() []string { return catalogItems(icons.EmojiCatalog, emojiCat.Get()) }, "", stored, tint)
			default:
				mui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(10, 0, 0, 0), s.NoShrink(true)).Children(func() {
					take := func() {
						if v := m.CustomListIcon(typed.Peek()); v != "" {
							stored.Set(v)
						}
					}
					in := mui.TextInputBase(typed)
					submitOn(in.Placeholder("输入一个 emoji，或一两个字"), take).OnChange(take).Label("自定义图标").Style(dialogField, s.Grow(1))
				})
			}
		})

		mui.Row().Style(formHeader, s.Margin(18, 0, 8, 0)).Children(func() {
			mui.Text("颜色").Style(s.Grow(1), s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(TextPrimary))
			mui.Show(func() bool { return color.Get() != 0 }, func() {
				PlainButton("默认", func() { color.Set(0) }, func() {
					mui.Text("默认").Style(s.FontSize(12), s.TextColor(Accent))
				})
			})
		})
		// The twelve colours fit one row of the narrowest dialog.
		mui.Row().Style(s.Gap(4), s.Wrap(true), s.NoShrink(true)).Children(func() {
			for _, c := range ListColors {
				on := func() bool {
					cur := color.Get()
					if cur == 0 {
						cur = ListColors[0]
					}
					return cur == c
				}
				mui.ButtonBase().Label("颜色").Checked(on).OnClick(func() { color.Set(c) }).
					Style(s.Width(28), s.Height(28), s.Radius(14), s.Padding(3), s.Cursor(s.CursorPointer),
						s.BorderWidth(2), s.BorderColor(func() s.Color {
							if on() {
								return TextPrimary.Alpha(0.6)
							}
							return s.Transparent
						})).
					Children(func() {
						mui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(11), s.Background(ARGB(c)))
					})
			}
		})
		mui.Text("符号图标和没有图标时的默认图标用这个颜色。").Style(s.FontSize(12), s.TextColor(TextSecondary), s.Margin(8, 0, 0, 0))
	})
	mui.Row().Style(dialogFoot).Children(func() {
		mui.Button("取消").OnClick(close)
		action := "添加"
		if list != nil {
			action = "完成"
		}
		b := mui.PrimaryButton(action)
		b.OnClick(committing(b, submit)).Disabled(func() bool { return !hasText(name.Get(), nameIn) })
	})
}

func catalogItems(cats []icons.Category, name string) []string {
	for _, c := range cats {
		if c.Name == name {
			return c.Items
		}
	}
	return nil
}

// listGlyph is an icon as stored, by itself: a symbol in the list's colour,
// an emoji or a character or two as text, the plain list icon for none.
func listGlyph(stored string, tint func() s.Color, size float32) {
	if sym, ok := strings.CutPrefix(stored, "sf:"); ok || stored == "" {
		name := "list"
		if ok {
			name = "sf:" + sym
		}
		mui.Icon(glyph(name, size, false)).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(tint))
		return
	}
	fs := size
	if len([]rune(stored)) > 1 && !isEmojiRun(stored) {
		fs = size * 0.6
	}
	mui.Text(stored).Style(s.FontSize(fs), s.LineHeight(1), s.NoWrap(true), s.TextColor(TextPrimary))
}

// isEmojiRun reports whether every rune of v is past the Latin, CJK and
// symbol blocks a typed-in name uses: an emoji sequence (with its joiners
// and selectors) draws at full size, letters smaller.
func isEmojiRun(v string) bool {
	for _, r := range v {
		if r < 0x2000 || (r >= 0x3000 && r < 0xA000) {
			return false
		}
	}
	return true
}

// categoryChips is a tab's categories, a row of chips.
func categoryChips(cats []icons.Category, chosen *mui.Signal[string]) {
	mui.Row().Style(s.Gap(6), s.Wrap(true), s.Margin(10, 0, 4, 0), s.NoShrink(true)).Children(func() {
		for _, c := range cats {
			on := func() bool { return chosen.Get() == c.Name }
			mui.ButtonBase().Label(c.Name).Checked(on).OnClick(func() { chosen.Set(c.Name) }).
				Style(s.Height(24), s.Padding(0, 10), s.Radius(12), s.Cursor(s.CursorPointer),
					s.Background(func() s.Color {
						if on() {
							return AccentSoft
						}
						return FieldFill
					}),
					s.TextColor(func() s.Color {
						if on() {
							return Accent
						}
						return TextPrimary
					})).
				Children(func() {
					mui.Text(c.Name).Style(s.FontSize(13), s.NoWrap(true), s.FontWeight(func() s.Weight {
						if on() {
							return s.Semibold
						}
						return s.Regular
					}))
				})
		}
	})
}

// iconGrid is a category's icons; a click chooses one (prefix makes what
// is stored: "sf:" for symbols).
func iconGrid(items func() []string, prefix string, stored *mui.Signal[string], tint func() s.Color) {
	mui.Row().Style(s.Gap(6), s.Wrap(true), s.Margin(4, 0, 0, 0), s.NoShrink(true)).Children(func() {
		mui.For(items, func(it string) string { return it }, func(it string) {
			value := prefix + it
			on := func() bool { return stored.Get() == value }
			mui.ButtonBase().Label(it).Checked(on).OnClick(func() { stored.Set(value) }).
				Style(s.Width(40), s.Height(40), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
					s.Background(func() s.Color {
						if on() {
							return Accent.Alpha(0.2)
						}
						return s.Transparent
					}), s.Hover(s.Background(RowHover))).
				Children(func() { listGlyph(value, tint, 24) })
		})
	})
}
