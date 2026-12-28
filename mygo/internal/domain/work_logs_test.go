// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/Insights/WorkLogsTests.swift,
// case for case. Now and the helpers are task_stats_test.go's (that week:
// 2026-11-30 to 12-06).

package domain

import "testing"

func workLog(id string, day Day, content, task string, created int64) WorkLog {
	l := NewWorkLog(id)
	l.Day, l.Content, l.CreatedAt, l.UpdatedAt = day, content, created, created
	if task != "" {
		l.TaskID = Some(task)
	}
	return l
}

func ids[T any](items []T, id func(T) string) []string {
	var out []string
	for _, x := range items {
		out = append(out, id(x))
	}
	return out
}

func logID(l WorkLog) string { return l.ID }
func taskID(t Task) string   { return t.ID }

// WorkLogs: "the days with a log or a finished task, oldest first, each in
// the order written and finished"
func TestWorkLogsByDay(t *testing.T) {
	week := StatsPeriodThisWeek.Range(insightsNow.Day())
	gone := workLog("gone", NewDay(2026, 12, 2), "删了的", "", 0)
	gone.DeletedAt = Some[int64](1)
	logs := []WorkLog{
		workLog("late", NewDay(2026, 12, 1), "后写的", "", 9),
		workLog("early", NewDay(2026, 12, 1), "先写的", "", 3),
		workLog("only", NewDay(2026, 11, 30), "周一", "", 0),
		workLog("before", NewDay(2026, 11, 29), "上周日", "", 0),
		workLog("after", NewDay(2026, 12, 7), "下周一", "", 0),
		gone,
	}
	trashed := finished("trashed", 2026, 12, 2)
	trashed.TrashedAt = Some[int64](1)
	tasks := []Task{
		finished("pm", 2026, 12, 1, finishedOpts{hour: Some(15)}), finished("am", 2026, 12, 1, finishedOpts{hour: Some(9)}),
		finished("thu", 2026, 12, 3, finishedOpts{hour: Some(9)}),
		finished("old", 2026, 11, 20),
		todo("gaveUp", func(t *Task) { t.Status, t.CompletedAt = TaskStatusWontDo, Some(shanghaiMs(2026, 12, 1, 12, 0)) }),
		trashed,
	}
	days := WorkDays(logs, tasks, week, insightsZone)
	if len(days) != 3 {
		t.Fatalf("got %d days: %v", len(days), days)
	}
	expectSlice(t, []Day{days[0].Day, days[1].Day, days[2].Day}, []Day{NewDay(2026, 11, 30), NewDay(2026, 12, 1), NewDay(2026, 12, 3)})
	expectStrings(t, ids(days[1].Logs, logID), "early", "late")
	expectStrings(t, ids(days[1].Finished, taskID), "am", "pm")
	expectEqual(t, len(days[2].Logs), 0)
	expectStrings(t, ids(days[2].Finished, taskID), "thu")
	expectEqual(t, len(WorkDays(nil, nil, week, insightsZone)), 0)
}

// WorkLogs: "as Markdown: a heading a day, tasks with their list, logs with
// their task, lines kept in their item"
func TestWorkLogsText(t *testing.T) {
	week := StatsPeriodThisWeek.Range(insightsNow.Day())
	report := NewTask("report")
	report.ListID, report.Title = "work", "写季度报告"
	logs := []WorkLog{
		workLog("a", NewDay(2026, 12, 1), "搭好大纲", "report", 1),
		workLog("b", NewDay(2026, 12, 1), "开了两个会：\n- 需求\n\n- 设计", "", 2),
		// Its task was deleted for good: the log still counts.
		workLog("c", NewDay(2026, 12, 3), "对完接口", "purged", 3),
	}
	invoice := finished("invoice", 2026, 12, 1, finishedOpts{hour: Some(9), list: "work"})
	invoice.Title = "报销\n十一月"
	days := WorkDays(logs, []Task{invoice, report}, week, insightsZone)
	got := WorkDaysText(days, "本周", week, map[string]Task{"report": report, "invoice": invoice},
		map[string]TaskList{"work": {ID: "work", Name: "工作"}})
	expectEqual(t, got, `# 本周的工作记录（2026-11-30 到 2026-12-06）

## 2026-12-01 周二

完成的任务：
- 报销 十一月（工作）

工作记录：
- 写季度报告：搭好大纲
- 开了两个会：
  - 需求

  - 设计

## 2026-12-03 周四

工作记录：
- 对完接口
`)
}

// WorkLogs: "a stretch with nothing in it says so"
func TestWorkLogsEmptyText(t *testing.T) {
	expectEqual(t, WorkDaysText(nil, "上月", StatsPeriodLastMonth.Range(insightsNow.Day()), nil, nil),
		"# 上月的工作记录（2026-11-01 到 2026-11-30）\n\n这段时间没有记录。\n")
}

// Added: the line breaks Swift's Character.isNewline knows, a CR LF as one.
func TestWorkLogsTextLineBreaks(t *testing.T) {
	expectEqual(t, indented("a\r\nb\u2028c\n\nd"), "a\n  b\n  c\n\n  d")
	expectEqual(t, oneLine("a\r\n\r\nb\u2029c"), "a b c")
}
