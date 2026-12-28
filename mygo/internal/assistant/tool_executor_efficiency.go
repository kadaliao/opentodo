// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/ToolExecutor+Efficiency.swift.
//
// The assistant's tools for the efficiency module and settings:
// `list_habits_countdowns`, `habit_checkin`, `manage_habits_countdowns`
// (writes that go on the card and undo, through data.EfficiencyRepo's
// recorded writes), `focus` (through UIBridge: the timer lives in the UI;
// not undoable, the turn's focusStarted lets the card offer 停止) and
// `change_settings` (through UIBridge: modules and task defaults only;
// always confirmed, not undoable).
//
// A tool for a module that's off answers “这个模块没开，问用户要不要打开”;
// the model asks, and turns it on with `change_settings` (confirmed). A
// module turned on or off here counts at once (moduleOverrides), before the
// next context says so.

package assistant

import (
	"slices"
	"strconv"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: Modules

// isModuleOn reports whether module is on: as changed this conversation,
// else as the context says, else as stored.
func (e *toolExecutor) isModuleOn(module domain.FeatureModule) bool {
	if v, ok := e.moduleOverrides[module]; ok {
		return v
	}
	if e.context != nil {
		return slices.Contains(e.context.Modules, module)
	}
	return e.appSettings().IsOn(module)
}

// appSettings returns the stored settings; the standard ones when they
// can't be read.
func (e *toolExecutor) appSettings() data.AppSettings {
	s, err := data.LoadAppSettings(e.ctx, e.repo.DB())
	if err != nil {
		return data.NewAppSettings()
	}
	return s
}

func (e *toolExecutor) requireModule(module domain.FeatureModule) error {
	if !e.isModuleOn(module) {
		return e.moduleOff(ModuleName(module), module == domain.FeatureModuleHabits)
	}
	return nil
}

func (e *toolExecutor) moduleOff(name string, habits bool) toolError {
	if e.external {
		return newToolError("这个模块没开（" + name + "），要用的话请用户在 OpenTodo 的设置里打开")
	}
	text := "这个模块没开，问用户要不要打开（" + name + "；用户同意后用 change_settings 打开，会先让用户确认）。" +
		"如果用户说的其实是任务（“吃药打卡”而有“吃药”这个任务），就是完成任务，用 complete_tasks，不用问"
	if habits {
		text += "；“每天早上8点提醒我喝水”这种带时间、要提醒的事是重复任务，用 create_tasks 建，也不用问"
	}
	return newToolError(text)
}

// MARK: Finding habits and countdowns

// habit returns a habit by ref (h1), id or name; archived ones too.
func (e *toolExecutor) habit(s string) (domain.Habit, error) {
	text := domain.FoundationTrimmed(s)
	if text == "" {
		return domain.Habit{}, newToolError("缺少习惯（短号或名字）")
	}
	pool := e.efficiencyData.Habits
	id := e.refs.ID(text, RefHabit).Or(text)
	for _, h := range pool {
		if h.ID == id {
			e.refs.Ref(RefHabit, h.ID)
			return h, nil
		}
	}
	found := match(text, pool, func(h domain.Habit) string { return h.Name })
	var live []domain.Habit
	for _, h := range found {
		if !h.ArchivedAt.OK {
			live = append(live, h)
		}
	}
	if len(found) == 1 || len(live) == 1 {
		h := found[0]
		if len(found) != 1 {
			h = live[0]
		}
		e.refs.Ref(RefHabit, h.ID)
		return h, nil
	}
	shown := found
	message := "习惯“" + text + "”有歧义，请问用户是哪一个"
	if len(found) == 0 {
		shown, message = pool, "没有叫“"+text+"”的习惯"
	}
	var candidates []domain.JSONValue
	for _, h := range shown[:min(len(shown), 10)] {
		candidates = append(candidates, domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefHabit, h.ID))),
			domain.JSONField("name", domain.JSONString(h.Name))))
	}
	return domain.Habit{}, newToolError(message, candidates...)
}

func (e *toolExecutor) countdown(s string) (domain.Countdown, error) {
	text := domain.FoundationTrimmed(s)
	if text == "" {
		return domain.Countdown{}, newToolError("缺少倒数日（短号或标题）")
	}
	pool := e.efficiencyData.Countdowns
	id := e.refs.ID(text, RefCountdown).Or(text)
	for _, c := range pool {
		if c.ID == id {
			e.refs.Ref(RefCountdown, c.ID)
			return c, nil
		}
	}
	found := match(text, pool, func(c domain.Countdown) string { return c.Title })
	if len(found) == 1 {
		e.refs.Ref(RefCountdown, found[0].ID)
		return found[0], nil
	}
	shown := found
	message := "倒数日“" + text + "”有歧义，请问用户是哪一个"
	if len(found) == 0 {
		shown, message = pool, "没有叫“"+text+"”的倒数日"
	}
	var candidates []domain.JSONValue
	for _, c := range shown[:min(len(shown), 10)] {
		candidates = append(candidates, domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefCountdown, c.ID))),
			domain.JSONField("title", domain.JSONString(c.Title))))
	}
	return domain.Countdown{}, newToolError(message, candidates...)
}

func (e *toolExecutor) readEfficiencyData() error {
	d, err := e.repo.DB().ReadEfficiencyData(e.ctx)
	if err != nil {
		return err
	}
	e.efficiencyData = d
	return nil
}

// MARK: list_habits_countdowns

func (e *toolExecutor) listHabitsCountdowns(a domain.JSONValue) (toolOutcome, error) {
	kind := a.Get("kind").V.StringValue().Or("all")
	if kind != "habits" && kind != "countdowns" && kind != "all" {
		return toolOutcome{}, newToolError("kind 要是 habits、countdowns 或 all")
	}
	wantHabits, wantCountdowns := kind != "countdowns", kind != "habits"
	habitsOn, countdownsOn := e.isModuleOn(domain.FeatureModuleHabits), e.isModuleOn(domain.FeatureModuleCountdowns)
	if kind == "habits" {
		if err := e.requireModule(domain.FeatureModuleHabits); err != nil {
			return toolOutcome{}, err
		}
	}
	if kind == "countdowns" {
		if err := e.requireModule(domain.FeatureModuleCountdowns); err != nil {
			return toolOutcome{}, err
		}
	}
	if kind == "all" && !habitsOn && !countdownsOn {
		return toolOutcome{}, e.moduleOff("习惯和倒数日都没开", true)
	}
	if err := e.readEfficiencyData(); err != nil {
		return toolOutcome{}, err
	}
	today := e.today()
	f := []domain.JSONPair{domain.JSONField("today", domain.JSONString(dayText(today)))}
	var counts []string
	if wantHabits && habitsOn {
		archived := a.Get("include_archived").V.BoolValue().Or(false)
		var habits []domain.Habit
		for _, h := range e.efficiencyData.Habits {
			if archived || !h.ArchivedAt.OK {
				habits = append(habits, h)
			}
		}
		byKey := map[string]domain.HabitCheckin{}
		for _, c := range e.efficiencyData.Checkins {
			if _, ok := byKey[c.ID]; !ok {
				byKey[c.ID] = c
			}
		}
		rows := make([]domain.JSONValue, len(habits))
		for i, h := range habits {
			c, hasCheckin := byKey[domain.HabitCheckinID(h.ID, today)]
			checkin := domain.None[domain.HabitCheckin]()
			if hasCheckin {
				checkin = domain.Some(c)
			}
			st := domain.Streak(h, e.efficiencyData.Checkins, today)
			r := []domain.JSONPair{
				domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefHabit, h.ID))), domain.JSONField("name", domain.JSONString(h.Name)),
				domain.JSONField("frequency", domain.JSONString(domain.DescribeHabitFrequency(h.Frequency))),
			}
			if h.GoalKind == domain.HabitGoalCount {
				r = append(r, domain.JSONField("goal", domain.JSONString("每天 "+number(h.Goal)+" "+h.Unit)))
			}
			var state string
			switch domain.DayState(h, today, checkin, today).Kind {
			case domain.HabitDayBeforeStart:
				state = "还没开始"
			case domain.HabitDayNotDue:
				state = "今天不用打"
			case domain.HabitDayDone:
				state = "已打卡"
			case domain.HabitDayPartial:
				state = "进行中 " + number(checkin.V.Value) + "/" + number(h.Goal) + " " + h.Unit
			case domain.HabitDayAbandoned:
				state = "今天放弃了"
			default:
				state = "未打卡"
			}
			r = append(r, domain.JSONField("today", domain.JSONString(state)))
			r = append(r, domain.JSONField("streak", domain.JSONString(streakText(st))))
			if h.ArchivedAt.OK {
				r = append(r, domain.JSONField("archived", domain.JSONBool(true)))
			}
			rows[i] = domain.JSONFields(r...)
		}
		f = append(f, domain.JSONField("habits", domain.JSONArray(rows...)))
		counts = append(counts, "习惯 "+strconv.Itoa(len(habits)))
	} else if wantHabits {
		f = append(f, domain.JSONField("habits", domain.JSONString("习惯模块没开")))
	}
	if wantCountdowns && countdownsOn {
		rows := make([]domain.JSONValue, len(e.efficiencyData.Countdowns))
		for i, c := range e.efficiencyData.Countdowns {
			date := c.Date.Key()
			if c.Lunar {
				date += "（按农历）"
			}
			r := []domain.JSONPair{
				domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefCountdown, c.ID))), domain.JSONField("title", domain.JSONString(c.Title)),
				domain.JSONField("type", domain.JSONString(c.Kind.Name())), domain.JSONField("date", domain.JSONString(date)),
			}
			if s, ok := domain.CountdownStatusOn(c, today).Get(); ok {
				status := "还有 " + strconv.Itoa(s.Days) + " 天（" + s.Target.Key() + "）"
				if s.Days == 0 {
					status = "就是今天"
				} else if s.Past {
					status = "已经 " + strconv.Itoa(s.Days) + " 天"
				}
				r = append(r, domain.JSONField("status", domain.JSONString(status)))
			}
			rows[i] = domain.JSONFields(r...)
		}
		f = append(f, domain.JSONField("countdowns", domain.JSONArray(rows...)))
		counts = append(counts, "倒数日 "+strconv.Itoa(len(e.efficiencyData.Countdowns)))
	} else if wantCountdowns {
		f = append(f, domain.JSONField("countdowns", domain.JSONString("倒数日模块没开")))
	}
	return toolOutcome{content: domain.JSONFields(f...).Encoded(), label: "习惯和倒数日 · " + strings.Join(counts, "，")}, nil
}

// streakText writes 3 天 or 2 周.
func streakText(st domain.HabitStreak) string {
	unit := "天"
	if st.Unit == domain.StreakWeeks {
		unit = "周"
	}
	return strconv.Itoa(st.Current) + " " + unit
}

// MARK: habit_checkin

func (e *toolExecutor) habitCheckin(a domain.JSONValue) (toolPlan, error) {
	names := jsonStrings(a.Get("habits"))
	if len(names) == 0 {
		return toolPlan{}, newToolError("habits 是空的")
	}
	if err := e.readEfficiencyData(); err != nil {
		return toolPlan{}, err
	}
	// “吃药打卡” with a task 吃药 and no such habit: finishing the task.
	var tasks []domain.Task
	for _, n := range names {
		if _, err := e.habit(n); err == nil && e.isModuleOn(domain.FeatureModuleHabits) {
			continue
		}
		var open []domain.Task
		for _, t := range e.data.Tasks {
			if domain.IsOpen(t) && !t.DeletedAt.OK {
				open = append(open, t)
			}
		}
		if found := match(domain.FoundationTrimmed(n), open, func(t domain.Task) string { return t.Title }); len(found) > 0 {
			tasks = append(tasks, found[0])
		}
	}
	if len(tasks) == len(names) {
		candidates := make([]domain.JSONValue, len(tasks))
		for i, t := range tasks {
			candidates[i] = domain.JSONFields(domain.JSONField("ref", domain.JSONString(e.refs.Ref(RefTask, t.ID))),
				domain.JSONField("title", domain.JSONString(t.Title)))
		}
		return toolPlan{}, newToolError("没有这个习惯，但有同名的任务：用户说的“打卡”是完成任务，用 complete_tasks", candidates...)
	}
	if err := e.requireModule(domain.FeatureModuleHabits); err != nil {
		return toolPlan{}, err
	}
	action := a.Get("action").V.StringValue().Or("done")
	if action != "done" && action != "undo" {
		return toolPlan{}, newToolError("action 要是 done 或 undo")
	}
	today := e.today()
	day, err := e.dayArgument(a.Get("date"), today)
	if err != nil {
		return toolPlan{}, err
	}
	if day > today {
		return toolPlan{}, newToolError("不能给以后的日子打卡")
	}
	amount, value := a.Get("amount").V.DoubleValue(), a.Get("value").V.DoubleValue()
	if v, ok := value.Get(); ok && v < 0 {
		return toolPlan{}, newToolError("value 不能小于 0")
	}
	var out []writeItem
	var errs []domain.JSONValue
	for i, name := range names {
		item, err := e.checkinItem(i, name, action, day, amount, value)
		if err != nil {
			errs = append(errs, itemError(i, asToolError(err), domain.Some(name)))
			continue
		}
		out = append(out, item)
	}
	label := "打卡"
	if action == "undo" {
		label = "取消打卡"
	}
	if len(out) == 1 {
		label += " · " + out[0].title
	} else {
		label += " · " + strconv.Itoa(len(out)) + " 个习惯"
	}
	return writePlan(writeBatch{tool: ToolHabitCheckin, label: label, items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(ToolHabitCheckin, 0, false)}), nil
}

func (e *toolExecutor) checkinItem(i int, name, action string, day domain.Day, amount, value domain.Opt[float64]) (writeItem, error) {
	h, err := e.habit(name)
	if err != nil {
		return writeItem{}, err
	}
	if h.ArchivedAt.OK {
		return writeItem{}, newToolError("“" + h.Name + "”已经归档，要先取消归档")
	}
	when := domain.DateLabel(day, e.today())
	var existing domain.Opt[domain.HabitCheckin]
	for _, c := range e.efficiencyData.Checkins {
		if c.HabitID == h.ID && c.Day == day {
			existing = domain.Some(c)
			break
		}
	}
	if action == "undo" {
		if !existing.OK {
			return writeItem{}, newToolError("“" + h.Name + "”" + when + "没有打卡，不用取消")
		}
		return writeItem{index: i, title: h.Name, summary: "取消" + when + "的打卡", targetID: domain.Some(h.ID),
			op: opUndoCheckin{habit: h.ID, day: day}}, nil
	}
	if v, ok := value.Get(); ok && h.GoalKind == domain.HabitGoalCount {
		return writeItem{index: i, title: h.Name, summary: when + "记为 " + number(v) + " " + h.Unit, targetID: domain.Some(h.ID),
			op: opSetCheckin{habit: h.ID, day: day, value: v}}, nil
	}
	if h.GoalKind == domain.HabitGoalOnce && existing.OK && existing.V.Status == domain.CheckinDone {
		return writeItem{}, newToolError("“" + h.Name + "”" + when + "已经打过卡了")
	}
	step := domain.None[float64]()
	summary := when + "打卡"
	if h.GoalKind == domain.HabitGoalCount {
		step = domain.Some(amount.Or(h.Step))
		summary = when + "加 " + number(step.V) + " " + h.Unit
	}
	return writeItem{index: i, title: h.Name, summary: summary, targetID: domain.Some(h.ID),
		op: opCheckIn{habit: h.ID, day: day, amount: step}}, nil
}

// MARK: manage_habits_countdowns

func (e *toolExecutor) manageHabitsCountdowns(a domain.JSONValue) (toolPlan, error) {
	ops := a.Get("ops").V.ArrayValue().V
	if len(ops) == 0 {
		return toolPlan{}, newToolError("ops 是空的")
	}
	if err := e.readEfficiencyData(); err != nil {
		return toolPlan{}, err
	}
	var out []writeItem
	var errs []domain.JSONValue
	deletes := false
	for i, op := range ops {
		item, deleting, err := e.efficiencyOp(i, op)
		if err != nil {
			title := op.Get("target").V.StringValue()
			if !title.OK {
				title = op.Get("name").V.StringValue()
			}
			errs = append(errs, itemError(i, asToolError(err), title))
			continue
		}
		deletes = deletes || deleting
		out = append(out, item)
	}
	label := "习惯和倒数日 · " + strconv.Itoa(len(out)) + " 项"
	if len(out) == 1 {
		label = out[0].summary + " · " + out[0].title
	}
	return writePlan(writeBatch{tool: ToolManageHabitsCountdowns, label: label, items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(ToolManageHabitsCountdowns, 0, deletes)}), nil
}

// efficiencyOp reads one op of manage_habits_countdowns; deletes: it
// deletes something.
func (e *toolExecutor) efficiencyOp(i int, op domain.JSONValue) (writeItem, bool, error) {
	action := op.Get("action").V.StringValue().Or("")
	kind := op.Get("kind").V.StringValue().Or("")
	if kind != "habit" && kind != "countdown" {
		return writeItem{}, false, newToolError("kind 要是 habit 或 countdown")
	}
	if action == "create" && kind == "habit" && !e.isModuleOn(domain.FeatureModuleHabits) {
		return writeItem{}, false, newToolError("习惯模块没开。用户没明确说要建“习惯”的话（“每天早上8点提醒我喝水”），这是一个重复任务：用 create_tasks 建（when + repeat），不用问；" +
			"用户明确要习惯时，再用 ask_user 问要不要打开习惯模块")
	}
	module := domain.FeatureModuleCountdowns
	if kind == "habit" {
		module = domain.FeatureModuleHabits
	}
	if err := e.requireModule(module); err != nil {
		return writeItem{}, false, err
	}
	target := op.Get("target").V.StringValue().Or("")
	newName := func() (string, error) {
		n := domain.FoundationTrimmed(op.Get("name").V.StringValue().Or(""))
		if n == "" {
			return "", newToolError("新建要有 name")
		}
		return n, nil
	}
	switch action + "/" + kind {
	case "create/habit":
		name, err := newName()
		if err != nil {
			return writeItem{}, false, err
		}
		d := habitDraft{name: name, goalKind: domain.HabitGoalOnce, goal: 1, step: 1, frequency: domain.HabitDaily(),
			section: domain.HabitAnytime}
		for _, same := range e.efficiencyData.Habits {
			if same.Name == d.name {
				archived := ""
				if same.ArchivedAt.OK {
					archived = "，归档了"
				}
				return writeItem{}, false, newToolError("已经有叫“" + d.name + "”的习惯（" + e.refs.Ref(RefHabit, same.ID) + archived +
					"），不要重复建；要打卡用 habit_checkin")
			}
		}
		edit, err := habitEditOf(op)
		if err != nil {
			return writeItem{}, false, err
		}
		if emoji, ok := edit.Emoji.Get(); ok {
			d.emoji = emoji
		}
		d.goalKind = edit.GoalKind.Or(domain.HabitGoalOnce)
		d.goal = edit.Goal.Or(1)
		d.step = edit.Step.Or(1)
		d.unit = edit.Unit.Or("")
		d.frequency = edit.Frequency.Or(domain.HabitDaily())
		d.section = edit.Section.Or(domain.HabitAnytime)
		d.reminders = edit.Reminders.Or([]int{})
		return writeItem{index: i, title: d.name, summary: "新建习惯（" + domain.DescribeHabitFrequency(d.frequency) + "）",
			op: opAddHabit{d}}, false, nil
	case "update/habit", "archive/habit", "unarchive/habit":
		h, err := e.habit(target)
		if err != nil {
			return writeItem{}, false, err
		}
		edit, err := habitEditOf(op)
		if err != nil {
			return writeItem{}, false, err
		}
		if n := domain.FoundationTrimmed(op.Get("name").V.StringValue().Or("")); n != "" {
			edit.Name = domain.Some(n)
		}
		if action != "update" {
			edit.Archived = domain.Some(action == "archive")
		}
		if edit.IsEmpty() {
			return writeItem{}, false, newToolError("没有要改的")
		}
		summary := "修改习惯"
		switch action {
		case "archive":
			summary = "归档"
		case "unarchive":
			summary = "取消归档"
		}
		return writeItem{index: i, title: h.Name, summary: summary, targetID: domain.Some(h.ID), op: opEditHabit{h.ID, edit}}, false, nil
	case "delete/habit":
		h, err := e.habit(target)
		if err != nil {
			return writeItem{}, false, err
		}
		n := 0
		for _, c := range e.efficiencyData.Checkins {
			if c.HabitID == h.ID {
				n++
			}
		}
		summary := "删除习惯"
		if n > 0 {
			summary += "（连同 " + strconv.Itoa(n) + " 次打卡记录）"
		}
		return writeItem{index: i, title: h.Name, summary: summary, targetID: domain.Some(h.ID), op: opDeleteHabit{h.ID}}, true, nil
	case "create/countdown":
		title, err := newName()
		if err != nil {
			return writeItem{}, false, err
		}
		edit, err := e.countdownEditOf(op)
		if err != nil {
			return writeItem{}, false, err
		}
		date, ok := edit.Date.Get()
		if !ok {
			return writeItem{}, false, newToolError("倒数日要有日期：给 date（YYYY-MM-DD）或 when")
		}
		kind := edit.Kind.Or(domain.CountdownDays)
		d := countdownDraft{title: title, kind: kind, date: date}
		d.lunar = edit.Lunar.Or(false)
		repeats := domain.CountdownRepeatYearly
		if kind == domain.CountdownDays {
			repeats = domain.CountdownRepeatNone
		}
		d.repeats = edit.Repeats.Or(repeats)
		if emoji, ok := edit.Emoji.Get(); ok {
			d.emoji = emoji
		}
		d.showInToday = edit.ShowInToday.Or(false)
		d.pinned = edit.Pinned.Or(false)
		return writeItem{index: i, title: title, summary: "新建" + kind.Name() + " " + date.Key(), op: opAddCountdown{d}}, false, nil
	case "update/countdown":
		c, err := e.countdown(target)
		if err != nil {
			return writeItem{}, false, err
		}
		edit, err := e.countdownEditOf(op)
		if err != nil {
			return writeItem{}, false, err
		}
		if n := domain.FoundationTrimmed(op.Get("name").V.StringValue().Or("")); n != "" {
			edit.Title = domain.Some(n)
		}
		if edit.IsEmpty() {
			return writeItem{}, false, newToolError("没有要改的")
		}
		return writeItem{index: i, title: c.Title, summary: "修改倒数日", targetID: domain.Some(c.ID), op: opEditCountdown{c.ID, edit}}, false, nil
	case "delete/countdown":
		c, err := e.countdown(target)
		if err != nil {
			return writeItem{}, false, err
		}
		return writeItem{index: i, title: c.Title, summary: "删除倒数日", targetID: domain.Some(c.ID), op: opDeleteCountdown{c.ID}}, true, nil
	}
	if action == "archive" || action == "unarchive" {
		return writeItem{}, false, newToolError("倒数日没有归档，要删除就用 delete")
	}
	return writeItem{}, false, newToolError("action 要是 create、update、archive、unarchive、delete")
}

// habitEditOf returns the habit fields an op gives (the name aside).
func habitEditOf(op domain.JSONValue) (data.HabitEdit, error) {
	var ed data.HabitEdit
	if v, ok := op.Get("emoji").V.StringValue().Get(); ok {
		if t := domain.FoundationTrimmed(v); t == "" {
			ed.Emoji = domain.Some(domain.None[string]())
		} else {
			ed.Emoji = domain.Some(domain.Some(t))
		}
	}
	if v, ok := op.Get("frequency").V.StringValue().Get(); ok {
		f, ok := domain.ParseHabitPhrase(v).Get()
		if !ok {
			return ed, newToolError("frequency 看不懂：“" + v + "”。可以用：每天、每周一三五、工作日、周末、每周3次")
		}
		ed.Frequency = domain.Some(f)
	}
	if g, ok := op.Get("goal").V.DoubleValue().Get(); ok {
		if g <= 0 {
			return ed, newToolError("goal 要大于 0")
		}
		if g == 1 && !op.Get("unit").OK {
			ed.GoalKind = domain.Some(domain.HabitGoalOnce)
		} else {
			ed.GoalKind = domain.Some(domain.HabitGoalCount)
		}
		ed.Goal = domain.Some(g)
	}
	if s, ok := op.Get("step").V.DoubleValue().Get(); ok {
		if s <= 0 {
			return ed, newToolError("step 要大于 0")
		}
		ed.Step = domain.Some(s)
	}
	if u, ok := op.Get("unit").V.StringValue().Get(); ok {
		ed.Unit = domain.Some(domain.FoundationTrimmed(u))
		if !ed.GoalKind.OK && domain.FoundationTrimmed(u) != "" {
			ed.GoalKind = domain.Some(domain.HabitGoalCount)
		}
	}
	if s, ok := op.Get("section").V.StringValue().Get(); ok {
		sections := map[string]domain.HabitSection{"morning": domain.HabitMorning, "afternoon": domain.HabitAfternoon,
			"evening": domain.HabitEvening, "anytime": domain.HabitAnytime}
		v, ok := sections[s]
		if !ok {
			return ed, newToolError("section 要是 morning、afternoon、evening、anytime")
		}
		ed.Section = domain.Some(v)
	}
	if op.Get("reminder_times").OK {
		var times []int
		for _, s := range jsonStrings(op.Get("reminder_times")) {
			m, ok := domain.ParseClock(s).Get()
			if !ok {
				return ed, newToolError("提醒时间“" + s + "”要写成 HH:mm")
			}
			times = append(times, m)
		}
		if times == nil {
			times = []int{}
		}
		ed.Reminders = domain.Some(times)
	}
	return ed, nil
}

// countdownEditOf returns the countdown fields an op gives (the title
// aside).
func (e *toolExecutor) countdownEditOf(op domain.JSONValue) (data.CountdownEdit, error) {
	var ed data.CountdownEdit
	if v, ok := op.Get("emoji").V.StringValue().Get(); ok {
		if t := domain.FoundationTrimmed(v); t == "" {
			ed.Emoji = domain.Some(domain.None[string]())
		} else {
			ed.Emoji = domain.Some(domain.Some(t))
		}
	}
	if t, ok := op.Get("type").V.StringValue().Get(); ok {
		kinds := map[string]domain.CountdownKind{"countdown": domain.CountdownDays, "anniversary": domain.CountdownAnniversary,
			"birthday": domain.CountdownBirthday, "holiday": domain.CountdownHoliday}
		k, ok := kinds[t]
		if !ok {
			return ed, newToolError("type 要是 countdown、anniversary、birthday、holiday")
		}
		ed.Kind = domain.Some(k)
	}
	if s, ok := op.Get("date").V.StringValue().Get(); ok {
		d, ok := domain.ParseDay(domain.FoundationTrimmed(s)).Get()
		if !ok {
			return ed, newToolError("date 要写成 YYYY-MM-DD")
		}
		ed.Date = domain.Some(d)
	} else if w, ok := op.Get("when").V.StringValue().Get(); ok && domain.FoundationTrimmed(w) != "" {
		r, err := e.when(domain.JSONFields(domain.JSONField("when", domain.JSONString(w))))
		if err != nil {
			return ed, err
		}
		d, ok := domain.FlatMapOpt(r, func(r domain.ResolvedWhen) domain.Opt[domain.Day] { return r.Date }).Get()
		if !ok {
			return ed, newToolError("when 看不懂：“" + w + "”，请给 date（YYYY-MM-DD）")
		}
		ed.Date = domain.Some(d)
		if strings.Contains(w, "农历") || strings.Contains(w, "阴历") {
			ed.Lunar = domain.Some(true)
		}
	}
	if r, ok := op.Get("repeat").V.StringValue().Get(); ok {
		repeats := map[string]domain.CountdownRepeat{"none": domain.CountdownRepeatNone, "yearly": domain.CountdownRepeatYearly,
			"monthly": domain.CountdownRepeatMonthly}
		v, ok := repeats[r]
		if !ok {
			return ed, newToolError("repeat 要是 none、yearly、monthly")
		}
		ed.Repeats = domain.Some(v)
	}
	if v, ok := op.Get("lunar").V.BoolValue().Get(); ok {
		ed.Lunar = domain.Some(v)
	}
	if v, ok := op.Get("show_in_today").V.BoolValue().Get(); ok {
		ed.ShowInToday = domain.Some(v)
	}
	if v, ok := op.Get("pinned").V.BoolValue().Get(); ok {
		ed.Pinned = domain.Some(v)
	}
	return ed, nil
}

// MARK: focus

func (e *toolExecutor) focus(a domain.JSONValue) (toolOutcome, error) {
	if err := e.requireModule(domain.FeatureModuleFocus); err != nil {
		return toolOutcome{}, err
	}
	action := a.Get("action").V.StringValue().Or("")
	if action != "start" && action != "stop" {
		return toolOutcome{}, newToolError("action 要是 start 或 stop")
	}
	bridge := e.bridge()
	if bridge == nil {
		return toolOutcome{}, newToolError("这里做不了：没有打开的应用界面（比如在 Siri 里），专注要在应用里开始")
	}
	if action == "stop" {
		if problem, ok := bridge.StopFocus().Get(); ok {
			return toolOutcome{}, newToolError(problem)
		}
		e.focusStarted = domain.None[FocusRequest]()
		return toolOutcome{content: domain.JSONFields(domain.JSONField("stopped", domain.JSONBool(true))).Encoded(), label: "专注 · 停止"}, nil
	}
	var request FocusRequest
	if a.Get("task").OK {
		t, err := e.task(a.Get("task"))
		if err != nil {
			return toolOutcome{}, err
		}
		if t.TrashedAt.OK {
			return toolOutcome{}, newToolError("“" + t.Title + "”在垃圾桶里")
		}
		request.TaskID = domain.Some(t.ID)
		request.TaskTitle = domain.Some(t.Title)
	}
	if m, ok := a.Get("minutes").V.IntValue().Get(); ok {
		if m < 1 || m > 240 {
			return toolOutcome{}, newToolError("minutes 要在 1 到 240 之间")
		}
		request.Minutes = domain.Some(m)
	}
	request.Stopwatch = a.Get("mode").V.StringValue().Or("") == "stopwatch"
	if problem, ok := bridge.StartFocus(request).Get(); ok {
		return toolOutcome{}, newToolError(problem)
	}
	e.focusStarted = domain.Some(request)
	started := "番茄钟"
	if request.Stopwatch {
		started = "正计时"
	}
	f := []domain.JSONPair{domain.JSONField("started", domain.JSONString(started))}
	if m, ok := request.Minutes.Get(); ok {
		f = append(f, domain.JSONField("minutes", domain.JSONInt(m)))
	}
	if title, ok := request.TaskTitle.Get(); ok {
		f = append(f, domain.JSONField("task", domain.JSONString(title)))
	}
	f = append(f, domain.JSONField("note", domain.JSONString("专注不能撤销；用户要停就再调 focus stop")))
	label := "专注 · 开始"
	if request.Stopwatch {
		label += "正计时"
	} else if m, ok := request.Minutes.Get(); ok {
		label += " " + strconv.Itoa(m) + " 分钟"
	}
	if title, ok := request.TaskTitle.Get(); ok {
		label += " · " + title
	}
	return toolOutcome{content: domain.JSONFields(f...).Encoded(), label: label}, nil
}

// MARK: change_settings

func (e *toolExecutor) changeSettings(a domain.JSONValue) (toolPlan, error) {
	var out []writeItem
	var errs []domain.JSONValue
	i := 0
	for _, m := range a.Get("modules").V.ArrayValue().V {
		raw := m.Get("module").V.StringValue()
		module := domain.FeatureModule(raw.V)
		if !raw.OK || !slices.Contains(domain.AllFeatureModules(), module) {
			errs = append(errs, itemError(i, newToolError("module 要是 matrix、focus、habits、countdowns"), raw))
			i++
			continue
		}
		on, ok := m.Get("on").V.BoolValue().Get()
		if !ok {
			errs = append(errs, itemError(i, newToolError("缺少 on（true 打开，false 关闭）"), domain.Some(string(module))))
			i++
			continue
		}
		name := ModuleName(module)
		if e.isModuleOn(module) == on {
			state := "关闭"
			if on {
				state = "打开"
			}
			errs = append(errs, itemError(i, newToolError(name+"已经是"+state+"的"), domain.Some(name)))
			i++
			continue
		}
		summary := "关闭" + name + "（数据保留，只是不显示）"
		if on {
			summary = "打开" + name
		}
		out = append(out, writeItem{index: i, title: name, summary: summary, op: opSetModule{module, on}})
		i++
	}
	if a.Get("timed_reminders").OK || a.Get("all_day_reminders").OK || a.Get("span_minutes").OK {
		item, err := e.defaultsItem(a, i)
		if err != nil {
			errs = append(errs, itemError(i, asToolError(err), domain.Some("新任务的默认设置")))
		} else {
			out = append(out, item)
		}
	}
	if len(out) == 0 && len(errs) == 0 {
		return toolPlan{}, newToolError("没有要改的。只能改：modules（打开或关闭四象限、专注、习惯、倒数日），timed_reminders、all_day_reminders、span_minutes")
	}
	label := "设置 · " + strconv.Itoa(len(out)) + " 项"
	if len(out) == 1 {
		label = "设置 · " + out[0].summary
	}
	// Always confirmed (Policy), even when the batch is only errors.
	return writePlan(writeBatch{tool: ToolChangeSettings, label: label, items: out, errors: errs,
		needsConfirmation: e.policy().NeedsConfirmation(ToolChangeSettings, 0, false)}), nil
}

func (e *toolExecutor) defaultsItem(a domain.JSONValue, i int) (writeItem, error) {
	old := e.appSettings().Defaults
	next := domain.TaskDefaults{TimedReminders: slices.Clone(old.TimedReminders), AllDayReminders: slices.Clone(old.AllDayReminders),
		SpanMinutes: old.SpanMinutes}
	var parts []string
	if a.Get("timed_reminders").OK {
		r, err := e.reminders(a.Get("timed_reminders"), true, domain.Some(9*60))
		if err != nil {
			return writeItem{}, err
		}
		slices.Sort(r)
		next.TimedReminders = r
		parts = append(parts, "有时间的任务提醒："+domain.RemindersSummary(r, false))
	}
	if a.Get("all_day_reminders").OK {
		r, err := e.reminders(a.Get("all_day_reminders"), true, domain.None[int]())
		if err != nil {
			return writeItem{}, err
		}
		slices.Sort(r)
		next.AllDayReminders = r
		parts = append(parts, "全天任务提醒："+domain.RemindersSummary(r, true))
	}
	if m, ok := a.Get("span_minutes").V.IntValue().Get(); ok {
		if m < 5 || m > 24*60 {
			return writeItem{}, newToolError("span_minutes 要在 5 到 1440 之间")
		}
		next.SpanMinutes = m
		parts = append(parts, "时间段默认 "+strconv.Itoa(m)+" 分钟")
	}
	if next.Equal(old) {
		return writeItem{}, newToolError("新任务的默认设置已经是这样了")
	}
	return writeItem{index: i, title: "新任务的默认设置", summary: strings.Join(parts, "；"), op: opSetDefaults{next}}, nil
}

// MARK: Running

func (e *toolExecutor) executeEfficiency(op writeOp) (executed, error) {
	ctx, eff := e.ctx, e.efficiency
	switch op := op.(type) {
	case opCheckIn:
		c, diff, err := eff.CheckInRecorded(ctx, op.habit, op.day, op.amount)
		if err == nil && !c.OK {
			err = newToolError("这个习惯已经不在了")
		}
		return did(ChangeHabit, op.habit, diff, err)
	case opSetCheckin:
		c, diff, err := eff.SetCheckinValueRecorded(ctx, op.habit, op.day, op.value)
		if err == nil && !c.OK {
			err = newToolError("这个习惯已经不在了")
		}
		return did(ChangeHabit, op.habit, diff, err)
	case opUndoCheckin:
		diff, err := eff.UndoCheckinRecorded(ctx, op.habit, op.day)
		return did(ChangeHabit, op.habit, diff, err)
	case opAddHabit:
		d := op.draft
		id, diff, err := eff.AddHabitRecorded(ctx, data.AddHabitArgs{
			Name: d.name, Emoji: d.emoji, GoalKind: d.goalKind, Goal: domain.Some(d.goal), Step: domain.Some(d.step), Unit: d.unit,
			Frequency: d.frequency, Reminders: d.reminders, StartDate: domain.Some(e.today()), Section: d.section,
		})
		return did(ChangeHabit, id, diff, err)
	case opEditHabit:
		diff, err := eff.UpdateHabitRecorded(ctx, op.id, op.edit)
		return did(ChangeHabit, op.id, diff, err)
	case opDeleteHabit:
		diff, err := eff.DeleteHabitRecorded(ctx, op.id)
		return did(ChangeHabit, op.id, diff, err)
	case opAddCountdown:
		d := op.draft
		id, diff, err := eff.AddCountdownRecorded(ctx, data.AddCountdownArgs{
			Title: d.title, Kind: d.kind, Date: d.date, Lunar: d.lunar, Repeats: d.repeats, Emoji: d.emoji, ShowInToday: d.showInToday,
		}, d.pinned)
		return did(ChangeCountdown, id, diff, err)
	case opEditCountdown:
		diff, err := eff.UpdateCountdownRecorded(ctx, op.id, op.edit)
		return did(ChangeCountdown, op.id, diff, err)
	case opDeleteCountdown:
		diff, err := eff.DeleteCountdownRecorded(ctx, op.id)
		return did(ChangeCountdown, op.id, diff, err)
	case opSetModule:
		bridge := e.bridge()
		if bridge == nil {
			return executed{}, newToolError("这里做不了：没有打开的应用界面，要在应用的设置里改")
		}
		if problem, ok := bridge.SetModule(op.module, op.on).Get(); ok {
			return executed{}, newToolError(problem)
		}
		if e.moduleOverrides == nil {
			e.moduleOverrides = map[domain.FeatureModule]bool{}
		}
		e.moduleOverrides[op.module] = op.on
		return executed{targetID: string(op.module)}, nil
	case opSetDefaults:
		bridge := e.bridge()
		if bridge == nil {
			return executed{}, newToolError("这里做不了：没有打开的应用界面，要在应用的设置里改")
		}
		if problem, ok := bridge.SetTaskDefaults(op.defaults).Get(); ok {
			return executed{}, newToolError(problem)
		}
		return executed{targetID: "defaults"}, nil
	}
	return executed{}, newToolError("内部错误：不是效率模块的写入")
}
