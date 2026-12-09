// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/PinyinTests.swift
// (itself from `app/test/pinyin_test.dart`). Ranges are compared as the
// Swift test writes them, in UTF-16 offsets, through spans; a few checks
// also spell out the byte offsets the Go API returns.

package domain

import (
	"slices"
	"testing"
)

// pinyin.readings: reads characters from the table and the polyphone list
func TestPinyinReadings(t *testing.T) {
	expectStrings(t, PinyinReadings('周'), "zhou")
	expectStrings(t, PinyinReadings('报'), "bao")
	expectStrings(t, PinyinReadings('女'), "nv")
	expectStrings(t, PinyinReadings('长'), "chang", "zhang")
	expectStrings(t, PinyinReadings('〇'), "ling")
	expectTrue(t, len(PinyinReadings('a')) == 0, "no reading for a")
	expectTrue(t, len(PinyinReadings('，')) == 0, "no reading for ，")
	expectTrue(t, HasHan("写周报"), "写周报 has Chinese")
	expectTrue(t, !HasHan("report 1"), "report 1 has no Chinese")
}

// pinyin.sorting: sorts Chinese and Latin titles together, A to Z
func TestPinyinSorting(t *testing.T) {
	titles := []string{"周报", "apple", "爱好", "Banana", "吃饭", "123", "ah", "aj", "长期目标"}
	slices.SortStableFunc(titles, ComparePinyin)
	expectStrings(t, titles, "123", "ah", "爱好", "aj", "apple", "Banana", "长期目标", "吃饭", "周报")
}

// pinyin.ranges: finds a title by its pinyin, initials or a mix
func TestPinyinRanges(t *testing.T) {
	check := func(text, term, want string) {
		t.Helper()
		expectEqual(t, spans(t, text, PinyinRanges(text, term)), want)
	}
	check("写周报", "zhoubao", "[1..<3 周报]")
	check("写周报", "zb", "[1..<3 周报]")
	check("写周报", "zhoub", "[1..<3 周报]")
	check("写周报", "xzb", "[0..<3 写周报]")
	check("写周报", "zhb", "[1..<3 周报]")
	check("写周报", "bz", "[]")
	check("去银行", "yinhang", "[1..<3 银行]")
	check("去银行", "yh", "[1..<3 银行]")
	check("买绿茶", "lvcha", "[1..<3 绿茶]")
	check("买绿茶", "lucha", "[1..<3 绿茶]")
	// Latin in the title matches as itself; spaces can be skipped.
	check("看 PPT 讲稿", "pptjg", "[2..<8 PPT 讲稿]")
	check("周会 周报", "zh", "[0..<1 周, 3..<4 周]")
	check("写周报", "zhou bao", "[]")
	check("写周报", "", "[]")

	// The Go API's positions are bytes: 写 is three.
	expectTrue(t, slices.Equal(PinyinRanges("写周报", "zb"), []TextRange{{3, 9}}), "写周报 zb is bytes 3..<9")
}

// pinyin.prefilter: the letter prefilter never changes an answer. (Not in
// the Dart test.)
func TestPinyinPrefilter(t *testing.T) {
	texts := []string{"写周报", "去银行", "买绿茶", "看 PPT 讲稿", "周会 周报", "女儿的绿色毛衣", "Kelvin 温度", "\u212A一", "İstanbul 行程",
		"整理文档 12", "长期目标", "〇号", "，。！", "😀周报", "ABC 周一 Zoom 会议", "旅游攻略", "略"}
	terms := []string{"zhoubao", "zb", "zhb", "yinhang", "yh", "lvcha", "lucha", "pptjg", "zh", "nver", "lvse", "nu", "lu",
		"k", "kelvin", "istanbul", "zl", "zhengli", "changqi", "zhang", "ling", "lh", "zoom", "lve", "lue", "x", "abc"}
	for _, text := range texts {
		for _, term := range terms {
			if !slices.Equal(pinyinRanges(text, term, true), pinyinRanges(text, term, false)) {
				t.Errorf("%s %s", text, term)
			}
		}
	}
}

// pinyin.table: the whole table converted. (Not in the Dart test.)
func TestPinyinTable(t *testing.T) {
	expectStrings(t, PinyinReadings(0x4E00), "yi")   // 一, the first entry
	expectStrings(t, PinyinReadings(0x9F99), "long") // 龙
	expectTrue(t, len(PinyinReadings(0x4DFF)) == 0, "no reading before the table")
	expectEqual(t, PinyinSortKey("周报 Q3"), "zhoubao q3")
	// Ranges are UTF-16 in Swift: an emoji before counts two. In Go it is
	// four bytes.
	expectEqual(t, spans(t, "😀周报", PinyinRanges("😀周报", "zb")), "[2..<4 周报]")
	expectTrue(t, slices.Equal(PinyinRanges("😀周报", "zb"), []TextRange{{4, 10}}), "😀周报 zb is bytes 4..<10")
}
