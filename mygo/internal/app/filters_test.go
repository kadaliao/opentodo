package app

// The filter editor: its model (FilterEditorModel's rules), and adding,
// editing and deleting a filter through the window; a filter view's quick
// add; the editor's golden.

import (
	"context"
	"slices"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

func TestFilterEditorModel(t *testing.T) {
	e := newFilterEditor(domain.None[domain.TaskFilter]())
	if e.title() != "添加过滤器" || e.advanced || e.canSave() {
		t.Fatalf("new: %q %v %v", e.title(), e.advanced, e.canSave())
	}
	if _, _, ok := e.result(); ok {
		t.Error("a result without a name")
	}
	e.name = "  重要工作 "
	e.setSimpleValues(domain.FilterFieldList, []string{"work"})
	e.setPriority("high", true)
	name, rule, ok := e.result()
	if !ok || name != "重要工作" ||
		rule.Encode() != `{"match":"all","conditions":[{"field":"list","values":["work"]},{"field":"priority","values":["high"]}]}` {
		t.Errorf("%q %s", name, rule.Encode())
	}
	// Priority chips keep 高中低无 order.
	e.setPriority("none", true)
	e.setPriority("medium", true)
	if got := e.simpleValues(domain.FilterFieldPriority); !slices.Equal(got, []string{"high", "medium", "none"}) {
		t.Errorf("%v", got)
	}
	// 内容包含: blank removes the row; saving trims it.
	e.setSimpleKeyword("  周报 ")
	if _, r, _ := e.result(); !slices.Equal(r.ValuesOf(domain.FilterFieldKeyword), []string{"周报"}) {
		t.Errorf("%s", r.Encode())
	}
	e.setSimpleKeyword("  ")
	if len(e.simpleValues(domain.FilterFieldKeyword)) != 0 {
		t.Error("blank keyword kept")
	}

	// 高级: 不包含 can't go back to 普通.
	e.setAdvanced(true)
	e.setExclude(1, true)
	if e.canSimple() {
		t.Error("不包含 is simple")
	}
	e.setAdvanced(false)
	if !e.advanced {
		t.Error("went back to 普通")
	}
	e.setExclude(1, false)
	e.addCondition()
	if f := e.rule.Conditions[len(e.rule.Conditions)-1].Field; f != domain.Some(domain.FilterFieldTag) {
		t.Errorf("added %v", f)
	}
	keys := slices.Clone(e.rowKeys)
	e.removeCondition(0)
	if !slices.Equal(e.rowKeys, keys[1:]) {
		t.Errorf("keys %v after %v", e.rowKeys, keys)
	}
	e.setField(0, domain.FilterFieldDate)
	if c := e.rule.Conditions[0]; c.Field != domain.Some(domain.FilterFieldDate) || len(c.Values) != 0 {
		t.Errorf("%+v", c)
	}
	e.setMatchAll(false)
	e.setAdvanced(false)
	if !e.advanced {
		t.Error("任一 went back to 普通")
	}

	// Going to 高级 with nothing yet: one empty 清单 row.
	fresh := newFilterEditor(domain.None[domain.TaskFilter]())
	fresh.setAdvanced(true)
	if len(fresh.rule.Conditions) != 1 || fresh.rule.Conditions[0].Field != domain.Some(domain.FilterFieldList) {
		t.Errorf("%+v", fresh.rule)
	}
	if filterCountText(0) != "现在没有符合条件的未完成任务" || filterCountText(5) != "现在有 5 个未完成任务符合条件" {
		t.Error("count text")
	}
}

func TestFilterValueOptions(t *testing.T) {
	work := domain.NewTaskList("work")
	work.Name, work.Emoji = "工作", domain.Some("💼")
	gone := domain.NewTaskList("gone")
	gone.Name, gone.DeletedAt = "旧", domain.Some(int64(1))
	opts := filterValueOptions(domain.FilterFieldList, []string{"gone", "work"}, []domain.TaskList{work, gone}, nil)
	var labels []string
	for _, o := range opts {
		labels = append(labels, o.label)
	}
	if !slices.Equal(labels, []string{"收集箱", "💼 工作", "已删除的清单"}) {
		t.Errorf("%v", labels)
	}
	if got := toggling(domain.InboxListID, []string{"work"}, opts); !slices.Equal(got, []string{domain.InboxListID, "work"}) {
		t.Errorf("%v", got)
	}
	dates := filterValueOptions(domain.FilterFieldDate, []string{"2026-12-01~2026-12-07"}, nil, nil)
	if len(dates) != len(domain.AllDateChoices()) {
		t.Errorf("range among the options: %v", dates)
	}
	if got := toggling("today", []string{"2026-12-01~2026-12-07"}, dates); !slices.Equal(got, []string{"today", "2026-12-01~2026-12-07"}) {
		t.Errorf("%v", got)
	}
}

// pickValue opens the value picker named field and ticks label.
func (f *fixture) pickValue(field, label string) {
	f.t.Helper()
	f.clickControl(field)
	f.clickControl(label)
	f.tt.Key(0, mui.KeyEscape)
	f.settle()
}

func TestFilterAddEditDelete(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.clickControl("添加过滤器")
	f.has("添加过滤器", "普通", "高级", "内容包含", "现在有 14 个未完成任务符合条件")
	if err := f.tt.Focus("名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Type("重要工作")
	f.settle()
	f.pickValue("清单", "💼 工作")
	f.has("现在有 6 个未完成任务符合条件")
	f.click("高")
	f.has("现在有 2 个未完成任务符合条件")
	f.click("保存")
	f.hasNot("内容包含")

	var added domain.TaskFilter
	for _, x := range f.live.derived.Peek().data.Filters {
		if x.Name == "重要工作" {
			added = x
		}
	}
	if added.Rule != `{"match":"all","conditions":[{"field":"list","values":["work"]},{"field":"priority","values":["high"]}]}` {
		t.Fatalf("rule %q", added.Rule)
	}
	// The new filter shows, with what it takes.
	if f.live.current.Peek() != "filter:"+added.ID {
		t.Errorf("showing %s", f.live.current.Peek())
	}
	f.has("评审设计稿的第二版", "写第四季度工作总结")
	f.noRow("部门周会")

	// Its quick add takes the list and the priority.
	f.typeIn("添加任务", "准备述职材料")
	got, ok := f.titled("准备述职材料")
	if !ok || got.ListID != "work" || got.Priority != domain.PriorityHigh {
		t.Errorf("quick add: %+v", got)
	}

	// 编辑过滤器 from its menu: 高级, 不包含 高.
	f.rightClickItem("重要工作")
	f.choose("编辑过滤器")
	f.has("编辑过滤器", "现在有 3 个未完成任务符合条件")
	f.click("高级")
	f.has("满足", "添加条件")
	f.clickControl("添加条件")
	f.has("标签")
	f.click("保存")
	f.has("评审设计稿的第二版")

	// The toolbar's 编辑过滤器, renamed.
	f.clickControl("编辑过滤器")
	if err := f.tt.Focus("名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(mui.Cmd, mui.KeyA)
	f.tt.Type("工作里的重要事")
	f.click("保存")
	if f.live.derived.Peek().filters[added.ID].Name != "工作里的重要事" {
		t.Errorf("not renamed: %+v", f.live.derived.Peek().filters[added.ID])
	}

	// 删除过滤器, asked first; on screen, back to 今天.
	f.rightClickItem("工作里的重要事")
	f.choose("删除过滤器")
	f.has("删除过滤器“工作里的重要事”？", "只删除过滤器，里面的任务不受影响。")
	f.clickControl("删除")
	if _, ok := f.live.derived.Peek().filters[added.ID]; ok {
		t.Error("not deleted")
	}
	if f.live.current.Peek() != "smart:today" {
		t.Errorf("showing %s", f.live.current.Peek())
	}
	f.clean()
}

func TestFilterRelativeDatesAndAny(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.clickControl("添加过滤器")
	if err := f.tt.Focus("名称"); err != nil {
		t.Fatal(err)
	}
	f.tt.Type("近期")
	f.pickValue("日期", "今天")
	f.has("现在有 5 个未完成任务符合条件")
	// 自定义范围: today and the six days after.
	f.clickControl("日期")
	f.clickControl("今天")
	f.clickControl("自定义范围")
	f.has("开始", "结束")
	f.tt.Key(0, mui.KeyEscape)
	f.settle()
	f.click("保存")
	var rule domain.FilterRule
	for _, x := range f.live.derived.Peek().data.Filters {
		if x.Name == "近期" {
			rule = domain.ParseFilterRule(x.Rule)
		}
	}
	if got := rule.ValuesOf(domain.FilterFieldDate); !slices.Equal(got, []string{"2026-12-07~2026-12-13"}) {
		t.Errorf("range %v", got)
	}
	// The view: today's and the coming week's.
	f.has("给阳台的花浇水", "订周末去杭州的高铁票", "读完《置身事内》")
	f.noRow("申报个税专项扣除")
	f.clean()
}

func TestFilterEditorAdvancedOr(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	ctx := context.Background()
	id, err := f.repo.AddFilter(ctx, "或", `{"match":"any","conditions":[{"field":"tag","values":["出行"]},{"field":"list","values":["read"]}]}`,
		domain.Some("or"))
	if err != nil {
		t.Fatal(err)
	}
	f.settle()
	f.click("或")
	f.has("订周末去杭州的高铁票", "读完《置身事内》")
	f.noRow("部门周会")
	f.rightClickItem("或")
	f.choose("编辑过滤器")
	f.has("满足", "任一条件", "现在有 2 个未完成任务符合条件")
	f.clean()
	golden.Match(t, f.tt, "testdata/filter-editor-advanced.png")
	f.clickControl("删除条件")
	f.has("现在有 1 个未完成任务符合条件")
	f.click("保存")
	if got := f.live.derived.Peek().filters[id].Rule; got != `{"match":"any","conditions":[{"field":"tag","values":["出行"]}]}` {
		t.Errorf("%s", got)
	}
}

func TestFilterEditorGolden(t *testing.T) {
	for _, dark := range []bool{false, true} {
		f := newFixture(t, 1280, 800, dark, seedScreens)
		f.rightClickItem("本周的重要工作")
		f.choose("编辑过滤器")
		f.click("中")
		name := "testdata/filter-editor.png"
		if dark {
			name = "testdata/filter-editor-dark.png"
		}
		golden.Match(t, f.tt, name)
	}
	f := newFixture(t, 390, 844, false, seedScreens)
	f.click("返回")
	f.click("本周的重要工作")
	f.clickControl("编辑过滤器")
	golden.Match(t, f.tt, "testdata/filter-editor-phone.png")
}
