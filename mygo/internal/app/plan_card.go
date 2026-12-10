package app

// 今日计划 (TodayPlanCard.swift): the card on top of 今天, there each day
// until closed (×: it stays away the rest of that day). It shows what's
// known here — 今天 6 件 · 过期 3 件 · 你平时一天完成 4–6 件 — and its
// buttons: 帮我排一下 and, with 3 or more overdue, N 个过期 · 整理, which are
// worked out on the device by fixed rules (assistant.LocalPlan through
// Session.Offer: no model, no network, no sign-in) and open the
// assistant's panel on a suggestion card to take whole or in part. Never
// while the assistant is off, nor while 设置 → AI 助手 → 今日计划卡片 is.
//
// One difference from Swift: there, without the means to ask the model
// (signed out, no service of one's own), the buttons give way to 登录后可以
// 让 AI 帮你排. The plan needs no model, so here they stay; only what is said
// to the assistant afterwards needs one (its card then says how to get it).

import (
	"strconv"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// planTidyFrom: overdue tasks from this many up get their own 整理 button.
const planTidyFrom = 3

// planSummary are the numbers the card shows (TodayPlanSummary).
type planSummary struct {
	today, overdue int
	// pace is 4–6 件, "" without enough days to tell.
	pace string
}

func planSummaryOf(tasks []domain.Task, now domain.LocalDateTime, a *assistantState) planSummary {
	var s planSummary
	for _, c := range domain.PlanCandidates(tasks, now, domain.DefaultPlanWeights()) {
		days, overdue := c.Factors.OverdueDays.Get()
		if c.Factors.DueToday || overdue && days == 0 {
			s.today++
		}
		if overdue && days > 0 {
			s.overdue++
		}
	}
	if p, ok := domain.UsualPaceFor(tasks, now.Day(), a.l.loc, 4, 3).Get(); ok {
		s.pace = p.Label()
	}
	return s
}

// line is 今天 6 件 · 过期 3 件 · 你平时一天完成 4–6 件.
func (s planSummary) line() string {
	parts := []string{"今天还没有任务"}
	if s.today > 0 {
		parts[0] = "今天 " + strconv.Itoa(s.today) + " 件"
	}
	if s.overdue > 0 {
		parts = append(parts, "过期 "+strconv.Itoa(s.overdue)+" 件")
	}
	if s.pace != "" {
		parts = append(parts, "你平时一天完成 "+s.pace)
	}
	return strings.Join(parts, " · ")
}

// The words the panel shows for the two buttons (PlanRequests).
const planShown = "帮我排一下今天"

func planTidyShown(overdue int) string {
	return "整理 " + strconv.Itoa(overdue) + " 个过期的任务"
}

// planCard is the card for 今天, nil when it doesn't show. Read in the
// page's memo.
func (a *assistantState) planCard(v domain.ViewRef) *ui.Plan {
	if v != domain.SmartView(domain.SmartKindToday) || !a.config.Get().Enabled || !a.l.st.app.Get().PlanCard {
		return nil
	}
	today := a.l.now.Get().Day()
	if d, ok := a.closedDay.Get().Get(); ok && d == today {
		return nil
	}
	if !a.l.loaded.Get() {
		return nil
	}
	s := planSummaryOf(a.l.snap.Get().Tasks, a.l.now.Get(), a)
	p := &ui.Plan{Summary: s.line(), Arrange: "帮我排一下", Busy: a.running.Get()}
	// No request can go anywhere: the card says so in place of its
	// buttons (canAsk; a scripted model, a test's, always can).
	if a.make == nil && !a.canAsk() {
		p.SignIn = "登录后可以让 AI 帮你排"
	}
	if s.overdue >= planTidyFrom {
		p.Overdue = strconv.Itoa(s.overdue) + " 个过期 · 整理"
	}
	return p
}

// runPlan is a button of the card.
func (a *assistantState) runPlan(kind string) {
	switch kind {
	case string(assistant.LocalPlanOverdue):
		s := planSummaryOf(a.l.snap.Peek().Tasks, a.l.now.Peek(), a)
		a.plan(assistant.LocalPlanOverdue, planTidyShown(s.overdue))
	default:
		a.plan(assistant.LocalPlanToday, planShown)
	}
}

// closePlan is the card's ×: away for the rest of today.
func (a *assistantState) closePlan() {
	today := a.l.today()
	a.closedDay.Set(domain.Some(today))
	a.l.st.change(func(s *data.LocalSettings) { s.ClosePlanCard(today) })
}
