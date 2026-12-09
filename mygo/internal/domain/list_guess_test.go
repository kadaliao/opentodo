// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/Insights/ListGuessTests.swift,
// case for case. ListGuess (自动归类 in 收集箱's quick add). New in the Swift
// version.

package domain

import (
	"fmt"
	"testing"
	"time"
)

// listGuessHistory is 购物 and 工作 with enough history; 读书 with too little.
func listGuessHistory() []Task {
	var tasks []Task
	add := func(list string, titles []string, tags ...string) {
		for _, title := range titles {
			tasks = append(tasks, todo(list+"-"+title, func(t *Task) { t.ListID, t.Title, t.Tags = list, title, tags }))
		}
	}
	add("L-shop", []string{"买牛奶", "买鸡蛋", "买面包", "买苹果", "买酸奶", "买洗衣液", "超市买纸巾"}, "购物")
	add("L-work", []string{"写周报", "开周会", "回复客户邮件", "准备周会材料", "写季度总结", "整理会议纪要", "Review PR"}, "工作")
	add("L-read", []string{"读三体", "读算法导论"})
	add(InboxListID, []string{"随便记一下", "想想周末去哪", "打电话给妈妈"})
	return tasks
}

func guessWordList(text string) []string {
	var out []string
	for _, w := range guessWords(text) {
		out = append(out, w.word)
	}
	return out
}

func guess(ix ListGuessIndex, title string) ListGuessResult {
	return ix.Guess(title, DefaultListGuessThreshold)
}

func newGuessIndex(tasks []Task) ListGuessIndex {
	return NewListGuessIndex(tasks, DefaultListGuessMinimumSamples)
}

// ListGuess.words
func TestListGuessWords(t *testing.T) {
	expectStrings(t, guessWordList("买牛奶"), "买", "牛", "奶", "买牛", "牛奶")
	expectStrings(t, guessWordList("review pr 2026"), "review", "pr")
	expectStrings(t, guessWordList("周报 v2"), "周", "报", "周报", "v2")
	expectEqual(t, guessWords("买牛奶")[0].weight, ListGuessCharacterWeight)
}

// ListGuess.guesses
func TestListGuessGuesses(t *testing.T) {
	index := newGuessIndex(listGuessHistory())
	milk := guess(index, "买橙子")
	expectEqual(t, milk.List.V.Key, "L-shop")
	expectTrue(t, milk.List.V.Confidence >= 0.6, "sure enough")
	var tags []string
	for _, k := range milk.Tags {
		tags = append(tags, k.Key)
	}
	expectStrings(t, tags, "购物")
	expectEqual(t, guess(index, "写下周的周报").List.V.Key, "L-work")
	expectEqual(t, guess(index, "周会议程").List.V.Key, "L-work")
	expectEqual(t, guess(index, "Review the PR").List.V.Key, "L-work")
}

// ListGuess: "no guess: unknown words, too few samples, 收集箱, or not sure
// enough" (ListGuessTests.noGuess)
func TestListGuessNoGuess(t *testing.T) {
	index := newGuessIndex(listGuessHistory())
	expectTrue(t, guess(index, "学吉他").IsEmpty(), "unknown words")
	// 读书 has only 2 tasks.
	expectEqual(t, guess(index, "读红楼梦").List, None[ScoredKey]())
	// Most like 收集箱's own tasks: no list.
	expectEqual(t, guess(index, "打电话给爸爸").List, None[ScoredKey]())
	// An impossible threshold.
	expectTrue(t, index.Guess("买橙子", 1.01).IsEmpty(), "an impossible threshold")
	expectTrue(t, guess(newGuessIndex(nil), "买橙子").IsEmpty(), "no history")
	expectTrue(t, guess(index, "").IsEmpty(), "no title")
}

// ListGuess: "a repeating task's copies count once; deleted tasks not at
// all" (ListGuessTests.dedupe)
func TestListGuessDedupe(t *testing.T) {
	tasks := listGuessHistory()
	for i := range 50 {
		tasks = append(tasks, todo(fmt.Sprintf("copy%d", i), func(t *Task) {
			t.ListID, t.Title, t.Status = "L-read", "背单词", TaskStatusDone
		}))
	}
	tasks = append(tasks, todo("gone", func(t *Task) { t.ListID, t.Title, t.DeletedAt = "L-read", "买书", Some[int64](1) }))
	index := newGuessIndex(tasks)
	// 读书 has 3 distinct tasks now: still too few.
	expectEqual(t, guess(index, "背单词").List, None[ScoredKey]())
	expectEqual(t, guess(index, "买书").List.V.Key, "L-shop")
}

// ListGuess: "fast: thousands of tasks, a guess well under a millisecond"
// (ListGuessTests.fast)
func TestListGuessFast(t *testing.T) {
	words := []string{"报告", "会议", "邮件", "客户", "代码", "测试", "超市", "水果", "蔬菜", "运动", "跑步", "医院", "孩子", "学校"}
	var tasks []Task
	for i := range 5000 {
		title := words[i%len(words)] + words[(i*7)%len(words)] + fmt.Sprint(i)
		tasks = append(tasks, todo(fmt.Sprintf("t%d", i), func(t *Task) {
			t.ListID, t.Title, t.Tags = fmt.Sprintf("L%d", i%12), title, []string{fmt.Sprintf("tag%d", i%9)}
		}))
	}
	start := time.Now()
	index := newGuessIndex(tasks)
	build := time.Since(start)
	start = time.Now()
	for range 1000 {
		guess(index, "客户会议报告整理")
	}
	guesses := time.Since(start)
	expectTrue(t, build < 2*time.Second, fmt.Sprintf("the index built in under 2 s (%v)", build))
	// 1000 guesses: well under a second even in a debug build.
	expectTrue(t, guesses < time.Second, fmt.Sprintf("1000 guesses in under 1 s (%v)", guesses))
}
