package ui

// Search results (SearchPage.swift, SearchRows.swift): in the list's place
// while something is typed in the sidebar's field, and the phone's 搜索 tab.
// Lists, filters and tags found by name, then tasks with the words marked
// and the line that shows why each was found; a click shows it.

import (
	"reflect"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// SearchPageProps are what the results show and do.
type SearchPageProps struct {
	Results func() SearchResults
	// OnOpen shows a result (SearchItem.ID).
	OnOpen   func(id string)
	OnToggle func(taskID string)
	// Query, when given, puts a search field at the top (the phone's tab).
	Query *mui.Signal[string]
	// Recent are the recent searches, shown while Typed is empty; OnRecent
	// types one.
	Recent   *RecentSearches
	Typed    func() string
	OnRecent func(query string)
	Metrics  *Metrics
	Phone    bool
	// Active is the result the keys are on (a Mac's panel: mac_search.go),
	// tinted; nil for none.
	Active func() string
}

// SearchMark is the yellow behind matched words, toned down in the dark.
var SearchMark = s.LightDark(s.RGB(255, 224, 138), s.RGBA(184, 135, 10, 0.55))

// SearchPage is the results' column.
func SearchPage(p SearchPageProps) mui.Element {
	m := p.Metrics
	if m == nil {
		m = Desktop
	}
	res := mui.NewMemoFunc(p.Results, func(a, b SearchResults) bool { return reflect.DeepEqual(a, b) })
	col := mui.Column().Style(listColumn, s.When(p.Phone, s.Background(PhoneBackground))).Label("搜索结果")
	col.Children(func() {
		if p.Phone {
			mui.Column().Style(s.Padding(16, 16, 6, 16), s.Gap(12), s.NoShrink(true)).Children(func() {
				mui.Text("搜索").Style(s.FontSize(m.LargeTitle), s.FontWeight(s.Bold), s.TextColor(TextPrimary)).Role(mui.RoleHeading)
				mui.Row().Style(searchBox, s.Height(40), s.Radius(12)).Children(func() {
					Icon("search", 16, TextSecondary)
					// No autocorrect: a space after "tongbu" would make it
					// "tongue". The word being typed still isn't in the
					// value until it's finished (ime.go), so the results
					// follow whole words.
					// The tab opens with the field taking the typing, the
					// keyboard up (the iPhone's search tab, role .search).
					mui.TextInputBase(p.Query).Placeholder("任务、清单、标签和过滤器").Autocorrect(false).Label("任务、清单、标签和过滤器").
						Style(searchInput, s.FontSize(m.Body)).AutoFocus()
				})
			})
		} else {
			dragsWindow(mui.Row().Style(listHeader)).Children(func() {
				headerLead()
				mui.Text("搜索").Style(s.Grow(1), s.FontSize(m.Body), s.FontWeight(s.Bold), s.TextColor(TextPrimary), s.SingleLine(true)).Role(mui.RoleHeading)
			})
		}
		foot := float32(24)
		if p.Phone {
			foot = TabBarSpace + 8
		}
		searchResults(p, res, m, s.Padding(4, m.ListInset, foot, m.ListInset))
	})
	return col
}

// marked is text with the byte ranges in marks set off.
func marked(text string, marks []Mark) []mui.Span {
	var out []mui.Span
	pos := 0
	for _, r := range marks {
		// Ranges are sorted and don't overlap; skip any that doesn't fit.
		if r.Start < pos || r.End > len(text) || r.Start >= r.End {
			continue
		}
		if r.Start > pos {
			out = append(out, mui.Span{Text: text[pos:r.Start]})
		}
		out = append(out, mui.Span{Text: text[r.Start:r.End], Style: s.Background(SearchMark)})
		pos = r.End
	}
	if pos < len(text) {
		out = append(out, mui.Span{Text: text[pos:]})
	}
	return out
}

var searchRow = s.Of(s.Direction(s.Horizontal), s.Gap(10), s.Padding(7, 8), s.Radius(7), s.NoShrink(true),
	s.Cursor(s.CursorDefault), s.Hover(s.Background(RowHover)))

// searchViewRow is a list, filter or tag found by name.
func searchViewRow(it SearchItem, p SearchPageProps, m *Metrics) {
	mui.Row().Style(searchRow, s.Align(s.Center), activeRow(p, it.ID)).Role(mui.RoleButton).Label(it.Title).
		OnClick(func() { call1(p.OnOpen, it.ID) }).Children(func() {
		mui.Box().Style(s.Width(22), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			NavIcon(it.Icon, it.Emoji, it.Tint, m.Icon)
		})
		mui.Spans(marked(it.Title, it.Marks)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
	})
}

// searchTaskRow is a task found: its check, its title with the words
// marked, the line that shows why, where it lives and when it's due.
func searchTaskRow(it SearchItem, p SearchPageProps, m *Metrics) {
	title := it.Title
	titleMarks := it.Marks
	color := TextPrimary
	if title == "" {
		title, titleMarks = "无标题", nil
	}
	if it.Done || it.Title == "" {
		color = TextSecondary
	}
	id := it.ID[len("task:"):]
	lineH := m.Body * 1.25
	hit := max(m.Check+4, 20)
	mui.Row().Style(searchRow, s.Align(s.Start), activeRow(p, it.ID)).Role(mui.RoleListItem).Label(title).
		OnClick(func() { call1(p.OnOpen, it.ID) }).Children(func() {
		var toggle func()
		if p.OnToggle != nil {
			toggle = func() { p.OnToggle(id) }
		}
		PriorityCheckbox(func() bool { return it.Done }, func() Priority { return it.Priority }, m.Check, hit, toggle).
			Style(s.Margin((lineH-hit)/2, -(hit-m.Check)/2, 0, -(hit-m.Check)/2))
		mui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mui.Spans(marked(title, titleMarks)).Style(s.FontSize(m.Body), s.LineHeight(1.25), s.MaxLines(2), s.TextColor(color),
				s.When(it.Done, s.Strikethrough(true)))
			if it.Snippet != "" {
				mui.Spans(marked(it.Snippet, it.SnippetMarks)).Style(s.FontSize(m.Sub), s.MaxLines(2), s.TextColor(TextSecondary))
			}
		})
		mui.Column().Style(s.Align(s.End), s.Gap(2), s.NoShrink(true), s.MaxWidth(140), s.FontSize(m.Caption), s.TextColor(TextSecondary)).Children(func() {
			mui.Text(it.List).Style(s.SingleLine(true))
			if it.Due != "" {
				due := TextSecondary
				if it.Overdue {
					due = Overdue
				}
				mui.Text(it.Due).Style(s.NoWrap(true), s.TextColor(due))
			}
		})
	})
}

// searchResults are the results of a search (its sections, the recent
// searches, or what to search for), scrolling, with pad around them: the
// results' column's, and the Mac's search panel's (mac_search.go).
func searchResults(p SearchPageProps, res *mui.Memo[SearchResults], m *Metrics, pad s.Attr) {
	titles := mui.NewMemoFunc(func() []string {
		var out []string
		for _, sec := range res.Get().Sections {
			out = append(out, sec.Title)
		}
		return out
	}, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	mui.ScrollView().Style(s.Grow(1), pad).Children(func() {
		mui.For(titles.Get, func(t string) string { return t }, func(title string) {
			sec := mui.NewMemoFunc(func() SearchSection {
				for _, sc := range res.Get().Sections {
					if sc.Title == title {
						return sc
					}
				}
				return SearchSection{Title: title}
			}, func(a, b SearchSection) bool { return reflect.DeepEqual(a, b) })
			mui.Text(title).Style(s.FontSize(m.Sub), s.FontWeight(s.Semibold), s.TextColor(TextSecondary),
				s.Margin(16, 0, 4, 0), s.NoShrink(true)).Role(mui.RoleHeading)
			mui.For(func() []SearchItem { return sec.Get().Items }, func(it SearchItem) string { return it.ID }, func(it SearchItem) {
				if it.Task {
					searchTaskRow(it, p, m)
				} else {
					searchViewRow(it, p, m)
				}
			})
			if title == "任务" {
				mui.Show(func() bool { return res.Get().More != "" }, func() {
					mui.Text(func() string { return res.Get().More }).Style(s.FontSize(m.Sub), s.TextColor(TextSecondary), s.Margin(8, 0, 0, 0))
				})
			}
		})
		mui.Show(func() bool { return hasRecent(p.Recent, p.Typed) }, func() {
			recentSection(p.Recent, func(q string) { call1(p.OnRecent, q) }, m)
		}, func() {
			mui.Show(func() bool { return len(res.Get().Sections) == 0 }, func() {
				emptyState(func() EmptyState { return res.Get().Empty }, m)
			})
		})
	})
}

// activeRow tints the result id while the keys are on it (Active).
func activeRow(p SearchPageProps, id string) s.Attr {
	if p.Active == nil {
		return s.Of()
	}
	return s.Dynamic(func() s.Attr {
		if p.Active() == id {
			return searchActive
		}
		return s.Attr{}
	})
}

var searchActive = s.Of(s.Background(Accent.Alpha(0.18)), s.Radius(10))
