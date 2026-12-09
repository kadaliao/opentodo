package app

// What the Android pass left (2026-12-09): the board's empty column says
// nothing about dragging where nothing drags; the 搜索 tab opens with its
// field taking the typing; the calendar doesn't keep the task left chosen
// on the 任务 tab highlighted.

import (
	"context"
	"strings"
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// seedEmptySection is seedLayouts with a section of 工作 holding nothing.
func seedEmptySection(t *testing.T, r *data.TaskRepo) {
	seedLayouts(t, r)
	if _, err := r.AddSection(context.Background(), "work", "以后再说", domain.Some("s-later")); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyColumnHintOnlyWhereCardsDrag(t *testing.T) {
	for _, c := range []struct {
		w, h float32
		hint bool
	}{{1280, 800, true}, {390, 844, false}} {
		f := newFixture(t, c.w, c.h, false, seedEmptySection)
		f.live.lay.setLayout("list:work", "board")
		f.live.current.Set("list:work")
		f.settle()
		if _, ok := f.tt.Find("以后再说"); !ok && c.hint {
			t.Fatal("no empty column")
		}
		if got := f.tt.HasText("拖任务到这里"); got != c.hint {
			t.Errorf("%v wide: the hint shows = %v", c.w, got)
		}
	}
}

func TestPhoneSearchTabTakesTheTyping(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.click("搜索")
	if !f.tt.Focused("任务、清单、标签和过滤器") {
		t.Fatal("the search field hasn't the focus")
	}
	if active, _ := f.tt.TextInputActive(); !active {
		t.Error("the keyboard isn't asked for")
	}
	f.tt.Type("gaotie")
	f.settle()
	f.has("订周末去杭州的高铁票")
}

func TestPhoneCalendarHighlightsNothingLeftChosen(t *testing.T) {
	f := newFixture(t, 390, 844, false, seedScreens)
	f.openOnPhone(844, "超市：牛奶、鸡蛋、面包")
	f.has("子任务")
	f.back()
	f.click("日历")
	var row mui.AccessInfo
	for _, a := range f.tt.AccessAll() {
		if a.Role == mui.RoleListItem && strings.HasPrefix(a.Name, "超市：牛奶、鸡蛋、面包") {
			row = a
		}
	}
	if row.Bounds.W == 0 {
		t.Fatal("the task isn't on the calendar's day")
	}
	img := f.tt.Image()
	scale := float32(img.Bounds().Dx()) / 390
	px := img.RGBAAt(int((row.Bounds.X+row.Bounds.W-6)*scale), int((row.Bounds.Y+row.Bounds.H/2)*scale))
	if px.R < 250 || px.G < 250 || px.B < 250 {
		t.Errorf("the row is highlighted: %v", px)
	}
}
