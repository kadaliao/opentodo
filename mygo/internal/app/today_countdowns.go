package app

// 今天's row of countdowns (TodayCountdownsRow, todayCountdownCaption in
// EfficiencyScreen.swift): those marked 显示在“今天” whose day is today,
// while 倒数日 is on.

import (
	"strconv"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// todayCountdowns is the row for v: nothing but on 今天.
func (e *efficiency) todayCountdowns(v domain.ViewRef) []ui.Countdown {
	if e == nil || v != domain.SmartView(domain.SmartKindToday) || !e.on(domain.FeatureModuleCountdowns) {
		return nil
	}
	today := e.today()
	var out []ui.Countdown
	for _, c := range domain.TodayCountdowns(e.data().Countdowns, today) {
		out = append(out, ui.Countdown{ID: c.ID, Emoji: c.Emoji.Or(""), Icon: countdownIcon(c.Kind), Title: c.Title,
			Caption: todayCountdownCaption(c, today), Tint: ui.EffColor(c.Color.Or(0))})
	}
	return out
}

// todayCountdownCaption is 26岁生日 / 3周年 / 今天.
func todayCountdownCaption(c domain.Countdown, today domain.Day) string {
	switch c.Kind {
	case domain.CountdownBirthday:
		if age, ok := domain.CountdownAge(c, today).Get(); ok && age > 0 {
			return strconv.Itoa(age) + "岁生日"
		}
		return "生日"
	case domain.CountdownAnniversary:
		if years, _, _ := domain.CalendarSpan(c.Date, today); years > 0 && c.Date < today {
			return strconv.Itoa(years) + "周年"
		}
	}
	return "今天"
}
