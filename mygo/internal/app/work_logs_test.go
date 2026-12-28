package app

// 工作记录 in the window (WorkLogsUITests.swift, and its screens): 进度记录
// in a task's detail, 工作记录 in 回顾, the editor, 复制为文字, 上月.

import (
	"context"
	"slices"
	"strings"
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// logged are the work logs as they are kept: day, task and text.
func (f *fixture) logged() []string {
	f.t.Helper()
	var out []string
	err := f.db.Read(context.Background(), func(tx data.Tx) error {
		logs, err := data.ReadWorkLogs(context.Background(), tx)
		for _, l := range logs {
			out = append(out, l.Day.Key()+" "+l.TaskID.Or("-")+" "+l.Content)
		}
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *fixture) expectLogged(want ...string) {
	f.t.Helper()
	if got := f.logged(); !slices.Equal(got, want) {
		f.t.Errorf("work logs %q, want %q", got, want)
	}
}

// button clicks the button named name (a text may have the same name).
func (f *fixture) button(name string) {
	f.t.Helper()
	b, ok := f.tt.AccessByRole(mui.RoleButton, name)
	if !ok {
		f.t.Fatalf("no button %q; showing %q", name, f.tt.Texts())
	}
	f.tt.ClickAt(b.Bounds.Center())
	f.settle()
}

func seedLog(t *testing.T, r *data.TaskRepo, id string, day domain.Day, content, task string) {
	t.Helper()
	a := data.AddWorkLogArgs{ID: domain.Some(id), Day: day, Content: content}
	if task != "" {
		a.TaskID = domain.Some(task)
	}
	if _, err := r.AddWorkLog(context.Background(), a); err != nil {
		t.Fatal(err)
	}
}

// WorkLogsUITests: "adding, a task's progress newest day first, editing,
// deleting with an undo", through the detail and the editor.
func TestWorkLogsInTheDetail(t *testing.T) {
	f := newFixture(t, 1280, 1400, false, seedScreens)
	f.click("写第四季度工作总结")
	f.has("进度记录", "记一下进展")

	// Forgot the day before yesterday: 前天, then ⌘Return.
	f.click("记一下进展")
	f.has("记进度")
	f.button("前天")
	f.tt.Type("搭好大纲")
	f.tt.Key(mui.Cmd, mui.KeyEnter)
	f.settle()
	f.hasNot("记进度")
	f.expectLogged("2026-12-05 t08 搭好大纲")
	f.has("已记到12月5日", "进度记录 1", "搭好大纲", "12月5日")

	// Today's says nothing and goes on top.
	f.click("记一下进展")
	f.tt.Type("写了一半")
	f.button("保存")
	f.expectLogged("2026-12-05 t08 搭好大纲", "2026-12-07 t08 写了一半")
	f.has("进度记录 2")
	items := mui.Untrack(f.live.detail).WorkLogs
	if len(items) != 2 || items[0].Content != "写了一半" || items[0].Note != "今天" {
		t.Errorf("%+v", items)
	}

	// Edit it: another day.
	f.click("工作记录 搭好大纲")
	f.has("编辑记录", "删除记录")
	f.button("昨天")
	f.button("保存")
	f.expectLogged("2026-12-06 t08 搭好大纲", "2026-12-07 t08 写了一半")

	// Delete it from its menu, and undo.
	f.rightClick("工作记录 搭好大纲")
	f.choose("删除")
	f.expectLogged("2026-12-07 t08 写了一半")
	f.has("已删除工作记录")
	f.click("撤销")
	f.expectLogged("2026-12-06 t08 搭好大纲", "2026-12-07 t08 写了一半")

	// 删除记录 in the editor.
	f.click("工作记录 搭好大纲")
	f.click("删除记录")
	f.expectLogged("2026-12-07 t08 写了一半")

	// 拷贝.
	f.rightClick("工作记录 写了一半")
	f.choose("拷贝")
	if got := f.tt.Clipboard(); got != "写了一半" {
		t.Errorf("copied %q", got)
	}
	f.clean()
}

// Blank text can't be kept, and 取消 keeps nothing.
func TestWorkLogEditorBlankAndCancel(t *testing.T) {
	f := newFixture(t, 1280, 1400, false, seedScreens)
	f.click("写第四季度工作总结")
	f.click("记一下进展")
	f.tt.Type("  ")
	f.tt.Key(mui.Cmd, mui.KeyEnter)
	f.settle()
	f.has("记进度")
	f.tt.Type("想了想")
	f.button("取消")
	f.hasNot("记进度")
	f.expectLogged()
	// A word the input method still composes is kept by 保存.
	f.click("记一下进展")
	f.tt.Compose("联调", 2)
	f.button("保存")
	f.expectLogged("2026-12-07 t08 联调")
	f.clean()
}

// The last five until asked for all; in the trash they are read-only, and
// deleting the task for good leaves them.
func TestWorkLogsLongAndTrashed(t *testing.T) {
	f := newFixture(t, 1280, 1400, false, func(t *testing.T, r *data.TaskRepo) {
		seedScreens(t, r)
		for i, text := range []string{"一", "二", "三", "四", "五", "六", "七"} {
			seedLog(t, r, "w"+text, today.AddDays(i-6), "进展"+text, "t08")
		}
	})
	f.click("写第四季度工作总结")
	f.has("进度记录 7", "进展七", "进展三", "显示全部 7 条")
	f.hasNot("进展二")
	f.click("显示全部 7 条")
	f.has("进展一")
	f.hasNot("显示全部 7 条")

	ctx := context.Background()
	if err := f.repo.TrashTask(ctx, "t08"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	f.click("垃圾桶")
	f.click("写第四季度工作总结")
	f.has("进度记录 7", "进展七")
	f.hasNot("记一下进展")
	if err := f.repo.PurgeTask(ctx, "t08"); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if got := f.logged(); len(got) != 7 {
		t.Errorf("after 永久删除: %q", got)
	}
	f.clean()
}

func seedWorkLogs(t *testing.T, r *data.TaskRepo) {
	seedReview(t, r)
	seedLog(t, r, "w1", today.AddDays(-6), "对完接口", "t08")
	seedLog(t, r, "w2", today.AddDays(-6), "开了两个会：\n- 需求\n- 设计", "")
	seedLog(t, r, "w3", today, "写了一半", "t08")
	seedLog(t, r, "old", domain.NewDay(2026, 11, 12), "上个月的", "gone")
}

// 工作记录 in 回顾: the period's days with what was finished, 记一条,
// 复制为文字.
func TestWorkLogsInReview(t *testing.T) {
	f := newFixture(t, 1280, 1400, false, seedWorkLogs)
	f.live.ai.review.open()
	f.settle()
	f.has("工作记录", "今天, 周一", "写了一半", "写第四季度工作总结")
	f.hasNot("对完接口")

	f.click("记一条")
	f.has("前天", "保存")
	f.tt.Type("和客户通话")
	f.button("保存")
	f.has("和客户通话")
	if got := f.logged(); !slices.Contains(got, "2026-12-07 - 和客户通话") {
		t.Errorf("%q", got)
	}

	f.click("上周")
	f.has("12月1日, 周二", "对完接口", "完成 2 件：完成的r1、完成的r2")
	f.hasNot("写了一半")
	f.click("复制为文字")
	f.has("已复制上周的工作记录")
	text := f.tt.Clipboard()
	want := "# 上周的工作记录（2026-11-30 到 2026-12-06）\n\n## 2026-12-01 周二\n\n完成的任务：\n- 完成的r1（工作）\n- 完成的r2（工作）\n\n" +
		"工作记录：\n- 写第四季度工作总结：对完接口\n- 开了两个会：\n  - 需求\n  - 设计\n\n## 2026-12-02 周三\n"
	if !strings.HasPrefix(text, want) {
		t.Errorf("copied:\n%s\nwant it to start with:\n%s", text, want)
	}

	// 上月: its range, compared with the month before it; a log whose task
	// is gone still shows.
	f.click("上月")
	f.has("上个月的", "11月1日 – 11月30日", "11月12日, 周四")
	s := mui.Untrack(f.live.ai.review.summary)
	if !strings.HasPrefix(s.completedNote(), "比前一个月多") || !strings.Contains(s.completedNote(), "前 4 月平均") {
		t.Errorf("%q", s.completedNote())
	}
	// 让 AI 看看 still sends numbers only.
	if sent := s.aiRequest(); strings.Contains(sent, "上个月的") || strings.Contains(sent, "工作记录") {
		t.Errorf("sent:\n%s", sent)
	}
	f.clean()
}

// Nothing in the period: how to begin, and nothing to copy.
func TestWorkLogsInReviewEmpty(t *testing.T) {
	f := newFixture(t, 390, 844, false, nil)
	f.live.ai.review.open()
	f.settle()
	f.has("工作记录", "这段时间还没有记录。下班前记一条今天做了什么，忘了的话之后可以补。")
	before := f.tt.Clipboard()
	f.click("复制为文字")
	if f.tt.Clipboard() != before {
		t.Errorf("copied %q", f.tt.Clipboard())
	}
	f.clean()
}

// While the server is too old for them, both places say so.
func TestWorkLogsServerTooOld(t *testing.T) {
	db, err := data.InMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctrl := data.NewSyncController(db, data.NewKeyValueTokenStore(db), data.SyncControllerOptions{})
	t.Cleanup(ctrl.Stop)
	f := newFixtureWith(t, fixtureOptions{w: 1280, h: 1400, db: db, sync: ctrl, seed: seedScreens})
	note := "当前同步服务版本较旧，不支持同步工作记录，记录只保存在本机，请升级服务端。"
	f.click("写第四季度工作总结")
	f.hasNot(note)
	st := ctrl.State()
	st.WorkLogsUnsupported = true
	f.live.acct.state.Set(st)
	f.settle()
	f.has(note)
	f.live.ai.review.open()
	f.settle()
	f.has(note)
}

// The debug launch's review:log.
func TestWorkLogRoute(t *testing.T) {
	f := newFixture(t, 1280, 1400, false, nil)
	f.live.openRoute("review:log")
	f.settle()
	f.has("回顾", "工作记录", "和设计对了两处改动，明天出新稿", "前天", "保存")
}
