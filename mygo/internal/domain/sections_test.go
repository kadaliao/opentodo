// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/SectionsTests.swift
// (itself from `app/test/sections_test.dart`), the parts that test pure
// functions. The Dart tests build their data through TaskRepo; here the
// same tasks and sections are made directly. Left to the data layer:
// "deleting a section keeps its tasks; moving a task to another list leaves
// its section", "deleting a list deletes its sections", and the repo checks
// inside the first test (sections numbered per list, `dirty` after a move).

package domain

import (
	"strings"
	"testing"
)

func placed(t Task, sectionID Opt[string], order float64) Task {
	t.SectionID = sectionID
	t.SortOrder = order
	return t
}

// sections.sectionsInOrder: sections go in order; a list without them has
// no headers
func TestSectionsInOrder(t *testing.T) {
	// Added one after the other, so the later ones come first.
	tasks := []Task{makeTask("甲", taskOpts{listID: "work"}), makeTask("乙", taskOpts{listID: "work"})}
	s := BuildSections(ListView("work"), tasks, nil, testNow, ViewOptions{}, testZone)
	expectStrings(t, shape(s), untitled("乙", "甲")) // newest first
	expectEqual(t, targetKind(firstTarget(s)), "SectionTarget")

	doing := section("doing", "进行中", OrderStep, "work")
	todo := section("todo", "待办", 2*OrderStep, "work")
	elsewhere := section("other", "别的清单的", OrderStep, "home")
	byList := map[string][]ListSection{"work": {todo, doing}, "home": {elsewhere}}
	build := func() []TaskSection {
		return BuildSections(ListView("work"), tasks, nil, testNow, ViewOptions{SectionsByList: byList}, testZone)
	}
	s = build()
	// Unsectioned tasks first; empty sections still show, to drop into.
	expectStrings(t, shape(s),
		sec("未分组", "乙", "甲"),
		sec("进行中"),
		sec("待办"),
	)
	expectEqual(t, MapOpt(s[1].ListSection, func(x ListSection) string { return x.ID }), Some("doing"))

	tasks = append(tasks, makeTask("丙", taskOpts{listID: "work", sectionID: Some("todo")}))
	// Drag 甲 above 乙 within 未分组, then 乙 into 进行中.
	jia, yi := tasks[0], tasks[1]
	move := PlanMove([]string{yi.ID, jia.ID}, jia.ID, 0, func(id string) float64 {
		for _, t := range tasks {
			if t.ID == id {
				return t.SortOrder
			}
		}
		panic("no task " + id)
	})
	order, ok := move[jia.ID]
	if !ok {
		t.Fatal("甲 doesn't move")
	}
	tasks[0] = placed(jia, None[string](), order)
	tasks[1] = placed(yi, Some("doing"), 0)
	s = build()
	expectStrings(t, shape(s),
		sec("未分组", "甲"),
		sec("进行中", "乙"),
		sec("待办", "丙"),
	)

	// Once everything is sorted, 未分组 goes away.
	tasks[0] = placed(tasks[0], Some("todo"), 99_999_999_999_999)
	s = build()
	expectStrings(t, shape(s),
		sec("进行中", "乙"),
		sec("待办", "丙", "甲"),
	)
}

// sections.board: the board: a column per section, finished cards at the
// bottom of theirs
func TestSectionsBoard(t *testing.T) {
	secs := []ListSection{section("doing", "进行中", OrderStep, "work"), section("done", "完成了", 2*OrderStep, "work")}
	tasks := []Task{
		makeTask("甲", taskOpts{listID: "work", sectionID: Some("doing")}),
		makeTask("乙", taskOpts{listID: "work", sectionID: Some("doing")}),
		makeTask("丙", taskOpts{listID: "work", status: TaskStatusDone, completedAt: Some(testNowMillis), sectionID: Some("done")}),
		makeTask("别处", taskOpts{listID: "home"}),
	}
	columnTitles := func(cols []BoardColumn) []string {
		var out []string
		for _, c := range cols {
			out = append(out, c.Group.Title())
		}
		return out
	}

	cols := BoardColumns("work", tasks, secs, TaskSortManual)
	expectStrings(t, columnTitles(cols), "进行中", "完成了")
	expectStrings(t, taskTitles(cols[0].Group.Tasks), "乙", "甲")
	expectEqual(t, len(cols[1].Group.Tasks), 0)
	expectStrings(t, taskTitles(cols[1].Done), "丙")

	// A finished task outside any section brings 未分组 back.
	tasks[0] = placed(tasks[0], None[string](), 0)
	tasks[0].Status = TaskStatusDone
	tasks[0].CompletedAt = Some(testNowMillis + 1000)
	cols = BoardColumns("work", tasks, secs, TaskSortManual)
	expectStrings(t, columnTitles(cols), "未分组", "进行中", "完成了")
	expectStrings(t, taskTitles(cols[0].Done), "甲")

	// No sections: one 未分组 column, even when empty.
	cols = BoardColumns("empty", tasks, nil, TaskSortManual)
	expectStrings(t, columnTitles(cols), "未分组")
}

// sections.stray: a task whose section is gone, or another list's, is
// under 未分组
func TestSectionsStray(t *testing.T) {
	mine := section("mine", "进行中", 0, "work")
	stray := makeTask("迷路", taskOpts{listID: "work", sectionID: Some("elsewhere")})
	home := makeTask("归位", taskOpts{listID: "work", sectionID: Some("mine")})
	var groups []string
	for _, g := range ListGroups([]Task{stray, home}, []ListSection{mine}, TaskSortManual) {
		groups = append(groups, g.Title()+": "+strings.Join(taskTitles(g.Tasks), ""))
	}
	expectStrings(t, groups, "未分组: 迷路", "进行中: 归位")
	expectEqual(t, ArrangedListID(SmartView(SmartKindInbox)), Some(InboxListID))
	expectEqual(t, ArrangedListID(SmartView(SmartKindToday)), None[string]())
	expectEqual(t, ArrangedListID(TagView("x")), None[string]())
}
