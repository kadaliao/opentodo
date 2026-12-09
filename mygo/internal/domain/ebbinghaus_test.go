// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/EbbinghausTests.swift.
//
// 艾宾浩斯记忆法 repeats: a Swift-version addition with no Dart test to
// port (see EbbinghausReviewDays in recurrence.go).

package domain

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ebbinghausStudy is a Sunday.
var ebbinghausStudy = NewDay(2026, 11, 15)

// ebbinghausAsOlderAppReads returns the rule an older app (the Dart
// version) reads: it ignores parts it doesn't know, which here is just
// X-EBBINGHAUS.
func ebbinghausAsOlderAppReads(text string) Opt[RepeatRule] {
	var kept []string
	for _, p := range strings.Split(text, ";") {
		if p != "" && !strings.HasPrefix(p, "X-EBBINGHAUS=") {
			kept = append(kept, p)
		}
	}
	return ParseRepeatRule(strings.Join(kept, ";"))
}

// ebbinghausAfterStudy returns the study day plus each of days.
func ebbinghausAfterStudy(days ...int) []Day {
	out := make([]Day, len(days))
	for i, d := range days {
		out[i] = ebbinghausStudy + Day(d)
	}
	return out
}

// EbbinghausTests.text: "text, round by round"
func TestEbbinghausText(t *testing.T) {
	expectEqual(t, EbbinghausRule(0).String(), "FREQ=DAILY;X-EBBINGHAUS=0;COUNT=9")
	expectEqual(t, EbbinghausRule(2).String(), "FREQ=DAILY;INTERVAL=2;X-EBBINGHAUS=2;COUNT=7")
	expectEqual(t, EbbinghausRule(8).String(), "FREQ=DAILY;X-EBBINGHAUS=8;COUNT=1")
	for k := 0; k <= len(EbbinghausReviewDays); k++ {
		r := EbbinghausRule(k)
		parsed, ok := ParseRepeatRule(r.String()).Get()
		expectTrue(t, ok && parsed.Equal(r), "round "+strconv.Itoa(k)+" reads back")
		expectEqual(t, parsed.EbbinghausRound, Some(k))
	}
	// The round decides; INTERVAL and COUNT follow from it.
	expectTrue(t, ParseRepeatRule("FREQ=DAILY;INTERVAL=9;X-EBBINGHAUS=3;COUNT=50").V.Equal(EbbinghausRule(3)), "round 3 whatever INTERVAL and COUNT say")
	expectTrue(t, ParseRepeatRule("x-ebbinghaus=1;freq=daily").V.Equal(EbbinghausRule(1)), "lower case, any order")
	// Not a round of the series: read as the plain rule.
	expectEqual(t, MapOpt(ParseRepeatRule("FREQ=DAILY;X-EBBINGHAUS=9;COUNT=3"), RepeatRule.String), Some("FREQ=DAILY;COUNT=3"))
	expectEqual(t, ParseRepeatRule("FREQ=DAILY;X-EBBINGHAUS=abc").V.EbbinghausRound, None[int]())
	// Still needs a FREQ, as every rule does.
	expectTrue(t, !ParseRepeatRule("X-EBBINGHAUS=0").OK, "no FREQ, no rule")
}

// EbbinghausTests.schedule: "reviews 1, 2, 4, 7, 15, 30, 90 and 180 days after the study, then stops"
func TestEbbinghausSchedule(t *testing.T) {
	expectEqual(t, EbbinghausReviewDays, [...]int{1, 2, 4, 7, 15, 30, 90, 180})
	expectDays(t, takeDays(OccurrencesAfter(EbbinghausRule(0), ebbinghausStudy), -1), ebbinghausAfterStudy(EbbinghausReviewDays[:]...)...)
	// From the third review (day 4) on.
	expectDays(t, takeDays(OccurrencesAfter(EbbinghausRule(3), ebbinghausStudy+4), -1), ebbinghausAfterStudy(7, 15, 30, 90, 180)...)
	expectDays(t, takeDays(OccurrencesAfter(EbbinghausRule(8), ebbinghausStudy+180), -1))
	expectEqual(t, NextOccurrence(EbbinghausRule(0), ebbinghausStudy), Some(ebbinghausStudy+1))
	expectEqual(t, NextOccurrence(EbbinghausRule(5), ebbinghausStudy+15), Some(ebbinghausStudy+30))
	expectEqual(t, NextOccurrence(EbbinghausRule(6), ebbinghausStudy+30), Some(ebbinghausStudy+90))
	expectEqual(t, NextOccurrence(EbbinghausRule(8), ebbinghausStudy+180), None[Day]())
	expectEqual(t, FirstOccurrence(EbbinghausRule(0), ebbinghausStudy), ebbinghausStudy)
}

// EbbinghausTests.completingOnTime: "completing each session on its day walks the series"
func TestEbbinghausCompletingOnTime(t *testing.T) {
	rule := EbbinghausRule(0)
	due := ebbinghausStudy
	var dates []Day
	for {
		a, ok := AdvanceRepeat(rule, due, due, RepeatFromDueDate).Get()
		if !ok {
			break
		}
		dates = append(dates, a.Date)
		rule = a.Rule
		due = a.Date
	}
	expectDays(t, dates, ebbinghausAfterStudy(EbbinghausReviewDays[:]...)...)
	expectTrue(t, rule.Equal(EbbinghausRule(8)), "the last round")
	expectTrue(t, !AdvanceRepeat(rule, due, due, RepeatFromDueDate).OK, "the last review closes the task")
}

// EbbinghausTests.lateAndEarly: "a review done late counts from that day; done early, from its date"
func TestEbbinghausLateAndEarly(t *testing.T) {
	// The third review was due on day 4 (gap to the next: 3 days).
	late, ok := AdvanceRepeat(EbbinghausRule(3), ebbinghausStudy+4, ebbinghausStudy+6, RepeatFromDueDate).Get()
	if !ok {
		t.Fatal("no advance")
	}
	expectEqual(t, late.Date, ebbinghausStudy+9)
	expectTrue(t, late.Rule.Equal(EbbinghausRule(4)), "on to round 4")
	// No round is skipped, whichever way the task counts.
	fromCompletion, ok := AdvanceRepeat(EbbinghausRule(3), ebbinghausStudy+4, ebbinghausStudy+20, RepeatFromCompletion).Get()
	if !ok {
		t.Fatal("no advance")
	}
	expectEqual(t, fromCompletion.Date, ebbinghausStudy+23)
	expectTrue(t, fromCompletion.Rule.Equal(EbbinghausRule(4)), "on to round 4, not past it")
	early, ok := AdvanceRepeat(EbbinghausRule(3), ebbinghausStudy+4, ebbinghausStudy+2, RepeatFromDueDate).Get()
	if !ok {
		t.Fatal("no advance")
	}
	expectEqual(t, early.Date, ebbinghausStudy+7)
}

// EbbinghausTests.olderApp: "an older app reads a daily rule landing on the next review"
func TestEbbinghausOlderApp(t *testing.T) {
	for k := range len(EbbinghausReviewDays) {
		r := EbbinghausRule(k)
		due := ebbinghausStudy
		if k > 0 {
			due += Day(EbbinghausReviewDays[k-1])
		}
		old, ok := ebbinghausAsOlderAppReads(r.String()).Get()
		if !ok {
			t.Fatalf("round %d: the older app reads no rule", k)
		}
		expectEqual(t, old.EbbinghausRound, None[int]())
		expectEqual(t, old.Freq, FreqDaily)
		if got, want := NextOccurrence(old, due), NextOccurrence(r, due); got != want {
			t.Errorf("round %d: got %v, want %v", k, got, want)
		}
		expectEqual(t, old.Count, r.Count)
	}
	// At the last review it ends there too.
	last, ok := ebbinghausAsOlderAppReads(EbbinghausRule(8).String()).Get()
	if !ok {
		t.Fatal("the older app reads no rule")
	}
	expectEqual(t, NextOccurrence(last, ebbinghausStudy+180), None[Day]())
}

// EbbinghausTests.words: "described in words"
func TestEbbinghausWords(t *testing.T) {
	expectEqual(t, DescribeRepeat(EbbinghausRule(0), ebbinghausStudy, RepeatFromDueDate), "艾宾浩斯记忆法，复习8次")
	expectEqual(t, DescribeRepeat(EbbinghausRule(3), ebbinghausStudy, RepeatFromCompletion), "艾宾浩斯记忆法，第3次复习（共8次）")
	expectEqual(t, DescribeRepeat(EbbinghausRule(8), ebbinghausStudy, RepeatFromDueDate), "艾宾浩斯记忆法，第8次复习（共8次）")
}

// EbbinghausTests.quickAdd: "quick add: 艾宾浩斯 and 记忆曲线"
func TestEbbinghausQuickAdd(t *testing.T) {
	now := NewLocalDateTime(2026, 11, 15, 10, 0)
	text := EbbinghausRule(0).String()
	isEbbinghaus := func(r QuickAddResult) bool { return r.Repeat.OK && r.Repeat.V.Equal(EbbinghausRule(0)) }

	r := ParseQuickAdd("艾宾浩斯 背单词", now)
	expectTrue(t, isEbbinghaus(r), "艾宾浩斯 repeats")
	expectEqual(t, r.Title, "背单词")
	expectEqual(t, r.Date, Some(ebbinghausStudy))

	r = ParseQuickAdd("按记忆曲线复习第三章 #英语", now)
	expectEqual(t, MapOpt(r.Repeat, RepeatRule.String), Some(text))
	expectEqual(t, r.Title, "复习第三章")
	expectTrue(t, slices.Equal(r.Tags, []string{"英语"}), "tag 英语")

	r = ParseQuickAdd("明天遗忘曲线背课文", now)
	expectTrue(t, isEbbinghaus(r), "遗忘曲线 repeats")
	expectEqual(t, r.Title, "背课文")
	expectEqual(t, r.Date, Some(ebbinghausStudy+1))

	input := "按艾宾浩斯记忆法 晚上8点 背古诗"
	r = ParseQuickAdd(input, now)
	expectTrue(t, isEbbinghaus(r), "按艾宾浩斯记忆法 repeats")
	expectEqual(t, r.Title, "背古诗")
	expectEqual(t, r.Date, Some(ebbinghausStudy))
	expectEqual(t, r.Time, Some(20*60))
	// Swift: QuickAddToken(0, 8, .repeat), in UTF-16 units; here bytes.
	expectTrue(t, len(r.Tokens) > 0, "tokens")
	expectEqual(t, r.Tokens[0], QuickAddToken{0, 24, QuickAddTokenRepeat})
	expectEqual(t, r.Tokens[0].Text(input), "按艾宾浩斯记忆法")

	// 8:00 has gone by: the study is tomorrow, as for any repeat.
	expectEqual(t, ParseQuickAdd("艾宾浩斯记忆曲线 8点背单词", now).Date, Some(ebbinghausStudy+1))
	// Plain words stay words.
	expectTrue(t, !ParseQuickAdd("复习艾宾", now).Repeat.OK, "复习艾宾 doesn't repeat")
}
