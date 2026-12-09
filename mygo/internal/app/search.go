package app

// Search (SearchModel.swift, SearchRows.swift): what the sidebar's field
// finds, by section, with the words to mark.

import (
	"strconv"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

func marks(rs []domain.TextRange) []ui.Mark {
	if len(rs) == 0 {
		return nil
	}
	out := make([]ui.Mark, len(rs))
	for i, r := range rs {
		out[i] = ui.Mark{Start: r.Start, End: r.End}
	}
	return out
}

// results is what search found for the text in the field.
func (l *Live) results() ui.SearchResults {
	q := l.search.Get()
	terms := domain.SearchTerms(q)
	if len(terms) == 0 {
		return ui.SearchResults{Empty: ui.EmptyState{Icon: "search", Title: "搜索任务、清单、标签和过滤器", Hint: "会查找标题、描述和子任务；多个词用空格隔开"}}
	}
	d := l.derived.Get()
	now := l.now.Get()
	found := domain.Search(q, d.data.Tasks, d.checklists, d.data.Lists, d.tags, d.data.Filters, domain.SearchTaskLimit)
	var out ui.SearchResults
	if len(found.Lists) > 0 {
		sec := ui.SearchSection{Title: "清单"}
		for _, list := range found.Lists {
			it := ui.SearchItem{ID: "list:" + list.ID, Title: list.Name, Marks: marks(domain.FindRanges(list.Name, terms, true))}
			it.Emoji, it.Icon, it.Tint = listIcon(list)
			if it.Icon == "list" {
				// The plain list icon is grey here, not in the list's colour.
				it.Tint = ui.TextSecondary
			}
			sec.Items = append(sec.Items, it)
		}
		out.Sections = append(out.Sections, sec)
	}
	if len(found.Filters) > 0 {
		sec := ui.SearchSection{Title: "过滤器"}
		for _, f := range found.Filters {
			sec.Items = append(sec.Items, ui.SearchItem{ID: "filter:" + f.ID, Title: f.Name,
				Marks: marks(domain.FindRanges(f.Name, terms, true)), Icon: "list-filter", Tint: ui.TextSecondary})
		}
		out.Sections = append(out.Sections, sec)
	}
	if len(found.Tags) > 0 {
		sec := ui.SearchSection{Title: "标签"}
		for _, tag := range found.Tags {
			sec.Items = append(sec.Items, ui.SearchItem{ID: "tag:" + tag, Title: tag,
				Marks: marks(domain.FindRanges(tag, terms, true)), Icon: "hash", Tint: ui.TextSecondary})
		}
		out.Sections = append(out.Sections, sec)
	}
	if len(found.Tasks) > 0 {
		sec := ui.SearchSection{Title: "任务"}
		for _, hit := range found.Tasks {
			t := hit.Task
			it := ui.SearchItem{
				ID:       "task:" + t.ID,
				Title:    t.Title,
				Marks:    marks(hit.TitleRanges),
				Task:     true,
				Done:     t.Status != domain.TaskStatusOpen,
				Priority: ui.Priority(t.Priority),
				Snippet:  hit.Snippet.Or(""),
				List:     searchListLabel(t.ListID, d),
			}
			if hit.Snippet.OK {
				it.SnippetMarks = marks(hit.SnippetRanges)
			}
			if due, ok := t.DueDate.Get(); ok {
				it.Due = domain.DueLabel(due, t.DueTime, now.Day(), t.Duration)
				it.Overdue = domain.IsOverdue(t, now)
			}
			sec.Items = append(sec.Items, it)
		}
		out.Sections = append(out.Sections, sec)
	}
	if found.MoreTasks > 0 {
		out.More = "还有 " + strconv.Itoa(found.MoreTasks) + " 个任务，多输几个字缩小范围"
	}
	if len(out.Sections) == 0 {
		out.Empty = ui.EmptyState{Icon: "search", Title: "没有找到“" + strings.TrimSpace(q) + "”", Hint: "垃圾桶里的任务不在搜索范围内"}
	}
	return out
}

// searchListLabel is where a found task lives: 📚 读书, 收集箱.
func searchListLabel(listID string, d *derived) string {
	list, ok := d.lists[listID]
	if listID == domain.InboxListID || !ok {
		return "收集箱"
	}
	return strings.TrimSpace(list.TextEmoji().Or("") + " " + list.Name)
}

// openResult shows a result: a view as it is; a task where it lives
// (ViewForTask), opened.
func (l *Live) openResult(id string) {
	kind, value, ok := cut(id)
	if !ok {
		return
	}
	l.rememberSearch()
	if kind != "task" {
		l.current.Set(id)
		l.selected.Set("")
		return
	}
	d := l.derived.Peek()
	t, ok := d.tasks[value]
	if !ok {
		return
	}
	current, _ := parseView(l.current.Peek())
	v := domain.ViewForTask(t, current, l.now.Peek(), d.filterRules)
	l.current.Set(navID(v))
	l.selected.Set(t.ID)
}

// navID is a view's sidebar item's ID.
func navID(v domain.ViewRef) string { return v.String() }
