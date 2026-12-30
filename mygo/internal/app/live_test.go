package app

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// The tests' clock: Monday 7 December 2026, 9:41, in China.
var (
	testZone = time.FixedZone("CST", 8*3600)
	testNow  = time.Date(2026, 12, 7, 9, 41, 0, 0, testZone)
	today    = domain.NewDay(2026, 12, 7)
)

func clock() time.Time { return testNow }

// fixture is a shell over an in-memory database.
type fixture struct {
	t        *testing.T
	tt       *mui.Tester
	live     *Live
	db       *data.DB
	repo     *data.TaskRepo
	settings *data.LocalSettings
	// c is the window's.
	c *mui.Context
}

// newFixture opens the shell w×h over a database seeded by seed (nil for
// an empty one).
func newFixture(t *testing.T, w, h float32, dark bool, seed func(*testing.T, *data.TaskRepo)) *fixture {
	t.Helper()
	return newFixtureWith(t, fixtureOptions{w: w, h: h, dark: dark, seed: seed})
}

// fixtureOptions are newFixtureWith's.
type fixtureOptions struct {
	w, h float32
	dark bool
	seed func(*testing.T, *data.TaskRepo)
	// db is the database, nil for a new in-memory one; sync the sync
	// controller, nil for none.
	db   *data.DB
	sync *data.SyncController
	// options changes the shell's options (efficiency_test.go: the focus
	// timer).
	options func(*Options)
	// reminders and desktop are Options', nil for none; settings the
	// LocalSettings they share with the shell, nil for new ones.
	reminders *Reminders
	desktop   *Desktop
	settings  *data.LocalSettings
	// before runs in the view before the shell (back_test.go: what Escape
	// goes on to when the shell leaves it).
	before func()
}

// newFixtureWith opens the shell as main.go does: the settings read from
// the database first, feeding the repository's defaults.
func newFixtureWith(t *testing.T, o fixtureOptions) *fixture {
	t.Helper()
	db := o.db
	if db == nil {
		var err error
		db, err = data.InMemory()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
	}
	settings := o.settings
	if settings == nil {
		settings = data.NewLocalSettings(context.Background(), db)
	}
	repo := data.NewTaskRepo(db, data.TaskRepoOptions{Now: clock, Location: func() *time.Location { return testZone },
		Defaults: settings.DefaultsProvider()})
	if err := AdoptModules(context.Background(), db, settings); err != nil {
		t.Fatal(err)
	}
	if o.seed != nil {
		o.seed(t, repo)
	}
	f := &fixture{t: t, db: db, repo: repo, settings: settings}
	appearance := LoadAppearance(context.Background(), db)
	f.tt = mui.NewTesterWith(func() {
		f.c = mui.Current()
		if o.before != nil {
			o.before()
		}
		opts := Options{Now: clock, Location: testZone, Settings: settings, Appearance: appearance, Sync: o.sync,
			Version: "0.1.0", Reminders: o.reminders, Desktop: o.desktop}
		if o.options != nil {
			o.options(&opts)
		}
		f.live = Shell(db, repo, opts)
	}, o.w, o.h, mui.TesterOptions{Dark: o.dark, Now: testNow})
	t.Cleanup(f.tt.Close)
	f.tt.SetLocale("zh-Hans")
	f.tt.SetRegion(i18n.RegionFor("zh-CN"))
	f.settle()
	return f
}

// settle lets the database's goroutine finish and the window take in what
// it posted.
func (f *fixture) settle() {
	for range 10 {
		f.live.Wait()
		f.tt.Frame()
		f.live.Wait()
		if !f.tt.FrameRequested() {
			f.live.Wait()
			f.tt.Frame()
			return
		}
	}
}

func (f *fixture) click(s string) {
	f.t.Helper()
	if err := f.tt.Click(s); err != nil {
		f.t.Fatalf("click %q: %v", s, err)
	}
	f.settle()
}

func (f *fixture) rightClick(s string) {
	f.t.Helper()
	if err := f.tt.RightClick(s); err != nil {
		f.t.Fatalf("right click %q: %v", s, err)
	}
	f.tt.Frame()
}

// rightClickItem right-clicks the sidebar's item named name.
func (f *fixture) rightClickItem(name string) {
	f.t.Helper()
	it, ok := f.tt.AccessByRole(mui.RoleTreeItem, name)
	if !ok {
		f.t.Fatalf("no sidebar item %q", name)
	}
	f.tt.RightClickAt(mui.Point{X: it.Bounds.X + it.Bounds.W/2, Y: it.Bounds.Y + it.Bounds.H/2})
	f.tt.Frame()
}

// noRow checks no task row named title shows.
func (f *fixture) noRow(title string) {
	f.t.Helper()
	if _, ok := f.tt.AccessByRole(mui.RoleListItem, title); ok {
		f.t.Errorf("the row %q is showing", title)
	}
}

func (f *fixture) choose(path ...string) {
	f.t.Helper()
	if err := f.tt.ChooseMenuItem(path...); err != nil {
		f.t.Fatalf("menu %v: %v (showing %v)", path, err, f.tt.Menu())
	}
	f.settle()
}

// typeIn types text into the field labelled label and presses Return.
func (f *fixture) typeIn(label, text string) {
	f.t.Helper()
	if err := f.tt.Focus(label); err != nil {
		f.t.Fatalf("focus %q: %v", label, err)
	}
	f.tt.Type(text)
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
}

func (f *fixture) has(texts ...string) {
	f.t.Helper()
	for _, s := range texts {
		if !f.tt.HasText(s) {
			f.t.Errorf("%q isn't showing", s)
		}
	}
}

func (f *fixture) hasNot(texts ...string) {
	f.t.Helper()
	for _, s := range texts {
		if f.tt.HasText(s) {
			f.t.Errorf("%q is showing", s)
		}
	}
}

// task reads a task from the database.
func (f *fixture) task(id string) domain.Task {
	f.t.Helper()
	t, err := f.repo.GetTask(context.Background(), id)
	if err != nil || !t.OK {
		f.t.Fatalf("task %s: %v", id, err)
	}
	return t.V
}

// tasks reads every task.
func (f *fixture) tasks() []domain.Task {
	f.t.Helper()
	d, err := f.db.ReadTaskData(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return d.Tasks
}

func (f *fixture) titled(title string) (domain.Task, bool) {
	for _, t := range f.tasks() {
		if t.Title == title {
			return t, true
		}
	}
	return domain.Task{}, false
}

func (l *Live) sidebarForTest() ui.SidebarData { return mui.Untrack(l.sidebar) }

// badge is the count beside a sidebar item, "" for none.
func (f *fixture) badge(id string) string {
	it, _ := f.live.sidebarForTest().Find(id)
	return it.Badge
}

func (f *fixture) clean() {
	f.t.Helper()
	if u := f.tt.Untracked(); len(u) > 0 {
		f.t.Errorf("untracked reads:\n%s", strings.Join(u, "\n"))
	}
	if e := f.tt.StaticEffects(); len(e) > 0 {
		f.t.Errorf("static effects:\n%s", strings.Join(e, "\n"))
	}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// seedScreens is the data of the screenshots: the demo's lists and tasks
// (internal/ui/demo.go), in the database.
func seedScreens(t *testing.T, r *data.TaskRepo) {
	ctx := context.Background()
	id := must[string](t)
	for _, l := range []struct {
		id, name, icon string
		color          int64
	}{
		{"work", "工作", "💼", 0},
		{"life", "生活", "🏠", 0},
		{"shop", "购物", "🛒", 0},
		{"read", "读书", "📚", 0},
		{"fit", "健身", "sf:figure.run", 0xFFFF9500},
	} {
		color := domain.None[int64]()
		if l.color != 0 {
			color = domain.Some(l.color)
		}
		id(r.AddList(ctx, l.name, domain.Some(l.icon), color, domain.Some(l.id)))
	}
	day := func(n int) domain.Opt[domain.Day] { return domain.Some(today.AddDays(n)) }
	at := func(h, m int) domain.Opt[int] { return domain.Some(h*60 + m) }
	add := func(a data.AddTaskArgs) string {
		if a.Reminders == nil {
			a.Reminders = data.NewTaskReminders(a.DueDate, a.DueTime, domain.StandardTaskDefaults())
		}
		return id(r.AddTask(ctx, a))
	}
	add(data.AddTaskArgs{ID: domain.Some("t01"), Title: "整理家里的旧衣服", ListID: "life", DueDate: day(-12)})
	add(data.AddTaskArgs{ID: domain.Some("t02"), Title: "申报个税专项扣除", ListID: "work", DueDate: day(-9)})
	add(data.AddTaskArgs{ID: domain.Some("t03"), Title: "评审设计稿的第二版", ListID: "work", DueDate: day(-2), Priority: domain.PriorityHigh, Tags: []string{"工作"}})
	add(data.AddTaskArgs{ID: domain.Some("t04"), Title: "报销十一月的差旅费", ListID: "work", DueDate: day(-1), Priority: domain.PriorityMedium,
		Tags: []string{"财务"}, Reminders: []int{540}})
	add(data.AddTaskArgs{ID: domain.Some("t05"), Title: "官网改版上线", ListID: "work", DueDate: day(-2), Duration: domain.Some(5 * 1440),
		Priority: domain.PriorityMedium, Tags: []string{"工作"}})
	add(data.AddTaskArgs{ID: domain.Some("t06"), Title: "给阳台的花浇水", ListID: "life", DueDate: day(0), RepeatRule: domain.Some(domain.DailyRule().String())})
	add(data.AddTaskArgs{ID: domain.Some("t07"), Title: "部门周会", ListID: "work", DueDate: day(0), DueTime: at(10, 0), Duration: domain.Some(60),
		Priority: domain.PriorityMedium, RepeatRule: domain.Some(domain.WeeklyRule().String())})
	add(data.AddTaskArgs{ID: domain.Some("t08"), Title: "写第四季度工作总结", ListID: "work", DueDate: day(0), DueTime: at(15, 0),
		Priority: domain.PriorityHigh, Tags: []string{"工作"}, Reminders: []int{-30}})
	if err := r.SetContent(ctx, "t08", "重点写两个上线的项目和明年的计划，周五前发给主管。"); err != nil {
		t.Fatal(err)
	}
	for i, title := range []string{"列出今年上线的项目", "收集各项目的数据", "写问题和教训", "写明年的计划", "请同事看一遍"} {
		item := id(r.AddChecklistItem(ctx, "t08", title))
		if i < 2 {
			if err := r.UpdateChecklistItem(ctx, item, data.ChecklistItemPatch{Done: domain.Some(true)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(data.AddTaskArgs{ID: domain.Some("t09"), Title: "超市：牛奶、鸡蛋、面包", ListID: "shop", DueDate: day(0), DueTime: at(19, 0)})
	for i, title := range []string{"牛奶", "鸡蛋", "面包"} {
		item := id(r.AddChecklistItem(ctx, "t09", title))
		if i == 0 {
			if err := r.UpdateChecklistItem(ctx, item, data.ChecklistItemPatch{Done: domain.Some(true)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(data.AddTaskArgs{ID: domain.Some("t10"), Title: "订周末去杭州的高铁票", DueDate: day(1), Tags: []string{"出行"}})
	add(data.AddTaskArgs{ID: domain.Some("t11"), Title: "读完《置身事内》", ListID: "read", DueDate: day(3)})
	add(data.AddTaskArgs{ID: domain.Some("t12"), Title: "预约体检"})
	add(data.AddTaskArgs{ID: domain.Some("t13"), Title: "跑步 5 公里", ListID: "fit", DueDate: day(1), DueTime: at(7, 0),
		RepeatRule: domain.Some(domain.WeeklyRule().String())})
	add(data.AddTaskArgs{ID: domain.Some("t14"), Title: "买猫粮", ListID: "shop", Tags: []string{"家"}})
	add(data.AddTaskArgs{ID: domain.Some("t15"), Title: "交物业费", ListID: "life", DueDate: day(0)})
	if _, err := r.SetCompleted(ctx, "t15", true); err != nil {
		t.Fatal(err)
	}
	add(data.AddTaskArgs{ID: domain.Some("t16"), Title: "旧的会议纪要", ListID: "work"})
	if err := r.TrashTask(ctx, "t16"); err != nil {
		t.Fatal(err)
	}
	id(r.AddFilter(ctx, "本周的重要工作",
		`{"match":"all","conditions":[{"field":"list","values":["work"]},{"field":"date","values":["thisWeek"]}]}`, domain.Some("week-work")))
}

func TestSidebarCountsFollowTheDatabase(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	// 今天: two overdue... every open task due by today.
	if got := f.badge("smart:today"); got != "9" {
		t.Errorf("今天 shows %q", got)
	}
	if got := f.badge("smart:inbox"); got != "2" {
		t.Errorf("收集箱 shows %q", got)
	}
	if got := f.badge("list:work"); got != "6" {
		t.Errorf("工作 shows %q", got)
	}
	if got := f.badge("tag:工作"); got != "3" {
		t.Errorf("#工作 shows %q", got)
	}
	f.has("今天", "明天", "最近7天", "收集箱", "工作", "健身", "本周的重要工作", "出行", "家", "已完成", "垃圾桶", "登录以同步")
	f.clean()

	// A write the screens didn't make (as sync's) shows up.
	ctx := context.Background()
	if _, err := f.repo.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("x1"), Title: "从别处来的任务", DueDate: domain.Some(today)}); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if got := f.badge("smart:today"); got != "10" {
		t.Errorf("今天 shows %q after a task was added", got)
	}
	f.has("从别处来的任务")
	if err := f.repo.MoveToList(ctx, "x1", "read"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.AddList(ctx, "旅行", domain.Some("✈️"), domain.None[int64](), domain.Some("trip")); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if got := f.badge("list:read"); got != "2" {
		t.Errorf("读书 shows %q", got)
	}
	f.has("旅行")
}

func TestQuickAdd(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	// In 今天: due today, in the inbox.
	f.typeIn("添加任务", "买菜")
	got, ok := f.titled("买菜")
	if !ok {
		t.Fatal("买菜 wasn't added")
	}
	if got.DueDate != domain.Some(today) || got.ListID != domain.InboxListID {
		t.Errorf("买菜: due %v in %q", got.DueDate, got.ListID)
	}
	// It opens beside the list.
	f.has("买菜")
	if f.live.selected.Peek() != got.ID {
		t.Errorf("the new task isn't open: %q", f.live.selected.Peek())
	}

	// In 工作: in the list, with what the text says.
	f.click("工作")
	f.typeIn("添加任务", "开会 明天 下午3点 #标签 !高")
	got, ok = f.titled("开会")
	if !ok {
		t.Fatalf("开会 wasn't added: %v", f.tasks())
	}
	if got.ListID != "work" || got.DueDate != domain.Some(today.AddDays(1)) || got.DueTime != domain.Some(15*60) ||
		!slices.Equal(got.Tags, []string{"标签"}) || got.Priority != domain.PriorityHigh {
		t.Errorf("开会: %+v", got)
	}
	// A task with a time gets the default reminder (准时).
	if !slices.Equal(got.Reminders, []int{0}) {
		t.Errorf("开会's reminders: %v", got.Reminders)
	}
	f.has("开会", "#标签")

	// In 今天, one dated another day says where it went.
	f.click("今天")
	f.typeIn("添加任务", "交房租 后天")
	f.has("已添加到后天")
	f.clean()
}

func TestQuickAddTintsWhatItRecognises(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	p := f.live.preview("开会 明天 下午3点 #标签 !高")
	// Rune offsets: 明天 is runes 3–5.
	if len(p.Marks) == 0 || p.Marks[0].Start != 3 || p.Marks[0].End != 5 {
		t.Errorf("marks: %v", p.Marks)
	}
	if p.Chip != "明天, 下午3:00" {
		t.Errorf("chip: %q", p.Chip)
	}
	if p := f.live.preview("浇花 每天"); !p.Repeats || !strings.Contains(p.Chip, "每天") {
		t.Errorf("repeat chip: %+v", p)
	}
}

func TestTickingARepeatingTask(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	before := len(f.tasks())
	f.click("给阳台的花浇水")
	// The open task's check.
	f.clickControl("完成")
	moved := f.task("t06")
	if moved.Status != domain.TaskStatusOpen || moved.DueDate != domain.Some(today.AddDays(1)) {
		t.Errorf("t06 after ticking: %v, due %v", moved.Status, moved.DueDate)
	}
	if n := len(f.tasks()); n != before+1 {
		t.Errorf("%d tasks after ticking, %d before: no finished copy", n, before)
	}
	var copies int
	for _, x := range f.tasks() {
		if x.Title == "给阳台的花浇水" && x.Status == domain.TaskStatusDone {
			copies++
		}
	}
	if copies != 1 {
		t.Errorf("%d finished copies", copies)
	}
	f.has("已完成，下次：明天")
	// 撤销 puts it back.
	f.click("撤销")
	if back := f.task("t06"); back.DueDate != domain.Some(today) {
		t.Errorf("t06 after undo: due %v", back.DueDate)
	}
}

func TestCheckboxCompletesThroughTheRow(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("整理家里的旧衣服")
	// The open task's check, in the detail.
	if err := f.tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if got := f.task("t01"); got.Status != domain.TaskStatusDone {
		t.Errorf("t01 is %v", got.Status)
	}
	if got := f.badge("smart:today"); got != "8" {
		t.Errorf("今天 shows %q", got)
	}
}

func TestDetailEditsWriteThrough(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("收集箱")
	f.click("预约体检")
	f.has("无优先级", "收集箱")

	// Title, on Return.
	if err := f.tt.Focus("标题"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("预约年度体检")
	f.tt.Key(0, mui.KeyEnter)
	f.settle()
	if got := f.task("t12"); got.Title != "预约年度体检" {
		t.Errorf("title: %q", got.Title)
	}
	// Notes, after a pause.
	if err := f.tt.Focus("描述"); err != nil {
		t.Fatal(err)
	}
	f.tt.Type("空腹去")
	f.tt.Advance(500 * time.Millisecond)
	f.settle()
	if got := f.task("t12"); got.Content != "空腹去" {
		t.Errorf("notes: %q", got.Content)
	}
	// Priority and list, from their menus.
	f.clickControl("优先级")
	f.choose("高优先级")
	if got := f.task("t12"); got.Priority != domain.PriorityHigh {
		t.Errorf("priority: %v", got.Priority)
	}
	f.clickControl("清单")
	f.choose("📚 读书")
	if got := f.task("t12"); got.ListID != "read" {
		t.Errorf("list: %q", got.ListID)
	}
	// The date: the popover, 明天, 确定.
	f.click("日期")
	f.has("下周一", "下个月", "时间", "提醒", "重复", "清除", "确定")
	f.clickControl("明天")
	f.click("确定")
	got := f.task("t12")
	if got.DueDate != domain.Some(today.AddDays(1)) || got.DueTime.OK {
		t.Errorf("date: %v %v", got.DueDate, got.DueTime)
	}
	f.has("明天")
	// A time and a repeat.
	f.click("日期")
	f.clickControl("时间")
	f.clickControl("重复")
	f.choose("每天")
	f.click("确定")
	got = f.task("t12")
	if got.DueTime != domain.Some(9*60) || got.RepeatRule != domain.Some(domain.DailyRule().String()) ||
		!slices.Equal(got.Reminders, []int{0}) {
		t.Errorf("schedule: time %v, repeat %v, reminders %v", got.DueTime, got.RepeatRule, got.Reminders)
	}
	f.has("明天, 上午9:00", "每天", "准时")
	// 清除.
	f.click("日期")
	f.click("清除")
	if got := f.task("t12"); got.DueDate.OK || got.RepeatRule.OK || len(got.Reminders) > 0 {
		t.Errorf("cleared: %+v", got)
	}
	f.has("设置日期")

	// Tags: 添加标签 takes several at once (detail_tags_test.go); × takes one off.
	f.click("添加标签")
	f.typeIn("标签名称，多个用空格隔开", "体检 健康")
	if got := f.task("t12"); !slices.Equal(got.Tags, []string{"体检", "健康"}) {
		t.Errorf("tags: %v", got.Tags)
	}
	f.click("标签 健康")
	f.click("标签 体检")
	if got := f.task("t12"); len(got.Tags) != 0 {
		t.Errorf("tags after removing: %v", got.Tags)
	}

	// Subtasks: add, tick, rename, delete.
	f.typeIn("添加子任务", "带身份证")
	f.typeIn("添加子任务", "带体检单")
	f.has("子任务 0/2")
	if err := f.tt.Click("带身份证"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	items := f.checklist("t12")
	if len(items) != 2 || !items[0].Done {
		t.Fatalf("subtasks after ticking: %+v", items)
	}
	f.has("子任务 1/2")
	f.live.renameSubtask("t12", items[1].ID, "带上次的体检单")
	f.settle()
	f.has("带上次的体检单")
	f.live.deleteSubtask("t12", items[0].ID)
	f.settle()
	if items := f.checklist("t12"); len(items) != 1 || items[0].Title != "带上次的体检单" {
		t.Errorf("subtasks after deleting: %+v", items)
	}
	// 置顶.
	f.clickControl("置顶")
	if got := f.task("t12"); !got.PinnedAt.OK {
		t.Error("not pinned")
	}
	f.clean()
}

func (f *fixture) checklist(taskID string) []domain.ChecklistItem {
	f.t.Helper()
	d, err := f.db.ReadTaskData(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	var out []domain.ChecklistItem
	for _, it := range d.ChecklistItems {
		if it.TaskID == taskID {
			out = append(out, it)
		}
	}
	return out
}

// clickControl clicks the last element named name (a control rather than
// the text beside it).
func (f *fixture) clickControl(name string) {
	f.t.Helper()
	var last mui.AccessInfo
	found := false
	for _, a := range f.tt.AccessAll() {
		if a.Name == name {
			last, found = a, true
		}
	}
	if !found {
		f.t.Fatalf("no element named %q", name)
	}
	f.tt.ClickAt(mui.Point{X: last.Bounds.X + last.Bounds.W/2, Y: last.Bounds.Y + last.Bounds.H/2})
	f.settle()
}

func TestTrashAndRestore(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.rightClick("官网改版上线")
	f.choose("删除")
	if got := f.task("t05"); !got.TrashedAt.OK {
		t.Fatal("t05 isn't in the trash")
	}
	f.has("已删除“官网改版上线”")
	f.noRow("官网改版上线")
	f.click("撤销")
	if got := f.task("t05"); got.TrashedAt.OK {
		t.Fatal("撤销 didn't restore t05")
	}
	f.has("官网改版上线")

	// Delete it again; in 垃圾桶 it opens read-only, with 恢复.
	f.rightClick("官网改版上线")
	f.choose("删除")
	f.click("垃圾桶")
	f.has("官网改版上线", "旧的会议纪要", "垃圾桶里的任务可以恢复；清空后无法找回。")
	f.click("官网改版上线")
	f.has("这个任务在垃圾桶里", "永久删除")
	f.click("恢复")
	if got := f.task("t05"); got.TrashedAt.OK {
		t.Fatal("恢复 didn't restore t05")
	}
	f.noRow("官网改版上线")
	f.hasNot("这个任务在垃圾桶里")

	// 永久删除 from the menu, then 清空 after asking.
	f.rightClick("旧的会议纪要")
	f.choose("永久删除")
	if g, _ := f.repo.GetTask(context.Background(), "t16"); g.OK && !g.V.DeletedAt.OK {
		t.Error("t16 wasn't deleted")
	}
	f.click("工作")
	f.rightClick("申报个税专项扣除")
	f.choose("删除")
	f.click("垃圾桶")
	f.click("清空")
	f.has("清空垃圾桶？", "垃圾桶里的任务会被永久删除，无法恢复。")
	f.clickControl("清空")
	f.has("垃圾桶是空的")
	f.clean()
}

func TestListsAddRenameDelete(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.has("用清单把任务分类，比如“工作”“购物”")
	f.click("添加清单")
	f.has("添加清单", "清单名称", "符号", "Emoji", "颜色", "符号图标和没有图标时的默认图标用这个颜色，日历里的任务也用这个颜色。")
	f.typeIn("清单名称", "旅行")
	d, _ := f.db.ReadTaskData(context.Background())
	if len(d.Lists) != 1 || d.Lists[0].Name != "旅行" || d.Lists[0].Emoji != domain.Some("📋") {
		t.Fatalf("lists: %+v", d.Lists)
	}
	id := d.Lists[0].ID
	// It shows, chosen.
	if f.live.current.Peek() != "list:"+id {
		t.Errorf("showing %q", f.live.current.Peek())
	}
	f.hasNot("用清单把任务分类，比如“工作”“购物”")

	// 编辑清单: another name, a symbol and a colour.
	f.rightClickItem("旅行")
	f.choose("编辑清单")
	f.has("编辑清单")
	f.clickControl("符号")
	f.clickControl("出行")
	f.clickControl("airplane")
	if err := f.tt.Focus("清单名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("出差")
	f.clickControl("完成")
	d, _ = f.db.ReadTaskData(context.Background())
	if d.Lists[0].Name != "出差" || d.Lists[0].Emoji != domain.Some("sf:airplane") {
		t.Errorf("after editing: %+v", d.Lists[0])
	}
	f.has("出差")

	// A task in it, then 删除清单: the task goes to the trash.
	f.typeIn("添加任务", "订酒店")
	f.rightClickItem("出差")
	f.choose("删除清单")
	f.has("删除清单“出差”？", "清单里的任务会移到垃圾桶，可以从那里恢复。")
	f.clickControl("删除")
	d, _ = f.db.ReadTaskData(context.Background())
	if len(d.Lists) != 0 {
		t.Errorf("lists after deleting: %+v", d.Lists)
	}
	if got, ok := f.titled("订酒店"); !ok || !got.TrashedAt.OK {
		t.Errorf("订酒店 after deleting its list: %+v", got)
	}
	if f.live.current.Peek() != "smart:inbox" {
		t.Errorf("showing %q after deleting the list", f.live.current.Peek())
	}
	f.clean()
}

// A colour of one's own for a list: kept with it, opaque, and the list's
// tasks take it on the calendar.
func TestListTakesAColourOfOnesOwn(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.rightClickItem("工作")
	f.choose("编辑清单")
	f.clickControl("自定义颜色")
	if err := f.tt.Focus("颜色代码"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("#8A2BE2")
	f.settle()
	f.tt.KeyPress(0, mui.KeyEnter) // puts the sliders away
	f.settle()
	f.hasNot("饱和度")
	f.clickControl("完成")
	d, _ := f.db.ReadTaskData(context.Background())
	i := slices.IndexFunc(d.Lists, func(l domain.TaskList) bool { return l.Name == "工作" })
	if i < 0 || d.Lists[i].Color != domain.Some[int64](0xFF8A2BE2) {
		t.Fatalf("lists: %+v", d.Lists)
	}
	f.openCalendar()
	bars := f.bars("t07") // 部门周会, in 工作
	if len(bars) == 0 || bars[0].Tint != ui.ARGB(0xFF8A2BE2) {
		t.Errorf("on the calendar: %+v", bars)
	}
	f.clean()
}

func TestSearch(t *testing.T) {
	inlineSearch(t)
	f := newFixture(t, 1280, 800, false, seedScreens)
	// By pinyin: zongjie finds 总结.
	f.typeIn("搜索", "zongjie")
	f.has("任务", "写第四季度工作总结")
	f.hasNot("今天, 周一")
	// Lists and tags by name.
	if err := f.tt.Focus("搜索"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("工作")
	f.settle()
	f.has("清单", "过滤器", "标签", "本周的重要工作")
	// A result opens where the task lives.
	f.click("评审设计稿的第二版")
	if f.live.selected.Peek() != "t03" {
		t.Errorf("open: %q", f.live.selected.Peek())
	}
	f.has("评审设计稿的第二版", "已过期")
	if f.live.search.Peek() != "" {
		t.Error("the field wasn't cleared")
	}
	// Nothing found.
	f.typeIn("搜索", "火星")
	f.has("没有找到“火星”", "垃圾桶里的任务不在搜索范围内")
	f.clean()
}

func TestViewOptions(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("工作")
	f.clickControl("显示选项")
	f.choose("分组：自定义", "按优先级")
	f.has("高优先级", "中优先级")
	f.clickControl("显示选项")
	f.choose("显示已完成")
	f.click("生活")
	f.has("已完成")
	f.click("工作")
	f.hasNot("已完成 1")
	f.clean()
}

func TestPhoneSearchTab(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	// 日历 is a tab; 效率 comes with its modules.
	f.has("日历")
	f.hasNot("效率")
	f.click("搜索")
	f.typeIn("任务、清单、标签和过滤器", "gaotie")
	f.has("订周末去杭州的高铁票")
	f.click("订周末去杭州的高铁票")
	f.has("子任务", "创建于 今天 上午9:41")
}

// Goldens: the shell over the screenshots' data.

func TestGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
	}{
		{"live-1280-light", 1280, 800, false},
		{"live-1280-dark", 1280, 800, true},
		{"live-390-light", 390, 844, false},
	} {
		f := newFixture(t, c.w, c.h, c.dark, seedScreens)
		// Wide, a task open beside the list; a phone opens on 今天.
		if c.w >= 1000 {
			f.click("写第四季度工作总结")
		}
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}

	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("写第四季度工作总结")
	f.click("日期")
	golden.Match(t, f.tt, "testdata/live-date-picker.png")

	was := ui.SetMacLook(false) // the field in the sidebar (mac_search.go)
	f = newFixture(t, 1280, 800, false, seedScreens)
	f.typeIn("搜索", "gongzuo")
	golden.Match(t, f.tt, "testdata/live-search.png")
	ui.SetMacLook(was)
}
