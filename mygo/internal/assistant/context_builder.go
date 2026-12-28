// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/ContextBuilder.swift.
//
// The text the model gets with every command about where the person is:
// today's date and weekday, holidays in the next 30 days, what they are
// looking at, the open and selected tasks, the lists (with sections and how
// many open tasks), the tags they use most, the saved filters, the modules
// turned on. The UI takes an AssistantContext snapshot on its own thread
// and hands it over; the text is put together off it (a pure function).
//
//	text := assistant.ContextText(c, &refs)
//
// The same input always gives the same text (lists in their order, tags by
// how often they are used, then by name), and every part has a cap, so a
// big database doesn't make a big prompt.

package assistant

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// AssistantContext is where the person is when they give a command, as the
// UI sees it.
type AssistantContext struct {
	Data data.TaskData
	// Now is the app's now.
	Now domain.LocalDateTime
	// Location is the time zone; nil is time.Local. The context names it
	// (ZoneName: a location loaded by name keeps its name; time.Local gets
	// the system's IANA name where it can be found, else GMT+0800).
	Location *time.Location
	// ViewName is what the window shows, in words (`今天`, `日历 · 12月`);
	// None: nothing in particular (a shortcut, a notification).
	ViewName domain.Opt[string]
	View     domain.Opt[domain.ViewRef]
	// OpenTaskID is the task open in the detail pane.
	OpenTaskID domain.Opt[string]
	// SelectedTaskIDs are the tasks picked together (多选).
	SelectedTaskIDs []string
	// Modules are the modules turned on.
	Modules []domain.FeatureModule
}

func (c AssistantContext) location() *time.Location {
	if c.Location == nil {
		return time.Local
	}
	return c.Location
}

// The caps of the context text.
const (
	ContextMaxLists           = 40
	ContextMaxSectionsPerList = 12
	ContextMaxTags            = 40
	ContextMaxFilters         = 20
	ContextMaxSelected        = 20
	// ContextHolidayDays are the days of holidays to mention.
	ContextHolidayDays = 30
)

// ContextText returns the context text for c; refs gets the refs it gave
// out (Swift's `ContextBuilder.text`, and `build` with a copy of refs).
func ContextText(c AssistantContext, refs *RefTable) string {
	today := c.Now.Day()
	lists := c.Data.Lists
	listsByID := listMap(lists)
	tasksByID := map[string]domain.Task{}
	for _, t := range c.Data.Tasks {
		if _, ok := tasksByID[t.ID]; !ok {
			tasksByID[t.ID] = t
		}
	}
	out := []string{"【当前情况】"}

	out = append(out, "现在："+today.Key()+" "+domain.WeekdayName(today)+" "+contextClock(c.Now.MinuteOfDay())+
		"，时区 "+ZoneName(c.location(), c.Now.Time(c.location())))
	if holidays := HolidayRuns(today, ContextHolidayDays); len(holidays) > 0 {
		out = append(out, "接下来 "+strconv.Itoa(ContextHolidayDays)+" 天的节假日："+strings.Join(holidays, "；"))
	}

	if where, ok := viewDescription(c, listsByID, refs).Get(); ok {
		out = append(out, "正在看："+where)
	}
	if id, ok := c.OpenTaskID.Get(); ok {
		if t, ok := tasksByID[id]; ok {
			out = append(out, "打开的任务："+refs.Ref(RefTask, id)+" "+t.Title)
		}
	}
	var picked []domain.Task
	for _, id := range c.SelectedTaskIDs {
		if t, ok := tasksByID[id]; ok {
			picked = append(picked, t)
		}
	}
	if len(picked) > 0 {
		var shown []string
		for _, t := range picked[:min(len(picked), ContextMaxSelected)] {
			shown = append(shown, refs.Ref(RefTask, t.ID)+" "+t.Title)
		}
		more := ""
		if len(picked) > ContextMaxSelected {
			more = "等"
		}
		out = append(out, "已选中 "+strconv.Itoa(len(picked))+" 个任务："+strings.Join(shown, "；")+more)
	}

	// Lists, with their sections and open tasks.
	open, tagOrder, tagCounts := openCounts(c.Data.Tasks)
	sectionsByList := map[string][]domain.ListSection{}
	for _, s := range c.Data.Sections {
		sectionsByList[s.ListID] = append(sectionsByList[s.ListID], s)
	}
	listLine := func(id, name string) string {
		line := "- " + refs.Ref(RefList, id) + " " + name + " " + strconv.Itoa(open[id])
		if sections := sectionsByList[id]; len(sections) > 0 {
			var names []string
			for _, s := range sections[:min(len(sections), ContextMaxSectionsPerList)] {
				names = append(names, refs.Ref(RefSection, s.ID)+" "+s.Name)
			}
			line += "；分组：" + strings.Join(names, "、")
			if len(sections) > ContextMaxSectionsPerList {
				line += "等"
			}
		}
		return line
	}
	out = append(out, "清单（短号 名字 未完成数）：")
	out = append(out, listLine(domain.InboxListID, "收集箱"))
	for _, l := range lists[:min(len(lists), ContextMaxLists)] {
		out = append(out, listLine(l.ID, l.Name))
	}
	if len(lists) > ContextMaxLists {
		out = append(out, "- 还有 "+strconv.Itoa(len(lists)-ContextMaxLists)+" 个清单没列出")
	}

	if len(tagOrder) > 0 {
		var tags []string
		for _, tag := range tagOrder[:min(len(tagOrder), ContextMaxTags)] {
			tags = append(tags, tag+"("+strconv.Itoa(tagCounts[tag])+")")
		}
		out = append(out, "常用标签（未完成数）："+strings.Join(tags, "、"))
	}
	if len(c.Data.Filters) > 0 {
		var filters []string
		for _, f := range c.Data.Filters[:min(len(c.Data.Filters), ContextMaxFilters)] {
			filters = append(filters, refs.Ref(RefFilter, f.ID)+" "+f.Name)
		}
		out = append(out, "过滤器："+strings.Join(filters, "、"))
	}
	var modules []string
	for _, m := range c.Modules {
		modules = append(modules, ModuleName(m))
	}
	if len(modules) == 0 {
		out = append(out, "打开的模块：无")
	} else {
		out = append(out, "打开的模块："+strings.Join(modules, "、"))
	}
	return strings.Join(out, "\n")
}

// openCounts returns how many open tasks each list has, and the tags they
// use with how many each: the most used first.
func openCounts(tasks []domain.Task) (byList map[string]int, tags []string, byTag map[string]int) {
	byList, byTag = map[string]int{}, map[string]int{}
	for _, t := range tasks {
		if !domain.IsOpen(t) || t.DeletedAt.OK {
			continue
		}
		byList[t.ListID]++
		for _, tag := range t.Tags {
			if _, ok := byTag[tag]; !ok {
				tags = append(tags, tag)
			}
			byTag[tag]++
		}
	}
	slices.SortFunc(tags, func(a, b string) int {
		if byTag[a] != byTag[b] {
			return byTag[b] - byTag[a]
		}
		return domain.CompareUTF16(a, b)
	})
	return byList, tags, byTag
}

func viewDescription(c AssistantContext, lists map[string]domain.TaskList, refs *RefTable) domain.Opt[string] {
	view, ok := c.View.Get()
	if !ok {
		return c.ViewName
	}
	var described string
	switch view.Kind {
	case domain.ViewKindSmart:
		described = domain.ViewTitle(view, lists, nil)
	case domain.ViewKindList:
		described = "清单“" + domain.ListName(view.Value, lists) + "”（" + refs.Ref(RefList, view.Value) + "）"
	case domain.ViewKindTag:
		described = "标签 #" + view.Value
	default:
		name := "过滤器"
		for _, f := range c.Data.Filters {
			if f.ID == view.Value {
				name = f.Name
				break
			}
		}
		described = "过滤器“" + name + "”（" + refs.Ref(RefFilter, view.Value) + "）"
	}
	if name, ok := c.ViewName.Get(); ok && name != described && !strings.Contains(described, name) {
		return domain.Some(name + "（" + described + "）")
	}
	return domain.Some(described)
}

// contextClock writes minutes after midnight as HH:MM (unwrapped: the
// moment is within the day).
func contextClock(minute int) string {
	h, m := minute/60, minute%60
	s := ""
	if h < 10 {
		s = "0"
	}
	s += strconv.Itoa(h) + ":"
	if m < 10 {
		s += "0"
	}
	return s + strconv.Itoa(m)
}

// ModuleName returns a module's name: 四象限, 专注, 习惯, 倒数日.
func ModuleName(m domain.FeatureModule) string {
	switch m {
	case domain.FeatureModuleMatrix:
		return "四象限"
	case domain.FeatureModuleFocus:
		return "专注"
	case domain.FeatureModuleHabits:
		return "习惯"
	}
	return "倒数日"
}

// HolidayRuns returns the holidays and the weekend days worked in exchange
// in the days days from start, a run of days as one: 元旦 2027-01-01 至
// 2027-01-03 放假；2027-01-04 周日 调休上班（元旦）.
func HolidayRuns(start domain.Day, days int) []string {
	type run struct {
		name        string
		off         bool
		first, last domain.Day
	}
	var runs []run
	for d := start; d < start.AddDays(days); d++ {
		h, ok := domain.HolidayOn(d).Get()
		if !ok {
			continue
		}
		if n := len(runs); n > 0 && runs[n-1].name == h.Name && runs[n-1].off == h.Off && runs[n-1].last+1 == d {
			runs[n-1].last = d
		} else {
			runs = append(runs, run{h.Name, h.Off, d, d})
		}
	}
	out := make([]string, 0, len(runs))
	for _, r := range runs {
		when := r.first.Key() + " 至 " + r.last.Key()
		if r.first == r.last {
			when = r.first.Key() + " " + domain.WeekdayName(r.first)
		}
		if r.off {
			out = append(out, r.name+" "+when+" 放假")
		} else {
			out = append(out, when+" 调休上班（"+r.name+"）")
		}
	}
	return out
}

// listMap returns the lists by id, the first of a repeated id kept.
func listMap(lists []domain.TaskList) map[string]domain.TaskList {
	m := make(map[string]domain.TaskList, len(lists))
	for _, l := range lists {
		if _, ok := m[l.ID]; !ok {
			m[l.ID] = l
		}
	}
	return m
}
