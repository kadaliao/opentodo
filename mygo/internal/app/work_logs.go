package app

// 工作记录 (WorkLogs/WorkLogsModel.swift, and what WorkLogViews.swift works
// out): the work logs, read with the snapshot (live.go), as a task's
// detail and 回顾 list them, and what's done to them. The editor is
// ui/work_logs.go's.

import (
	"context"
	"slices"
	"strconv"
	"strings"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

type workLogs struct {
	l *Live
	// all are not deleted, by day, then in the order written.
	all *mui.Signal[[]domain.WorkLog]
}

func newWorkLogs(l *Live) *workLogs {
	return &workLogs{l: l, all: mui.NewSignalFunc([]domain.WorkLog(nil), slices.Equal)}
}

// find is a log by its id.
func (w *workLogs) find(id string) (domain.WorkLog, bool) {
	logs := w.all.Peek()
	if i := slices.IndexFunc(logs, func(l domain.WorkLog) bool { return l.ID == id }); i >= 0 {
		return logs[i], true
	}
	return domain.WorkLog{}, false
}

// of are a task's, newest day first.
func (w *workLogs) of(taskID string, today domain.Day) []ui.WorkLogItem {
	var out []ui.WorkLogItem
	logs := w.all.Get()
	for i := len(logs) - 1; i >= 0; i-- {
		if l := logs[i]; l.TaskID == domain.Some(taskID) {
			out = append(out, ui.WorkLogItem{ID: l.ID, Content: l.Content, Note: domain.DateLabel(l.Day, today)})
		}
	}
	return out
}

// notice is said where the logs are listed while the server can't take
// them (serverNote).
func (w *workLogs) notice() string {
	if a := w.l.acct; a != nil && a.state.Get().WorkLogsUnsupported {
		return "当前同步服务版本较旧，不支持同步工作记录，记录只保存在本机，请升级服务端。"
	}
	return ""
}

// MARK: 回顾

func (w *workLogs) period() domain.StatsPeriod { return domain.StatsPeriod(w.l.ai.review.period.Get()) }

// days are the days of 回顾's period with something to show, oldest first.
func (w *workLogs) days() ([]domain.WorkDay, domain.StatsRange) {
	rng := w.period().Range(w.l.now.Get().Day())
	return domain.WorkDays(w.all.Get(), w.l.snap.Get().Tasks, rng, w.l.loc), rng
}

// review is 工作记录 of 回顾: the days, newest first.
func (w *workLogs) review() []ui.WorkLogDay {
	days, _ := w.days()
	tasks := w.l.derived.Get().tasks
	today := w.l.now.Get().Day()
	out := make([]ui.WorkLogDay, 0, len(days))
	for _, d := range slices.Backward(days) {
		day := ui.WorkLogDay{Title: domain.DaySectionTitle(d.Day, today)}
		for _, l := range d.Logs {
			day.Logs = append(day.Logs, ui.WorkLogItem{ID: l.ID, Content: l.Content, Note: tasks[l.TaskID.Or("")].Title})
		}
		if len(d.Finished) > 0 {
			titles := make([]string, len(d.Finished))
			for i, t := range d.Finished {
				titles[i] = t.Title
			}
			day.Finished = "完成 " + strconv.Itoa(len(titles)) + " 件：" + strings.Join(titles, "、")
		}
		out = append(out, day)
	}
	return out
}

// text is 复制为文字's.
func (w *workLogs) text() string {
	days, rng := w.days()
	d := w.l.derived.Get()
	return domain.WorkDaysText(days, w.period().Label(), rng, d.tasks, d.lists)
}

func (w *workLogs) copyReview() {
	w.l.c.WriteClipboard(mui.Untrack(w.text))
	w.l.notice("已复制"+mui.Untrack(w.period).Label()+"的工作记录", nil)
}

// MARK: Writing

// draft is what the editor starts from.
func (w *workLogs) draft(id, taskID string) ui.WorkLogDraft {
	d := ui.WorkLogDraft{Day: w.l.now.Get().Day().Key(), TaskID: taskID}
	if l, ok := w.find(id); ok {
		d = ui.WorkLogDraft{Day: l.Day.Key(), Content: l.Content, TaskID: l.TaskID.Or("")}
	}
	d.TaskTitle = w.l.derived.Get().tasks[d.TaskID].Title
	return d
}

// save keeps the editor's; a new one says so when its day isn't today (the
// entry may land outside what's on screen).
func (w *workLogs) save(id string, d ui.WorkLogDraft) {
	l := w.l
	day, ok := domain.ParseDay(d.Day).Get()
	if !ok {
		return
	}
	if id != "" {
		l.write(func(ctx context.Context) error {
			return l.repo.UpdateWorkLog(ctx, id, domain.Some(day), domain.Some(d.Content))
		}, nil)
		return
	}
	args := data.AddWorkLogArgs{Day: day, Content: d.Content}
	if d.TaskID != "" {
		args.TaskID = domain.Some(d.TaskID)
	}
	l.write(func(ctx context.Context) error {
		_, err := l.repo.AddWorkLog(ctx, args)
		return err
	}, func() {
		if today := l.today(); day != today {
			l.notice("已记到"+domain.DateLabel(day, today), nil)
		}
	})
}

// delete deletes one, with an undo.
func (w *workLogs) delete(id string) {
	l := w.l
	log, ok := w.find(id)
	if !ok {
		return
	}
	l.write(func(ctx context.Context) error { return l.repo.DeleteWorkLog(ctx, id) }, func() {
		l.notice("已删除工作记录", func() {
			l.write(func(ctx context.Context) error { return l.repo.RestoreWorkLog(ctx, log) }, nil)
		})
	})
}

func (w *workLogs) copy(id string) {
	if log, ok := w.find(id); ok {
		w.l.c.WriteClipboard(log.Content)
	}
}

// model is the logs for the screens.
func (w *workLogs) model() *ui.WorkLogsModel {
	return &ui.WorkLogsModel{
		Today:      func() string { return w.l.now.Get().Day().Key() },
		Draft:      w.draft,
		Save:       w.save,
		Delete:     w.delete,
		Copy:       w.copy,
		Notice:     w.notice,
		Review:     w.review,
		CopyReview: w.copyReview,
		CopyHint: func() string {
			return "把" + w.period().Label() + "完成的任务和工作记录按天拼成文字，可以贴给写周报、月报的助手"
		},
	}
}
