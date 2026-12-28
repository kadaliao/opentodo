// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/WorkLogs.swift.
//
// Work logs (工作记录) by day, and as text. A WorkLog says what was done on
// a day: progress on a task that isn't finished, or a line of its own. 回顾
// lists them with the tasks finished that day, and copies the lot as
// Markdown for a weekly or monthly report, written by hand or by an agent.
// Pure, like the rest of the domain.
//
//	days := WorkDays(logs, tasks, rng, loc)
//	WorkDaysText(days, "本周", rng, byID, lists)

package domain

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// WorkDay is a day with something to show: what was written down and what
// was finished.
type WorkDay struct {
	Day Day
	// Logs are in the order written.
	Logs []WorkLog
	// Finished are the tasks finished that day (as TaskStatsFor counts
	// them), in that order.
	Finished []Task
}

// WorkDays are the days of rng with a work log or a finished task, oldest
// first.
func WorkDays(logs []WorkLog, tasks []Task, rng StatsRange, loc *time.Location) []WorkDay {
	days := map[Day]*WorkDay{}
	at := func(d Day) *WorkDay {
		if days[d] == nil {
			days[d] = &WorkDay{Day: d}
		}
		return days[d]
	}
	for _, l := range logs {
		if !l.DeletedAt.OK && rng.Contains(l.Day) {
			d := at(l.Day)
			d.Logs = append(d.Logs, l)
		}
	}
	for _, t := range tasks {
		if when, ok := finishedAt(t, loc).Get(); ok && rng.Contains(when.Day()) {
			d := at(when.Day())
			d.Finished = append(d.Finished, t)
		}
	}
	out := make([]WorkDay, 0, len(days))
	for _, d := range days {
		slices.SortFunc(d.Logs, func(a, b WorkLog) int {
			return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID))
		})
		slices.SortFunc(d.Finished, func(a, b Task) int {
			return cmp.Or(cmp.Compare(a.CompletedAt.Or(0), b.CompletedAt.Or(0)), cmp.Compare(a.ID, b.ID))
		})
		out = append(out, *d)
	}
	slices.SortFunc(out, func(a, b WorkDay) int { return cmp.Compare(a.Day, b.Day) })
	return out
}

// WorkDaysText is days as Markdown: a heading a day, the finished tasks
// (with their list), then the work logs (with their task, when it's still
// there). Dates carry the year, so a stretch of any length reads right on
// its own.
func WorkDaysText(days []WorkDay, title string, rng StatsRange, tasks map[string]Task, lists map[string]TaskList) string {
	out := []string{"# " + title + "的工作记录（" + rng.From.Key() + " 到 " + rng.Through.Key() + "）"}
	if len(days) == 0 {
		out = append(out, "", "这段时间没有记录。")
	}
	for _, d := range days {
		out = append(out, "", "## "+d.Day.Key()+" "+WeekdayName(d.Day))
		if len(d.Finished) > 0 {
			out = append(out, "", "完成的任务：")
			for _, t := range d.Finished {
				out = append(out, "- "+oneLine(t.Title)+"（"+oneLine(ListName(t.ListID, lists))+"）")
			}
		}
		if len(d.Logs) > 0 {
			out = append(out, "", "工作记录：")
			for _, l := range d.Logs {
				task := ""
				if id, ok := l.TaskID.Get(); ok {
					if t, ok := tasks[id]; ok {
						task = oneLine(t.Title) + "："
					}
				}
				out = append(out, "- "+task+indented(l.Content))
			}
		}
	}
	return strings.Join(out, "\n") + "\n"
}

// textLines splits s at Swift's Character.isNewline (a CR LF is one),
// empty lines kept.
func textLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
			return '\n'
		}
		return r
	}, s), "\n")
}

func oneLine(s string) string {
	return strings.Join(slices.DeleteFunc(textLines(s), func(l string) bool { return l == "" }), " ")
}

// indented moves the lines after the first in, so they stay part of the
// list item.
func indented(s string) string {
	lines := textLines(s)
	for i, l := range lines {
		if i > 0 && l != "" {
			lines[i] = "  " + l
		}
	}
	return strings.Join(lines, "\n")
}
