package ui

// Demo data: the tasks of the Swift version's screenshots (detail-light.png
// and the iPhone ones), held in memory, so that the interface can be seen
// and tried before internal/data is wired in. Dates are days from the
// demo's today; the screenshots' today is Monday 7 December 2026.

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// noDate is a task's due day when it has none.
const noDate = 1 << 20

type demoList struct {
	id, name, emoji, icon string
	tint                  s.Color
}

type demoTask struct {
	id, title string
	list      string // a demoList's id, or "inbox"
	priority  Priority
	// due is the day (from today), noDate for none; last the span's last
	// day (due when it isn't a span); at the time in minutes, -1 for none;
	// dur the minutes it lasts, 0 for none.
	due, last, at, dur int
	repeat, remind     string
	tags               []string
	notes              string
	subs               []Subtask
	done               bool
	completed          int // the day it was done
	pinned             bool
	created, createdAt int
	order              int
}

func (t demoTask) hasDue() bool { return t.due != noDate }

// Demo is the demo's tasks and the interface's state over them.
type Demo struct {
	today    time.Time
	lists    []demoList
	tasks    *mui.Signal[[]demoTask]
	current  *mui.Signal[string]
	selected *mui.Signal[string]
	search   *mui.Signal[string]
	seq      int
}

// NewDemo makes the demo with today's date; call it in a view.
func NewDemo(today time.Time) *Demo {
	y, m, dd := today.Date()
	d := &Demo{
		today: time.Date(y, m, dd, 0, 0, 0, 0, time.Local),
		lists: []demoList{
			{id: "work", name: "工作", emoji: "💼"},
			{id: "life", name: "生活", emoji: "🏠"},
			{id: "shop", name: "购物", emoji: "🛒"},
			{id: "read", name: "读书", emoji: "📚"},
			{id: "fit", name: "健身", icon: "person-running", tint: TintOrange},
		},
		current:  mui.NewSignal("smart:today"),
		selected: mui.NewSignal("t08"),
		search:   mui.NewSignal(""),
	}
	d.tasks = mui.NewSignalFunc(demoTasks(), nil)
	d.seq = len(d.tasks.Peek())
	return d
}

// task is a task of the demo's: on day due (noDate for none) at minute at
// (-1 for none).
func task(id, title, list string, p Priority, due, at int) demoTask {
	return demoTask{id: id, title: title, list: list, priority: p, due: due, last: due, at: at, created: -7, createdAt: 600}
}

func demoTasks() []demoTask {
	sub := func(id, title string, done bool) Subtask { return Subtask{ID: id, Title: title, Done: done} }
	out := []demoTask{
		// 已过期
		task("t01", "整理家里的旧衣服", "life", PriorityNone, -12, -1),
		task("t02", "申报个税专项扣除", "work", PriorityNone, -9, -1),
		task("t03", "评审设计稿的第二版", "work", PriorityHigh, -2, -1),
		task("t04", "报销十一月的差旅费", "work", PriorityMedium, -1, -1),
		// 今天
		task("t05", "官网改版上线", "work", PriorityMedium, -2, -1),
		task("t06", "给阳台的花浇水", "life", PriorityNone, 0, -1),
		task("t07", "部门周会", "work", PriorityMedium, 0, 600),
		task("t08", "写第四季度工作总结", "work", PriorityHigh, 0, 900),
		task("t09", "超市：牛奶、鸡蛋、面包", "shop", PriorityNone, 0, 1140),
		// 明天 and after
		task("t10", "给客户发报价单", "work", PriorityMedium, 1, -1),
		task("t11", "预约牙医", "life", PriorityLow, 1, -1),
		task("t12", "买猫粮", "shop", PriorityNone, 1, -1),
		task("t13", "准备产品评审的材料", "work", PriorityMedium, 2, -1),
		task("t14", "读完《置身事内》第五章", "read", PriorityNone, 2, -1),
		task("t15", "跑步 5 公里", "fit", PriorityLow, 2, 420),
		task("t16", "更新项目周报", "work", PriorityNone, 3, -1),
		task("t17", "给妈妈打电话", "inbox", PriorityNone, 3, 1200),
		task("t18", "交物业费", "life", PriorityNone, 4, -1),
		task("t19", "修理厨房的水龙头", "life", PriorityLow, 5, -1),
		task("t20", "周末去游泳", "fit", PriorityNone, 5, -1),
		// No date
		task("t21", "和设计团队对齐需求", "work", PriorityNone, noDate, -1),
		task("t22", "订春节回家的车票", "life", PriorityHigh, noDate, -1),
		task("t23", "换一个新的台灯", "shop", PriorityNone, noDate, -1),
		task("t24", "看一下新出的记账软件", "inbox", PriorityNone, noDate, -1),
		task("t25", "研究一下周末去哪儿玩", "inbox", PriorityNone, noDate, -1),
		task("t26", "退掉多买的那件外套", "inbox", PriorityNone, noDate, -1),
		// Done
		task("t27", "提交十一月的考勤", "work", PriorityNone, -3, -1),
		task("t28", "交上个月的房租", "life", PriorityMedium, -6, -1),
	}
	for i := range out {
		t := &out[i]
		t.order = i
		switch t.id {
		case "t03":
			t.tags = []string{"工作"}
		case "t04":
			t.remind, t.tags = "准时", []string{"财务"}
		case "t05":
			t.last, t.tags = 2, []string{"工作"}
		case "t06":
			t.repeat = "每天"
		case "t07":
			t.dur, t.repeat, t.remind = 60, "每周一", "提前10分钟"
		case "t08":
			t.remind, t.tags = "提前30分钟", []string{"工作"}
			t.notes = "重点写两个上线的项目和明年的计划，周五前发给主管。"
			t.subs = []Subtask{
				sub("s1", "列出今年上线的项目", true),
				sub("s2", "收集各项目的数据", true),
				sub("s3", "写问题和教训", false),
				sub("s4", "写明年的计划", false),
				sub("s5", "请同事看一遍", false),
			}
			t.created, t.createdAt = -7, 630
		case "t09":
			t.subs = []Subtask{sub("s1", "牛奶", true), sub("s2", "鸡蛋", false), sub("s3", "面包", false)}
		case "t15":
			t.repeat = "每周一、三、五"
		case "t17":
			t.remind = "准时"
		case "t18", "t19":
			t.tags = []string{"家"}
		case "t22":
			t.tags = []string{"出行"}
		case "t27":
			t.done, t.completed = true, -3
		case "t28":
			t.done, t.completed = true, -5
		}
	}
	return out
}

// Model is the demo as the shell takes it.
func (d *Demo) Model() *Model {
	sidebar := mui.NewMemoFunc(d.sidebar, func(a, b SidebarData) bool { return reflect.DeepEqual(a, b) })
	return &Model{
		Sidebar:  sidebar.Get,
		Current:  d.current,
		Page:     d.page,
		Selected: d.selected,
		Detail:   d.detail,
		Lists: func() []ListChoice {
			out := make([]ListChoice, len(d.lists))
			for i, l := range d.lists {
				out[i] = ListChoice{ID: l.id, Name: l.name, Emoji: l.emoji}
			}
			return out
		},
		Search: d.search,
		Toggle: func(id string) {
			d.update(id, func(t *demoTask) {
				t.done = !t.done
				t.completed = 0
			})
		},
		QuickAdd: d.quickAdd,
		ToggleSubtask: func(id, sub string) {
			d.update(id, func(t *demoTask) {
				t.subs = slices.Clone(t.subs)
				for i := range t.subs {
					if t.subs[i].ID == sub {
						t.subs[i].Done = !t.subs[i].Done
					}
				}
			})
		},
		AddSubtask: func(id, title string) {
			d.update(id, func(t *demoTask) {
				d.seq++
				t.subs = append(slices.Clone(t.subs), Subtask{ID: "s" + strconv.Itoa(d.seq), Title: title})
			})
		},
		Rename:      func(id, title string) { d.update(id, func(t *demoTask) { t.title = title }) },
		SetNotes:    func(id, notes string) { d.update(id, func(t *demoTask) { t.notes = notes }) },
		SetPinned:   func(id string, on bool) { d.update(id, func(t *demoTask) { t.pinned = on }) },
		SetPriority: func(id string, p Priority) { d.update(id, func(t *demoTask) { t.priority = p }) },
		SetList:     func(id, list string) { d.update(id, func(t *demoTask) { t.list = list }) },
		RemoveTag: func(id, tag string) {
			d.update(id, func(t *demoTask) {
				t.tags = slices.DeleteFunc(slices.Clone(t.tags), func(x string) bool { return x == tag })
			})
		},
		AddTag: func(id, tag string) {
			d.update(id, func(t *demoTask) {
				if tag = strings.Trim(strings.TrimSpace(tag), "#"); tag != "" && !slices.Contains(t.tags, tag) {
					t.tags = append(slices.Clone(t.tags), tag)
				}
			})
		},
	}
}

func (d *Demo) update(id string, fn func(t *demoTask)) {
	out := slices.Clone(d.tasks.Peek())
	for i := range out {
		if out[i].id == id {
			fn(&out[i])
		}
	}
	d.tasks.Set(out)
}

// quickAdd adds a task to the view showing: its list, its tag, its day,
// the inbox otherwise.
func (d *Demo) quickAdd(title string) {
	d.seq++
	t := task("n"+strconv.Itoa(d.seq), title, "inbox", PriorityNone, noDate, -1)
	t.created, t.createdAt = 0, 9*60+41
	t.order = d.seq
	kind, id, _ := strings.Cut(d.current.Peek(), ":")
	switch kind {
	case "smart":
		switch id {
		case "today", "next7":
			t.due, t.last = 0, 0
		case "tomorrow":
			t.due, t.last = 1, 1
		}
	case "list":
		t.list = id
	case "tag":
		t.tags = []string{id}
	}
	d.tasks.Set(append(slices.Clone(d.tasks.Peek()), t))
}

func (d *Demo) list(id string) (demoList, bool) {
	for _, l := range d.lists {
		if l.id == id {
			return l, true
		}
	}
	return demoList{id: "inbox", name: "收集箱", icon: "inbox", tint: TintBlue}, id == "inbox"
}

// The views.

type demoView struct {
	title    string
	quickAdd string // the list it adds to
	smart    bool
	// in says whether a task belongs to the view.
	in func(t demoTask) bool
	// days, when set, groups the view by day: from first, so many days.
	first, days int
	byDone      bool
	empty       EmptyState
}

func (d *Demo) view(id string) demoView {
	kind, rest, _ := strings.Cut(id, ":")
	switch kind {
	case "smart":
		switch rest {
		case "today":
			return demoView{title: "今天", quickAdd: "收集箱", smart: true, days: 1,
				in:    func(t demoTask) bool { return t.hasDue() && t.due <= 0 },
				empty: EmptyState{"sun", "今天没有任务", "享受这一天，或者添加一个"}}
		case "tomorrow":
			return demoView{title: "明天", quickAdd: "收集箱", smart: true, first: 1, days: 1,
				in:    func(t demoTask) bool { return t.hasDue() && t.due == 1 },
				empty: EmptyState{"list-todo", "没有任务", "添加一个任务开始吧"}}
		case "next7":
			return demoView{title: "最近7天", quickAdd: "收集箱", smart: true, days: 7,
				in:    func(t demoTask) bool { return t.hasDue() && t.due <= 6 },
				empty: EmptyState{"list-todo", "没有任务", "添加一个任务开始吧"}}
		case "inbox":
			return demoView{title: "收集箱", quickAdd: "收集箱", smart: true,
				in:    func(t demoTask) bool { return t.list == "inbox" },
				empty: EmptyState{"inbox", "收集箱是空的", "想到什么先记在这里，之后再整理"}}
		case "completed":
			return demoView{title: "已完成", smart: true, byDone: true,
				in:    func(t demoTask) bool { return t.done },
				empty: EmptyState{"circle-check", "还没有完成的任务", "完成的任务会出现在这里"}}
		case "trash":
			return demoView{title: "垃圾桶", smart: true,
				in:    func(demoTask) bool { return false },
				empty: EmptyState{"trash-2", "垃圾桶是空的", "删除的任务会在这里保留，可以恢复"}}
		}
	case "list":
		l, _ := d.list(rest)
		return demoView{title: l.name, quickAdd: l.name,
			in:    func(t demoTask) bool { return t.list == rest },
			empty: EmptyState{"list-todo", "没有任务", "添加一个任务开始吧"}}
	case "filter":
		weekEnd := 6 - d.weekdayIndex(0)
		return demoView{title: "本周的重要工作",
			in: func(t demoTask) bool {
				return t.list == "work" && t.priority == PriorityHigh && t.hasDue() && t.due >= -d.weekdayIndex(0) && t.due <= weekEnd
			},
			empty: EmptyState{"list-filter", "没有符合条件的任务", "可以调整过滤器的条件"}}
	case "tag":
		return demoView{title: "#" + rest, quickAdd: "收集箱",
			in:    func(t demoTask) bool { return slices.Contains(t.tags, rest) },
			empty: EmptyState{"hash", "没有任务", "添加一个任务开始吧"}}
	}
	return demoView{title: id, in: func(demoTask) bool { return false }}
}

// open counts the view's open tasks.
func (d *Demo) open(v demoView, tasks []demoTask) int {
	n := 0
	for _, t := range tasks {
		if !t.done && v.in(t) {
			n++
		}
	}
	return n
}

func (d *Demo) sidebar() SidebarData {
	tasks := d.tasks.Get()
	count := func(id string) string {
		if n := d.open(d.view(id), tasks); n > 0 {
			return strconv.Itoa(n)
		}
		return ""
	}
	smart := func(id, title, icon string, tint s.Color) NavItem {
		return NavItem{ID: id, Title: title, Icon: icon, Tint: tint, Badge: count(id)}
	}
	data := SidebarData{
		Smart: []NavItem{
			smart("smart:today", "今天", "sun", TintOrange),
			smart("smart:tomorrow", "明天", "sunrise", TintPink),
			smart("smart:next7", "最近7天", "calendar-clock", TintPurple),
			smart("smart:inbox", "收集箱", "inbox", TintBlue),
		},
		Modules: []NavItem{
			{ID: "module:calendar", Title: "日历", Icon: "calendar-days", Tint: TintRed},
			{ID: "module:matrix", Title: "四象限", Icon: "layout-grid", Tint: TintIndigo},
			{ID: "module:focus", Title: "专注", Icon: "timer", Tint: TintOrange},
			{ID: "module:habits", Title: "习惯", Icon: "leaf", Tint: TintGreen, Badge: "1/5"},
			{ID: "module:countdowns", Title: "倒数日", Icon: "hourglass", Tint: TintTeal, Badge: "今天"},
		},
		Filters: []NavItem{{ID: "filter:week-work", Title: "本周的重要工作", Icon: "list-filter", Tint: TintTeal, Badge: count("filter:week-work")}},
		Archive: []NavItem{
			{ID: "smart:completed", Title: "已完成", Icon: "circle-check", Tint: TintGreen},
			{ID: "smart:trash", Title: "垃圾桶", Icon: "trash-2", Tint: TintGray},
		},
		Account: Account{Title: "登录以同步", Subtitle: "在手机和电脑之间同步任务"},
	}
	for _, l := range d.lists {
		id := "list:" + l.id
		data.Lists = append(data.Lists, NavItem{ID: id, Title: l.name, Emoji: l.emoji, Icon: l.icon, Tint: l.tint, Badge: count(id)})
	}
	for _, tag := range []string{"出行", "家"} {
		id := "tag:" + tag
		data.Tags = append(data.Tags, NavItem{ID: id, Title: tag, Icon: "hash", Tint: TintGray, Badge: count(id)})
	}
	return data
}

func (d *Demo) page() TaskPage {
	tasks := d.tasks.Get()
	if q := strings.TrimSpace(d.search.Get()); q != "" {
		var found []TaskRow
		for _, t := range d.sorted(tasks) {
			if strings.Contains(t.title, q) || strings.Contains(t.notes, q) {
				found = append(found, d.row(t, true))
			}
		}
		pg := TaskPage{Title: "搜索", Count: len(found), Empty: EmptyState{"search", "没有找到“" + q + "”", "换个词试试"}}
		if len(found) > 0 {
			pg.Sections = []Section{{ID: "found", Tasks: found}}
		}
		return pg
	}
	id := d.current.Get()
	v := d.view(id)
	pg := TaskPage{Title: v.title, Empty: v.empty}
	if v.quickAdd != "" {
		pg.QuickAdd = "添加任务至“" + v.quickAdd + "”，回车创建"
	}
	var open, done []demoTask
	for _, t := range d.sorted(tasks) {
		switch {
		case !v.in(t):
		case !t.done:
			open = append(open, t)
		case v.byDone || !v.smart || t.completed == 0:
			// A date view lists the tasks done today; a list all of them.
			done = append(done, t)
		}
	}
	pg.Count = len(open)
	showList := !strings.HasPrefix(id, "list:")
	rows := func(ts []demoTask) []TaskRow {
		out := make([]TaskRow, len(ts))
		for i, t := range ts {
			out[i] = d.row(t, showList)
		}
		return out
	}
	if v.byDone {
		// 已完成: by the day each was done.
		slices.SortStableFunc(done, func(a, b demoTask) int { return b.completed - a.completed })
		for i := 0; i < len(done); {
			j := i
			for j < len(done) && done[j].completed == done[i].completed {
				j++
			}
			day := done[i].completed
			pg.Sections = append(pg.Sections, Section{ID: "done-" + strconv.Itoa(day), Title: d.daySectionTitle(day), Count: j - i, Tasks: rows(done[i:j])})
			i = j
		}
		return pg
	}
	switch {
	case v.days > 0:
		var overdue []demoTask
		byDay := make([][]demoTask, v.days)
		for _, t := range open {
			if t.last < 0 {
				overdue = append(overdue, t)
				continue
			}
			k := max(t.due, v.first) - v.first
			if k < v.days {
				byDay[k] = append(byDay[k], t)
			}
		}
		if len(overdue) > 0 {
			pg.Sections = append(pg.Sections, Section{ID: "overdue", Title: "已过期", Count: len(overdue), Alert: true, Tasks: rows(overdue)})
		}
		if len(open) > 0 {
			for k, ts := range byDay {
				day := v.first + k
				pg.Sections = append(pg.Sections, Section{ID: "day-" + strconv.Itoa(day), Title: d.daySectionTitle(day), Count: len(ts), Dimmed: len(ts) == 0, Tasks: rows(ts)})
			}
		}
	case len(open) > 0:
		pg.Sections = append(pg.Sections, Section{ID: "all", Tasks: rows(open)})
	}
	if len(done) > 0 {
		pg.Sections = append(pg.Sections, Section{ID: "done", Title: "已完成", Count: len(done), Collapsed: !v.smart, Tasks: rows(done)})
	}
	if id == "smart:today" {
		today, overdue := 0, 0
		for _, t := range open {
			switch {
			case t.last < 0:
				overdue++
			case t.due == 0:
				today++
			}
		}
		pl := Plan{Summary: fmt.Sprintf("今天 %d 件", today), Arrange: "帮我排一下"}
		if overdue > 0 {
			pl.Summary += fmt.Sprintf(" · 过期 %d 件", overdue)
			pl.Overdue = fmt.Sprintf("%d 个过期 · 整理", overdue)
		}
		pl.Summary += " · 你平时一天完成 3–5 件"
		pg.Plan = &pl
		pg.Countdowns = []Countdown{{ID: "c1", Emoji: "🎈", Title: "小宇的生日", Caption: "7岁生日", Tint: TintBlue}}
	}
	return pg
}

// sorted is the tasks in the order the lists show them: pinned first, then
// by day, the untimed before the timed, then by time.
func (d *Demo) sorted(tasks []demoTask) []demoTask {
	out := slices.Clone(tasks)
	slices.SortStableFunc(out, func(a, b demoTask) int {
		switch {
		case a.pinned != b.pinned:
			if a.pinned {
				return -1
			}
			return 1
		case a.due != b.due:
			return a.due - b.due
		case a.at != b.at:
			return a.at - b.at
		}
		return a.order - b.order
	})
	return out
}

func (d *Demo) row(t demoTask, showList bool) TaskRow {
	r := TaskRow{
		ID: t.id, Title: t.title, Done: t.done, Priority: t.priority,
		Overdue: t.hasDue() && t.last < 0 && !t.done,
		Repeats: t.repeat != "", Reminds: t.remind != "",
		Tags: t.tags, Pinned: t.pinned, ListID: t.list,
	}
	if t.hasDue() {
		r.Due = d.dueLabel(t)
	}
	if showList {
		l, _ := d.list(t.list)
		r.List, r.ListEmoji, r.ListIcon, r.ListTint = l.name, l.emoji, l.icon, l.tint
	}
	for _, st := range t.subs {
		r.ChecklistTotal++
		if st.Done {
			r.ChecklistDone++
		}
	}
	return r
}

func (d *Demo) detail() *TaskDetail {
	id := d.selected.Get()
	for _, t := range d.tasks.Get() {
		if t.id != id {
			continue
		}
		l, _ := d.list(t.list)
		out := &TaskDetail{
			ID: t.id, Title: t.title, Done: t.done, Priority: t.priority,
			Tags: t.tags, Notes: t.notes,
			DateOverdue: t.hasDue() && t.last < 0 && !t.done,
			Reminds:     t.remind != "", Repeats: t.repeat != "",
			Repeat: t.repeat, Reminders: t.remind,
			ListName: l.name, ListEmoji: l.emoji, ListIcon: l.icon, ListTint: l.tint,
			Pinned:   t.pinned,
			ListID:   t.list,
			Subtasks: t.subs,
			Created:  "创建于 " + d.dateTitle(t.created) + " " + timeLabel(t.createdAt),
		}
		if t.hasDue() {
			out.Date = d.fullDueLabel(t)
		}
		return out
	}
	return nil
}

// Dates, as Dates.swift writes them.

var weekdayNames = [...]string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}

func (d *Demo) day(off int) time.Time { return d.today.AddDate(0, 0, off) }

// weekdayIndex is the day's place in its week, from 0 for Monday.
func (d *Demo) weekdayIndex(off int) int { return (int(d.day(off).Weekday()) + 6) % 7 }

func (d *Demo) weekday(off int) string { return weekdayNames[d.weekdayIndex(off)] }

// dateTitle is 11月25日, or 2027年1月3日 in another year.
func (d *Demo) dateTitle(off int) string {
	t := d.day(off)
	if t.Year() == d.today.Year() {
		return fmt.Sprintf("%d月%d日", t.Month(), t.Day())
	}
	return fmt.Sprintf("%d年%d月%d日", t.Year(), t.Month(), t.Day())
}

// dateLabel is 今天 / 明天 / 后天 / 昨天 / 周三 / 下周一 / 11月20日.
func (d *Demo) dateLabel(off int) string {
	switch off {
	case 0:
		return "今天"
	case 1:
		return "明天"
	case 2:
		return "后天"
	case -1:
		return "昨天"
	}
	nextWeek := 7 - d.weekdayIndex(0)
	switch {
	case off > 0 && off < nextWeek:
		return d.weekday(off)
	case off > 0 && off < nextWeek+7:
		return "下" + d.weekday(off)
	}
	return d.dateTitle(off)
}

// daySectionTitle is 今天, 周一 / 12月9日, 周三.
func (d *Demo) daySectionTitle(off int) string {
	head := d.dateTitle(off)
	switch off {
	case 0:
		head = "今天"
	case 1:
		head = "明天"
	case -1:
		head = "昨天"
	}
	return head + ", " + d.weekday(off)
}

// timeLabel is 上午9:00 / 下午3:30.
func timeLabel(minutes int) string {
	h, m := minutes/60, minutes%60
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	half := "上午"
	if h >= 12 {
		half = "下午"
	}
	return fmt.Sprintf("%s%d:%02d", half, h12, m)
}

// timeRangeLabel is 上午10:00-11:00, or 上午11:00-下午1:00 across noon.
func timeRangeLabel(start, end int) string {
	a, b := timeLabel(start), timeLabel(end%(24*60))
	if (start < 720) == (end%(24*60) < 720) {
		return a + "-" + strings.TrimPrefix(strings.TrimPrefix(b, "上午"), "下午")
	}
	return a + "-" + b
}

// dueLabel is the row's date: the time alone for today's timed tasks, both
// ends of a span.
func (d *Demo) dueLabel(t demoTask) string {
	switch {
	case t.last != t.due:
		return d.dateLabel(t.due) + "-" + d.dateLabel(t.last)
	case t.at >= 0 && t.due == 0 && t.dur > 0:
		return timeRangeLabel(t.at, t.at+t.dur)
	case t.at >= 0 && t.due == 0:
		return timeLabel(t.at)
	}
	return d.dateLabel(t.due)
}

// fullDueLabel is the detail's date: 今天, 下午3:00.
func (d *Demo) fullDueLabel(t demoTask) string {
	label := d.dateLabel(t.due)
	switch {
	case t.last != t.due:
		return label + " - " + d.dateLabel(t.last)
	case t.at >= 0 && t.dur > 0:
		return label + ", " + timeRangeLabel(t.at, t.at+t.dur)
	case t.at >= 0:
		return label + ", " + timeLabel(t.at)
	}
	return label
}
