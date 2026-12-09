package app

import (
	"context"
	"slices"
	"strconv"
	"testing"

	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// quadrantTitles are the titles quadrant i shows, in order.
func quadrantTitles(f *fixture, i int) []string {
	f.t.Helper()
	var out []string
	for _, t := range mui.Untrack(f.live.eff.matrixCells)[i].Tasks {
		out = append(out, t.Title)
	}
	return out
}

// moved is ts with the one titled title moved to position.
func moved(ts []string, title string, position int) []string {
	i := slices.Index(ts, title)
	out := slices.Delete(slices.Clone(ts), i, i+1)
	return slices.Insert(out, position, title)
}

// The ≡ at a block's row moves the task within its quadrant: the first
// time every quadrant switches to 自定义 keeping the order it showed; the
// rest of the row still drags into another quadrant.
func TestMatrixHandleMovesWithinTheQuadrant(t *testing.T) {
	f := newFixture(t, 1280, 800, false, seedScreens)
	f.setModules(domain.FeatureModuleMatrix)
	f.openModule("四象限")
	const q = 3 // 不重要不紧急
	before := quadrantTitles(f, q)
	if len(before) < 3 {
		t.Fatalf("不重要不紧急 shows %v", before)
	}
	others := [][]string{quadrantTitles(f, 0), quadrantTitles(f, 1), quadrantTitles(f, 2)}
	// The third task by its ≡ to the top.
	third := f.at(mui.RoleListItem, before[2])
	first := f.at(mui.RoleListItem, before[0])
	f.tt.Drag(mui.Point{X: third.X + third.W - 10, Y: third.Y + third.H/2}, mui.Point{X: first.X + 40, Y: first.Y + 4})
	f.settle()
	want := moved(before, before[2], 0)
	if got := quadrantTitles(f, q); !slices.Equal(got, want) {
		t.Errorf("after the move %v, want %v", got, want)
	}
	if !data.NewLocalSettings(context.Background(), f.db).MatrixPrefs().ManualOrder {
		t.Error("not switched to 自定义")
	}
	for i, o := range others {
		if got := quadrantTitles(f, i); !slices.Equal(got, o) {
			t.Errorf("quadrant %d went from %v to %v", i, o, got)
		}
	}
	// By its ≡ into another block: nothing moves.
	row := f.at(mui.RoleListItem, want[1])
	to := f.at(mui.RoleButton, "重要且紧急，"+strconv.Itoa(len(others[0]))+"个任务")
	f.tt.Drag(mui.Point{X: row.X + row.W - 10, Y: row.Y + row.H/2}, mui.Point{X: to.X + to.W/2, Y: to.Y + 80})
	f.settle()
	if got := quadrantTitles(f, q); !slices.Equal(got, want) {
		t.Errorf("a ≡ drag left the quadrant: %v", got)
	}
	f.clean()
}

// A quadrant's page: 排序 shows every ≡; a finger on one moves the task
// (a phone), 完成 goes back to the rows.
func TestMatrixPageSortsByFinger(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.setModules(domain.FeatureModuleMatrix)
	f.openModule("四象限")
	const q = 3
	before := quadrantTitles(f, q)
	f.click("不重要不紧急，" + strconv.Itoa(len(before)) + "个任务")
	f.click("排序")
	f.has("完成")
	golden.Match(t, f.tt, "testdata/matrix-sorting-phone.png")
	// The first task's ≡ (at the row's right end) down past the third.
	row := f.at(mui.RoleListItem, before[0])
	from := mui.Point{X: row.X + row.W - 12, Y: row.Y + row.H/2}
	third := f.at(mui.RoleListItem, before[2])
	f.tt.FingerDown(from)
	for y := from.Y; y < third.Y+third.H-4; y += 12 {
		f.tt.FingerMove(mui.Point{X: from.X, Y: y})
		f.tt.Frame()
	}
	f.has("放在这里")
	end := mui.Point{X: from.X, Y: third.Y + third.H - 4}
	f.tt.FingerMove(end)
	f.tt.FingerUp(end)
	f.settle()
	want := moved(before, before[0], 2)
	if got := quadrantTitles(f, q); !slices.Equal(got, want) {
		t.Errorf("after the finger %v, want %v", got, want)
	}
	f.click("完成")
	f.has("排序")
	f.clean()
}
