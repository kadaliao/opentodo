// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/LocalPlan.swift.
//
// 帮我排一下 and 整理过期 as a suggestion card, worked out on the device by
// domain.PlanToday / domain.TidyOverdue (domain/day_plan.go): no model
// decides what moves. Two ways in:
//
//   - the 今日计划 card's buttons: Session.Offer shows the card as a turn of
//     its own, without a request;
//   - asked in words (“帮我排一下今天”): the model calls `plan_day` with
//     `propose`, and the same card comes back from the tool.
//
// Either way the history gets the card in words (short refs and all), so
// what is said next (“照无眠留到明天”) is understood.

package assistant

import (
	"strconv"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// LocalPlanKind is which plan.
type LocalPlanKind string

const (
	// LocalPlanToday is 帮我排一下今天.
	LocalPlanToday LocalPlanKind = "today"
	// LocalPlanOverdue is 整理过期.
	LocalPlanOverdue LocalPlanKind = "overdue"
)

// LocalPlanKindOf returns the kind named raw (Swift's init(rawValue:)).
func LocalPlanKindOf(raw string) (LocalPlanKind, bool) {
	switch k := LocalPlanKind(raw); k {
	case LocalPlanToday, LocalPlanOverdue:
		return k, true
	}
	return "", false
}

// localPlanCard is a plan as the card shows it and as the model is told it.
type localPlanCard struct {
	title  string
	drafts []suggestionDraft
	// summary is the answer under the card: one or two sentences.
	summary string
	// detail is the card in words, for the model.
	detail string
	// label is the step chip.
	label string
}

// localPlan returns kind's plan over e.data (read it fresh first) as of now.
func (e *toolExecutor) localPlan(kind LocalPlanKind) localPlanCard {
	tasksByID := map[string]domain.Task{}
	for _, t := range e.data.Tasks {
		if _, ok := tasksByID[t.ID]; !ok {
			tasksByID[t.ID] = t
		}
	}
	pace := e.usualPace()
	var plan domain.DayPlan
	if kind == LocalPlanToday {
		plan = domain.PlanToday(e.data.Tasks, e.now(), pace, domain.DefaultLaterDays, domain.DefaultStaleDays)
	} else {
		plan = domain.TidyOverdue(e.data.Tasks, e.now(), domain.DefaultSpreadDays, domain.DefaultStaleDays)
	}
	title := func(id string) string {
		if t, ok := tasksByID[id]; ok {
			return t.Title
		}
		return "任务"
	}

	var drafts []suggestionDraft
	var lines []string
	for i, step := range plan.Steps {
		name := title(step.TaskID)
		summary, call := e.draft(step, i)
		reason := e.reason(step, plan, kind)
		drafts = append(drafts, suggestionDraft{summary: "“" + name + "”" + summary, reason: domain.Some(reason), call: call})
		lines = append(lines, "- "+e.refs.Ref(RefTask, step.TaskID)+" "+name+"："+summary+"（"+reason+"）")
	}

	var summary string
	cardTitle := "整理过期"
	done := "整理了过期的任务"
	if kind == LocalPlanToday {
		summary = e.todaySummary(plan)
		cardTitle = "今天的安排"
		done = "排好了今天"
	} else {
		summary = tidySummary(plan)
	}
	detail := "（应用在本机按规则" + done + "，"
	if len(drafts) == 0 {
		detail += "没有要改的。）"
	} else {
		detail += "显示成建议卡片“" + cardTitle + "”，用户勾选采纳后才执行：\n" + strings.Join(lines, "\n") + "\n）"
	}
	if kind == LocalPlanToday && len(plan.Today) > 0 {
		names := make([]string, len(plan.Today))
		for i, id := range plan.Today {
			names[i] = e.refs.Ref(RefTask, id) + " " + title(id)
		}
		detail += "\n采纳后今天的任务：" + strings.Join(names, "、")
	}
	detail += "\n" + summary
	var label string
	if kind == LocalPlanToday {
		label = "计划 · 今天 " + strconv.Itoa(len(plan.Today)) + " 件"
		if len(drafts) == 0 {
			label += "，不用调整"
		} else {
			label += "，" + strconv.Itoa(len(drafts)) + " 条建议"
		}
	} else if len(drafts) == 0 {
		label = "整理 · 没有过期的"
	} else {
		label = "整理 · " + strconv.Itoa(len(drafts)) + " 条建议"
	}
	return localPlanCard{title: cardTitle, drafts: drafts, summary: summary, detail: detail, label: label}
}

// draft returns what the card says a step does (after the title) and the
// write it holds.
func (e *toolExecutor) draft(step domain.PlanStep, i int) (string, LLMToolCall) {
	id := "plan-" + strconv.Itoa(i)
	today := e.today()
	updates := func(u ...domain.JSONPair) LLMToolCall {
		return LLMToolCall{ID: id, Name: string(ToolUpdateTasks),
			Arguments: domain.JSONFields(domain.JSONField("updates", domain.JSONArray(domain.JSONFields(u...)))).Encoded()}
	}
	switch step.Action.Kind {
	case domain.PlanActionToToday:
		u := []domain.JSONPair{domain.JSONField("task", domain.JSONString(step.TaskID)), domain.JSONField("date", domain.JSONString(today.Key()))}
		if step.Action.AllDay {
			u = append(u, domain.JSONField("all_day", domain.JSONBool(true)))
		}
		return "挪到今天", updates(u...)
	case domain.PlanActionMoveTo:
		day := step.Action.Day
		return "挪到" + domain.DateLabel(day, today), updates(domain.JSONField("task", domain.JSONString(step.TaskID)),
			domain.JSONField("date", domain.JSONString(day.Key())))
	case domain.PlanActionClearDate:
		return "去掉日期", updates(domain.JSONField("task", domain.JSONString(step.TaskID)), domain.JSONField("clear_date", domain.JSONBool(true)))
	}
	return "跳过这一次", LLMToolCall{ID: id, Name: string(ToolCompleteTasks), Arguments: domain.JSONFields(
		domain.JSONField("tasks", domain.JSONArray(domain.JSONString(step.TaskID))), domain.JSONField("action", domain.JSONString("skip")),
	).Encoded()}
}

func (e *toolExecutor) reason(step domain.PlanStep, plan domain.DayPlan, kind LocalPlanKind) string {
	why := strings.Join(e.reasons(step.Factors), "、")
	overdue := why
	if d, ok := step.Factors.OverdueDays.Get(); ok {
		overdue = "过期 " + strconv.Itoa(d) + " 天"
	}
	switch step.Action.Kind {
	case domain.PlanActionToToday:
		if kind == LocalPlanToday {
			return why + "，今天还排得下"
		}
		return overdue + "，今天事少"
	case domain.PlanActionMoveTo:
		target := domain.DateLabel(step.Action.Day, e.today())
		if kind == LocalPlanOverdue {
			return overdue + "，" + target + "事少"
		}
		full := "今天已满 " + strconv.Itoa(plan.Capacity) + " 件"
		load := ""
		if n, ok := step.DayLoad.Get(); ok {
			if n == 0 {
				load = "，" + target + "还空着"
			} else {
				load = "，" + target + "只有 " + strconv.Itoa(n) + " 件"
			}
		}
		if step.Factors.OverdueDays.OK {
			return overdue + "，" + full + load
		}
		return full + load
	case domain.PlanActionClearDate:
		return overdue + "，先去掉日期"
	}
	return "重复任务，跳过这次，下次照常"
}

func (e *toolExecutor) todaySummary(plan domain.DayPlan) string {
	n := strconv.Itoa(len(plan.Today))
	var text string
	if len(plan.Steps) == 0 {
		text = "今天 " + n + " 件，不用调整。"
	} else {
		// The pace is on the 今日计划 card already; only say it when it's a
		// guess.
		text = "今天排 " + n + " 件"
		if p := plan.PulledIn(); p > 0 {
			text += "，其中 " + strconv.Itoa(p) + " 件是过期的"
		}
		var rest []string
		if m := plan.MovedLater(); m > 0 {
			rest = append(rest, strconv.Itoa(m)+" 件挪到以后")
		}
		if c := plan.Cleared(); c > 0 {
			rest = append(rest, strconv.Itoa(c)+" 件去掉日期")
		}
		if s := plan.Skipped(); s > 0 {
			rest = append(rest, strconv.Itoa(s)+" 件跳过这次")
		}
		if len(rest) > 0 {
			text += "；" + strings.Join(rest, "，")
		}
		text += "。"
		if !plan.Pace.OK {
			text += "记录太少，先按一天 " + strconv.Itoa(domain.DefaultDayCapacity) + " 件排。"
		}
	}
	if len(plan.Running) > 0 {
		first := plan.Running[0]
		for _, t := range e.data.Tasks {
			if t.ID != first {
				continue
			}
			if due, ok := t.DueDate.Get(); ok {
				end := domain.SpanLastDay(due, t.DueTime, t.Duration)
				text += "“" + t.Title + "”"
				if len(plan.Running) > 1 {
					text += "等 " + strconv.Itoa(len(plan.Running)) + " 件"
				}
				text += "还在进行（到" + domain.DateLabel(end, e.today()) + "），没动。"
			}
			break
		}
	}
	return text
}

func tidySummary(plan domain.DayPlan) string {
	if len(plan.Steps) == 0 {
		return "没有过期的任务。"
	}
	var parts []string
	if moved := plan.PulledIn() + plan.MovedLater(); moved > 0 {
		parts = append(parts, strconv.Itoa(moved)+" 件摊到最近几天")
	}
	if c := plan.Cleared(); c > 0 {
		parts = append(parts, strconv.Itoa(c)+" 件去掉日期")
	}
	if s := plan.Skipped(); s > 0 {
		parts = append(parts, strconv.Itoa(s)+" 件跳过这次")
	}
	return "过期 " + strconv.Itoa(len(plan.Steps)) + " 件：" + strings.Join(parts, "，") + "。"
}

// proposePlan is `plan_day` with `propose`: the card, or nothing to change.
func (e *toolExecutor) proposePlan(kind LocalPlanKind) toolPlan {
	card := e.localPlan(kind)
	if len(card.drafts) == 0 {
		return donePlan(toolOutcome{content: domain.JSONFields(domain.JSONField("no_changes", domain.JSONBool(true)),
			domain.JSONField("summary", domain.JSONString(card.summary))).Encoded(), label: card.label})
	}
	return toolPlan{kind: planSuggest, title: card.title, drafts: card.drafts,
		note: domain.Some("应用已经在本机排好并显示成建议卡片，不要再用 suggest_changes 另排。回答照这段说：" + card.summary)}
}
