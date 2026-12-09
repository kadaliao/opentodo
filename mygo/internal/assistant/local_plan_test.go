// Ported from apple/OpenTodoKit/Tests/OpenTodoAssistantTests/LocalPlanTests.swift.
//
// 帮我排一下 and 整理过期 worked out on the device (local_plan.go): from the
// 今日计划 card (Session.Offer, no request to the model) and asked in words
// (`plan_day` with `propose`).

package assistant

import (
	"slices"
	"strings"
	"testing"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// world is the fixture (no finishing history: a day holds 5) plus overdue
// ones: 交税 (high, 3 days), 修水管 (5 days), 学吉他 (months), 晨跑 (daily).
func world(t *testing.T) *fixture {
	f := newFixture(t)
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-tax"), Title: "交税", ListID: f.work, DueDate: day(2026, 11, 30), Priority: domain.PriorityHigh})
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-pipe"), Title: "修水管", ListID: f.life, DueDate: day(2026, 11, 28)})
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-guitar"), Title: "学吉他", DueDate: day(2026, 9, 1)})
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-run"), Title: "晨跑", ListID: f.life, DueDate: day(2026, 12, 1),
		RepeatRule: domain.Some("FREQ=DAILY")})
	return f
}

func summaries(card SuggestionCard) []string {
	var out []string
	for _, i := range card.Items {
		out = append(out, i.Summary)
	}
	return out
}

// LocalPlanTests · the card's button: a suggestion card and a sentence, no
// request; taken, it moves the tasks.
func TestLocalPlanOfferToday(t *testing.T) {
	f := world(t)
	client := script(say("好的，照无眠留到明天。"))
	session := f.session(client)
	before := f.tasks()
	events := offer(t, session, LocalPlanToday, "帮我排一下今天", f.context())
	expect(t, len(client.requests()) == 0, "a request")
	cards := events.suggestions()
	if len(cards) == 0 {
		t.Fatal("no card")
	}
	card := cards[0]
	expect(t, card.Title == "今天的安排", "title %q", card.Title)
	expect(t, slices.Equal(summaries(card), []string{"“交税”挪到今天", "“修水管”挪到今天", "“学吉他”去掉日期", "“晨跑”跳过这一次"}),
		"summaries %v", summaries(card))
	expect(t, card.Items[0].Reason == domain.Some("过期 3 天、高优先级，今天还排得下"), "reason %v", card.Items[0].Reason)
	result := events.result().V
	expect(t, !result.Err.OK && len(result.ChangeSet.Changes()) == 0, "result %+v", result)
	expect(t, strings.HasPrefix(result.Text, "今天排 5 件，其中 2 件是过期的"), "text %q", result.Text)
	expect(t, strings.Contains(result.Text, "先按一天 5 件排"), "text %q", result.Text)
	expect(t, !strings.Contains(result.Text, "采纳"), "text %q", result.Text) // the card has its own buttons
	expect(t, slices.Equal(events.labels(), []string{"计划 · 今天 5 件，4 条建议"}), "labels %v", events.labels())
	// Nothing written until it's taken.
	expect(t, sameTasks(f.tasks(), before), "written")

	applied, err := session.Apply(bg, card.ID, []int{0, 1, 2, 3}, domain.None[AssistantContext]())
	if err != nil || !applied.OK {
		t.Fatalf("apply: %v", err)
	}
	expect(t, len(applied.V.ChangeSet.Changes()) == 4, "changes")
	expect(t, f.day("T-tax") == day(2026, 12, 3), "交税")
	expect(t, f.day("T-pipe") == day(2026, 12, 3), "修水管")
	expect(t, !f.day("T-guitar").OK, "学吉他")
	// Skipped past today, as finishing an overdue repeating task does.
	expect(t, f.day("T-run") == day(2026, 12, 4), "晨跑 %v", f.day("T-run"))
	// Undone like any other turn.
	_, err = session.Undo(bg, applied.V.Turn)
	expect(t, err == nil && f.day("T-tax") == day(2026, 11, 30), "undo")

	// What is said next reaches the model with the plan in its history.
	run(t, session, "照无眠留到明天", f.context(), TierFast, nil)
	var history strings.Builder
	messages := client.requests()[0].Messages
	for _, m := range messages {
		if m.Role == RoleAssistant && m.Content.OK {
			history.WriteString(m.Content.V)
		}
	}
	h := history.String()
	expect(t, strings.Contains(h, "应用在本机按规则排好了今天") && strings.Contains(h, "交税：挪到今天"), "history %q", h)
	expect(t, contains(messages, UserMessage("帮我排一下今天")), "command")
}

// LocalPlanTests · nothing to change: no card, a sentence; 整理过期 with
// nothing overdue says so.
func TestLocalPlanNothingToChange(t *testing.T) {
	f := newFixture(t)
	session := f.session(script())
	events := offer(t, session, LocalPlanToday, "帮我排一下今天", f.context())
	expect(t, !events.has(EventSuggestion), "a card")
	// 写周报, 回复邮件 and 吃药 (its 9:00 has gone, it's still today's).
	text := events.result().V.Text
	expect(t, strings.HasPrefix(text, "今天 3 件"), "text %q", text)
	expect(t, strings.Contains(text, "不用调整"), "text %q", text)

	tidy := offer(t, session, LocalPlanOverdue, "整理过期", f.context())
	// 吃药's time today has gone, but it isn't overdue from before today.
	expect(t, tidy.result().V.Text == "没有过期的任务。", "text %q", tidy.result().V.Text)
}

// LocalPlanTests · 整理过期 from the card: spread, skipped, cleared.
func TestLocalPlanOfferTidy(t *testing.T) {
	f := world(t)
	events := offer(t, f.session(script()), LocalPlanOverdue, "整理 4 个过期的任务", f.context())
	cards := events.suggestions()
	if len(cards) == 0 {
		t.Fatal("no card")
	}
	card := cards[0]
	expect(t, card.Title == "整理过期", "title %q", card.Title)
	got := summaries(card)
	expect(t, slices.Contains(got, "“晨跑”跳过这一次") && slices.Contains(got, "“学吉他”去掉日期"), "summaries %v", got)
	expect(t, len(card.Items) == 4, "items %d", len(card.Items))
	expect(t, events.result().V.Text == "过期 4 件：2 件摊到最近几天，1 件去掉日期，1 件跳过这次。", "text %q", events.result().V.Text)
}

// LocalPlanTests · asked in words: plan_day with propose shows the same card;
// nothing written.
func TestLocalPlanProposeFromTheModel(t *testing.T) {
	f := world(t)
	before := f.tasks()
	client := script(call("plan_day", `{"propose":"today"}`), say("今天排 5 件。"))
	events := run(t, f.session(client), "帮我排一下今天", f.context(), TierFast, nil)
	cards := events.suggestions()
	if len(cards) == 0 {
		t.Fatal("no card")
	}
	expect(t, summaries(cards[0])[0] == "“交税”挪到今天", "first %q", summaries(cards[0])[0])
	note := str(firstResult(client.requests()[1]).V.Get("note"))
	expect(t, strings.Contains(note, "不要再用 suggest_changes 另排") && strings.Contains(note, "今天排 5 件"), "note %q", note)
	expect(t, sameTasks(f.tasks(), before), "written")

	wrong := script(call("plan_day", `{"propose":"week"}`), say("好。"))
	run(t, f.session(wrong), "排一下", f.context(), TierFast, nil)
	expect(t, strings.Contains(str(firstResult(wrong.requests()[1]).V.Get("error")), "today 或 overdue"), "error")
}

// LocalPlanTests · a running stretch is left alone and said so.
func TestLocalPlanRunning(t *testing.T) {
	f := newFixture(t)
	f.addTask(data.AddTaskArgs{ID: domain.Some("T-window"), Title: "给服务充值", DueDate: day(2026, 12, 2), DueTime: domain.Some(16 * 60),
		Duration: domain.Some(7*24*60 + 60)})
	events := offer(t, f.session(script()), LocalPlanToday, "帮我排一下今天", f.context())
	text := events.result().V.Text
	expect(t, strings.Contains(text, "“给服务充值”还在进行（到下周三），没动。"), "text %q", text)
}
