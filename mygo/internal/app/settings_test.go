package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// tab clicks a tab of 设置.
func (f *fixture) tab(title string) {
	f.t.Helper()
	tab, ok := f.tt.AccessByRole(mui.RoleTab, title)
	if !ok {
		f.t.Fatalf("no tab %q", title)
	}
	f.tt.ClickAt(tab.Bounds.Center())
	f.settle()
}

// pick chooses option in the pop-up labelled label.
func (f *fixture) pick(label, option string) {
	f.t.Helper()
	sel, ok := f.tt.AccessByRole(mui.RolePopUpButton, label)
	if !ok {
		sel, ok = f.tt.AccessByRole(mui.RoleComboBox, label)
	}
	if !ok {
		f.clickControl(label)
	} else {
		f.tt.ClickAt(sel.Bounds.Center())
		f.settle()
	}
	// The options show last, over the rest.
	f.clickControl(option)
}

// count is how many times text shows.
func (f *fixture) count(text string) int {
	n := 0
	for _, s := range f.tt.Texts() {
		if s == text {
			n++
		}
	}
	return n
}

// openSettings opens 设置 as Ctrl+, does.
func (f *fixture) openSettings() {
	f.tt.Key(mui.Cmd, mui.KeyComma)
	f.settle()
}

func TestViewOptionsSurviveARestart(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.click("工作")
	f.clickControl("显示选项")
	f.choose("分组：自定义", "按优先级")
	f.clickControl("显示选项")
	f.choose("排序：自定义", "按标题")
	// 生活 has a task done: 已完成 shows under the list (and in the
	// sidebar).
	f.click("生活")
	shown := f.count("已完成")
	f.clickControl("显示选项")
	f.choose("显示已完成")
	if n := f.count("已完成"); n >= shown {
		t.Errorf("hidden: 已完成 shows %d times, %d before", n, shown)
	}
	if p := f.settings.ViewPrefs(domain.ListView("work")); p.Grouping != domain.Some(domain.TaskGroupingPriority) ||
		p.Sort != domain.Some(domain.TaskSortTitle) {
		t.Errorf("stored: %+v", p)
	}

	// The window again, over the same database: 显示已完成 is for the
	// session (as the Swift version's), the rest is kept.
	g := newFixtureWith(t, fixtureOptions{w: 1280, h: 800, db: f.db})
	g.click("生活")
	if n := g.count("已完成"); n != shown {
		t.Errorf("after a restart: 已完成 shows %d times, %d before", n, shown)
	}
	g.click("工作")
	g.has("高优先级", "中优先级")
	g.clickControl("显示选项")
	if !slices.Contains(g.tt.Menu(), "排序：标题") {
		t.Errorf("menu: %q", g.tt.Menu())
	}
	g.tt.Key(0, mui.KeyEscape)
	g.clean()
}

func TestTaskDefaultsApplyToQuickAdd(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.openSettings()
	f.has("设置", "外观")
	f.tab("任务")
	f.has("新任务的默认提醒", "有时间的任务", "全天任务", "快速添加、日期对话框和在日历里拖动时，任务新有了日期或时间，就带上这里的提醒。")
	f.pick("有时间的任务", "提前30分钟")
	f.pick("全天任务", "无")
	if d := f.settings.Settings().Defaults; !slices.Equal(d.TimedReminders, []int{-30}) || len(d.AllDayReminders) != 0 {
		t.Fatalf("defaults: %+v", d)
	}
	f.click("完成")
	f.typeIn("添加任务", "开会 明天下午3点")
	task, ok := f.titled("开会")
	if !ok {
		t.Fatalf("no task: %+v", f.tasks())
	}
	if !slices.Equal(task.Reminders, []int{-30}) {
		t.Errorf("reminders %v", task.Reminders)
	}
	f.typeIn("添加任务", "交房租 明天")
	task, _ = f.titled("交房租")
	if len(task.Reminders) != 0 {
		t.Errorf("all day: reminders %v", task.Reminders)
	}
	// Kept for the next start.
	if d := data.NewLocalSettings(context.Background(), f.db).Settings().Defaults; !slices.Equal(d.TimedReminders, []int{-30}) {
		t.Errorf("stored: %+v", d)
	}

	// 稍后提醒.
	f.openSettings()
	f.tab("通知")
	f.pick("稍后提醒", "30分钟后")
	if m := f.settings.Settings().SnoozeMinutes; m != 30 {
		t.Errorf("snooze %d", m)
	}
	f.clean()
}

func TestAppearance(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	dark := func(f *fixture) bool { return mui.Untrack(f.c.Theme).Dark }
	if dark(f) {
		t.Fatal("dark to begin with")
	}
	f.openSettings()
	f.pick("外观", "深色")
	if !dark(f) {
		t.Error("深色 isn't dark")
	}
	if got := LoadAppearance(context.Background(), f.db); got != ui.AppearanceDark {
		t.Errorf("stored %q", got)
	}
	// It stays dark in a light system.
	f.tt.SetDark(false)
	if !dark(f) {
		t.Error("深色 follows the system")
	}
	// The window again opens dark.
	g := newFixtureWith(t, fixtureOptions{w: 1280, h: 800, db: f.db})
	if !dark(g) {
		t.Error("not dark after a restart")
	}
	f.pick("外观", "浅色")
	f.tt.SetDark(true)
	if dark(f) {
		t.Error("浅色 is dark")
	}
	f.pick("外观", "跟随系统")
	f.tt.SetDark(false)
	if dark(f) {
		t.Error("跟随系统 is dark in a light system")
	}
	f.tt.SetDark(true)
	if !dark(f) {
		t.Error("跟随系统 is light in a dark system")
	}
	if got, _ := f.db.GetValue(context.Background(), KeyAppearance); got.OK {
		t.Errorf("跟随系统 stored %q", got.V)
	}
	f.clean()
}

func TestAbout(t *testing.T) {
	f := newFixture(t, 1280, 800, false, nil)
	f.openSettings()
	f.tab("关于")
	f.has("OpenTodo", "版本 0.1.0", "开源协议", "AGPL-3.0", "源代码", "github.com/kadaliao/opentodo",
		"OpenTodo 是开源软件，按 GNU Affero 通用公共许可证第 3 版发布。")
	f.click("github.com/kadaliao/opentodo")
	if got := f.tt.OpenedURLs(); !slices.Contains(got, "https://github.com/kadaliao/opentodo") {
		t.Errorf("opened %q", got)
	}
	// 功能模块 lists the modules with a screen.
	f.tab("通用")
	f.has("功能模块", "习惯", "倒数日")
	f.clean()
}

// sheet is 设置's panel on a desktop; false while it is closed.
func (f *fixture) sheet() (mui.Rect, bool) {
	d, ok := f.tt.AccessByRole(mui.RoleDialog, "设置")
	return d.Bounds, ok
}

// 设置 keeps its size, so that its tabs stay where they are as they are
// gone through (issue #18), also in a window it hardly fits.
func TestSettingsKeepsItsSize(t *testing.T) {
	for _, size := range [][2]float32{{1280, 800}, {700, 480}} {
		f, _ := previewFixture(t, size[0], size[1], false)
		f.openSettings()
		first, ok := f.sheet()
		if !ok {
			t.Fatalf("%v: 设置 isn't open", size)
		}
		if want := min(600, size[1]-48); first.H != want || first.Y < 0 || first.Y+first.H > size[1] {
			t.Errorf("%v: the sheet is at %+v, want it %v high in the window", size, first, want)
		}
		titles := []string{"通用", "任务", "通知", "AI 助手", "账号", "关于"}
		// controls are where the tabs and 完成 are.
		controls := func() []mui.Rect {
			var out []mui.Rect
			for _, title := range titles {
				tab, _ := f.tt.AccessByRole(mui.RoleTab, title)
				out = append(out, tab.Bounds)
			}
			done, _ := f.tt.AccessByRole(mui.RoleButton, "完成")
			return append(out, done.Bounds)
		}
		before := controls()
		if done := before[len(before)-1]; done.H <= 0 || done.Y+done.H > first.Y+first.H {
			t.Errorf("%v: 完成 is at %+v, the sheet at %+v", size, done, first)
		}
		for _, title := range titles {
			f.tab(title)
			if at, _ := f.sheet(); at != first {
				t.Errorf("%v: on %s the sheet is at %+v, %+v before", size, title, at, first)
			}
			if at := controls(); !slices.Equal(at, before) {
				t.Errorf("%v: on %s the tabs and 完成 are at %+v, %+v before", size, title, at, before)
			}
		}
		f.clean()
	}
}

// A tab opens at its top, wherever the one before was scrolled to.
func TestSettingsTabsOpenAtTheTop(t *testing.T) {
	f, _ := previewFixture(t, 700, 480, false)
	f.openSettings()
	sheet, _ := f.sheet()
	// Both are higher than the sheet here; label is on top of each.
	label := map[string]string{"通用": "外观", "AI 助手": "使用 AI 助手"}
	at := func(tab string) mui.Rect {
		t.Helper()
		r, ok := f.tt.Find(label[tab])
		if !ok {
			t.Fatalf("%s: no %q", tab, label[tab])
		}
		return r
	}
	top := map[string]mui.Rect{}
	for tab := range label {
		f.tab(tab)
		top[tab] = at(tab)
	}
	for from, to := range map[string]string{"通用": "AI 助手", "AI 助手": "通用"} {
		f.tab(from)
		f.tt.Scroll(sheet.Center(), 0, 2000)
		f.tt.Advance(time.Second)
		f.settle()
		if at(from) == top[from] {
			t.Fatalf("%s doesn't scroll", from)
		}
		f.tab(to)
		if got := at(to); got != top[to] {
			t.Errorf("%s after %s scrolled down: %s at %+v, %+v at the top", to, from, label[to], got, top[to])
		}
	}
	f.clean()
}

// A press outside 设置 leaves it, and what is being typed in it, as it was
// (issue #18); Esc and 完成 close it, and so does what opens something it
// would cover.
func TestSettingsStaysOnAPressOutside(t *testing.T) {
	f, _ := previewFixture(t, 1280, 800, false)
	outside := func() {
		t.Helper()
		sheet, ok := f.sheet()
		if !ok {
			t.Fatal("设置 isn't open")
		}
		for _, p := range []mui.Point{{X: 5, Y: 400}, {X: sheet.X - 5, Y: sheet.Y + 20}, {X: 640, Y: sheet.Y + sheet.H + 20}, {X: 1200, Y: 20}} {
			f.tt.ClickAt(p)
			f.settle()
			if _, ok := f.sheet(); !ok {
				t.Fatalf("a press at %+v closed 设置", p)
			}
		}
	}
	closed := func(how string) {
		t.Helper()
		if _, ok := f.sheet(); ok {
			t.Fatalf("%s: 设置 is still open", how)
		}
	}

	f.openSettings()
	f.tab("账号")
	f.fill("邮箱", "me@example.com")
	outside()
	if field, _ := f.tt.AccessByRole(mui.RoleTextField, "邮箱"); field.Value != "me@example.com" {
		t.Errorf("邮箱 holds %q after a press outside", field.Value)
	}
	// The field still has the keyboard.
	f.tt.Type(".cn")
	f.settle()
	if field, _ := f.tt.AccessByRole(mui.RoleTextField, "邮箱"); field.Value != "me@example.com.cn" {
		t.Errorf("邮箱 holds %q after typing on", field.Value)
	}
	f.back()
	closed("Esc in a field")

	// Each way of closing it, after a press outside, and it opens again.
	f.openSettings()
	outside()
	f.back()
	closed("Esc")
	f.openSettings()
	outside()
	f.click("完成")
	closed("完成")
	f.openSettings()
	outside()
	f.live.Actions().Open("list:work")
	f.settle()
	closed("opening a list")
	f.openSettings()
	outside()
	f.live.Actions().AddTask()
	f.settle()
	closed("快速添加")
	if !f.tt.Focused("添加任务") {
		t.Error("快速添加 didn't focus the field")
	}

	// A pop-up over it goes first, on its own.
	for _, close := range []func(){f.back, func() { f.tt.ClickAt(mui.Point{X: 5, Y: 400}); f.settle() }} {
		f.openSettings()
		n := f.count("深色")
		sel, ok := f.tt.AccessByRole(mui.RolePopUpButton, "外观")
		if !ok {
			sel, ok = f.tt.AccessByRole(mui.RoleComboBox, "外观")
		}
		if !ok {
			t.Fatal("no pop-up 外观")
		}
		f.tt.ClickAt(sel.Bounds.Center())
		f.settle()
		if f.count("深色") != n+1 {
			t.Fatal("外观's choices don't show")
		}
		close()
		if f.count("深色") != n {
			t.Error("外观's choices still show")
		}
		if _, ok := f.sheet(); !ok {
			t.Error("设置 closed with the pop-up over it")
		}
		f.back()
		closed("Esc after the pop-up")
	}
	f.clean()
}

// The questions asked over 设置 close on their own, and a press outside
// 重新登录, a small dialog, still closes that one alone.
func TestSettingsUnderItsQuestions(t *testing.T) {
	f, d := previewFixture(t, 1280, 800, false)
	d.ctrl.SetPreviewState(domain.Some(data.Account{ServerURL: "https://example.com", Email: "me@example.com", Token: "stale", UserID: "u"}),
		data.SyncStatus{Phase: data.SyncPhaseError, Error: domain.Some(data.NewSyncError("unauthorized", "登录已失效，请重新登录"))},
		0, domain.None[data.SyncReport]())
	f.settle()
	f.openSettings()
	f.tab("账号")
	for how, dismiss := range map[string]func(){
		"Esc":             f.back,
		"a press outside": func() { f.tt.ClickAt(mui.Point{X: 5, Y: 400}); f.settle() },
	} {
		f.clickControl("重新登录…")
		if _, ok := f.tt.AccessByRole(mui.RoleDialog, "登录账号"); !ok {
			t.Fatalf("%s: 重新登录 isn't asked", how)
		}
		dismiss()
		if _, ok := f.tt.AccessByRole(mui.RoleDialog, "登录账号"); ok {
			t.Errorf("%s: 重新登录 is still asked", how)
		}
		if _, ok := f.sheet(); !ok {
			t.Fatalf("%s: 设置 closed with 重新登录", how)
		}
	}
	f.clean()
}

func TestSettingsChoices(t *testing.T) {
	if got := minutesText(90); got != "1小时30分钟" {
		t.Error(got)
	}
	if got := minutesText(120); got != "2小时" {
		t.Error(got)
	}
	if got := minutesText(15); got != "15分钟" {
		t.Error(got)
	}
	if got := remindersOf(remindersID([]int{-30, 540})); !slices.Equal(got, []int{-30, 540}) {
		t.Error(got)
	}
	if got := remindersOf(""); len(got) != 0 {
		t.Error(got)
	}
	// A value set elsewhere shows as it is.
	if got := including([]int{5, 10}, 7, func(a, b int) bool { return a == b }); !slices.Equal(got, []int{5, 10, 7}) {
		t.Error(got)
	}
}

// The token store over a credential store that isn't there, and one that
// is.

type fakeSecrets struct {
	values map[string][]byte
	err    error
}

func (s *fakeSecrets) Get(key string) ([]byte, error) {
	if s.err != nil {
		return nil, s.err
	}
	v, ok := s.values[key]
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return v, nil
}

func (s *fakeSecrets) Set(key string, value []byte) error {
	if s.err != nil {
		return s.err
	}
	s.values[key] = value
	return nil
}

func (s *fakeSecrets) Delete(key string) error {
	if s.err != nil {
		return s.err
	}
	delete(s.values, key)
	return nil
}

func TestTokenStore(t *testing.T) {
	ctx := context.Background()
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// No credential store: the database, where MoveLegacyToken leaves it.
	none := &fakeSecrets{values: map[string][]byte{}, err: errors.ErrUnsupported}
	store := openTokenStore(db, none)
	if _, ok := store.(*data.KeyValueTokenStore); !ok {
		t.Fatalf("got %T", store)
	}

	// One: the token goes there, and one left in the database moves in.
	if err := db.SetValue(ctx, data.KeyToken, domain.Some("legacy")); err != nil {
		t.Fatal(err)
	}
	secrets := &fakeSecrets{values: map[string][]byte{}}
	store = openTokenStore(db, secrets)
	if err := data.MoveLegacyToken(ctx, db, store); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Token(ctx); got != domain.Some("legacy") {
		t.Errorf("moved: %+v", got)
	}
	if got, _ := db.GetValue(ctx, data.KeyToken); got.OK {
		t.Error("the token stays in the database")
	}
	if err := store.SetToken(ctx, domain.None[string]()); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Token(ctx); got.OK {
		t.Error("not removed")
	}

	// A store that fails otherwise (a locked keyring) is kept.
	locked := &fakeSecrets{values: map[string][]byte{}, err: errors.New("locked")}
	if _, ok := openTokenStore(db, locked).(*SecretTokenStore); !ok {
		t.Error("a failing store was dropped")
	}
}

// Goldens: 设置, light and dark; the phone's.

func TestSettingsGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h float32
		dark bool
		tab  string
	}{
		{"settings-light", 1280, 800, false, "任务"},
		{"settings-dark", 1280, 800, true, "任务"},
		{"settings-general", 1280, 800, false, ""},
		{"settings-about", 1280, 800, false, "关于"},
		{"settings-phone", 390, 844, false, ""},
	} {
		f, _ := previewFixture(t, c.w, c.h, c.dark)
		if c.w < 600 {
			// A phone opens on 今天: back to the lists, where the gear is.
			f.click("返回")
			f.click("设置")
		} else {
			f.openSettings()
		}
		if c.tab != "" {
			f.tab(c.tab)
		}
		f.clean()
		golden.Match(t, f.tt, "testdata/"+c.name+".png")
	}
}
