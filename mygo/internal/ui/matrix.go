package ui

// 四象限 (Efficiency/Matrix/MatrixRootView.swift): the open tasks in four
// blocks by the quadrants' rules, 编辑象限 to name them and choose the
// priorities each gathers, and a quadrant as a page of its own.
//
// On a computer each block lists its tasks with a checkbox, takes a new
// task typed at its foot (it gets what the quadrant asks for: 高优先级 in
// 重要且紧急), and takes a task dragged from another block; a right click
// offers 完成, 打开 and 移到 (the other quadrants). A click on a task opens
// it where it lives, as the Swift version's revealTask. On a phone the
// blocks are small, a tap opening the quadrant's page, and nothing drags.
//
// 编辑象限 names each quadrant and opens its 条件 in the filter editor
// (filter_editor.go), titled 编辑象限, as the Swift app passes its
// FilterEditor as MatrixRuleEditor; a model without EditRule gets Swift's
// fallback, the priority chips (a rule with other conditions shows as
// 自定义条件 and keeps them).
//
// The ≡ that puts a quadrant in 自定义 order, and a page's 排序, are in
// matrix_order.go.

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// MatrixModel is 四象限's state and what it does.
type MatrixModel struct {
	// Cells are the four quadrants with their tasks.
	Cells func() []MatrixCell
	// QuickAdd adds a task from quick-add text to quadrant i.
	QuickAdd func(quadrant int, text string)
	// Move puts a task in quadrant i (移到, or dropped there).
	Move func(taskID string, quadrant int)
	// Reorder moves a task by its ≡ to position (its place once moved) in
	// its quadrant, switching every quadrant to 自定义 order the first
	// time; nil: no ≡.
	Reorder func(taskID string, position, quadrant int)
	// Quadrants are what 编辑象限 starts from; Defaults what 恢复默认 brings
	// back. SetQuadrants saves the four as edited.
	Quadrants    func() []MatrixQuadrant
	Defaults     []MatrixQuadrant
	SetQuadrants func(qs []MatrixQuadrant)
	// EditRule opens the filter editor on quadrant q's name and rule; its
	// 保存 hands done the quadrant as edited (MatrixRuleEditor). Nil: the
	// priority chips instead.
	EditRule func(q MatrixQuadrant, done func(MatrixQuadrant)) FilterSession
}

// MatrixCell is a quadrant and its tasks.
type MatrixCell struct {
	Index int
	Name  string
	Tasks []MatrixTask
}

// MatrixTask is a task in a block.
type MatrixTask struct {
	ID       string
	Title    string
	Priority Priority
	// Detail is the date and the list (明天 · 工作); Overdue paints it red.
	Detail  string
	Overdue bool
	Tags    []string
	Pinned  bool
}

// MatrixQuadrant is a quadrant as 编辑象限 edits it.
type MatrixQuadrant struct {
	Name string
	// Priorities are those its rule asks for; Custom: the rule has other
	// conditions too (kept as they are).
	Priorities []Priority
	Custom     bool
	// Rule is the rule's text, kept as it is unless the chips change the
	// priorities ("" for none yet).
	Rule string
}

// matrixTints are the quadrants' colours, by position (MatrixStyle.tint).
var matrixTints = []s.Color{TintRed, TintOrange, TintBlue, TintGreen}

// The quadrants' tints as hex, light and dark (the Tint* pairs), to work
// out the blocks' colours from.
var matrixTintHex = [4][2]string{{"#FF383C", "#FF4245"}, {"#FF8D28", "#FF9230"}, {"#0088FF", "#0091FF"}, {"#34C759", "#30D158"}}

// A block is washed with its tint over the card colour (MatrixStyle.
// fillOpacity): 10% light, 12% dark, more under a dragged task (18%,
// 22%); its edge is a hairline of the tint (26% light, 30% dark) over the
// wash. Its name is the tint deepened toward black in light mode (orange
// and green most) and lifted toward white in dark (MatrixStyle.title).
const (
	matrixWashLight, matrixWashDark         = 0.10, 0.12
	matrixWashLightOver, matrixWashDarkOver = 0.18, 0.22
	matrixEdgeLight, matrixEdgeDark         = 0.26, 0.30
)

var matrixTitleDeepen = [4]float64{0.12, 0.24, 0.12, 0.30}

// matrixLook is a quadrant's colours on a block: the wash, the wash under a
// dragged task, the edge, the name.
type matrixLook struct{ wash, over, edge, title s.Color }

// matrixLooks are the four quadrants' colours on a computer's panel
// (PanelFill) and on a phone's card (CardFill).
var matrixLooks = func() (out [2][4]matrixLook) {
	bases := [2][2]string{{"#FFFFFF", "#1E1E1E"}, {"#F7F7F7", "#2B2B2B"}}
	for k, base := range bases {
		for i, tint := range matrixTintHex {
			wl, wd := mixHex(base[0], tint[0], matrixWashLight), mixHex(base[1], tint[1], matrixWashDark)
			out[k][i] = matrixLook{
				wash:  s.LightDark(s.Hex(wl), s.Hex(wd)),
				over:  s.LightDark(s.Hex(mixHex(base[0], tint[0], matrixWashLightOver)), s.Hex(mixHex(base[1], tint[1], matrixWashDarkOver))),
				edge:  s.LightDark(s.Hex(mixHex(wl, tint[0], matrixEdgeLight)), s.Hex(mixHex(wd, tint[1], matrixEdgeDark))),
				title: s.LightDark(s.Hex(mixHex(tint[0], "#000000", matrixTitleDeepen[i])), s.Hex(mixHex(tint[1], "#FFFFFF", 0.1))),
			}
		}
	}
	return out
}()

// matrixLookOf is quadrant i's colours, on a phone's card or a computer's
// panel.
func matrixLookOf(i int, phone bool) matrixLook {
	k := 0
	if phone {
		k = 1
	}
	return matrixLooks[k][i%4]
}

// mixHex is colour a with fraction t of colour b laid over it ("#RRGGBB").
func mixHex(a, b string, t float64) string {
	ch := func(h string, n int) float64 {
		v, _ := strconv.ParseUint(h[1+2*n:3+2*n], 16, 8)
		return float64(v)
	}
	out := "#"
	for n := 0; n < 3; n++ {
		v := ch(a, n)*(1-t) + ch(b, n)*t
		out += fmt.Sprintf("%02X", int(v+0.5))
	}
	return out
}

// priorityLabels are the rule editor's chips, highest first.
var priorityLabels = []struct {
	p     Priority
	label string
}{{PriorityHigh, "高"}, {PriorityMedium, "中"}, {PriorityLow, "低"}, {PriorityNone, "无"}}

// ruleSummary is a quadrant's rule in a line: 高优先级, 高、中优先级,
// 无优先级, 所有任务, 自定义条件.
func ruleSummary(q MatrixQuadrant) string {
	if q.Custom {
		return "自定义条件"
	}
	if len(q.Priorities) == 0 {
		return "所有任务"
	}
	var labels []string
	for _, c := range priorityLabels {
		for _, p := range q.Priorities {
			if p == c.p {
				labels = append(labels, c.label)
			}
		}
	}
	if len(labels) == 1 && labels[0] == "无" {
		return "无优先级"
	}
	return strings.Join(labels, "、") + "优先级"
}

// MatrixProps are MatrixView's.
type MatrixProps struct {
	Model   *Model
	Dialogs *Dialogs
	Phone   bool
	// OnOpen reveals a task ("task:<id>") where it lives.
	OnOpen func(id string)
}

// matrixDragged is a task dragged between the blocks, or by its ≡
// (handle) within its own.
type matrixDragged struct {
	id     string
	from   int
	handle bool
}

type matrixView struct {
	mx    *MatrixModel
	m     *Model
	d     *Dialogs
	phone bool
	met   *Metrics
	open  func(id string)
	// page is the quadrant shown as a page, -1 for the four.
	page    *mui.Signal[int]
	editing *mui.Signal[bool]
}

// MatrixView is 四象限.
func MatrixView(p MatrixProps) mui.Element {
	mv := &matrixView{mx: p.Model.Efficiency.Matrix, m: p.Model, d: p.Dialogs, phone: p.Phone, met: metricsOf(p.Phone),
		open: p.OnOpen, page: mui.NewSignal(-1), editing: mui.NewSignal(false)}
	p.Model.Efficiency.takePage("matrix", func(page string) {
		if i, err := strconv.Atoi(strings.TrimPrefix(page, "quadrant:")); err == nil {
			mv.page.Set(i)
		}
	})
	col := effScreen("四象限", p.Phone)
	col.Children(func() {
		mui.DynamicOn(mv.page.Get, func(i int) {
			if i < 0 {
				mv.grid()
			} else {
				mv.quadrantPage(i)
			}
		})
		mv.editDialog()
	})
	return col
}

func (mv *matrixView) cell(i int) MatrixCell {
	cells := mv.mx.Cells()
	if i >= 0 && i < len(cells) {
		return cells[i]
	}
	return MatrixCell{Index: i}
}

// grid is the four blocks under the toolbar.
func (mv *matrixView) grid() {
	effBar(mv.phone, nil, func() { effTitle(mv.m.Efficiency, "matrix", "四象限", mv.phone) }, func() {
		if mv.mx.SetQuadrants != nil {
			barButton("编辑象限", "sliders-horizontal", mv.phone, func() { mv.editing.Set(true) })
		}
	})
	gap := float32(14)
	pad := float32(16)
	if mv.phone {
		gap, pad = 10, 12
	}
	bottom := pad
	if mv.phone {
		bottom = TabBarSpace + 4
	}
	mui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(gap), s.Padding(0, pad, bottom, pad)).Children(func() {
		for row := 0; row < 2; row++ {
			mui.Row().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(gap), s.Align(s.Stretch)).Children(func() {
				mv.block(row * 2)
				mv.block(row*2 + 1)
			})
		}
	})
}

// block is a quadrant: its header (a tap opens it as a page), its tasks,
// the field adding one (on a computer); a task dragged here moves here.
func (mv *matrixView) block(i int) {
	tint := matrixTints[i%4]
	look := matrixLookOf(i, mv.phone)
	cell := mui.NewMemoFunc(func() MatrixCell { return mv.cell(i) }, matrixCellEqual)
	over := mui.NewSignal(false)
	pad := float32(14)
	if mv.phone {
		pad = 10
	}
	// A wash of the quadrant's colour with a hairline of it round the
	// edge; a task dragged over it deepens the wash and draws the edge in
	// full.
	b := mui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0), s.Radius(14),
		s.Background(func() s.Color {
			if over.Get() {
				return look.over
			}
			return look.wash
		}),
		s.Overflow(s.Clip), s.BorderWidth(func() float32 {
			if over.Get() {
				return 2.5
			}
			return 1
		}), s.BorderColor(func() s.Color {
			if over.Get() {
				return tint
			}
			return look.edge
		}))
	ids := mui.NewMemoFunc(func() []string {
		var out []string
		for _, t := range cell.Get().Tasks {
			out = append(out, t.ID)
		}
		return out
	}, stringsEqual)
	var ord *matrixOrder
	if !mv.phone && mv.mx.Reorder != nil {
		ord = newMatrixOrder(i, ids.Get, false)
	}
	if !mv.phone && mv.mx.Move != nil {
		b.OnDragOver(func(d matrixDragged, in bool) {
			over.Set(in && d.from != i && !d.handle)
			if !in && ord != nil {
				ord.line.Set(orderLine{})
			}
		})
		b.OnDragMove(func(d matrixDragged, at mui.Point) {
			if ord != nil && d.handle && d.from == i {
				_, l := ord.at(at)
				ord.line.Set(l)
			}
		})
		b.OnDrop(func(d matrixDragged, at mui.Point) {
			over.Set(false)
			switch {
			case d.handle && ord != nil:
				ord.line.Set(orderLine{})
				if d.from == i {
					n, _ := ord.at(at)
					mv.mx.Reorder(d.id, ord.position(d.id, n), i)
				}
			case d.from != i:
				mv.mx.Move(d.id, i)
			}
		})
	}
	b.Children(func() {
		head := mui.ButtonBase().Label(func() string {
			return cell.Get().Name + "，" + strconv.Itoa(len(cell.Get().Tasks)) + "个任务"
		}).OnClick(func() { mv.page.Set(i) }).
			Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Padding(12, pad, 6, pad), s.NoShrink(true),
				s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.6)))
		if mv.phone {
			head.Style(s.Padding(10, pad, 6, pad))
		}
		head.Children(func() {
			quadrantNumber(i, tint, mv.met.Body+3)
			// The Mac's headline: the body's size, bold.
			nameSize, weight := mv.met.Body, s.Bold
			if mv.phone {
				nameSize, weight = mv.met.Sub, s.Semibold
			}
			mui.Text(func() string { return cell.Get().Name }).Style(s.FontSize(nameSize), s.FontWeight(weight),
				s.TextColor(look.title), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			mui.Spacer()
			mui.Text(func() string { return strconv.Itoa(len(cell.Get().Tasks)) }).Style(s.FontSize(mv.met.Sub+1), s.TextColor(TextSecondary))
			Icon("chevron-right", mv.met.Caption+2, TextTertiary)
		})
		mui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, pad, 0, pad)).Children(func() {
			mui.For(ids.Get, func(id string) string { return id }, func(id string) {
				t := mui.NewMemoFunc(func() MatrixTask {
					for _, x := range cell.Get().Tasks {
						if x.ID == id {
							return x
						}
					}
					return MatrixTask{ID: id}
				}, matrixTaskEqual)
				mv.row(t.Get, i, tint, mv.phone, ord)
			})
			mui.Show(func() bool { return len(cell.Get().Tasks) == 0 }, func() {
				hint := "没有任务，可以把任务拖到这里"
				if mv.phone || mv.mx.Move == nil {
					hint = "没有任务"
				}
				mui.Text(hint).Style(s.FontSize(mv.met.Sub), s.TextColor(TextTertiary), s.Padding(8, 0))
			})
		})
		if !mv.phone && mv.mx.QuickAdd != nil {
			mv.addField(i, tint, "添加任务", false)
		}
	})
}

// quadrantNumber is a quadrant's number on a disc of its tint (the
// N.circle.fill symbol).
func quadrantNumber(i int, tint s.Color, size float32) {
	mui.Box().Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Background(tint), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		mui.Text(strconv.Itoa(i+1)).Style(s.FontSize(size*0.62), s.FontWeight(s.Bold), s.TextColor(s.Hex("#FFFFFF")), s.LineHeight(1))
	})
}

// addField is a quick-add field into quadrant i.
func (mv *matrixView) addField(i int, tint s.Color, placeholder string, page bool) {
	text := mui.NewSignal("")
	submit := func() {
		v := strings.TrimSpace(text.Peek())
		if v == "" {
			return
		}
		text.Set("")
		mv.mx.QuickAdd(i, v)
	}
	st := s.Of(s.Gap(6), s.Align(s.Center), s.Padding(10, 14), s.NoShrink(true))
	if page {
		st = s.Of(phoneGroup, s.Gap(8), s.Align(s.Center), s.Padding(0, 14), s.Height(mv.met.CardRow))
	}
	mui.Row().Style(st).Children(func() {
		if page {
			Icon("circle-plus", mv.met.Icon, tint)
		} else {
			Icon("plus", mv.met.Icon-2, tint)
		}
		in := mui.TextInputBase(text)
		submitOn(in.Placeholder(placeholder), submit).Label(placeholder).
			Style(s.Grow(1), s.MinWidth(0), s.FontSize(mv.met.Sub+1), s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary))
	})
}

// row is a task in a block or on a quadrant's page.
func (mv *matrixView) row(t func() MatrixTask, quadrant int, tint s.Color, compact bool, ord *matrixOrder) {
	id := mui.Untrack(t).ID
	r := mui.Row().Style(s.Gap(8), s.Align(s.Start), s.Padding(6, 0), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(RowHover)), s.Radius(6)).
		Role(mui.RoleListItem).Label(func() string { return taskTitle(t().Title) })
	if ord != nil {
		ord.keep(id, r)
		r.Group()
	}
	if compact {
		r.Style(s.Padding(3, 0))
		r.OnClick(func() { mv.page.Set(quadrant) })
	} else {
		r.OnClick(func() { mv.open("task:" + id) })
	}
	if !mv.phone && mv.mx.Move != nil && !compact {
		// Pressed on its ≡, the row moves within its block only.
		byHandle := false
		if ord != nil {
			r.OnPointer(func(ev mui.PointerEvent) {
				if ev.Kind == mui.PointerPress {
					byHandle = ev.X >= r.LayoutBounds().W-tlHandleZone
				}
			})
		}
		r.DragFrom(func() any { return matrixDragged{id: id, from: quadrant, handle: byHandle} })
	}
	r.ContextMenu(func(menu *mui.Menu) { mv.menu(menu, id, quadrant) })
	r.Children(func() {
		if compact {
			mui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.BorderWidth(1.2), s.Margin(3, 0, 0, 0), s.NoShrink(true),
				s.BorderColor(func() s.Color { return PriorityColor(t().Priority) }))
		} else {
			PriorityCheckbox(func() bool { return false }, func() Priority { return t().Priority }, mv.met.Check, mv.met.Check+6,
				func() {
					if mv.m.Toggle != nil {
						mv.m.Toggle(id)
					}
				})
		}
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			size := mv.met.Body
			if compact {
				size = mv.met.Sub
			}
			mui.Text(func() string { return taskTitle(t().Title) }).Style(s.FontSize(size), s.TextColor(TextPrimary),
				s.When(compact, s.SingleLine(true)), s.When(!compact, s.MaxLines(2)))
			if !compact {
				mui.Show(func() bool { return t().Detail != "" || len(t().Tags) > 0 }, func() {
					mui.Row().Style(s.Gap(6), s.Overflow(s.ClipX), s.Align(s.Center)).Children(func() {
						mui.Text(func() string { return t().Detail }).Style(s.FontSize(mv.met.Caption+1), s.SingleLine(true), s.NoShrink(true),
							s.TextColor(func() s.Color {
								if t().Overdue {
									return Overdue
								}
								return TextSecondary
							}))
						mui.For(func() []string {
							tags := t().Tags
							if len(tags) > 3 {
								tags = tags[:3]
							}
							return tags
						}, func(tag string) string { return tag }, func(tag string) {
							mui.Text("#"+tag).Style(s.FontSize(mv.met.Caption+1), s.TextColor(Accent), s.NoWrap(true), s.NoShrink(true))
						})
					})
				})
			}
		})
		mui.Show(func() bool { return t().Pinned }, func() {
			FilledIcon("pin", mv.met.Caption, TextSecondary).Style(s.Margin(3, 0, 0, 0))
		})
		if ord != nil {
			ord.lineOver(id)
			ord.handle(16)
		}
	})
}

// sortRow is a task on a quadrant's page in 排序: its priority, title and
// date, and its ≡, which moves it (a mouse or a finger); nothing else
// takes a press.
func (mv *matrixView) sortRow(t func() MatrixTask, tint s.Color, ord *matrixOrder) {
	id := mui.Untrack(t).ID
	r := mui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 0), s.NoShrink(true), s.Radius(6),
		s.When(func() bool { return ord.moving.Get() == id }, s.Of(s.Background(boardCardFill),
			s.Shadow(s.BoxShadow{Y: 2, Blur: 10, Color: s.RGBA(0, 0, 0, 0.16)})))).
		Role(mui.RoleListItem).Label(func() string { return taskTitle(t().Title) })
	ord.keep(id, r)
	r.Children(func() {
		mui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.BorderWidth(1.2), s.NoShrink(true),
			s.BorderColor(func() s.Color { return PriorityColor(t().Priority) }))
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mui.Text(func() string { return taskTitle(t().Title) }).Style(s.FontSize(mv.met.Body), s.TextColor(TextPrimary), s.MaxLines(2))
			mui.Show(func() bool { return t().Detail != "" }, func() {
				mui.Text(func() string { return t().Detail }).Style(s.FontSize(mv.met.Caption+1), s.SingleLine(true),
					s.TextColor(func() s.Color {
						if t().Overdue {
							return Overdue
						}
						return TextSecondary
					}))
			})
		})
		ord.lineOver(id)
		h := ord.handle(18)
		h.Style(s.Height(mv.met.Check + 14))
		ord.follow(h, id, mv.mx.Reorder)
	})
}

func taskTitle(title string) string {
	if strings.TrimSpace(title) == "" {
		return "无标题"
	}
	return title
}

// menu is a task's menu in 四象限: 完成, 打开, 移到.
func (mv *matrixView) menu(menu *mui.Menu, id string, quadrant int) {
	if mv.m.Toggle != nil {
		menu.Item("完成").OnClick(func() { mv.m.Toggle(id) })
	}
	menu.Item("打开").OnClick(func() { mv.open("task:" + id) })
	if mv.mx.Move != nil {
		menu.Submenu("移到", func(sub *mui.Menu) {
			for _, c := range mui.Untrack(mv.mx.Cells) {
				if c.Index != quadrant {
					sub.Item(c.Name).OnClick(func() { mv.mx.Move(id, c.Index) })
				}
			}
		})
	}
}

// quadrantPage is one quadrant as a page: a field adding to it, its tasks.
func (mv *matrixView) quadrantPage(i int) {
	tint := matrixTints[i%4]
	cell := mui.NewMemoFunc(func() MatrixCell { return mv.cell(i) }, matrixCellEqual)
	ids := mui.NewMemoFunc(func() []string {
		var out []string
		for _, t := range cell.Get().Tasks {
			out = append(out, t.ID)
		}
		return out
	}, stringsEqual)
	// 排序: every row's ≡, and nothing else to press (matrix_order.go).
	sorting := mui.NewSignal(false)
	ord := newMatrixOrder(i, ids.Get, true)
	effBar(mv.phone, func() { mv.page.Set(-1) }, func() {
		// The quadrant's number in its colour before the name; on a phone
		// the name in the colour too (MatrixQuadrantPage's toolbar).
		if mv.phone {
			quadrantNumber(i, tint, 24)
			pageTitle(func() string { return cell.Get().Name }, mv.met).Style(s.TextColor(matrixLookOf(i, true).title), s.Margin(0, 0, 0, 4))
		} else {
			quadrantNumber(i, tint, 20)
			pageTitle(func() string { return cell.Get().Name }, mv.met)
		}
	}, func() {
		if mv.mx.Reorder == nil {
			return
		}
		mui.Show(func() bool { return len(ids.Get()) > 1 || sorting.Get() }, func() {
			mui.DynamicOn(sorting.Get, func(on bool) {
				label := "排序"
				if on {
					label = "完成"
				}
				barTextButton(label, mv.phone, func() { sorting.Set(!on) })
			})
		})
	})
	effPage(mv.phone, 640, func() {
		if mv.mx.QuickAdd != nil {
			mv.addField(i, tint, mui.Untrack(func() string { return "添加任务到“" + cell.Get().Name + "”" }), true)
		}
		mui.Column().Style(phoneGroup, s.Padding(4, 14)).Children(func() {
			mui.For(ids.Get, func(id string) string { return id }, func(id string) {
				t := mui.NewMemoFunc(func() MatrixTask {
					for _, x := range cell.Get().Tasks {
						if x.ID == id {
							return x
						}
					}
					return MatrixTask{ID: id}
				}, matrixTaskEqual)
				mui.DynamicOn(sorting.Get, func(on bool) {
					if on {
						mv.sortRow(t.Get, tint, ord)
					} else {
						mv.row(t.Get, i, tint, false, nil)
					}
				})
			})
			mui.Show(func() bool { return len(cell.Get().Tasks) == 0 }, func() {
				mui.Text("没有任务").Style(s.FontSize(mv.met.Body), s.TextColor(TextSecondary), s.Padding(10, 0))
			})
		})
	})
}

// editDialog is 编辑象限: each quadrant's name and priorities, 恢复默认.
func (mv *matrixView) editDialog() {
	if mv.mx.SetQuadrants == nil || mv.mx.Quadrants == nil {
		return
	}
	mui.Dialog(mv.editing, func(p mui.Element) {
		start := mui.Untrack(mv.mx.Quadrants)
		draft := mui.NewSignalFunc(cloneQuadrants(start), func(a, b []MatrixQuadrant) bool { return quadrantsEqual(a, b) })
		names := make([]*mui.Signal[string], 4)
		for i := range names {
			name := ""
			if i < len(start) {
				name = start[i].Name
			}
			names[i] = mui.NewSignal(name)
		}
		// ruleOf is the quadrant whose 条件 is open in the filter editor
		// ("" none), over this sheet.
		ruleOf := mui.NewSignal("")
		if edit := mv.mx.EditRule; edit != nil {
			mui.DialogFor(ruleOf, func(key string, panel mui.Element) {
				i, _ := strconv.Atoi(key)
				q := cloneQuadrants(draft.Peek())[i]
				q.Name = names[i].Peek()
				sess := edit(q, func(got MatrixQuadrant) {
					d := cloneQuadrants(draft.Peek())
					if name := strings.TrimSpace(got.Name); name != "" {
						names[i].Set(name)
					}
					got.Name = d[i].Name
					d[i] = got
					draft.Set(d)
				})
				filterEditor(panel, sess, func() { ruleOf.Set("") }, mv.phone)
			})
		}
		save := func() {
			qs := cloneQuadrants(draft.Peek())
			for i := range qs {
				qs[i].Name = strings.TrimSpace(names[i].Peek())
				if qs[i].Name == "" && i < len(mv.mx.Defaults) {
					qs[i].Name = mv.mx.Defaults[i].Name
				}
			}
			mv.editing.Set(false)
			mv.mx.SetQuadrants(qs)
		}
		sheet(p, func() string { return "编辑象限" }, 420, "完成", nil, func() { mv.editing.Set(false) }, save, func() {
			for i := 0; i < 4 && i < len(start); i++ {
				q := func() MatrixQuadrant {
					if d := draft.Get(); i < len(d) {
						return d[i]
					}
					return MatrixQuadrant{}
				}
				sheetSection("象限"+strconv.Itoa(i+1), "", func() {
					mui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinHeight(40)).Children(func() {
						quadrantNumber(i, matrixTints[i], 18)
						typed(mui.TextInputBase(names[i])).Placeholder("名称").Label("名称").
							Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(TextPrimary), s.PlaceholderColor(TextTertiary))
					})
					Hairline()
					if mv.mx.EditRule != nil {
						formButtonRow(Desktop, "条件", func() { ruleOf.Set(strconv.Itoa(i)) }, func() {
							mui.Text("条件").Style(s.FontSize(13), s.TextColor(TextPrimary), s.NoWrap(true))
							mui.Spacer()
							mui.Text(func() string { return ruleSummary(q()) }).Style(s.FontSize(13), s.TextColor(TextSecondary), s.NoWrap(true))
							Icon("chevron-right", 13, TextTertiary).Style(s.Margin(0, 0, 0, 4))
						}).Style(s.MinHeight(40), s.Gap(10))
						return
					}
					sheetRow("优先级", func() {
						for _, c := range priorityLabels {
							on := func() bool {
								for _, p := range q().Priorities {
									if p == c.p {
										return true
									}
								}
								return false
							}
							mui.ButtonBase().Label(c.label+"优先级").Checked(on).OnClick(func() {
								d := cloneQuadrants(draft.Peek())
								var ps []Priority
								had := false
								for _, p := range d[i].Priorities {
									if p == c.p {
										had = true
									} else {
										ps = append(ps, p)
									}
								}
								if !had {
									ps = append(ps, c.p)
								}
								d[i].Priorities = ps
								draft.Set(d)
							}).Style(s.Height(26), s.MinWidth(34), s.Padding(0, 10), s.Radius(13), s.Align(s.Center), s.Justify(s.Center),
								s.FontSize(12.5), s.Cursor(s.CursorPointer),
								s.Background(func() s.Color {
									if on() {
										return PriorityColor(c.p)
									}
									return FieldFill
								}),
								s.TextColor(func() s.Color {
									if on() {
										return s.Hex("#FFFFFF")
									}
									return TextPrimary
								})).Children(func() { mui.Text(c.label) })
						}
					})
				})
				mui.Text(func() string { return ruleSummary(q()) }).Style(s.FontSize(12), s.TextColor(TextSecondary), s.Margin(6, 4, 0, 4))
			}
			sheetSection("", "一个任务符合几个象限时，放在排在前面的那个。", func() {
				formButtonRow(Desktop, "恢复默认", func() {
					draft.Set(cloneQuadrants(mv.mx.Defaults))
					for i, n := range names {
						if i < len(mv.mx.Defaults) {
							n.Set(mv.mx.Defaults[i].Name)
						}
					}
				}, nil)
			})
		})
	})
}

func cloneQuadrants(qs []MatrixQuadrant) []MatrixQuadrant {
	out := make([]MatrixQuadrant, len(qs))
	for i, q := range qs {
		out[i] = q
		out[i].Priorities = append([]Priority(nil), q.Priorities...)
	}
	return out
}

func quadrantsEqual(a, b []MatrixQuadrant) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Custom != b[i].Custom || a[i].Rule != b[i].Rule || len(a[i].Priorities) != len(b[i].Priorities) {
			return false
		}
		for j := range a[i].Priorities {
			if a[i].Priorities[j] != b[i].Priorities[j] {
				return false
			}
		}
	}
	return true
}

func matrixTaskEqual(a, b MatrixTask) bool {
	return a.ID == b.ID && a.Title == b.Title && a.Priority == b.Priority && a.Detail == b.Detail && a.Overdue == b.Overdue &&
		a.Pinned == b.Pinned && stringsEqual(a.Tags, b.Tags)
}

func matrixCellEqual(a, b MatrixCell) bool {
	if a.Index != b.Index || a.Name != b.Name || len(a.Tasks) != len(b.Tasks) {
		return false
	}
	for i := range a.Tasks {
		if !matrixTaskEqual(a.Tasks[i], b.Tasks[i]) {
			return false
		}
	}
	return true
}

func stringsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
