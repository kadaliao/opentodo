// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/Assistant/HabitPhraseTests.swift,
// case for case. Habit frequencies from words (habit_phrase.go), for the
// assistant's manage_habits_countdowns. New in the Swift version.

package domain

import "testing"

func expectHabitPhrase(t *testing.T, text string, want Opt[HabitFrequency]) {
	t.Helper()
	got := ParseHabitPhrase(text)
	if got.OK != want.OK || (got.OK && !got.V.Equal(want.V)) {
		t.Errorf("%q: got %v, want %v", text, got, want)
	}
}

// HabitPhrase.phrases
func TestHabitPhrasePhrases(t *testing.T) {
	expectHabitPhrase(t, "每天", Some(HabitDaily()))
	expectHabitPhrase(t, "每周一三五", Some(HabitWeekdays(1, 3, 5)))
	expectHabitPhrase(t, "每周一、三、五", Some(HabitWeekdays(1, 3, 5)))
	expectHabitPhrase(t, "周二周四", Some(HabitWeekdays(2, 4)))
	expectHabitPhrase(t, "每周日", Some(HabitWeekdays(7)))
	expectHabitPhrase(t, "工作日", Some(HabitWeekdays(1, 2, 3, 4, 5)))
	expectHabitPhrase(t, "周末", Some(HabitWeekdays(6, 7)))
	expectHabitPhrase(t, "每周3次", Some(HabitTimes(3)))
	expectHabitPhrase(t, "一周两次", Some(HabitTimes(2)))
	expectHabitPhrase(t, "每周7次", Some(HabitDaily()))
	expectHabitPhrase(t, "FREQ=WEEKLY;TIMES=4", Some(HabitTimes(4)))
	expectHabitPhrase(t, "隔一天", None[HabitFrequency]())
	expectHabitPhrase(t, "", None[HabitFrequency]())
}

// HabitPhrase.words
func TestHabitPhraseWords(t *testing.T) {
	expectEqual(t, DescribeHabitFrequency(HabitDaily()), "每天")
	expectEqual(t, DescribeHabitFrequency(HabitWeekdays(1, 3, 5)), "每周一、三、五")
	expectEqual(t, DescribeHabitFrequency(HabitTimes(3)), "每周 3 次")
}
