// Not in Swift: randomized checks of the recorded writes and Restore
// (task_repo_recorded.go, row_diff.go, efficiency_repo_recorded.go). A seeded
// database gets a random sequence of recorded writes of every kind (tasks,
// subtasks, lists, sections, filters, habits, check-ins, countdowns, on live
// rows, tombstones and ids that don't exist), sometimes synced in between,
// half of those times purging the synced tombstones (so a check-in taken
// back can be made anew under the same id by a later write); before the
// undo it is synced and the synced tombstones are purged (so rows deleted
// by the writes have to be inserted again); then Restore
// undoes everything, the last first. Afterwards every live row is as it
// was, field for field (updatedAt and dirty aside, as RecordedWriteTests
// compares), the report is complete, every row the undo changed is stamped
// and dirty, and rows no diff names are left alone.
//
// The second test also makes unrelated plain edits between the recorded
// writes: to rows no recorded write touches (a list of their own with its
// tasks, subtasks, section, a filter, a habit and its check-ins, a
// countdown), and to a field no recorded write changes (a task's time zone)
// on rows they do touch. Those edits survive the undo.
//
// Each seed is a subtest; a failure names the seed and the writes.

package data

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

const propSeeds = 40

func TestRecordedRestoreRandomWrites(t *testing.T) {
	for seed := uint64(1); seed <= propSeeds; seed++ {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { runRestoreProperty(t, seed, false) })
	}
}

func TestRecordedRestoreUnrelatedEditsSurvive(t *testing.T) {
	for seed := uint64(1); seed <= propSeeds; seed++ {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { runRestoreProperty(t, 1000+seed, true) })
	}
}

func runRestoreProperty(t *testing.T, seed uint64, unrelated bool) {
	p := newPropWorld(t, seed)
	initial := readLive(t, p.f.db)
	initialTasks := slices.Sorted(maps.Keys(initial.tasks))
	initialTasks = slices.DeleteFunc(initialTasks, func(id string) bool { return p.bystanders[id] })
	zones := map[string]string{} // task id → the time zone an unrelated edit gave it

	var diffs []RowDiff
	var log []string
	named := map[string]bool{} // every row id some diff names
	steps := 20 + p.rng.IntN(25)
	for range steps {
		p.f.clock.advance(time.Duration(1+p.rng.IntN(240)) * time.Minute)
		if unrelated && p.rng.IntN(2) == 0 {
			log = append(log, p.unrelatedEdit(initialTasks, zones))
		}
		if p.rng.IntN(8) == 0 {
			// Half the syncs purge the synced tombstones, as the sync
			// engine does: a check-in taken back may then be made anew
			// under the same id by a later write.
			purge := p.one(2)
			p.sync(purge)
			log = append(log, map[bool]string{false: "(sync)", true: "(sync, purge)"}[purge])
		}
		op := propOps[p.rng.IntN(len(propOps))]
		diff, err := op.run(p)
		must(t, err)
		log = append(log, op.name)
		diffs = append(diffs, diff)
		nameRows(named, diff)
	}
	p.sync(true)
	pre := p.allRows()
	preLive := readLive(t, p.f.db)

	p.f.clock.advance(time.Minute)
	report, err := p.f.repo.Restore(ctx, diffs...)
	must(t, err)
	now := p.f.clock.ms()
	writes := strings.Join(log, ", ")
	if !report.IsComplete() {
		t.Errorf("not complete: %s %+v\nwrites: %s", report.Message(), report.Skipped, writes)
	}

	// Live rows: as they were, but the bystanders as the unrelated edits
	// left them and the time zones those edits set.
	want := liveRows{
		tasks:      expected(initial.tasks, preLive.tasks, p.bystanders),
		lists:      expected(initial.lists, preLive.lists, p.bystanders),
		sections:   expected(initial.sections, preLive.sections, p.bystanders),
		filters:    expected(initial.filters, preLive.filters, p.bystanders),
		checklist:  expected(initial.checklist, preLive.checklist, p.bystanders),
		habits:     expected(initial.habits, preLive.habits, p.bystanders),
		checkins:   expected(initial.checkins, preLive.checkins, p.bystanders),
		countdowns: expected(initial.countdowns, preLive.countdowns, p.bystanders),
	}
	for id, zone := range zones {
		if task, ok := want.tasks[id]; ok {
			task.TimeZone = domain.Some(zone)
			want.tasks[id] = task
		}
	}
	for _, d := range want.differences(readLive(t, p.f.db)) {
		t.Errorf("not as it was: %s\nwrites: %s", d, writes)
	}

	// Stamps: every row the undo changed is stamped and dirty; only rows
	// the diffs name are touched at all (a row may be stamped and come out
	// as it went in, when two of the writes cancel out); nothing is removed.
	post := p.allRows()
	for table, rows := range post {
		for id, r := range rows {
			was, had := pre[table][id]
			changed := !had || was.content != r.content
			if changed && (!r.dirty || r.updatedAt != now) {
				t.Errorf("%s %s changed by the undo but not stamped and dirty (dirty %v, updatedAt %d, now %d)",
					table, id, r.dirty, r.updatedAt, now)
			}
			if (changed || r.dirty || r.updatedAt != was.updatedAt) && !named[id] {
				t.Errorf("%s %s touched by the undo but no diff names it", table, id)
			}
		}
		for id := range pre[table] {
			if _, ok := rows[id]; !ok {
				t.Errorf("%s %s removed by the undo", table, id)
			}
		}
	}
}

// expected is initial's rows, but the bystanders' as they are in now.
func expected[R any](initial, now map[string]R, bystanders map[string]bool) map[string]R {
	out := maps.Clone(initial)
	maps.DeleteFunc(out, func(id string, _ R) bool { return bystanders[id] })
	for id, r := range now {
		if bystanders[id] {
			out[id] = r
		}
	}
	return out
}

// nameRows adds the ids of every row diff names.
func nameRows(named map[string]bool, d RowDiff) {
	add := func(ids []string) {
		for _, id := range ids {
			named[id] = true
		}
	}
	add(changeIDs(taskRows, d.Tasks))
	add(changeIDs(listRows, d.Lists))
	add(changeIDs(sectionRows, d.Sections))
	add(changeIDs(filterRows, d.Filters))
	add(changeIDs(checklistRows, d.Checklist))
	add(changeIDs(habitRows, d.Habits))
	add(changeIDs(checkinRows, d.Checkins))
	add(changeIDs(countdownRows, d.Countdowns))
}

func changeIDs[R any](k *restorable[R], changes []RowChange[R]) []string {
	return mapOf(changes, func(c RowChange[R]) string { return k.id(c.row()) })
}

// MARK: - The world

// propWorld is a seeded database and a random source. Bystanders are rows
// only the unrelated edits touch.
type propWorld struct {
	t          *testing.T
	f          repoFixture
	eff        *EfficiencyRepo
	rng        *rand.Rand
	bystanders map[string]bool
	// items is the bystander tasks' subtasks.
	items []string
}

var (
	propRules = []string{"FREQ=DAILY", "FREQ=WEEKLY;BYDAY=MO,TH", "FREQ=DAILY;COUNT=2", "FREQ=MONTHLY", "FREQ=WEEKLY;INTERVAL=2"}
	propTags  = []string{"工作", "#急", " 生活 ", "WORK", "work", "#", "读书"}
	propNames = []string{"开会", "买菜", "写周报", "跑步", "看书", "交房租", "打电话"}
	propZones = []string{"Asia/Shanghai", "Asia/Tokyo", "Europe/Paris"}
)

func newPropWorld(t *testing.T, seed uint64) *propWorld {
	t.Helper()
	f := newRepoFixture(t, nil, nil)
	p := &propWorld{t: t, f: f, eff: f.repo.EfficiencyRepo(), rng: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
		bystanders: map[string]bool{}, items: []string{"B-C1"}}
	p.seed()
	return p
}

func (p *propWorld) seed() {
	t, repo, eff := p.t, p.f.repo, p.eff
	day := func(m, d int) domain.Day { return domain.NewDay(2026, m, d) }
	for _, l := range []struct {
		id, name string
		emoji    domain.Opt[string]
		color    domain.Opt[int64]
	}{
		{"P-L1", "工作", some("💼"), domain.None[int64]()},
		{"P-L2", "生活", domain.None[string](), some(int64(0xFF3366CC))},
		{"B-L", "旁观", domain.None[string](), domain.None[int64]()},
	} {
		_, err := repo.AddList(ctx, l.name, l.emoji, l.color, some(l.id))
		must(t, err)
	}
	for _, s := range [][3]string{{"P-S1", "P-L1", "进行中"}, {"P-S2", "P-L1", "等待"}, {"P-S3", "P-L2", "周末"}, {"B-S", "B-L", "其他"}} {
		_, err := repo.AddSection(ctx, s[1], s[2], some(s[0]))
		must(t, err)
	}
	for _, a := range []AddTaskArgs{
		{ID: some("P-T1"), Title: "写周报", ListID: "P-L1", SectionID: some("P-S1"), DueDate: some(day(11, 16)), DueTime: some(900),
			Tags: []string{"工作"}, Priority: domain.PriorityMedium, Reminders: []int{0}},
		{ID: some("P-T2"), Title: "吃药", DueDate: some(day(11, 15)), DueTime: some(480), Reminders: []int{0}, RepeatRule: some("FREQ=DAILY")},
		{ID: some("P-T3"), Title: "买牛奶"},
		{ID: some("P-T4"), Title: "旧任务", ListID: "P-L1"},
		{ID: some("P-T5"), Title: "跑步", ListID: "P-L2", SectionID: some("P-S3"), DueDate: some(day(11, 14)), Duration: some(2880),
			RepeatRule: some("FREQ=WEEKLY;BYDAY=MO,TH"), RepeatFrom: domain.RepeatFromOf(1)},
		{ID: some("P-T6"), Title: "交房租", ListID: "P-L2", DueDate: some(day(11, 20)), DueTime: some(600), Duration: some(90),
			RepeatRule: some("FREQ=MONTHLY"), Tags: []string{"生活", "钱"}},
		{ID: some("P-T7"), Title: "读书"},
		{ID: some("P-T8"), Title: "看医生", ListID: "P-L1", DueDate: some(day(11, 18)), Priority: domain.PriorityHigh},
		{ID: some("P-T9"), Title: "背单词", DueDate: some(day(11, 15)), RepeatRule: some("FREQ=DAILY;COUNT=2")},
		{ID: some("B-T1"), Title: "旁观一", ListID: "B-L"},
		{ID: some("B-T2"), Title: "旁观二", ListID: "B-L", SectionID: some("B-S"), DueDate: some(day(11, 17))},
	} {
		addTask(t, repo, a)
	}
	must(t, repo.TrashTask(ctx, "P-T4"))
	setCompleted(t, repo, "P-T7", true)
	must(t, repo.SetPinned(ctx, "P-T8", true))
	for _, c := range []struct {
		id, task, title string
		done            bool
	}{
		{"P-C1", "P-T2", "早上", true}, {"P-C2", "P-T2", "晚上", false}, {"P-C3", "P-T5", "热身", true},
		{"P-C4", "P-T1", "数据", false}, {"B-C1", "B-T1", "旁观的子任务", false},
	} {
		must(t, p.f.db.Write(ctx, func(tx Tx) error {
			w := repo.In(ctx, tx)
			if err := w.AddChecklistItem(c.task, c.title, c.id); err != nil {
				return err
			}
			return w.UpdateChecklistItem(c.id, ChecklistItemPatch{Done: some(c.done)})
		}))
	}
	for _, fl := range [][2]string{{"P-F1", "重要"}, {"P-F2", "今天"}, {"B-F", "旁观"}} {
		_, err := repo.AddFilter(ctx, fl[1], `{"match":"all","conditions":[]}`, some(fl[0]))
		must(t, err)
	}
	addHabit(t, eff, AddHabitArgs{ID: some("P-H1"), Name: "跑步", Frequency: domain.HabitWeekdays(1, 3, 5), StartDate: some(day(11, 1))})
	addHabit(t, eff, AddHabitArgs{ID: some("P-H2"), Name: "喝水", GoalKind: domain.HabitGoalCount, Goal: some(8.0), Unit: "杯",
		StartDate: some(day(11, 1))})
	addHabit(t, eff, AddHabitArgs{ID: some("B-H"), Name: "冥想", StartDate: some(day(11, 1))})
	checkIn(t, eff, "P-H1", day(11, 12), domain.None[float64]())
	checkIn(t, eff, "P-H1", day(11, 13), domain.None[float64]())
	_, err := eff.SetCheckinValue(ctx, "P-H2", day(11, 13), 3)
	must(t, err)
	_, err = eff.AbandonDay(ctx, "P-H2", day(11, 14))
	must(t, err)
	checkIn(t, eff, "B-H", day(11, 13), domain.None[float64]())
	addCountdown(t, eff, AddCountdownArgs{ID: some("P-D1"), Title: "春节", Kind: domain.CountdownHoliday, Date: domain.NewDay(2027, 2, 6),
		Repeats: domain.CountdownRepeatYearly})
	addCountdown(t, eff, AddCountdownArgs{ID: some("P-D2"), Title: "生日", Kind: domain.CountdownBirthday, Date: domain.NewDay(1990, 5, 1),
		Repeats: domain.CountdownRepeatYearly, Reminders: []int{-1440 + 540}})
	must(t, eff.SetCountdownPinned(ctx, "P-D2", true))
	addCountdown(t, eff, AddCountdownArgs{ID: some("B-D"), Title: "考试", Date: domain.NewDay(2026, 12, 20)})
	for _, id := range []string{"B-L", "B-S", "B-T1", "B-T2", "B-C1", "B-F", "B-H", "B-D", domain.HabitCheckinID("B-H", day(11, 13))} {
		p.bystanders[id] = true
	}
	p.sync(false)
}

// sync is the sync engine having pushed everything; purge: and having
// dropped the synced tombstones.
func (p *propWorld) sync(purge bool) {
	write(p.t, p.f.db, func(tx Tx) error {
		for _, table := range allSyncedTables {
			if err := exec(ctx, tx, "UPDATE "+string(table)+" SET dirty = 0"); err != nil {
				return err
			}
		}
		if purge {
			return purgeSyncedTombstones(ctx, tx)
		}
		return nil
	})
}

// rowState is a row as the stamp checks see it.
type rowState struct {
	// content is the row without updatedAt and dirty.
	content   string
	dirty     bool
	updatedAt int64
}

// allRows is every row of the eight tables, tombstones included, by table
// and id.
func (p *propWorld) allRows() map[string]map[string]rowState {
	return map[string]map[string]rowState{
		"tasks":      rowStates(p.t, p.f.db, taskRows),
		"lists":      rowStates(p.t, p.f.db, listRows),
		"sections":   rowStates(p.t, p.f.db, sectionRows),
		"filters":    rowStates(p.t, p.f.db, filterRows),
		"checklist":  rowStates(p.t, p.f.db, checklistRows),
		"habits":     rowStates(p.t, p.f.db, habitRows),
		"checkins":   rowStates(p.t, p.f.db, checkinRows),
		"countdowns": rowStates(p.t, p.f.db, countdownRows),
	}
}

func rowStates[R any](t *testing.T, db *DB, k *restorable[R]) map[string]rowState {
	t.Helper()
	out := map[string]rowState{}
	for _, r := range fetch(t, db, k.table, "") {
		s := k.sync(&r)
		st := rowState{dirty: *s.dirty, updatedAt: *s.updatedAt}
		*s.dirty, *s.updatedAt = false, 0
		st.content = fmt.Sprintf("%+v", r)
		out[s.id] = st
	}
	return out
}

// MARK: - Picking

// ids is the table's ids, tombstones included, but the bystanders'.
func (p *propWorld) ids(table syncedTable) []string {
	all := read(p.t, p.f.db, func(tx Tx) ([]string, error) {
		return queryStrings(ctx, tx, "SELECT id FROM "+string(table)+" ORDER BY id")
	})
	return slices.DeleteFunc(all, func(id string) bool { return p.bystanders[id] })
}

// pick is one of ids, now and then one that doesn't exist.
func (p *propWorld) pick(ids []string) string {
	if len(ids) == 0 || p.rng.IntN(12) == 0 {
		return "nope"
	}
	return ids[p.rng.IntN(len(ids))]
}

func (p *propWorld) one(n int) bool { return p.rng.IntN(n) == 0 }

func pickFrom[T any](p *propWorld, items []T) T { return items[p.rng.IntN(len(items))] }

func (p *propWorld) day() domain.Day { return domain.NewDay(2026, 11, 10).AddDays(p.rng.IntN(16)) }

func (p *propWorld) checkinDay() domain.Day {
	return domain.NewDay(2026, 11, 11).AddDays(p.rng.IntN(5))
}

func (p *propWorld) optTime() domain.Opt[int] {
	if p.one(2) {
		return domain.None[int]()
	}
	return some(30 * p.rng.IntN(48))
}

func (p *propWorld) tags() []string {
	var out []string
	for range p.rng.IntN(4) {
		out = append(out, pickFrom(p, propTags))
	}
	return out
}

func (p *propWorld) reminders() []int {
	var out []int
	for range p.rng.IntN(3) {
		out = append(out, pickFrom(p, []int{0, -5, -30, -1440, 540 - 1440}))
	}
	return out
}

func (p *propWorld) list() string {
	return pickFrom(p, append(p.ids(syncedLists), domain.InboxListID, "nope"))
}

func (p *propWorld) taskEdit() TaskEdit {
	var e TaskEdit
	maybe := func() bool { return p.one(4) }
	if maybe() {
		e.Title = some(pickFrom(p, propNames))
	}
	if maybe() {
		e.Content = some(pickFrom(p, []string{"", "要附图", "记得带伞"}))
	}
	if maybe() {
		e.Priority = some(pickFrom(p, domain.AllPriorities()))
	}
	if maybe() {
		e.Tags = some(p.tags())
	}
	if maybe() {
		e.AddTags = p.tags()
	}
	if maybe() {
		e.RemoveTags = p.tags()
	}
	if maybe() {
		e.Pinned = some(p.one(2))
	}
	if maybe() {
		e.ListID = some(p.list())
	}
	if maybe() {
		e.SectionID = some(domain.None[string]())
		if p.one(2) {
			e.SectionID = some(some(p.pick(p.ids(syncedSections))))
		}
	}
	if maybe() {
		e.Date = some(domain.None[domain.Day]())
		if !p.one(3) {
			e.Date = some(some(p.day()))
		}
	}
	if maybe() {
		e.Time = some(p.optTime())
	}
	if maybe() {
		e.Duration = some(domain.None[int]())
		if p.one(2) {
			e.Duration = some(some(pickFrom(p, []int{30, 90, 1440, 2880})))
		}
	}
	if maybe() {
		e.RepeatRule = some(domain.None[string]())
		if p.one(2) {
			e.RepeatRule = some(some(pickFrom(p, propRules)))
		}
	}
	if maybe() {
		e.RepeatFrom = some(pickFrom(p, domain.AllRepeatFroms()))
	}
	if maybe() {
		e.Reminders = some(p.reminders())
	}
	return e
}

func (p *propWorld) newTask() NewTask {
	n := NewTask{
		Title: pickFrom(p, propNames), ListID: pickFrom(p, append(p.ids(syncedLists), "", domain.InboxListID, "nope")),
		Tags: p.tags(), Priority: pickFrom(p, domain.AllPriorities()), Pinned: p.one(3),
	}
	if p.one(2) {
		n.Content = "备注"
	}
	if p.one(2) {
		n.SectionID = some(p.pick(p.ids(syncedSections)))
	}
	if !p.one(3) {
		n.DueDate = some(p.day())
		n.DueTime = p.optTime()
	}
	if p.one(3) {
		n.Duration = some(pickFrom(p, []int{60, 1440}))
	}
	if p.one(3) {
		n.Reminders = some(p.reminders())
	}
	if p.one(3) {
		n.RepeatRule = some(pickFrom(p, propRules))
	}
	for range p.rng.IntN(3) {
		n.Subtasks = append(n.Subtasks, pickFrom(p, []string{"一", "二", "三"}))
	}
	return n
}

func (p *propWorld) habitEdit() HabitEdit {
	var e HabitEdit
	maybe := func() bool { return p.one(3) }
	if maybe() {
		e.Name = some(pickFrom(p, []string{"跑步", "早起", "喝水"}))
	}
	if maybe() {
		e.Emoji = some(domain.None[string]())
		if p.one(2) {
			e.Emoji = some(some("🏃"))
		}
	}
	if maybe() {
		e.GoalKind = some(pickFrom(p, domain.AllHabitGoalKinds()))
	}
	if maybe() {
		e.Goal = some(float64(1 + p.rng.IntN(10)))
	}
	if maybe() {
		e.Step = some(float64(1 + p.rng.IntN(3)))
	}
	if maybe() {
		e.Unit = some(pickFrom(p, []string{"", "杯", "公里"}))
	}
	if maybe() {
		e.Frequency = some(pickFrom(p, []domain.HabitFrequency{domain.HabitDaily(), domain.HabitWeekdays(2, 4), domain.HabitTimes(3)}))
	}
	if maybe() {
		e.Section = some(pickFrom(p, domain.AllHabitSections()))
	}
	if maybe() {
		e.Reminders = some(pickFrom(p, [][]int{nil, {480}, {1200, 420}}))
	}
	if maybe() {
		e.Archived = some(p.one(2))
	}
	return e
}

func (p *propWorld) countdownEdit() CountdownEdit {
	var e CountdownEdit
	maybe := func() bool { return p.one(3) }
	if maybe() {
		e.Title = some(pickFrom(p, []string{"过年", "纪念日", "考试"}))
	}
	if maybe() {
		e.Kind = some(pickFrom(p, domain.AllCountdownKinds()))
	}
	if maybe() {
		e.Date = some(p.day())
	}
	if maybe() {
		e.Lunar = some(p.one(2))
	}
	if maybe() {
		e.Repeats = some(pickFrom(p, domain.AllCountdownRepeats()))
	}
	if maybe() {
		e.Emoji = some(domain.None[string]())
		if p.one(2) {
			e.Emoji = some(some("🎉"))
		}
	}
	if maybe() {
		e.ShowInToday = some(p.one(2))
	}
	if maybe() {
		e.Reminders = some(pickFrom(p, [][]int{nil, {540}, {-1440 + 540, 540}}))
	}
	if maybe() {
		e.Pinned = some(p.one(2))
	}
	return e
}

// MARK: - The recorded writes

type propOp struct {
	name string
	run  func(p *propWorld) (RowDiff, error)
}

var propOps = []propOp{
	{"add task", func(p *propWorld) (RowDiff, error) { return diffOf(p.f.repo.AddTaskRecorded(ctx, p.newTask(), noID())) }},
	{"edit task", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.EditTaskRecorded(ctx, p.pick(p.ids(syncedTasks)), p.taskEdit())
	}},
	{"edit task", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.EditTaskRecorded(ctx, p.pick(p.ids(syncedTasks)), p.taskEdit())
	}},
	{"complete", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.f.repo.SetCompletedRecorded(ctx, p.pick(p.ids(syncedTasks)), !p.one(4)))
	}},
	{"skip", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.f.repo.SkipOccurrenceRecorded(ctx, p.pick(p.ids(syncedTasks))))
	}},
	{"trash", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.TrashTaskRecorded(ctx, p.pick(p.ids(syncedTasks)))
	}},
	{"untrash", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.RestoreTaskRecorded(ctx, p.pick(p.ids(syncedTasks)))
	}},
	{"add subtask", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.f.repo.AddChecklistItemRecorded(ctx, p.pick(p.ids(syncedTasks)), pickFrom(p, []string{"甲", "乙"}), p.one(3)))
	}},
	{"edit subtask", func(p *propWorld) (RowDiff, error) {
		var patch ChecklistItemPatch
		if p.one(2) {
			patch.Title = some(pickFrom(p, []string{"丙", "丁"}))
		}
		if p.one(2) {
			patch.Done = some(p.one(2))
		}
		if p.one(4) {
			patch.SortOrder = some(float64(p.rng.IntN(10)))
		}
		return p.f.repo.UpdateChecklistItemRecorded(ctx, p.pick(p.ids(syncedChecklist)), patch)
	}},
	{"delete subtask", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.DeleteChecklistItemRecorded(ctx, p.pick(p.ids(syncedChecklist)))
	}},
	{"add list", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.f.repo.AddListRecorded(ctx, pickFrom(p, []string{"学习", "家"}), some("📚"), domain.None[int64]()))
	}},
	{"edit list", func(p *propWorld) (RowDiff, error) {
		var patch ListPatch
		if p.one(2) {
			patch.Name = some(pickFrom(p, []string{"公司", "家里"}))
		}
		if p.one(2) {
			patch.Emoji = some(domain.None[string]())
		}
		if p.one(3) {
			patch.Color = some(some(int64(0xFF00AA00)))
		}
		return p.f.repo.UpdateListRecorded(ctx, p.pick(p.ids(syncedLists)), patch)
	}},
	{"delete list", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.DeleteListRecorded(ctx, p.pick(p.ids(syncedLists)))
	}},
	{"add section", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.f.repo.AddSectionRecorded(ctx, p.list(), "新分组"))
	}},
	{"rename section", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.UpdateSectionRecorded(ctx, p.pick(p.ids(syncedSections)), pickFrom(p, []string{"正在做", "完成"}))
	}},
	{"delete section", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.DeleteSectionRecorded(ctx, p.pick(p.ids(syncedSections)))
	}},
	{"add filter", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.f.repo.AddFilterRecorded(ctx, "新过滤器", `{"match":"any","conditions":[]}`))
	}},
	{"edit filter", func(p *propWorld) (RowDiff, error) {
		var patch FilterPatch
		if p.one(2) {
			patch.Name = some("很重要")
		}
		if p.one(2) {
			patch.Rule = some(`{"match":"all","conditions":[{"field":"priority","values":["high"]}]}`)
		}
		return p.f.repo.UpdateFilterRecorded(ctx, p.pick(p.ids(syncedFilters)), patch)
	}},
	{"delete filter", func(p *propWorld) (RowDiff, error) {
		return p.f.repo.DeleteFilterRecorded(ctx, p.pick(p.ids(syncedFilters)))
	}},
	{"check in", func(p *propWorld) (RowDiff, error) {
		amount := domain.None[float64]()
		if p.one(2) {
			amount = some(float64(1 + p.rng.IntN(3)))
		}
		return diffOf(p.eff.CheckInRecorded(ctx, p.pick(p.ids(syncedHabits)), p.checkinDay(), amount))
	}},
	{"set value", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.eff.SetCheckinValueRecorded(ctx, p.pick(p.ids(syncedHabits)), p.checkinDay(), float64(p.rng.IntN(10))))
	}},
	{"undo check-in", func(p *propWorld) (RowDiff, error) {
		return p.eff.UndoCheckinRecorded(ctx, p.pick(p.ids(syncedHabits)), p.checkinDay())
	}},
	{"add habit", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.eff.AddHabitRecorded(ctx, AddHabitArgs{Name: "新习惯", GoalKind: pickFrom(p, domain.AllHabitGoalKinds()),
			Goal: some(float64(1 + p.rng.IntN(5))), Frequency: domain.HabitWeekdays(1, 2), Section: domain.HabitEvening}))
	}},
	{"edit habit", func(p *propWorld) (RowDiff, error) {
		return p.eff.UpdateHabitRecorded(ctx, p.pick(p.ids(syncedHabits)), p.habitEdit())
	}},
	{"delete habit", func(p *propWorld) (RowDiff, error) {
		return p.eff.DeleteHabitRecorded(ctx, p.pick(p.ids(syncedHabits)))
	}},
	{"add countdown", func(p *propWorld) (RowDiff, error) {
		return diffOf(p.eff.AddCountdownRecorded(ctx, AddCountdownArgs{Title: "新倒数日", Date: p.day(), Reminders: []int{540}}, p.one(2)))
	}},
	{"edit countdown", func(p *propWorld) (RowDiff, error) {
		return p.eff.UpdateCountdownRecorded(ctx, p.pick(p.ids(syncedCountdowns)), p.countdownEdit())
	}},
	{"delete countdown", func(p *propWorld) (RowDiff, error) {
		return p.eff.DeleteCountdownRecorded(ctx, p.pick(p.ids(syncedCountdowns)))
	}},
}

// MARK: - Unrelated edits

// unrelatedEdit is a plain write the recorded ones don't know about: to a
// bystander, or a time zone on one of initialTasks (recorded into zones).
// It says what it did.
func (p *propWorld) unrelatedEdit(initialTasks []string, zones map[string]string) string {
	t, repo, eff := p.t, p.f.repo, p.eff
	task := pickFrom(p, []string{"B-T1", "B-T2"})
	switch p.rng.IntN(10) {
	case 0:
		must(t, repo.SetTitle(ctx, task, pickFrom(p, propNames)))
		return "(retitle " + task + ")"
	case 1:
		must(t, repo.SetPriority(ctx, task, pickFrom(p, domain.AllPriorities())))
		return "(priority " + task + ")"
	case 2:
		must(t, repo.SetDue(ctx, task, some(p.day()), p.optTime()))
		return "(date " + task + ")"
	case 3:
		id := addChecklistItem(t, repo, task, "旁观")
		p.bystanders[id] = true
		p.items = append(p.items, id)
		return "(subtask on " + task + ")"
	case 4:
		must(t, repo.UpdateChecklistItem(ctx, pickFrom(p, p.items), ChecklistItemPatch{Done: some(p.one(2))}))
		return "(tick a bystander subtask)"
	case 5:
		must(t, repo.UpdateList(ctx, "B-L", ListPatch{Name: some(pickFrom(p, []string{"旁观甲", "旁观乙"}))}))
		must(t, repo.UpdateSection(ctx, "B-S", SectionPatch{Name: some("其他" + pickFrom(p, []string{"一", "二"}))}))
		must(t, repo.UpdateFilter(ctx, "B-F", FilterPatch{Name: some("旁观" + pickFrom(p, []string{"一", "二"}))}))
		return "(rename the bystander list, section and filter)"
	case 6:
		must(t, eff.UpdateHabit(ctx, "B-H", func(h *domain.Habit) { h.Name = pickFrom(p, []string{"冥想", "静坐"}) }))
		day := p.checkinDay()
		checkIn(t, eff, "B-H", day, domain.None[float64]())
		p.bystanders[domain.HabitCheckinID("B-H", day)] = true
		return "(bystander habit)"
	case 7:
		must(t, eff.UpdateCountdown(ctx, "B-D", func(c *domain.Countdown) { c.Title = pickFrom(p, []string{"考试", "面试"}) }))
		return "(bystander countdown)"
	default:
		id := pickFrom(p, initialTasks)
		zone := pickFrom(p, propZones)
		must(t, repo.UpdateTask(ctx, id, func(t *domain.Task) { t.TimeZone = some(zone) }))
		zones[id] = zone
		return "(time zone of " + id + ")"
	}
}
