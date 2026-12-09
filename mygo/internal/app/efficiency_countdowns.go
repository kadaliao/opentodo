package app

// 倒数日 over the snapshot: the cards, a countdown's page and the editor's
// draft (Countdowns/CountdownsModel.swift, CountdownsRootView,
// CountdownDetailView); every write through EfficiencyRepo. How each
// card counts (天数 / 年月天 / 周天) lasts as long as the window, as Swift's
// EfficiencyModel.countdownFormats.

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

func (e *efficiency) countdownsModel() *ui.CountdownsModel {
	var kinds []ui.Choice
	for _, k := range []domain.CountdownKind{domain.CountdownAnniversary, domain.CountdownDays, domain.CountdownBirthday, domain.CountdownHoliday} {
		kinds = append(kinds, ui.Choice{ID: strconv.Itoa(int(k)), Title: k.Name()})
	}
	return &ui.CountdownsModel{
		Cards:  e.countdownCards,
		Detail: e.countdownDetail,
		Draft:  e.countdownDraft,
		Kinds:  kinds,
		Lunar: func(key string) (string, bool) {
			d, ok := domain.ParseDay(key).Get()
			if !ok {
				return "", false
			}
			l, ok := domain.ToLunar(d).Get()
			if !ok {
				return "", false
			}
			return l.String(), true
		},
		ReminderParts: domain.CountdownReminderParts,
		Reminder:      domain.CountdownReminder,
		Save:          e.saveCountdown,
		SetPinned: func(id string, pinned bool) {
			e.l.write(func(ctx context.Context) error { return e.repo.SetCountdownPinned(ctx, id, pinned) }, nil)
		},
		Delete: e.deleteCountdown,
		SetFormat: func(id, format string) {
			m := maps.Clone(e.formats.Peek())
			m[id] = domain.CountdownFormat(format)
			e.formats.Set(m)
		},
	}
}

// format is how a countdown counts in this window.
func (e *efficiency) format(id string) domain.CountdownFormat {
	if f, ok := e.formats.Get()[id]; ok {
		return f
	}
	return domain.CountdownFormatDays
}

func (e *efficiency) countdownCards() []ui.CountdownCard {
	today := e.today()
	var out []ui.CountdownCard
	for _, c := range domain.SortCountdowns(e.data().Countdowns, today) {
		out = append(out, countdownCard(c, today, e.format(c.ID)))
	}
	return out
}

// countdownCard is what a card says (countdownCardText).
func countdownCard(c domain.Countdown, today domain.Day, format domain.CountdownFormat) ui.CountdownCard {
	card := ui.CountdownCard{ID: c.ID, Title: c.Title, Emoji: c.Emoji.Or(""), Icon: countdownIcon(c.Kind), Color: c.Color.Or(0),
		Pinned: c.PinnedAt.OK, Format: string(format)}
	st, ok := domain.CountdownStatusOn(c, today).Get()
	if !ok {
		card.Runs, card.Date = []ui.TextRun{{Text: "–", Number: true}}, "超出农历范围"
		return card
	}
	text := domain.CountdownTextBetween(today, st.Target, format)
	switch {
	case st.Days == 0:
		card.Runs = []ui.TextRun{{Text: text, Number: true}}
	case st.Past && c.Kind == domain.CountdownAnniversary:
		card.Caption = "已经"
	case st.Past:
		card.Caption = "已过"
	default:
		card.Caption = "还有"
	}
	if st.Days != 0 {
		card.Runs = textRuns(text)
	}
	card.Date = countdownDateText(c, st.Target, today)
	return card
}

// textRuns splits 1年2个月3天 into numbers and units.
func textRuns(s string) []ui.TextRun {
	var out []ui.TextRun
	for _, r := range s {
		digit := r < unicode.MaxASCII && unicode.IsDigit(r)
		if n := len(out); n > 0 && out[n-1].Number == digit {
			out[n-1].Text += string(r)
		} else {
			out = append(out, ui.TextRun{Text: string(r), Number: digit})
		}
	}
	return out
}

// countdownDateText is the day with its weekday, and the lunar date for a
// lunar countdown: 2027年2月6日 周六 · 正月初一.
func countdownDateText(c domain.Countdown, d, today domain.Day) string {
	base := dayText(d, today)
	if !c.Lunar {
		return base
	}
	l, ok := domain.ToLunar(d).Get()
	if !ok {
		return base
	}
	return base + " · " + domain.LunarMonthName(l.Month, l.Leap) + domain.LunarDayName(l.Day)
}

// countdownIcon is a kind's icon on a badge without an emoji
// (countdownSymbol).
func countdownIcon(k domain.CountdownKind) string {
	switch k {
	case domain.CountdownAnniversary:
		return "heart"
	case domain.CountdownBirthday:
		return "cake"
	case domain.CountdownHoliday:
		return "party-popper"
	}
	return "hourglass"
}

// repeatText is 不重复 / 每年 / 农历每月….
func repeatText(c domain.Countdown) string {
	lunar := ""
	if c.Lunar {
		lunar = "农历"
	}
	switch c.Repeats {
	case domain.CountdownRepeatYearly:
		return lunar + "每年"
	case domain.CountdownRepeatMonthly:
		return lunar + "每月"
	}
	return "不重复"
}

// countdownReminderText is 当天 上午9:00 / 提前1天 上午9:00.
func countdownReminderText(offset int) string {
	days, minute := domain.CountdownReminderParts(offset)
	head := "当天 "
	if days != 0 {
		head = "提前" + strconv.Itoa(days) + "天 "
	}
	return head + domain.TimeLabel(minute)
}

func (e *efficiency) countdownDetail(id, format string) *ui.CountdownDetail {
	today := e.today()
	var c domain.Countdown
	found := false
	for _, x := range e.data().Countdowns {
		if x.ID == id {
			c, found = x, true
		}
	}
	if !found {
		return nil
	}
	f := e.format(id)
	if format != "" {
		f = domain.CountdownFormat(format)
	}
	d := &ui.CountdownDetail{Card: countdownCard(c, today, f), Kind: c.Kind.Name()}
	dateLabel := "日期"
	if c.Kind == domain.CountdownAnniversary || c.Kind == domain.CountdownBirthday {
		dateLabel = "起始日"
	}
	d.Rows = []ui.LabelValue{
		{Label: "类型", Value: c.Kind.Name()},
		{Label: dateLabel, Value: countdownDateText(c, c.Date, today)},
		{Label: "重复", Value: repeatText(c)},
	}
	st, ok := domain.CountdownStatusOn(c, today).Get()
	if c.Kind == domain.CountdownBirthday && ok && st.Target != c.Date {
		if age, ok := domain.CountdownAge(c, st.Target).Get(); ok {
			label := "下一个生日"
			if st.Target == today {
				label = "今天"
			}
			d.Rows = append(d.Rows, ui.LabelValue{Label: label, Value: strconv.Itoa(age) + "岁"})
		}
	}
	if c.Kind == domain.CountdownAnniversary && c.Date <= today && c.Repeats != domain.CountdownRepeatNone {
		if next := domain.CountdownOccurrences(c, today.AddDays(1), 1); len(next) > 0 {
			d.Rows = append(d.Rows, ui.LabelValue{Label: "下一个纪念日",
				Value: dayText(next[0], today) + "，还有" + strconv.Itoa(today.DaysTo(next[0])) + "天"})
		}
	}
	show := "否"
	if c.ShowInToday {
		show = "是"
	}
	d.Rows = append(d.Rows, ui.LabelValue{Label: "显示在“今天”", Value: show})
	if c.Repeats != domain.CountdownRepeatNone {
		for _, day := range domain.CountdownOccurrences(c, today, 4) {
			v := strconv.Itoa(today.DaysTo(day)) + "天后"
			if day == today {
				v = "今天"
			}
			d.Upcoming = append(d.Upcoming, ui.LabelValue{Label: countdownDateText(c, day, today), Value: v})
		}
	}
	rs := slices.Clone(c.Reminders)
	slices.Sort(rs)
	slices.Reverse(rs)
	for _, r := range rs {
		d.Reminders = append(d.Reminders, countdownReminderText(r))
	}
	return d
}

var repeatIDs = map[domain.CountdownRepeat]string{domain.CountdownRepeatNone: "none", domain.CountdownRepeatYearly: "yearly",
	domain.CountdownRepeatMonthly: "monthly"}

// countdownDraft is the editor's fields: the countdown's, or a new one's of
// kind (CountdownDraft's defaults).
func (e *efficiency) countdownDraft(id, kind string) ui.CountdownDraft {
	for _, c := range e.l.effData.Peek().Countdowns {
		if c.ID == id {
			return ui.CountdownDraft{Kind: strconv.Itoa(int(c.Kind)), Title: c.Title, Emoji: c.Emoji.Or(""), Color: c.Color.Or(0),
				Date: c.Date.Key(), Lunar: c.Lunar, Repeats: repeatIDs[c.Repeats], ShowInToday: c.ShowInToday, Pinned: c.PinnedAt.OK,
				Reminders: slices.Clone(c.Reminders)}
		}
	}
	n, _ := strconv.Atoi(kind)
	k := domain.CountdownKindOf(n)
	d := ui.CountdownDraft{Kind: strconv.Itoa(int(k)), Color: ui.EfficiencyColors[0], Date: e.l.today().Key(), Repeats: "yearly",
		ShowInToday: true, Reminders: []int{domain.CountdownReminder(1, 9*60)}}
	if k == domain.CountdownDays {
		d.Repeats, d.Reminders = "none", []int{domain.CountdownReminder(0, 9*60)}
	}
	return d
}

// saveCountdown saves the editor's draft (CountdownDraft.countdown): a new
// countdown for id "".
func (e *efficiency) saveCountdown(id string, d ui.CountdownDraft) {
	title := strings.TrimSpace(d.Title)
	date, ok := domain.ParseDay(d.Date).Get()
	if title == "" || !ok || (d.Lunar && !domain.ToLunar(date).OK) {
		return
	}
	n, _ := strconv.Atoi(d.Kind)
	kind := domain.CountdownKindOf(n)
	repeats := domain.CountdownRepeatNone
	for r, s := range repeatIDs {
		if s == d.Repeats {
			repeats = r
		}
	}
	emoji := domain.None[string]()
	if d.Emoji != "" {
		emoji = domain.Some(d.Emoji)
	}
	color := domain.None[int64]()
	if d.Color != 0 {
		color = domain.Some(d.Color)
	}
	reminders := slices.Clone(d.Reminders)
	slices.Sort(reminders)
	reminders = slices.Compact(reminders)
	pinned := d.Pinned
	e.l.write(func(ctx context.Context) error {
		if id == "" {
			var err error
			id, err = e.repo.AddCountdown(ctx, data.AddCountdownArgs{Title: title, Kind: kind, Date: date, Lunar: d.Lunar,
				Repeats: repeats, Emoji: emoji, Color: color, ShowInToday: d.ShowInToday, Reminders: reminders})
			if err != nil || !pinned {
				return err
			}
			return e.repo.SetCountdownPinned(ctx, id, true)
		}
		now := e.nowMs()
		return e.repo.UpdateCountdown(ctx, id, func(c *domain.Countdown) {
			c.Kind, c.Title, c.Date, c.Lunar, c.Repeats = kind, title, date, d.Lunar, repeats
			c.Emoji, c.Color, c.ShowInToday, c.Reminders = emoji, color, d.ShowInToday, reminders
			if pinned != c.PinnedAt.OK {
				c.PinnedAt = domain.None[int64]()
				if pinned {
					c.PinnedAt = domain.Some(now)
				}
			}
		})
	}, nil)
}

// deleteCountdown deletes a countdown; the note's 撤销 brings it back.
func (e *efficiency) deleteCountdown(id string) {
	title := ""
	for _, c := range e.l.effData.Peek().Countdowns {
		if c.ID == id {
			title = c.Title
		}
	}
	e.l.write(func(ctx context.Context) error { return e.repo.DeleteCountdown(ctx, id) }, func() {
		e.l.notice("已删除“"+title+"”", func() {
			e.l.write(func(ctx context.Context) error {
				return e.repo.UpdateCountdown(ctx, id, func(c *domain.Countdown) { c.DeletedAt = domain.None[int64]() })
			}, nil)
		})
	})
}
