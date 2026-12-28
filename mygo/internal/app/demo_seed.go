package app

// The Swift version's demo (Model/DemoData.swift and
// Efficiency/EfficiencyDebug.swift's EfficiencyDemo), written through the
// repositories into whatever database is open: the debug launch's
// `-OTSeed demo` (debug_launch.go in main, built with the otdebug tag), so
// that the two apps can be shot side by side on the same records. Ids are
// the Swift ones: lists work, life, shopping, reading, fitness; tasks
// report, standup, slides …; habits h-water …; countdowns c-mom ….
//
// Keep it the same as the Swift files: the screenshots compare them.

import (
	"context"
	"fmt"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// SeedDemo writes the demo into repo's database unless it has tasks
// already, dated around now (its day is today), and turns every module on,
// as `-OTSeed demo` does in the Swift app.
func SeedDemo(ctx context.Context, repo *data.TaskRepo, settings *data.LocalSettings, now time.Time) error {
	loc := repo.Location()
	td, err := repo.DB().ReadTaskData(ctx)
	if err != nil {
		return err
	}
	if len(td.Tasks) == 0 {
		if err := seedDemoTasks(ctx, repo, now.In(loc)); err != nil {
			return err
		}
	}
	if settings != nil {
		for _, m := range domain.AllFeatureModules() {
			settings.SetModule(m, true)
		}
	}
	eff, err := repo.DB().ReadEfficiencyData(ctx)
	if err != nil {
		return err
	}
	if len(eff.Habits) > 0 {
		return nil
	}
	return seedDemoEfficiency(ctx, repo.EfficiencyRepo(), domain.DayIn(now, loc), now, loc)
}

type demoTask struct {
	id, title, list, section string
	due                      *int
	at                       *[2]int
	duration                 *int
	priority                 domain.Priority
	tags                     []string
	notes                    string
	reminders                []int
	rule                     string
	pinned                   bool
	doneHoursAgo             *int
	trashed                  bool
	checklist                []demoItem
}

type demoItem struct {
	title string
	done  bool
}

func ip(v int) *int { return &v }

func seedDemoTasks(ctx context.Context, repo *data.TaskRepo, now time.Time) error {
	loc := repo.Location()
	today := domain.DayIn(now, loc)
	nowMs := now.UnixMilli()
	const hour = int64(3_600_000)
	weekday := func(d domain.Day) string { return []string{"MO", "TU", "WE", "TH", "FR", "SA", "SU"}[d.Weekday()-1] }
	at := func(h, m int) *[2]int { return &[2]int{h, m} }
	high, medium, low := domain.PriorityHigh, domain.PriorityMedium, domain.PriorityLow
	tasks := []demoTask{
		// 收集箱
		{id: "call", title: "给物业打电话问停车位的事"},
		{id: "idea", title: "把读书笔记整理成一篇文章", tags: []string{"想法"}},
		{id: "trip", title: "订春节回家的高铁票", priority: high, tags: []string{"出行"}, notes: "开售日是出发前 15 天，提前设好闹钟。"},
		// 工作
		{id: "report", title: "写第四季度工作总结", list: "work", section: "work-doing", due: ip(0), at: at(15, 0),
			priority: high, tags: []string{"工作"}, notes: "重点写两个上线的项目和明年的计划，周五前发给主管。",
			reminders: []int{-30},
			checklist: []demoItem{{"列出今年上线的项目", true}, {"收集各项目的数据", true}, {"写问题和教训", false},
				{"写明年的计划", false}, {"请同事看一遍", false}}},
		{id: "standup", title: "部门周会", list: "work", section: "work-doing", due: ip(0), at: at(10, 0), duration: ip(60),
			priority: medium, reminders: []int{-5}, rule: "FREQ=WEEKLY;BYDAY=" + weekday(today)},
		{id: "review", title: "评审设计稿的第二版", list: "work", section: "work-doing", due: ip(-2), priority: high, tags: []string{"工作"}},
		{id: "invoice", title: "报销十一月的差旅费", list: "work", section: "work-doing", due: ip(-1), at: at(18, 0),
			priority: medium, tags: []string{"财务"}, reminders: []int{0}},
		{id: "slides", title: "做季度汇报的幻灯片", list: "work", section: "work-doing", due: ip(1), at: at(14, 0),
			priority: medium, tags: []string{"工作"}, pinned: true, checklist: []demoItem{{"确定大纲", false}, {"做图表", false}}},
		{id: "launch", title: "官网改版上线", list: "work", section: "work-doing", due: ip(-2), duration: ip(5 * domain.MinutesPerDay),
			priority: medium, tags: []string{"工作"}},
		{id: "okr", title: "起草明年的 OKR", list: "work", section: "work-later", due: ip(3), priority: low},
		{id: "review-prep", title: "准备年终述职", list: "work", section: "work-later", due: ip(2), duration: ip(4 * domain.MinutesPerDay), priority: medium},
		{id: "onboarding", title: "给新同事准备入职资料", list: "work", section: "work-later"},
		{id: "email", title: "回复客户关于报价的邮件", list: "work", section: "work-doing", due: ip(0), priority: medium, doneHoursAgo: ip(2)},
		// 生活
		{id: "plants", title: "给阳台的花浇水", list: "life", due: ip(0), rule: "FREQ=DAILY;INTERVAL=3"},
		{id: "dentist", title: "看牙医（洗牙）", list: "life", due: ip(2), at: at(9, 30), priority: medium, reminders: []int{-60}},
		{id: "rent", title: "交房租", list: "life", due: ip(5), priority: high, tags: []string{"财务"}, reminders: []int{540},
			rule: fmt.Sprintf("FREQ=MONTHLY;BYMONTHDAY=%d", today.AddDays(5).Day())},
		{id: "dinner", title: "周末陪爸妈吃饭", list: "life", due: ip(4), at: at(18, 30), tags: []string{"家"}},
		{id: "parcel", title: "取快递", list: "life", due: ip(-1), doneHoursAgo: ip(20)},
		{id: "checkup", title: "体检", list: "life", due: ip(-4), at: at(8, 30), duration: ip(120), doneHoursAgo: ip(4 * 24)},
		{id: "friends", title: "和老同学吃晚饭", list: "life", due: ip(-1), at: at(19, 0), duration: ip(120), doneHoursAgo: ip(14)},
		{id: "haircut", title: "理发", list: "life", due: ip(3), at: at(11, 0), duration: ip(45)},
		// 购物
		{id: "milk", title: "超市：牛奶、鸡蛋、面包", list: "shopping", due: ip(0), at: at(19, 0),
			checklist: []demoItem{{"牛奶", true}, {"鸡蛋", false}, {"全麦面包", false}}},
		{id: "battery", title: "买 5 号电池", list: "shopping"},
		{id: "gift", title: "给小侄子挑生日礼物", list: "shopping", due: ip(6), priority: low, tags: []string{"家"}},
		// 读书
		{id: "book", title: "读完《置身事内》第二部分", list: "reading", due: ip(6), priority: low, tags: []string{"读书"}},
		{id: "notes", title: "整理上个月的读书摘录", list: "reading", doneHoursAgo: ip(30)},
		{id: "club", title: "读书会：聊《置身事内》", list: "reading", due: ip(-3), at: at(20, 0), duration: ip(90),
			tags: []string{"读书"}, doneHoursAgo: ip(2*24 + 12)},
		// 健身
		{id: "run", title: "晨跑 5 公里", list: "fitness", due: ip(0), at: at(7, 0), rule: "FREQ=DAILY", doneHoursAgo: ip(3)},
		{id: "gym", title: "健身房：练腿", list: "fitness", due: ip(1), at: at(19, 30), duration: ip(90),
			rule: "FREQ=WEEKLY;BYDAY=" + weekday(today.AddDays(1))},
		{id: "swim", title: "游泳 1 公里", list: "fitness", due: ip(-2), at: at(7, 30), duration: ip(60), doneHoursAgo: ip(2 * 24)},
		{id: "yoga", title: "瑜伽课", list: "fitness", due: ip(2), at: at(19, 0), duration: ip(60)},
		// 垃圾桶
		{id: "old", title: "预约汽车保养", list: "life", trashed: true},
	}
	lists := []struct {
		id, name, emoji string
		color           int64
	}{
		{"work", "工作", "💼", 0}, {"life", "生活", "🏠", 0}, {"shopping", "购物", "🛒", 0},
		{"reading", "读书", "📚", 0}, {"fitness", "健身", "sf:figure.run", 0xFFFF9500},
	}
	for _, l := range lists {
		color := domain.None[int64]()
		if l.color != 0 {
			color = domain.Some(l.color)
		}
		if _, err := repo.AddList(ctx, l.name, domain.Some(l.emoji), color, domain.Some(l.id)); err != nil {
			return err
		}
	}
	for _, sct := range [][3]string{{"work-doing", "work", "进行中"}, {"work-later", "work", "待安排"}} {
		if _, err := repo.AddSection(ctx, sct[1], sct[2], domain.Some(sct[0])); err != nil {
			return err
		}
	}
	for i, t := range tasks {
		a := data.AddTaskArgs{ID: domain.Some(t.id), Title: t.title, ListID: t.list, Tags: t.tags, Priority: t.priority}
		if t.section != "" {
			a.SectionID = domain.Some(t.section)
		}
		if t.due != nil {
			a.DueDate = domain.Some(today.AddDays(*t.due))
			a.Reminders = t.reminders
			if t.rule != "" {
				a.RepeatRule = domain.Some(t.rule)
			}
		}
		if t.at != nil {
			a.DueTime = domain.Some(t.at[0]*60 + t.at[1])
		}
		if t.duration != nil {
			a.Duration = domain.NormalizeDuration(a.DueTime, domain.Some(*t.duration))
		}
		if _, err := repo.AddTask(ctx, a); err != nil {
			return err
		}
		if t.notes != "" {
			if err := repo.SetContent(ctx, t.id, t.notes); err != nil {
				return err
			}
		}
		for _, item := range t.checklist {
			id, err := repo.AddChecklistItem(ctx, t.id, item.title)
			if err != nil {
				return err
			}
			if item.done {
				if err := repo.UpdateChecklistItem(ctx, id, data.ChecklistItemPatch{Done: domain.Some(true)}); err != nil {
					return err
				}
			}
		}
		if t.pinned {
			if err := repo.SetPinned(ctx, t.id, true); err != nil {
				return err
			}
		}
		if t.trashed {
			if err := repo.TrashTask(ctx, t.id); err != nil {
				return err
			}
		}
		order := float64(i+1) * 1024
		err := repo.UpdateTask(ctx, t.id, func(x *domain.Task) {
			x.SortOrder = order
			x.CreatedAt = nowMs - 7*24*hour
			if t.doneHoursAgo != nil {
				x.Status = domain.TaskStatusDone
				x.CompletedAt = domain.Some(nowMs - int64(*t.doneHoursAgo)*hour)
			}
		})
		if err != nil {
			return err
		}
	}
	_, err := repo.AddFilter(ctx, "本周的重要工作",
		`{"match":"all","conditions":[{"field":"date","values":["thisWeek"]},{"field":"priority","values":["high"]},{"field":"list","values":["work"]}]}`,
		domain.Some("important-week"))
	return err
}

func seedDemoEfficiency(ctx context.Context, repo *data.EfficiencyRepo, t domain.Day, now time.Time, loc *time.Location) error {
	nowMs := now.UnixMilli()
	habit := func(id, name, emoji string, color int64, start int, section domain.HabitSection, order float64, edit func(h *domain.Habit)) domain.Habit {
		h := domain.NewHabit(id)
		h.Name, h.Emoji, h.Color = name, domain.Some(emoji), domain.Some(color)
		h.StartDate, h.Section, h.SortOrder = t.AddDays(-start), section, order
		if edit != nil {
			edit(&h)
		}
		return h
	}
	habits := []domain.Habit{
		habit("h-wake", "早起", "☀️", 0xFFFF9500, 70, domain.HabitMorning, 1, nil),
		habit("h-meditate", "冥想十分钟", "🧘", 0xFF5856D6, 40, domain.HabitMorning, 2, func(h *domain.Habit) { h.Reminders = []int{7*60 + 30} }),
		habit("h-water", "喝水", "💧", 0xFF32ADE6, 90, domain.HabitAnytime, 3, func(h *domain.Habit) {
			h.GoalKind, h.Goal, h.Step, h.Unit = domain.HabitGoalCount, 8, 1, "杯"
			h.Reminders = []int{10 * 60, 15 * 60}
		}),
		habit("h-run", "跑步", "🏃", 0xFF34C759, 120, domain.HabitAfternoon, 4, func(h *domain.Habit) { h.Frequency = domain.HabitTimes(3) }),
		habit("h-read", "读书半小时", "📖", 0xFFA2845E, 50, domain.HabitEvening, 5, func(h *domain.Habit) { h.Frequency = domain.HabitWeekdays(1, 2, 3, 4, 5) }),
		habit("h-words", "背单词", "✍️", 0xFFFF2D55, 200, domain.HabitEvening, 6, func(h *domain.Habit) { h.ArchivedAt = domain.Some(nowMs) }),
	}
	var cs []domain.HabitCheckin
	add := func(id string, d domain.Day, value float64, st domain.CheckinStatus) {
		for i := range cs {
			if cs[i].HabitID == id && cs[i].Day == d {
				cs = append(cs[:i], cs[i+1:]...)
				break
			}
		}
		c := domain.NewHabitCheckin(id, d)
		c.Value, c.Status = value, st
		cs = append(cs, c)
	}
	done := domain.CheckinDone
	for k := 1; k <= 130; k++ {
		d := t.AddDays(-k)
		n := d.JulianDay()
		if k <= 70 && n%9 != 0 {
			add("h-wake", d, 1, done)
		}
		if k <= 40 && (k < 12 || n%4 != 0) {
			add("h-meditate", d, 1, done)
		}
		if k <= 90 {
			cups := float64(5 + n%5)
			st := domain.CheckinPartial
			if cups >= 8 {
				st = done
			}
			add("h-water", d, cups, st)
		}
		if wd := d.Weekday(); k <= 120 && (wd == 1 || wd == 3 || wd == 6) {
			add("h-run", d, 1, done)
		}
		if k <= 50 && d.Weekday() <= 5 && n%6 != 0 {
			add("h-read", d, 1, done)
		}
		if k == 9 {
			add("h-read", d, 0, domain.CheckinAbandoned)
		}
	}
	add("h-meditate", t, 1, done)
	add("h-water", t, 5, domain.CheckinPartial)

	// Focus sessions over the last ten weeks.
	ms := func(d domain.Day, minute int) int64 { return d.AtMinute(minute).Time(loc).Unix() * 1000 }
	taskIDs := []string{"report", "slides", "okr", "review", "", "standup"}
	var sessions []domain.FocusSession
	for k := 0; k <= 75; k++ {
		d := t.AddDays(-k)
		n := d.JulianDay()
		count := 1 + n%4
		if k == 0 {
			count = 3
		} else if n%7 == 0 {
			count = 0
		}
		for i := 0; i < count; i++ {
			starts := []int{9 * 60, 10*60 + 30, 14 * 60, 16*60 + 15}
			if k == 0 {
				starts = []int{8*60 + 40, 10*60 + 5, 14*60 + 30}
			}
			stopwatch := (n+i)%5 == 0
			minutes := 25
			kind := domain.FocusPomodoro
			if stopwatch {
				minutes = 35 + (n%4)*10
				kind = domain.FocusStopwatch
			}
			st := ms(d, starts[i])
			fs := domain.NewFocusSession(st)
			fs.EndedAt, fs.Duration, fs.Kind = st+int64(minutes)*60_000, minutes*60, kind
			fs.Completed = !(k > 0 && (n+i)%11 == 0)
			if id := taskIDs[(n+i)%len(taskIDs)]; id != "" {
				fs.TaskID = domain.Some(id)
			}
			sessions = append(sessions, fs)
		}
	}

	r := []int{domain.CountdownReminder(1, 9*60)}
	countdown := func(id, title string, kind domain.CountdownKind, date domain.Day, rep domain.CountdownRepeat, emoji string, color int64, edit func(c *domain.Countdown)) domain.Countdown {
		c := domain.NewCountdown(id)
		c.Title, c.Kind, c.Date, c.Repeats, c.Emoji, c.Color = title, kind, date, rep, domain.Some(emoji), domain.Some(color)
		if edit != nil {
			edit(&c)
		}
		return c
	}
	countdowns := []domain.Countdown{
		countdown("c-together", "在一起", domain.CountdownAnniversary, t.AddDays(-1000), domain.CountdownRepeatYearly, "❤️", 0xFFFF2D55,
			func(c *domain.Countdown) { c.PinnedAt = domain.Some(nowMs) }),
		countdown("c-spring", "春节", domain.CountdownHoliday, domain.NewDay(2026, 2, 17), domain.CountdownRepeatYearly, "🧧", 0xFFFF3B30,
			func(c *domain.Countdown) { c.Lunar, c.ShowInToday, c.Reminders = true, true, r }),
		countdown("c-mom", "妈妈的生日", domain.CountdownBirthday, domain.NewDay(1968, 9, 26), domain.CountdownRepeatYearly, "🎂", 0xFFFF9500,
			func(c *domain.Countdown) {
				c.Lunar, c.ShowInToday = true, true
				c.Reminders = append(append([]int{}, r...), domain.CountdownReminder(0, 8*60))
			}),
		countdown("c-exam", "考试", domain.CountdownDays, t.AddDays(25), domain.CountdownRepeatNone, "📚", 0xFF5856D6,
			func(c *domain.Countdown) { c.Reminders = r }),
		countdown("c-pay", "发工资", domain.CountdownDays, domain.NewDay(2026, 1, 15), domain.CountdownRepeatMonthly, "💰", 0xFF34C759, nil),
		countdown("c-kid", "小宇的生日", domain.CountdownBirthday, domain.NewDay(2019, t.Month(), t.Day()), domain.CountdownRepeatYearly, "🎈", 0xFF32ADE6,
			func(c *domain.Countdown) { c.ShowInToday = true }),
		countdown("c-trip", "去冰岛", domain.CountdownDays, t.AddDays(-12), domain.CountdownRepeatNone, "✈️", 0xFF007AFF, nil),
	}
	for i := range countdowns {
		countdowns[i].SortOrder = float64(i + 1)
	}
	return repo.InsertAll(ctx, habits, cs, sessions, countdowns)
}

// seedDemoHistory is DemoData.seedHistory (Review/ReviewDebug.swift): five
// weeks of finished tasks (a few a day, at varied hours, some late), two
// long overdue and one a month and more in 收集箱, and a few work logs, for
// 回顾's screenshots. Once.
func seedDemoHistory(ctx context.Context, repo *data.TaskRepo, now time.Time) error {
	if got, err := repo.GetTask(ctx, "hist-0"); err != nil || got.OK {
		return err
	}
	loc := repo.Location()
	today := domain.DayIn(now, loc)
	ms := func(t domain.LocalDateTime) int64 { return t.Time(loc).UnixMilli() }
	titles := [][2]string{
		{"回复供应商的报价", "work"}, {"整理周会纪要", "work"}, {"更新项目排期", "work"}, {"改需求文档", "work"},
		{"面试一位前端候选人", "work"}, {"核对发票", "work"}, {"买菜", "life"}, {"交水电费", "life"},
		{"洗车", "life"}, {"给妈妈打电话", "life"}, {"跑步 5 公里", "fitness"}, {"拉伸 20 分钟", "fitness"},
		{"读两章书", "reading"}, {"买猫粮", "shopping"}, {"退掉不合适的鞋", "shopping"},
		{"买洗衣液", "shopping"}, {"买抽纸", "shopping"}, {"买水果", "shopping"}, {"买酸奶", "shopping"},
		{"买苹果和香蕉", "shopping"}, {"买洗发水", "shopping"}, {"买一箱牛奶", "shopping"},
	}
	hours := []int{9, 10, 11, 14, 15, 16, 17, 20, 21, 10, 15, 16}
	n := 0
	for back := 1; back <= 35; back++ {
		day := today.AddDays(-back)
		count := (back*7 + 3) % 5
		if day.Weekday() < 6 {
			count += 2
		}
		for i := range count {
			t := titles[(back*3+i)%len(titles)]
			id := fmt.Sprintf("hist-%d", n)
			n++
			// Some were due a day before they got done.
			due := domain.None[domain.Day]()
			if i%3 == 0 {
				due = domain.Some(day)
				if n%4 == 0 {
					due = domain.Some(day.AddDays(-1))
				}
			}
			if _, err := repo.AddTask(ctx, data.AddTaskArgs{ID: domain.Some(id), Title: t[0], ListID: t[1], DueDate: due}); err != nil {
				return err
			}
			err := repo.UpdateTask(ctx, id, func(task *domain.Task) {
				task.CreatedAt = ms(day.AddDays(-(i % 4)).AtMinute(9 * 60))
				task.Status = domain.TaskStatusDone
				task.CompletedAt = domain.Some(ms(day.AtMinute(hours[(back+i*5)%len(hours)]*60 + (i*13)%60)))
			})
			if err != nil {
				return err
			}
		}
	}
	for _, a := range []data.AddTaskArgs{
		{ID: domain.Some("hist-closet"), Title: "整理家里的旧衣服", ListID: "life", DueDate: domain.Some(today.AddDays(-12))},
		{ID: domain.Some("hist-tax"), Title: "申报个税专项扣除", ListID: "work", DueDate: domain.Some(today.AddDays(-9))},
		{ID: domain.Some("hist-passport"), Title: "预约换护照"},
	} {
		if _, err := repo.AddTask(ctx, a); err != nil {
			return err
		}
	}
	err := repo.UpdateTask(ctx, "hist-passport", func(task *domain.Task) { task.CreatedAt = ms(today.AddDays(-41).AtMinute(600)) })
	if err != nil {
		return err
	}
	for i, l := range []struct {
		back          int
		content, task string
	}{
		{0, "和设计对了两处改动，明天出新稿", ""},
		{0, "数据部分写完，还差结论", "report"},
		{1, "搭好大纲，找齐三个月的数据", "report"},
		{2, "排查线上登录偶发超时：\n连接池太小，已调大，观察两天", ""},
		{6, "和各组收了一轮素材", "report"},
	} {
		a := data.AddWorkLogArgs{ID: domain.Some(fmt.Sprintf("hist-log-%d", i+1)), Day: today.AddDays(-l.back), Content: l.content}
		if l.task != "" {
			a.TaskID = domain.Some(l.task)
		}
		if _, err := repo.AddWorkLog(ctx, a); err != nil {
			return err
		}
	}
	return nil
}
