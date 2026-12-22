package ui

// One task in a list (TaskRow.swift): the priority checkbox, the title (two
// lines at most), and a line of small details under it: the date (red when
// overdue, with repeat and bell glyphs), the list it is in, checklist
// progress, tags. A pinned task has a pin at the end, a finished one is
// greyed. The chosen row is filled with the accent, its text white; the
// line under a row hides beside the chosen one, as macOS's lists do.

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// TaskRowProps are what a row does and how it looks.
type TaskRowProps struct {
	// Chosen tells whether the row is the chosen one (follows it).
	Chosen   func() bool
	OnOpen   func()
	OnToggle func()
	Metrics  *Metrics
	// Phone rows have no chosen look (a tap pushes the task), and their
	// line starts under the title, as iOS's.
	Phone bool
	// Menu, when set, fills the row's context menu (TaskMenu).
	Menu func(*mui.Menu)
	// Picked marks a phone's row picked in 多选 (a faint fill and a tick at
	// the end); on a desktop Chosen shows it.
	Picked func() bool
}

var (
	rowBox     = s.Of(s.Direction(s.Horizontal), s.Align(s.Start), s.NoShrink(true), s.Cursor(s.CursorDefault))
	rowFill    = s.Of(s.Position(s.Absolute), s.Top(-1), s.Bottom(0), s.Radius(7), s.GroupHover(s.Background(RowHover)))
	rowChosen  = s.Of(s.Background(AccentDeep), s.GroupHover(s.Background(AccentDeep)))
	rowLine    = s.Of(s.Position(s.Absolute), s.Bottom(0), s.Right(0), s.Height(1), s.Background(Separator))
	rowTitle   = s.Of(s.MaxLines(2), s.LineHeight(1.25))
	rowDetails = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Wrap(false), s.MinWidth(0), s.Overflow(s.ClipX), s.LineHeight(1.25))
	rowPiece   = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(3), s.NoShrink(true))
)

// TaskRowView shows t.
func TaskRowView(t TaskRow, p TaskRowProps) mui.Element {
	m := p.Metrics
	chosen := p.Chosen
	if chosen == nil || p.Phone {
		chosen = func() bool { return false }
	}
	// Colours that turn white on the chosen row.
	on := func(c s.Color, onChosen s.Color) func() s.Color {
		return func() s.Color {
			if chosen() {
				return onChosen
			}
			return c
		}
	}
	titleColor := TextPrimary
	if t.Done || t.Title == "" {
		titleColor = TextSecondary
	}
	title := t.Title
	if title == "" {
		title = "无标题"
	}
	lineH := m.Body * 1.25
	hit := max(m.Check+4, 20)
	if p.Phone {
		hit = 28
	}

	row := mui.Row().Style(rowBox, s.Gap(m.CheckGap), s.Padding(m.RowPadTop, 0, m.RowPadBottom, 0)).Group().
		Role(mui.RoleListItem).Label(title).Checked(chosen)
	if p.OnOpen != nil {
		row.OnClick(p.OnOpen)
	}
	if p.Menu != nil {
		row.ContextMenu(p.Menu)
	}
	row.Children(func() {
		// The fill behind the row: the chosen colour, or a faint one under
		// the pointer.
		fill := mui.Box().Style(rowFill, s.Left(-m.ChosenBleed), s.Right(-m.ChosenBleed+1))
		if !p.Phone {
			fill.Style(s.When(chosen, rowChosen))
		} else if p.Picked != nil {
			fill.Style(s.When(p.Picked, s.Background(AccentSoft), s.GroupHover(s.Background(AccentSoft))))
		}
		// The line under the row.
		line := mui.Box().Style(rowLine, s.Left(0))
		if p.Phone {
			line.Style(s.Left(hit + m.CheckGap - (hit-m.Check)/2))
		}
		line.Hidden(chosen)

		var toggle func()
		if p.OnToggle != nil {
			toggle = p.OnToggle
		}
		PriorityCheckbox(func() bool { return t.Done }, func() Priority { return t.Priority }, m.Check, hit, toggle).
			Style(s.Margin((lineH-hit)/2, -(hit-m.Check)/2, 0, -(hit-m.Check)/2), s.Width(hit), s.Height(hit))

		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(m.LineGap)).Children(func() {
			mui.Text(title).Style(rowTitle, s.FontSize(m.Body), s.TextColor(on(titleColor, TextOnAccent)))
			if hasDetails(t) {
				details(t, m, on, chosen)
			}
		})
		if t.Pinned && !t.Done {
			mui.Box().Style(s.Margin((lineH-m.SmallIcon)/2, 0, 0, 0), s.Rotate(45)).Children(func() {
				FilledIcon("pin", m.SmallIcon, s.Color{}).Style(s.TextColor(on(TintOrange, TextOnAccentDim)))
			}).Label("已置顶")
		}
		if p.Phone && p.Picked != nil {
			mui.Show(p.Picked, func() {
				Icon("circle-check", 20, Accent).Style(s.Margin((lineH-20)/2, 0, 0, 0)).Label("已选择")
			})
		}
	})
	return row
}

func hasDetails(t TaskRow) bool {
	return t.Due != "" || t.List != "" || t.ChecklistTotal > 0 || t.AttachmentCount > 0 || len(t.Tags) > 0
}

// details is the line under the title.
func details(t TaskRow, m *Metrics, on func(c, onChosen s.Color) func() s.Color, chosen func() bool) {
	muted := on(TextSecondary, TextOnAccentDim)
	opacity := float32(1)
	if t.Done {
		opacity = 0.7
	}
	mui.Row().Style(rowDetails, s.FontSize(m.Sub), s.Opacity(opacity), s.TextColor(muted)).Children(func() {
		if t.Due != "" {
			dueColor := TextSecondary
			if t.Overdue && !t.Done {
				dueColor = Overdue
			}
			mui.Row().Style(rowPiece, s.Gap(4), s.TextColor(on(dueColor, TextOnAccentDim))).Children(func() {
				st := s.Of(s.NoWrap(true))
				if t.Overdue && !t.Done {
					st = s.Of(st, s.FontWeight(s.Medium))
				}
				mui.Text(t.Due).Style(st)
				if t.Repeats {
					Icon("repeat", m.SmallIcon, s.Color{})
				}
				if t.Reminds && !t.Done {
					Icon("bell", m.SmallIcon, s.Color{})
				}
			}).Label(t.Due)
		}
		if t.List != "" {
			mui.Row().Style(rowPiece, s.Shrink(1), s.MinWidth(0)).Children(func() {
				if t.ListEmoji != "" {
					mui.Text(t.ListEmoji).Style(s.FontSize(m.Sub-1), s.NoWrap(true))
				} else if t.ListIcon != "" {
					Icon(t.ListIcon, m.SmallIcon, s.Color{}).Style(s.TextColor(on(t.ListTint, TextOnAccentDim)))
				}
				mui.Text(t.List).Style(s.SingleLine(true))
			})
		}
		if t.ChecklistTotal > 0 {
			mui.Row().Style(rowPiece).Label("子任务完成 " + strconv.Itoa(t.ChecklistDone) + " 个，共 " + strconv.Itoa(t.ChecklistTotal) + " 个").Children(func() {
				Icon("list-checks", m.SmallIcon+1, s.Color{})
				mui.Text(strconv.Itoa(t.ChecklistDone) + "/" + strconv.Itoa(t.ChecklistTotal)).Style(s.NoWrap(true))
			})
		}
		if t.AttachmentCount > 0 {
			mui.Row().Style(rowPiece).Label("附件 " + strconv.Itoa(t.AttachmentCount) + " 个").Children(func() {
				Icon("paperclip", m.SmallIcon, s.Color{})
				mui.Text(strconv.Itoa(t.AttachmentCount)).Style(s.NoWrap(true))
			})
		}
		for i, tag := range t.Tags {
			if i == 3 {
				break
			}
			mui.Text("#"+tag).Style(s.NoShrink(true), s.NoWrap(true), s.TextColor(on(Accent, TextOnAccentDim))).Label("标签 " + tag)
		}
	})
}
