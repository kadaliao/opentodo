// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/ChangeSet.swift.
//
// What one turn of the assistant changed, in order, and undoing it: all of
// it (撤销全部), newest first, or one row of the result card (unticking it).
// Each RecordedChange is one row of the card — one task, list, section,
// filter, habit (its check-ins too) or countdown, with its side effects —
// with the marks it shows (`+ 新建`, `日期 周三 → 周五`, `✓ 完成`,
// `→ 工作`, `✓ 打卡 今天`) and the data.RowDiff that TaskRepo.Restore puts
// back field by field. Settings changed by the assistant and focus started
// by it aren't rows: there is nothing to undo (the turn's TurnResult.Focus
// says what to offer 停止 for).
//
//	set := result.ChangeSet                         // a copy of its own
//	report, err := set.UndoAll(ctx, repo)           // report.Message(): what stayed
//	report, err = set.Undo(ctx, change.ID, repo)
//
// A ChangeSet is a value, as in Swift: a TurnResult carries a copy the UI
// may undo through on its own goroutine while the session keeps another
// (Session.Undo undoes through the session's).

package assistant

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// TurnID is one turn (one command) of a session: a UUID.
type TurnID string

// NewTurnID returns a new turn's id.
func NewTurnID() TurnID { return TurnID(newUUID()) }

// newUUID returns a random UUID (version 4) in Foundation's form:
// upper-case hex.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ChangeSubject is what a row of the card is about. RecordedChange's
// ChangeHabit is the habit itself, or a check-in on it (the marks say
// which).
type ChangeSubject string

const (
	ChangeTask      ChangeSubject = "task"
	ChangeList      ChangeSubject = "list"
	ChangeSection   ChangeSubject = "section"
	ChangeFilter    ChangeSubject = "filter"
	ChangeHabit     ChangeSubject = "habit"
	ChangeCountdown ChangeSubject = "countdown"
)

// RecordedChange is one row of the result card.
type RecordedChange struct {
	// ID is its place in the turn (0, 1, …).
	ID      int
	Subject ChangeSubject
	// TargetID is the task (list, section, filter …) the row is about: tap
	// it to open it.
	TargetID string
	// Title is its title or name as the change left it.
	Title string
	// Marks are what happened to it, in words for the card.
	Marks []string
	Diff  data.RowDiff
}

// Task returns the changed task as it is after the change (the UI's
// snapshot catches up a moment later); None for other subjects.
func (c RecordedChange) Task() domain.Opt[domain.Task] {
	if c.Subject != ChangeTask {
		return domain.None[domain.Task]()
	}
	if ch, ok := c.Diff.Task(c.TargetID).Get(); ok {
		return ch.After
	}
	return domain.None[domain.Task]()
}

// Equal reports whether c and d are the same row.
func (c RecordedChange) Equal(d RecordedChange) bool {
	return c.ID == d.ID && c.Subject == d.Subject && c.TargetID == d.TargetID && c.Title == d.Title &&
		slices.Equal(c.Marks, d.Marks) && c.Diff.Equal(d.Diff)
}

// ChangeSet is what one turn changed. Copy it with Clone before handing it
// to another goroutine.
type ChangeSet struct {
	turn    TurnID
	changes []RecordedChange
	undone  map[int]bool
}

// NewChangeSet returns turn's empty change set.
func NewChangeSet(turn TurnID) ChangeSet { return ChangeSet{turn: turn} }

// Turn returns the turn.
func (s ChangeSet) Turn() TurnID { return s.turn }

// Changes returns the rows, in order (undone ones included).
func (s ChangeSet) Changes() []RecordedChange { return slices.Clone(s.changes) }

// IsUndoneID reports whether change id was undone (one by one, or all).
func (s ChangeSet) IsUndoneID(id int) bool { return s.undone[id] }

// UndoneIDs returns the changes undone already, in order.
func (s ChangeSet) UndoneIDs() []int { return slices.Sorted(maps.Keys(s.undone)) }

// IsEmpty reports whether the turn changed nothing.
func (s ChangeSet) IsEmpty() bool { return len(s.changes) == 0 }

// Active returns the changes not undone.
func (s ChangeSet) Active() []RecordedChange {
	var out []RecordedChange
	for _, c := range s.changes {
		if !s.undone[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

// IsUndone reports whether there were changes and all are undone.
func (s ChangeSet) IsUndone() bool { return len(s.changes) > 0 && len(s.Active()) == 0 }

// Clone returns a copy that changes apart from s.
func (s ChangeSet) Clone() ChangeSet {
	return ChangeSet{turn: s.turn, changes: slices.Clone(s.changes), undone: maps.Clone(s.undone)}
}

// Equal reports whether s and t hold the same.
func (s ChangeSet) Equal(t ChangeSet) bool {
	return s.turn == t.turn && slices.EqualFunc(s.changes, t.changes, RecordedChange.Equal) &&
		slices.Equal(s.UndoneIDs(), t.UndoneIDs())
}

func (s *ChangeSet) append(c RecordedChange) { s.changes = append(s.changes, c) }

// nextID returns the next change's id.
func (s ChangeSet) nextID() int {
	if len(s.changes) == 0 {
		return 0
	}
	return s.changes[len(s.changes)-1].ID + 1
}

func (s *ChangeSet) markUndone(ids ...int) {
	u := maps.Clone(s.undone)
	if u == nil {
		u = map[int]bool{}
	}
	for _, id := range ids {
		u[id] = true
	}
	s.undone = u
}

// UndoAll undoes every change not undone yet, newest first, in one
// transaction.
func (s *ChangeSet) UndoAll(ctx context.Context, repo *data.TaskRepo) (data.RestoreReport, error) {
	active := s.Active()
	if len(active) == 0 {
		return data.RestoreReport{}, nil
	}
	diffs := make([]data.RowDiff, len(active))
	ids := make([]int, len(active))
	for i, c := range active {
		diffs[i], ids[i] = c.Diff, c.ID
	}
	report, err := repo.Restore(ctx, diffs...)
	if err != nil {
		return report, err
	}
	s.markUndone(ids...)
	return report, nil
}

// Undo undoes one change (a row unticked on the card).
func (s *ChangeSet) Undo(ctx context.Context, id int, repo *data.TaskRepo) (data.RestoreReport, error) {
	i := slices.IndexFunc(s.changes, func(c RecordedChange) bool { return c.ID == id })
	if i < 0 || s.undone[id] {
		return data.RestoreReport{}, nil
	}
	report, err := repo.Restore(ctx, s.changes[i].Diff)
	if err != nil {
		return report, err
	}
	s.markUndone(id)
	return report, nil
}

// Summary is a line for a toast: 新建 3 个任务，修改 2 个任务.
func (s ChangeSet) Summary() string { return changeSummary(s.Active()) }

// MARK: - In words (Swift's ChangeDescriber)

// taskMarks returns the marks for a task's change.
func taskMarks(change data.RowChange[domain.Task], completion domain.Opt[data.RepeatCompletion], skipped bool,
	today domain.Day, lists map[string]domain.TaskList, sections map[string]domain.ListSection) []string {
	a, ok := change.After.Get()
	if !ok {
		return nil
	}
	b, ok := change.Before.Get()
	if !ok {
		marks := []string{"+ 新建"}
		// With the time, as an update's mark has it (明天, 下午3:00).
		if d, ok := a.DueDate.Get(); ok {
			marks = append(marks, domain.FullDueLabel(d, a.DueTime, today, a.Duration))
		}
		if r, ok := domain.TryParseRepeatRule(a.RepeatRule).Get(); ok {
			if d, ok := a.DueDate.Get(); ok {
				marks = append(marks, domain.DescribeRepeat(r, d, a.RepeatFrom))
			}
		}
		if a.ListID != domain.InboxListID {
			marks = append(marks, "→ "+domain.ListName(a.ListID, lists))
		}
		if s, ok := a.SectionID.Get(); ok {
			if section, ok := sections[s]; ok {
				marks = append(marks, "分组 "+section.Name)
			}
		}
		for _, tag := range a.Tags {
			marks = append(marks, "#"+tag)
		}
		if a.Priority != domain.PriorityNone {
			marks = append(marks, "优先级 "+priorityName(a.Priority))
		}
		return marks
	}
	var marks []string
	if c, ok := completion.Get(); ok {
		return append(marks, "✓ 完成，下次 "+domain.DateLabel(c.Next, today))
	}
	if skipped {
		if next, ok := a.DueDate.Get(); ok && b.Status == a.Status {
			marks = append(marks, "跳过此次，下次 "+domain.DateLabel(next, today))
		} else {
			marks = append(marks, "跳过此次，不再重复")
		}
		return marks
	}
	if b.Status != a.Status {
		switch a.Status {
		case domain.TaskStatusDone:
			marks = append(marks, "✓ 完成")
		case domain.TaskStatusWontDo:
			marks = append(marks, "放弃")
		default:
			marks = append(marks, "取消完成")
		}
	}
	if !b.TrashedAt.OK && a.TrashedAt.OK {
		marks = append(marks, "删除")
	}
	if b.TrashedAt.OK && !a.TrashedAt.OK {
		marks = append(marks, "恢复")
	}
	if b.Title != a.Title {
		marks = append(marks, "标题 "+b.Title+" → "+a.Title)
	}
	if b.DueDate != a.DueDate || b.DueTime != a.DueTime || b.Duration != a.Duration {
		label := func(t domain.Task) string {
			if d, ok := t.DueDate.Get(); ok {
				return domain.FullDueLabel(d, t.DueTime, today, t.Duration)
			}
			return "无日期"
		}
		marks = append(marks, "日期 "+label(b)+" → "+label(a))
	}
	if b.RepeatRule != a.RepeatRule || b.RepeatFrom != a.RepeatFrom {
		r, okRule := domain.TryParseRepeatRule(a.RepeatRule).Get()
		d, okDate := a.DueDate.Get()
		if okRule && okDate {
			marks = append(marks, "重复 "+domain.DescribeRepeat(r, d, a.RepeatFrom))
		} else if b.RepeatRule.OK && a.DueDate.OK {
			marks = append(marks, "不再重复")
		}
	}
	if b.ListID != a.ListID {
		marks = append(marks, "→ "+domain.ListName(a.ListID, lists))
	}
	if b.SectionID != a.SectionID && b.ListID == a.ListID {
		mark := "移出分组"
		if s, ok := a.SectionID.Get(); ok {
			if section, ok := sections[s]; ok {
				mark = "分组 → " + section.Name
			}
		}
		marks = append(marks, mark)
	}
	if b.Priority != a.Priority {
		marks = append(marks, "优先级 "+priorityName(b.Priority)+" → "+priorityName(a.Priority))
	}
	var tagMarks []string
	for _, t := range a.Tags {
		if !slices.Contains(b.Tags, t) {
			tagMarks = append(tagMarks, "+#"+t)
		}
	}
	for _, t := range b.Tags {
		if !slices.Contains(a.Tags, t) {
			tagMarks = append(tagMarks, "−#"+t)
		}
	}
	if len(tagMarks) > 0 {
		marks = append(marks, strings.Join(tagMarks, " "))
	}
	if b.PinnedAt.OK != a.PinnedAt.OK {
		if a.PinnedAt.OK {
			marks = append(marks, "置顶")
		} else {
			marks = append(marks, "取消置顶")
		}
	}
	if b.Content != a.Content {
		if a.Content == "" {
			marks = append(marks, "清空备注")
		} else {
			marks = append(marks, "改了备注")
		}
	}
	if !slices.Equal(b.Reminders, a.Reminders) && b.DueDate == a.DueDate && b.DueTime == a.DueTime {
		if len(a.Reminders) == 0 {
			marks = append(marks, "不提醒")
		} else {
			marks = append(marks, "提醒 "+domain.RemindersSummary(a.Reminders, !a.DueTime.OK))
		}
	}
	return marks
}

func subtaskMarks(change data.RowChange[domain.ChecklistItem]) []string {
	a, ok := change.After.Get()
	if !ok {
		return nil
	}
	b, ok := change.Before.Get()
	if !ok {
		return []string{"+ 子任务 " + a.Title}
	}
	if !b.DeletedAt.OK && a.DeletedAt.OK {
		return []string{"删除子任务 " + b.Title}
	}
	var marks []string
	if b.Title != a.Title {
		marks = append(marks, "子任务 "+b.Title+" → "+a.Title)
	}
	if b.Done != a.Done {
		if a.Done {
			marks = append(marks, "✓ 子任务 "+a.Title)
		} else {
			marks = append(marks, "取消勾选子任务 "+a.Title)
		}
	}
	return marks
}

// rename is a name before and after.
type rename struct{ from, to string }

func containerMarks(created, deleted bool, renamed domain.Opt[rename], noun string, extra []string) []string {
	if created {
		return append([]string{"+ 新建" + noun}, extra...)
	}
	if deleted {
		return append([]string{"删除" + noun}, extra...)
	}
	var marks []string
	if r, ok := renamed.Get(); ok && r.from != r.to {
		marks = append(marks, "改名 "+r.from+" → "+r.to)
	}
	return append(marks, extra...)
}

// habitMarks returns a habit's row: made, changed, deleted, or checked in
// on (the check-ins of the diff that belong to it).
func habitMarks(change domain.Opt[data.RowChange[domain.Habit]], checkins []data.RowChange[domain.HabitCheckin],
	habit domain.Opt[domain.Habit], today domain.Day) []string {
	var marks []string
	if ch, ok := change.Get(); ok {
		if a, ok := ch.After.Get(); ok {
			if b, ok := ch.Before.Get(); ok {
				if !b.DeletedAt.OK && a.DeletedAt.OK {
					out := []string{"删除习惯"}
					if len(checkins) > 0 {
						out = append(out, strconv.Itoa(len(checkins))+" 次打卡")
					}
					return out
				}
				if b.Name != a.Name {
					marks = append(marks, "改名 "+b.Name+" → "+a.Name)
				}
				if !b.Frequency.Equal(a.Frequency) {
					marks = append(marks, domain.DescribeHabitFrequency(a.Frequency))
				}
				if b.GoalKind != a.GoalKind || b.Goal != a.Goal || b.Unit != a.Unit {
					if a.GoalKind == domain.HabitGoalCount {
						marks = append(marks, "目标 "+number(a.Goal)+" "+a.Unit)
					} else {
						marks = append(marks, "打卡一次即完成")
					}
				}
				if b.Section != a.Section {
					marks = append(marks, a.Section.Name())
				}
				if !slices.Equal(b.Reminders, a.Reminders) {
					if len(a.Reminders) == 0 {
						marks = append(marks, "不提醒")
					} else {
						times := make([]string, len(a.Reminders))
						for i, m := range a.Reminders {
							times[i] = domain.TimeLabel(m)
						}
						marks = append(marks, "提醒 "+strings.Join(times, "、"))
					}
				}
				if b.ArchivedAt.OK != a.ArchivedAt.OK {
					if a.ArchivedAt.OK {
						marks = append(marks, "归档")
					} else {
						marks = append(marks, "取消归档")
					}
				}
				if b.Emoji != a.Emoji {
					marks = append(marks, "改了图标")
				}
			} else {
				marks = []string{"+ 新建习惯", domain.DescribeHabitFrequency(a.Frequency)}
				if a.GoalKind == domain.HabitGoalCount {
					marks = append(marks, "每天 "+number(a.Goal)+" "+a.Unit)
				}
			}
		}
	}
	for _, c := range checkins {
		a, ok := c.After.Get()
		if !ok {
			continue
		}
		day := domain.DateLabel(a.Day, today)
		b, hadBefore := c.Before.Get()
		switch {
		case a.DeletedAt.OK:
			if !hadBefore || !b.DeletedAt.OK {
				marks = append(marks, "取消打卡 "+day)
			}
		case a.Status == domain.CheckinAbandoned:
			marks = append(marks, "放弃 "+day)
		case a.Status == domain.CheckinDone && (!hadBefore || b.Status != domain.CheckinDone || b.DeletedAt.OK):
			marks = append(marks, "✓ 打卡 "+day)
		default:
			if h, ok := habit.Get(); ok && h.GoalKind == domain.HabitGoalCount {
				marks = append(marks, "打卡 "+day+" "+number(a.Value)+"/"+number(h.Goal)+" "+h.Unit)
			} else {
				marks = append(marks, "打卡 "+day+" "+number(a.Value))
			}
		}
	}
	return marks
}

func countdownMarks(change domain.Opt[data.RowChange[domain.Countdown]], today domain.Day) []string {
	ch, ok := change.Get()
	if !ok {
		return nil
	}
	a, ok := ch.After.Get()
	if !ok {
		return nil
	}
	when := func(c domain.Countdown) string {
		s := c.Kind.Name() + " " + domain.DateLabel(c.Date, today)
		if c.Lunar {
			s += "（农历）"
		}
		return s
	}
	b, ok := ch.Before.Get()
	if !ok {
		marks := []string{"+ 新建倒数日", when(a)}
		if s, ok := domain.CountdownStatusOn(a, today).Get(); ok {
			switch {
			case s.Days == 0:
				marks = append(marks, "就是今天")
			case s.Past:
				marks = append(marks, "已经 "+strconv.Itoa(s.Days)+" 天")
			default:
				marks = append(marks, "还有 "+strconv.Itoa(s.Days)+" 天")
			}
		}
		return marks
	}
	if !b.DeletedAt.OK && a.DeletedAt.OK {
		return []string{"删除倒数日"}
	}
	var marks []string
	if b.Title != a.Title {
		marks = append(marks, "改名 "+b.Title+" → "+a.Title)
	}
	if b.Date != a.Date || b.Kind != a.Kind || b.Lunar != a.Lunar {
		marks = append(marks, when(a))
	}
	if b.Repeats != a.Repeats {
		switch a.Repeats {
		case domain.CountdownRepeatNone:
			marks = append(marks, "不重复")
		case domain.CountdownRepeatYearly:
			marks = append(marks, "每年")
		default:
			marks = append(marks, "每月")
		}
	}
	if b.ShowInToday != a.ShowInToday {
		if a.ShowInToday {
			marks = append(marks, "显示在今天")
		} else {
			marks = append(marks, "不显示在今天")
		}
	}
	if b.PinnedAt.OK != a.PinnedAt.OK {
		if a.PinnedAt.OK {
			marks = append(marks, "置顶")
		} else {
			marks = append(marks, "取消置顶")
		}
	}
	if b.Emoji != a.Emoji {
		marks = append(marks, "改了图标")
	}
	return marks
}

// number writes 2, 2.5.
func number(x float64) string { return domain.AmountText(x) }

// priorityName returns 高, 中, 低, 无.
func priorityName(p domain.Priority) string {
	switch p {
	case domain.PriorityHigh:
		return "高"
	case domain.PriorityMedium:
		return "中"
	case domain.PriorityLow:
		return "低"
	}
	return "无"
}

// changeSummary returns 新建 3 个任务，修改 2 个任务，删除 1 个清单.
func changeSummary(changes []RecordedChange) string {
	type count struct {
		verb, noun string
		n          int
	}
	var counts []count
	for _, c := range changes {
		var noun string
		switch c.Subject {
		case ChangeTask:
			noun = "任务"
		case ChangeList:
			noun = "清单"
		case ChangeSection:
			noun = "分组"
		case ChangeFilter:
			noun = "过滤器"
		case ChangeHabit:
			noun = "习惯"
		default:
			noun = "倒数日"
		}
		first, has := "", len(c.Marks) > 0
		if has {
			first = c.Marks[0]
		}
		verb := "修改"
		switch {
		case has && strings.HasPrefix(first, "+ 新建"):
			verb = "新建"
		case has && (first == "删除" || strings.HasPrefix(first, "删除"+noun)):
			verb = "删除"
		case has && strings.HasPrefix(first, "✓ 完成"):
			verb = "完成"
		case has && (strings.HasPrefix(first, "✓ 打卡") || strings.HasPrefix(first, "打卡")):
			verb = "打卡"
		case has && strings.HasPrefix(first, "取消打卡"):
			verb = "取消打卡"
		}
		if i := slices.IndexFunc(counts, func(x count) bool { return x.verb == verb && x.noun == noun }); i >= 0 {
			counts[i].n++
		} else {
			counts = append(counts, count{verb, noun, 1})
		}
	}
	parts := make([]string, len(counts))
	for i, c := range counts {
		parts[i] = c.verb + " " + strconv.Itoa(c.n) + " 个" + c.noun
	}
	return strings.Join(parts, "，")
}
