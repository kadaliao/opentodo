package app

// Renaming and merging tags from the sidebar (desktop right-click) and
// phone home (long-press / context menu): rewriting tasks and filters,
// migrating local view prefs, keeping the current view in sync, and
// showing a note when two tags merge.

import (
	"context"
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func seedTagRename(t *testing.T, r *data.TaskRepo) {
	ctx := context.Background()
	id := must[string](t)
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("a"), Title: "任务甲", Tags: []string{"出行", "工作"}}))
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("b"), Title: "任务乙", Tags: []string{"工作", "Home"}}))
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("c"), Title: "任务丙", Tags: []string{"work"}}))
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("d"), Title: "已完成", Tags: []string{"工作"}}))
	if _, err := r.SetCompleted(ctx, "d", true); err != nil {
		t.Fatal(err)
	}
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("e"), Title: "垃圾桶", Tags: []string{"工作"}}))
	if err := r.TrashTask(ctx, "e"); err != nil {
		t.Fatal(err)
	}
	id(r.AddFilter(ctx, "工作过滤",
		domain.NewFilterRule(domain.NewFilterCondition(domain.FilterFieldTag, []string{"工作", "出行"}, false)).Encode(),
		domain.Some("f1")))
}

func TestRenameTagAndMerge(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedTagRename)

	// Open tag:工作, set custom sort & hide done, then rename via sidebar context menu.
	f.click("工作")
	if f.live.current.Peek() != "tag:工作" {
		t.Fatalf("current = %q", f.live.current.Peek())
	}
	f.live.setSort("tag:工作", string(domain.TaskSortPriority))
	f.live.setShowsDone("tag:工作", false)
	f.settle()

	f.rightClickItem("工作")
	if got := f.tt.Menu(); !slices.Equal(got, []string{"重命名标签"}) {
		t.Fatalf("tag menu = %v", got)
	}
	f.choose("重命名标签")
	f.has("重命名标签")

	// Invalid input shows note and disables 确定.
	if err := f.tt.Focus("标签名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("公司 紧急")
	f.tt.Frame()
	f.has("标签名不能包含空格、逗号、顿号、分号或 #")
	if okBtn, ok := f.tt.AccessByRole(mui.RoleButton, "确定"); !ok || !okBtn.Disabled {
		t.Errorf("确定 should be disabled on invalid tag name: %+v", okBtn)
	}

	// Valid rename with leading # and spaces.
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type(" #公司 ")
	f.clickControl("确定")

	if got := f.live.current.Peek(); got != "tag:公司" {
		t.Errorf("current after rename = %q, want tag:公司", got)
	}
	if got := f.task("a").Tags; !slices.Equal(got, []string{"出行", "公司"}) {
		t.Errorf("task a tags = %q", got)
	}
	if got := f.task("d").Tags; !slices.Equal(got, []string{"公司"}) {
		t.Errorf("done task d tags = %q", got)
	}
	if got := f.task("e").Tags; !slices.Equal(got, []string{"公司"}) {
		t.Errorf("trashed task e tags = %q", got)
	}
	if got := f.settings.ViewPrefs(domain.TagView("公司")).Sort; got != domain.Some(domain.TaskSortPriority) {
		t.Errorf("migrated sort = %v", got)
	}
	if !f.settings.ViewPrefs(domain.TagView("工作")).IsDefault() {
		t.Errorf("old view prefs still present")
	}
	if !f.live.st.hidingDone.Peek()["tag:公司"] {
		t.Errorf("hidingDone not migrated")
	}
	if got := f.live.derived.Peek().filterRules["f1"].ValuesOf(domain.FilterFieldTag); !slices.Equal(got, []string{"公司", "出行"}) {
		t.Errorf("filter tags = %q", got)
	}

	// Case-only rename of itself is allowed without merge warning.
	f.rightClickItem("work")
	f.choose("重命名标签")
	if err := f.tt.Focus("标签名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("Work")
	f.clickControl("确定")
	if got := f.task("c").Tags; !slices.Equal(got, []string{"Work"}) {
		t.Errorf("case rename task c tags = %q", got)
	}

	// Merge into existing tag differing only in case: adopts Home, shows merge warning & toast, keeps target prefs.
	f.live.setSort("tag:公司", string(domain.TaskSortTitle))
	f.live.setSort("tag:Home", string(domain.TaskSortDue))
	f.live.lay.setLayout("tag:Home", string(data.ListLayoutTimeline))
	f.settle()

	f.rightClickItem("公司")
	f.choose("重命名标签")
	if err := f.tt.Focus("标签名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("home")
	f.tt.Frame()
	f.has("将合并到已有标签“Home”，合并后无法撤销。")
	f.clickControl("确定")

	if got := f.live.current.Peek(); got != "tag:Home" {
		t.Errorf("current after merge = %q, want tag:Home", got)
	}
	if got := f.task("b").Tags; !slices.Equal(got, []string{"Home"}) {
		t.Errorf("merged deduped task b tags = %q", got)
	}
	if got := f.task("a").Tags; !slices.Equal(got, []string{"出行", "Home"}) {
		t.Errorf("merged task a tags = %q", got)
	}
	if got := f.settings.ViewPrefs(domain.TagView("Home")); got.Layout != data.ListLayoutTimeline {
		t.Errorf("target prefs should win on merge: %+v", got)
	}
	if !f.settings.ViewPrefs(domain.TagView("公司")).IsDefault() {
		t.Errorf("old merged view prefs should be removed")
	}
	f.has("已将“公司”合并到“Home”")
	f.clean()
}

func TestPhoneHomeRenamesTag(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedTagRename)
	// Go back from 今天 to the views home screen.
	f.click("返回")
	f.has("标签", "工作")
	// Context menu on the phone tag row.
	if err := f.tt.RightClick("工作"); err != nil {
		t.Fatalf("right click tag on phone: %v", err)
	}
	f.tt.Frame()
	if got := f.tt.Menu(); !slices.Equal(got, []string{"重命名标签"}) {
		t.Fatalf("phone tag menu = %v", got)
	}
	f.choose("重命名标签")
	f.has("重命名标签")
	if err := f.tt.Focus("标签名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("项目")
	f.clickControl("确定")
	if got := f.task("a").Tags; !slices.Equal(got, []string{"出行", "项目"}) {
		t.Errorf("phone rename task a tags = %q", got)
	}
	f.has("项目")
	f.clean()
}
