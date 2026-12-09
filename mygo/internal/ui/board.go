package ui

// A list as a board (看板, BoardView.swift and BoardCard.swift): a column
// per section, cards dragged within and between columns (a line shows
// where a card would land; out of 自定义 order the whole column lights up,
// as only the column counts), a field per column for adding, the finished
// cards folded away at the bottom of each, a menu per section's column
// (重命名, 左移 / 右移, 删除分组) and 添加分组 at the far right. It scrolls
// sideways; each column scrolls on its own. A phone shows one column and a
// bit of the next and snaps column by column; nothing drags there (a finger
// moving in a scroll area scrolls it).

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// The board's sizes and colours (BoardLayout, BoardStyle).
const (
	boardColumnWidth  = 272
	boardCardRadius   = 12
	boardColumnRadius = 16
)

var (
	// boardCardFill is white in light mode; in dark mode a step above the
	// column.
	boardCardFill   = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#333333"))
	boardColumnFill = s.LightDark(s.RGBA(0, 0, 0, 0.04), s.RGBA(255, 255, 255, 0.05))
	boardCardLine   = s.LightDark(s.RGBA(0, 0, 0, 0.06), s.RGBA(255, 255, 255, 0.06))
)

// boardHover is where a card dragged over a column would land: before the
// card at Index (len: at the end); Lit lights the whole column instead.
type boardHover struct {
	Column string
	Index  int
	Lit    bool
}

type boardView struct {
	p     TaskListProps
	lay   *LayoutsModel
	met   *Metrics
	phone bool
	board *mui.Memo[BoardData]
	// adding is the column whose field shows; showDone the columns whose
	// finished cards show.
	adding   *mui.Signal[string]
	showDone *mui.Set[string]
	hover    *mui.Signal[boardHover]
	chosen   *mui.Selector[string]
	// rename and remove are the sections the dialogs are for.
	rename, remove *mui.Signal[string]
	// cards are the cards on screen, by column and task: where a drop
	// lands is worked out from them.
	cards map[string]map[string]mui.Element
	// pager turns a phone's board a column at a time (board_pager.go).
	pager *boardPager
	// cols drags columns by their tops (board_columns.go).
	cols *boardColumns
}

// BoardView is the view's list as a board, under the list's header.
func BoardView(p TaskListProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	bv := &boardView{
		p: p, lay: p.Model.Layouts, met: m, phone: p.Phone,
		board:    mui.NewMemoFunc(p.Model.Layouts.Board, func(a, b BoardData) bool { return reflect.DeepEqual(a, b) }),
		adding:   mui.NewSignal(""),
		showDone: mui.NewSet[string](),
		hover:    mui.NewSignal(boardHover{}),
		chosen:   mui.NewSelector(p.Selected),
		rename:   mui.NewSignal(""),
		remove:   mui.NewSignal(""),
		cards:    map[string]map[string]mui.Element{},
	}
	page := mui.NewMemoFunc(p.Page, func(a, b TaskPage) bool { return reflect.DeepEqual(a, b) })
	// 新建任务 opens the first column's field.
	newTask := func() {
		if cols := mui.Untrack(bv.board.Get).Columns; len(cols) > 0 && bv.lay.AddCard != nil {
			bv.adding.Set(cols[0].Key)
		}
	}
	// Ctrl+N, the tray's 快速添加 and the global shortcut too, as the
	// list's (tasklist.go).
	if !p.Phone {
		mui.Shortcut(mui.Cmd, mui.KeyN, newTask)
		if p.FocusAdd != nil {
			*p.FocusAdd = newTask
		}
	}
	bg := WindowBackground
	if p.Phone {
		bg = PhoneBackground
	}
	col := mui.Column().Style(listColumn, s.Background(bg)).Label("看板")
	col.Children(func() {
		if p.Phone {
			phoneListHeader(page, p.OnBack, newTask, p.Model, p.Dialogs, m)
		} else {
			listHeaderBar(page, p.OnBack, newTask, p.Model, p.Dialogs, m)
		}
		keys := mui.NewMemoFunc(func() []string {
			var out []string
			for _, c := range bv.board.Get().Columns {
				out = append(out, c.Key)
			}
			return out
		}, slices.Equal)
		pad := float32(16)
		strip := mui.Row().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.ScrollX), s.Align(s.Stretch), s.Gap(12),
			s.Padding(4, pad, 12, pad)).Label("分组")
		if p.Phone {
			strip.ScrollSnap(s.SnapMandatory).Style(s.Padding(4, pad, TabBarSpace+8, pad))
			size := mui.Current().Size()
			bv.pager = &boardPager{scroll: mui.NewScrollState(), gap: 12,
				width: func() float32 { return phoneColumnWidth(mui.Untrack(size.Get).Width) }}
			strip.TrackScroll(bv.pager.scroll)
		}
		strip.Children(func() {
			mui.For(keys.Get, func(k string) string { return k }, func(k string) { bv.column(k) })
			if ask := p.Dialogs.AskSection(); ask != nil {
				b := PlainButton("添加分组", func() { ask(mui.Untrack(bv.board.Get).ViewID) }, func() {
					Icon("plus", 14, Accent)
					mui.Text("添加分组").Style(s.FontSize(m.Body), s.TextColor(Accent), s.NoWrap(true))
				})
				b.Style(s.Height(28), s.Padding(0, 8), s.Margin(6, 8, 0, 0), s.NoShrink(true), s.Align(s.Center), s.AlignSelf(s.Start))
				if p.Phone {
					// A stop of its own at the end: the columns' starts
					// are the only others, and with one column the
					// strip always sprang back to it.
					b.Style(s.SnapAlign(s.End))
				}
			}
		})
		layoutBatch(p, func() []string { return boardOrder(mui.Untrack(bv.board.Get)) }, m)
	})
	bv.dialogs()
	return col
}

// columnOf is the column with the key as it is now, for handlers.
func (bv *boardView) columnOf(key string) (BoardColumn, bool) {
	for _, c := range mui.Untrack(bv.board.Get).Columns {
		if c.Key == key {
			return c, true
		}
	}
	return BoardColumn{}, false
}

// drags reports whether cards drag: with a mouse, when drops are taken.
func (bv *boardView) drags() bool { return !bv.phone && bv.lay.DropOnBoard != nil }

// column is a section's column: its header, its field, its cards, the
// space at its end and its finished cards.
func (bv *boardView) column(key string) {
	m := bv.met
	col := mui.NewMemoFunc(func() BoardColumn {
		for _, c := range bv.board.Get().Columns {
			if c.Key == key {
				return c
			}
		}
		return BoardColumn{Key: key}
	}, func(a, b BoardColumn) bool { return reflect.DeepEqual(a, b) })
	refs := map[string]mui.Element{}
	bv.cards[key] = refs
	mui.OnCleanup(func() { delete(bv.cards, key) })
	lit := func() bool { h := bv.hover.Get(); return h.Lit && h.Column == key }
	el := mui.Column().Style(s.NoShrink(true), s.Radius(boardColumnRadius), s.Background(boardColumnFill),
		s.When(lit, s.Of(s.Background(Accent.Alpha(0.08)), s.BorderWidth(1.5), s.BorderColor(Accent.Alpha(0.6))))).
		Role(mui.RoleGroup).Label(func() string { return col.Get().Title })
	if bv.phone {
		size := mui.Current().Size()
		el.Style(s.Width(func() float32 { return phoneColumnWidth(size.Get().Width) }), s.SnapAlign(s.Start))
		bv.pager.follow(el)
	} else {
		el.Style(s.Width(boardColumnWidth))
	}
	el.Children(func() {
		bv.columnLines(key)
		bv.columnHeader(col)
		mui.Show(func() bool { return bv.adding.Get() == key && bv.lay.AddCard != nil }, func() {
			bv.addField(col)
		})
		mui.ScrollView().Style(s.Grow(1), s.Padding(0, 8, 8, 8), s.Gap(8)).Children(func() {
			mui.For(func() []TaskRow { return col.Get().Cards }, func(t TaskRow) string { return t.ID }, func(t TaskRow) {
				index := func() int {
					return slices.IndexFunc(col.Get().Cards, func(c TaskRow) bool { return c.ID == t.ID })
				}
				wrap := mui.Box().Style(s.NoShrink(true))
				refs[t.ID] = wrap
				mui.OnCleanup(func() { delete(refs, t.ID) })
				wrap.Children(func() {
					card := bv.card(t, key)
					if bv.drags() && !t.Done {
						card.DragFrom(func() any {
							ids := draggedIDs(bv.p.Model, t.ID, boardOpen(mui.Untrack(bv.board.Get)))
							return TaskDrag{IDs: ids, Lead: t.ID, Origin: "board", Group: key, Title: t.Title}
						}).OnDragging(func(on bool) {
							if !on {
								bv.hover.Set(boardHover{})
							}
						})
					}
					bv.line(func() bool { h := bv.hover.Get(); return !h.Lit && h.Column == key && h.Index == index() })
				})
			})
			// The rest of the column takes a drop at the end.
			mui.Box().Style(s.NoShrink(true)).Children(func() {
				// The hint only where a card can be dragged here.
				mui.Show(func() bool { return len(col.Get().Cards) == 0 && bv.drags() }, func() {
					mui.Box().Style(s.Height(80), s.Radius(boardCardRadius), s.Align(s.Center), s.Justify(s.Center)).
						Draw(func(p *mui.Painter, r mui.Rect) { p.StrokeDashed(r, TextTertiary, boardCardRadius, 1) }).
						Children(func() {
							mui.Text("拖任务到这里").Style(s.FontSize(m.Sub), s.TextColor(TextTertiary))
						})
				}, func() {
					mui.Box().Style(s.Height(40))
				})
				bv.line(func() bool {
					h := bv.hover.Get()
					return !h.Lit && h.Column == key && h.Index == len(col.Get().Cards) && len(col.Get().Cards) > 0
				})
			})
			mui.Show(func() bool { return len(col.Get().Done) > 0 }, func() { bv.doneCards(col) })
		})
	})
	if bv.drags() {
		bv.drops(el, key, refs)
	}
	bv.columnDrops(el, key)
}

// line is the insertion line over the top of its parent, while on.
func (bv *boardView) line(on func() bool) {
	mui.Show(on, func() {
		mui.Box().Style(s.Position(s.Absolute), s.Left(-2), s.Right(-2), s.Top(-5), s.Height(2), s.Radius(1), s.Background(Accent)).
			Role(mui.RoleSeparator).Label("放在这里")
	})
}

// drops takes cards dropped on the column: before the card whose top half
// the pointer is over, else at the end; out of 自定义 order only into
// another column.
func (bv *boardView) drops(el mui.Element, key string, refs map[string]mui.Element) {
	el.OnDragMove(func(v TaskDrag, at mui.Point) { bv.hover.Set(bv.hoverAt(key, v, at, refs)) })
	el.OnDragOver(func(v TaskDrag, in bool) {
		if !in && bv.hover.Peek().Column == key {
			bv.hover.Set(boardHover{})
		}
	})
	el.OnDrop(func(v TaskDrag, at mui.Point) {
		h := bv.hoverAt(key, v, at, refs)
		bv.hover.Set(boardHover{})
		if h.Column != "" {
			bv.lay.DropOnBoard(mui.Untrack(bv.board.Get).ViewID, v.IDs, key, h.Index)
		}
	})
}

func (bv *boardView) hoverAt(key string, v TaskDrag, at mui.Point, refs map[string]mui.Element) boardHover {
	c, ok := bv.columnOf(key)
	manual := mui.Untrack(bv.board.Get).Manual
	if !ok || v.Handle || len(v.IDs) == 0 || (!manual && v.Group == key) {
		return boardHover{}
	}
	if !manual {
		return boardHover{Column: key, Index: len(c.Cards), Lit: true}
	}
	return boardHover{Column: key, Index: indexAt(c.Cards, refs, at)}
}

// indexAt is where a task let go at a point goes among rows (by their
// elements): before the first whose middle is below it, else at the end.
func indexAt(rows []TaskRow, refs map[string]mui.Element, at mui.Point) int {
	for i, r := range rows {
		el, ok := refs[r.ID]
		if !ok {
			continue
		}
		if _, ly, ok := el.WindowToLocal(at.X, at.Y); ok && ly < el.LayoutBounds().H/2 {
			return i
		}
	}
	return len(rows)
}

// columnHeader is a column's top: its title and count, + for its field,
// and a section's ⋯.
func (bv *boardView) columnHeader(col *mui.Memo[BoardColumn]) {
	m := bv.met
	head := mui.Row().Style(s.Padding(10, 8, 10, 14), s.Gap(6), s.Align(s.Center), s.NoShrink(true))
	bv.columnSource(head, col)
	head.Children(func() {
		mui.Text(func() string { return col.Get().Title }).
			Style(s.FontSize(m.Body+1), s.FontWeight(s.Semibold), s.TextColor(TextPrimary), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).
			Role(mui.RoleHeading)
		mui.Text(func() string { return strconv.Itoa(len(col.Get().Cards)) }).
			Style(s.FontSize(m.Sub), s.TextColor(TextSecondary), s.NoWrap(true), s.FontFeatures("tnum"))
		mui.Spacer()
		if bv.lay.AddCard != nil {
			label := func() string { return "在“" + col.Get().Title + "”里添加任务" }
			key := mui.Untrack(col.Get).Key
			b := mui.ButtonBase().Label(label).Tooltip(label).Style(plainButton, s.Width(22), s.Height(22), s.Align(s.Center), s.Justify(s.Center)).
				OnClick(func() {
					if bv.adding.Peek() == key {
						bv.adding.Set("")
					} else {
						bv.adding.Set(key)
					}
				})
			b.Children(func() {
				mui.Icon(func() *mui.SVG {
					if bv.adding.Get() == key {
						return iconSVG("x")
					}
					return iconSVG("plus")
				}).Style(s.Width(16), s.Height(16), s.TextColor(TextPrimary))
			})
		}
		mui.Show(func() bool { return col.Get().Section && bv.hasSectionMenu() }, func() {
			PlainButton("分组操作", nil, func() { Icon("ellipsis", 16, TextPrimary) }).Tooltip("分组操作").
				Style(s.Width(22), s.Height(22), s.Align(s.Center), s.Justify(s.Center)).
				Menu(func(menu *mui.Menu) { bv.sectionMenu(menu, mui.Untrack(col.Get)) })
		})
	})
}

func (bv *boardView) hasSectionMenu() bool {
	return bv.lay.RenameSection != nil || bv.lay.ShiftSection != nil || bv.lay.DeleteSection != nil
}

// sectionMenu is a section's ⋯ (SectionMenu, horizontal): 重命名, 左移 /
// 右移 where it can go, 删除分组.
func (bv *boardView) sectionMenu(menu *mui.Menu, c BoardColumn) {
	viewID := mui.Untrack(bv.board.Get).ViewID
	if bv.lay.RenameSection != nil {
		menu.Item("重命名").OnClick(func() { bv.rename.Set(c.Key) })
	}
	if bv.lay.ShiftSection != nil {
		if !c.First {
			menu.Item("左移").OnClick(func() { bv.lay.ShiftSection(viewID, c.Key, -1) })
		}
		if !c.Last {
			menu.Item("右移").OnClick(func() { bv.lay.ShiftSection(viewID, c.Key, 1) })
		}
	}
	if bv.lay.DeleteSection != nil {
		menu.Separator()
		menu.Item("删除分组").Danger().OnClick(func() { bv.remove.Set(c.Key) })
	}
}

// dialogs are 重命名分组 and the question before deleting a section.
func (bv *boardView) dialogs() {
	title := func(id string) string {
		if c, ok := bv.columnOf(id); ok {
			return c.Title
		}
		return ""
	}
	if bv.lay.RenameSection != nil {
		mui.DialogFor(bv.rename, func(id string, panel mui.Element) {
			panel.Style(dialogPanel, s.Width(dialogWidth(360)))
			text := mui.NewSignal(title(id))
			save := func() {
				name := strings.TrimSpace(text.Peek())
				if name == "" {
					return
				}
				bv.rename.Set("")
				bv.lay.RenameSection(id, name)
			}
			mui.Text("重命名分组").Style(dialogTitle).Role(mui.RoleHeading)
			var in *mui.TextInputElement
			mui.Column().Style(s.Padding(0, 16)).Children(func() {
				in = submitOn(mui.TextInputBase(text).Placeholder("名称"), save)
				in.Label("名称").Style(dialogField).AutoFocus()
			})
			mui.Row().Style(dialogFoot).Children(func() {
				mui.Button("取消").OnClick(func() { bv.rename.Set("") })
				b := mui.PrimaryButton("保存")
				b.OnClick(committing(b, save)).Disabled(func() bool { return !hasText(text.Get(), in) })
			})
		})
	}
	if bv.lay.DeleteSection != nil {
		confirm(bv.remove, func(id string) string { return "删除分组“" + title(id) + "”？" },
			"分组里的任务会留在清单里，归到“未分组”。", "删除", func(id string) { bv.lay.DeleteSection(id) })
	}
}

// addField is a column's own field: Return adds and keeps it for the
// next; Escape closes it.
func (bv *boardView) addField(col *mui.Memo[BoardColumn]) {
	c := mui.Untrack(col.Get)
	text := mui.NewSignal("")
	viewID := mui.Untrack(bv.board.Get).ViewID
	mui.Box().Style(s.Padding(0, 8, 8, 8), s.NoShrink(true)).Children(func() {
		in := mui.TextInputBase(text)
		submitOn(in.Placeholder("添加任务，回车创建"), func() {
			typed := strings.TrimSpace(text.Peek())
			if typed == "" {
				return
			}
			bv.lay.AddCard(viewID, c.Key, typed)
			text.Set("")
		})
		in.Label("添加任务").AutoFocus().
			Style(s.Width(s.Fill), s.Height(38), s.Padding(0, 12), s.Radius(boardCardRadius), s.FontSize(bv.met.Body),
				s.Background(boardCardFill), s.BorderWidth(1), s.BorderColor(Accent.Alpha(0.5)),
				s.TextColor(TextPrimary), s.PlaceholderColor(TextSecondary))
		in.OnKey(func(k mui.KeyEvent) bool {
			if k.Key == mui.KeyEscape && k.Mods == 0 {
				bv.adding.Set("")
				return true
			}
			return false
		})
	})
}

// doneCards are a column's finished cards under 已完成 N, folded.
func (bv *boardView) doneCards(col *mui.Memo[BoardColumn]) {
	m := bv.met
	key := mui.Untrack(col.Get).Key
	open := func() bool { return bv.showDone.Has(key) }
	b := mui.ButtonBase().Label("已完成").Style(s.Direction(s.Horizontal), s.Gap(6), s.Padding(4), s.Align(s.Center), s.AlignSelf(s.Start),
		s.NoShrink(true), s.Cursor(s.CursorPointer), s.FontSize(m.Sub), s.TextColor(TextSecondary), s.Pressed(s.Opacity(0.6))).
		Checked(open).OnClick(func() { bv.showDone.Toggle(key) })
	b.Children(func() {
		mui.Box().Style(s.Rotate(func() float32 {
			if open() {
				return 90
			}
			return 0
		})).Children(func() { Icon("chevron-right", 12, TextSecondary) })
		mui.Text("已完成").Style(s.NoWrap(true))
		mui.Text(func() string { return strconv.Itoa(len(col.Get().Done)) }).Style(s.TextColor(TextTertiary), s.NoWrap(true))
	})
	mui.Show(open, func() {
		mui.For(func() []TaskRow { return col.Get().Done }, func(t TaskRow) string { return t.ID }, func(t TaskRow) {
			bv.card(t, key)
		})
	})
}

// card is a task on the board (BoardCard): its box and title, then its
// date, marks, tags and checklist progress.
func (bv *boardView) card(t TaskRow, column string) mui.Element {
	m := bv.met
	selected := func() bool {
		return pickedLook(bv.p.Model, t.ID, func() bool { return !bv.phone && bv.chosen.Is(t.ID) })
	}
	title := t.Title
	if title == "" {
		title = "无标题"
	}
	el := mui.Row().Style(s.Gap(10), s.Padding(10, 12, 10, 12), s.Align(s.Start), s.Radius(boardCardRadius), s.NoShrink(true),
		s.Background(func() s.Color {
			if selected() {
				return Accent.Alpha(0.16)
			}
			return boardCardFill
		}),
		s.BorderWidth(func() float32 {
			if selected() {
				return 1
			}
			return 0.5
		}),
		s.BorderColor(func() s.Color {
			if selected() {
				return Accent.Alpha(0.55)
			}
			return boardCardLine
		}),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.06)}),
		s.When(t.Done, s.Opacity(0.75)), s.Cursor(s.CursorDefault)).
		Role(mui.RoleListItem).Label(title).Checked(selected)
	el.OnClick(func() {
		// Ctrl / Shift pick (多选), in the board's order.
		id := tapTask(bv.p.Model, t.ID, func() []string { return boardOrder(mui.Untrack(bv.board.Get)) }, bv.phone)
		if id == "" {
			return
		}
		bv.p.Selected.Set(id)
		if bv.p.OnOpen != nil {
			bv.p.OnOpen(id)
		}
	})
	if hasTaskMenu(bv.p.Model) {
		menu := t.MenuOf()
		el.ContextMenu(func(mn *mui.Menu) { taskMenu(mn, menu, bv.p.Model, bv.p.Dialogs) })
	}
	el.Children(func() {
		var toggle func()
		if bv.p.OnToggle != nil {
			toggle = func() { bv.p.OnToggle(t.ID) }
		}
		size := float32(18)
		lineH := m.Body * 1.3
		PriorityCheckbox(func() bool { return t.Done }, func() Priority { return t.Priority }, size, 24, toggle).
			Style(s.Margin((lineH-24)/2, -3, 0, -3))
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
			color := TextPrimary
			if t.Done || t.Title == "" {
				color = TextSecondary
			}
			mui.Text(title).Style(s.FontSize(m.Body), s.TextColor(color), s.MaxLines(3), s.LineHeight(1.3), s.Strikethrough(t.Done))
			if hasCardMeta(t) {
				cardMeta(t, m)
			}
		})
	})
	return el
}

func hasCardMeta(t TaskRow) bool {
	return t.Due != "" || len(t.Tags) > 0 || (t.Pinned && !t.Done) || t.ChecklistTotal > 0
}

// cardMeta is the line of a card's details, wrapping when long.
func cardMeta(t TaskRow, m *Metrics) {
	mui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center), s.FontSize(m.Caption+0.5), s.TextColor(TextSecondary)).Children(func() {
		if t.Pinned && !t.Done {
			FilledIcon("pin", m.SmallIcon, TextSecondary).Label("已置顶")
		}
		if t.Due != "" {
			due := Accent
			switch {
			case t.Done:
				due = TextSecondary
			case t.Overdue:
				due = Overdue
			}
			mui.Row().Style(s.Gap(3), s.Align(s.Center), s.TextColor(due), s.NoShrink(true)).Children(func() {
				if t.Reminds && !t.Done {
					Icon("alarm-clock", m.SmallIcon, s.Color{}).Label("有提醒")
				}
				if t.Repeats {
					Icon("repeat", m.SmallIcon, s.Color{}).Label("重复")
				}
				st := s.Of(s.NoWrap(true))
				if t.Overdue && !t.Done {
					st = s.Of(st, s.FontWeight(s.Semibold))
				}
				mui.Text(t.Due).Style(st)
			})
		}
		if t.ChecklistTotal > 0 {
			label := "子任务 " + strconv.Itoa(t.ChecklistDone) + "/" + strconv.Itoa(t.ChecklistTotal)
			mui.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true)).Label(label).Children(func() {
				Icon("list-checks", m.SmallIcon+1, s.Color{})
				mui.Text(strconv.Itoa(t.ChecklistDone)+"/"+strconv.Itoa(t.ChecklistTotal)).Style(s.NoWrap(true), s.FontFeatures("tnum"))
			})
		}
		for _, tag := range t.Tags {
			mui.Text(tag).Style(s.Padding(1, 6), s.Radius(8), s.Background(Accent.Alpha(0.12)), s.TextColor(Accent), s.NoWrap(true), s.NoShrink(true)).
				Label("标签 " + tag)
		}
	})
}

// phoneColumnWidth is a column's width on a phone a window w wide.
func phoneColumnWidth(w float32) float32 { return float32(math.Floor(float64(w) * 0.82)) }
