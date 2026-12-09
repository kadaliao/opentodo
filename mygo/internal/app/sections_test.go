package app

// A list's sections from their header's ⋯: 重命名, 上移, 下移, 删除分组.

import (
	"context"
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func seedSections(t *testing.T, r *data.TaskRepo) {
	ctx := context.Background()
	id := must[string](t)
	id(r.AddList(ctx, "工作", domain.Some("💼"), domain.None[int64](), domain.Some("work")))
	id(r.AddSection(ctx, "work", "进行中", domain.Some("s1")))
	id(r.AddSection(ctx, "work", "已排期", domain.Some("s2")))
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("a"), Title: "写周报", ListID: "work", SectionID: domain.Some("s1")}))
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("b"), Title: "开会", ListID: "work", SectionID: domain.Some("s2")}))
	id(r.AddTask(ctx, data.AddTaskArgs{ID: domain.Some("c"), Title: "整理桌面", ListID: "work"}))
}

// sectionNames are the work list's sections in order.
func (f *fixture) sectionNames() []string {
	var out []string
	for _, s := range f.live.derived.Peek().sectionsByList["work"] {
		out = append(out, s.Name)
	}
	return out
}

// sectionMenu opens the ⋯ of the i-th section header.
func (f *fixture) sectionMenu(i int) {
	f.t.Helper()
	var found []mui.AccessInfo
	for _, a := range f.tt.AccessAll() {
		if a.Name == "分组操作" {
			found = append(found, a)
		}
	}
	if i >= len(found) {
		f.t.Fatalf("%d section menus", len(found))
	}
	b := found[i].Bounds
	f.tt.ClickAt(mui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	f.tt.Frame()
}

func TestSectionsRenameMoveDelete(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedSections)
	f.click("工作")
	f.live.setGrouping("list:work", string(domain.TaskGroupingSections))
	f.settle()
	f.has("进行中", "已排期", "未分组")

	// The first can't go up, the last can't go down.
	f.sectionMenu(0)
	if got := f.tt.Menu(); !slices.Contains(got, "下移") || slices.Contains(got, "上移") || !slices.Contains(got, "重命名") {
		t.Errorf("first: %v", got)
	}
	f.choose("重命名")
	f.has("重命名分组")
	if err := f.tt.Focus("名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("正在做")
	f.click("保存")
	if got := f.sectionNames(); !slices.Equal(got, []string{"正在做", "已排期"}) {
		t.Errorf("renamed: %v", got)
	}

	f.sectionMenu(0)
	f.choose("下移")
	if got := f.sectionNames(); !slices.Equal(got, []string{"已排期", "正在做"}) {
		t.Errorf("moved down: %v", got)
	}
	f.sectionMenu(1)
	if got := f.tt.Menu(); !slices.Contains(got, "上移") || slices.Contains(got, "下移") {
		t.Errorf("last: %v", got)
	}
	f.choose("上移")
	if got := f.sectionNames(); !slices.Equal(got, []string{"正在做", "已排期"}) {
		t.Errorf("moved up: %v", got)
	}

	// 删除分组, asked first; its tasks stay in the list, 未分组.
	f.sectionMenu(0)
	f.choose("删除分组")
	f.has("删除分组“正在做”？", "分组里的任务会留在清单里，归到“未分组”。")
	f.clickControl("删除")
	if got := f.sectionNames(); !slices.Equal(got, []string{"已排期"}) {
		t.Errorf("deleted: %v", got)
	}
	if a := f.task("a"); a.ListID != "work" || a.SectionID.OK {
		t.Errorf("task: %v %v", a.ListID, a.SectionID)
	}
	f.has("写周报")

	// Folding a section is the window's: 已排期 folds and opens.
	f.click("已排期")
	f.noRow("开会")
	f.click("已排期")
	f.has("开会")
	f.clean()
}
