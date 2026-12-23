// Ported from apple/OpenTodoKit/Tests/OpenTodoDomainTests/TagInputTests.swift.

package domain

import (
	"slices"
	"testing"
)

func TestTagsTypedOneOrSeveral(t *testing.T) {
	for text, want := range map[string][]string{
		"工作":      {"工作"},
		"  #工作  ": {"工作"},
		"工作 紧急":   {"工作", "紧急"},
		"#工作 #紧急": {"工作", "紧急"},
		"#工作#紧急":  {"工作", "紧急"},
		"工作，紧急、家;读书,运动；出行": {"工作", "紧急", "家", "读书", "运动", "出行"},
		"工作\n紧急\t家":        {"工作", "紧急", "家"},
		"":                 nil,
		" # ，、 ":           nil,
		"工作 工作 #工作":        {"工作"},
	} {
		if got := TagsTyped(text, nil); !slices.Equal(got, want) {
			t.Errorf("TagsTyped(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestTagsTypedKnownKeepTheirCase(t *testing.T) {
	got := TagsTyped("opentodo 工作 OPENTODO", []string{"OpenTodo"})
	if want := []string{"OpenTodo", "工作"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestReplaceTagKeepsPositionAndDeduplicates(t *testing.T) {
	cases := []struct {
		tags []string
		old  string
		new  string
		want []string
	}{
		{[]string{"工作", "出行"}, "工作", "公司", []string{"公司", "出行"}},
		{[]string{"出行", "工作"}, "工作", "公司", []string{"出行", "公司"}},
		{[]string{"工作", "公司"}, "工作", "公司", []string{"公司"}},
		{[]string{"公司", "工作"}, "工作", "公司", []string{"公司"}},
		{[]string{"出行", "工作", "生活", "公司"}, "工作", "公司", []string{"出行", "公司", "生活"}},
		{[]string{"出行", "公司", "生活", "工作"}, "工作", "公司", []string{"出行", "公司", "生活"}},
		{[]string{"work", "home"}, "work", "Work", []string{"Work", "home"}},
		{[]string{"出行"}, "工作", "公司", []string{"出行"}},
		{nil, "工作", "公司", nil},
		{[]string{"工作", "出行"}, "工作", "工作", []string{"工作", "出行"}},
	}
	for _, tc := range cases {
		if got := ReplaceTag(tc.tags, tc.old, tc.new); !slices.Equal(got, tc.want) {
			t.Errorf("ReplaceTag(%q, %q, %q) = %q, want %q", tc.tags, tc.old, tc.new, got, tc.want)
		}
	}
}

func TestResolveTagRenameValidatesAndDetectsMerge(t *testing.T) {
	known := []string{"work", "Home", "出行"}
	check := func(text, old string, ks []string, want TagRename) {
		t.Helper()
		if got := ResolveTagRename(text, old, ks); got != want {
			t.Errorf("ResolveTagRename(%q, %q, %q) = %+v, want %+v", text, old, ks, got, want)
		}
	}
	check("公司", "work", known, TagRename{Kind: TagRenameRename, To: "公司"})
	check("  #公司  ", "work", known, TagRename{Kind: TagRenameRename, To: "公司"})
	check("Work", "work", known, TagRename{Kind: TagRenameRename, To: "Work"})
	check("#WORK", "work", known, TagRename{Kind: TagRenameRename, To: "WORK"})
	check("Home", "work", known, TagRename{Kind: TagRenameRename, To: "Home", Merged: true})
	check("home", "work", known, TagRename{Kind: TagRenameRename, To: "Home", Merged: true})
	check(" #HOME ", "work", known, TagRename{Kind: TagRenameRename, To: "Home", Merged: true})
	check("work", "work", known, TagRename{Kind: TagRenameUnchanged})
	check(" #work ", "work", []string{"work", "Work"}, TagRename{Kind: TagRenameUnchanged})
	check("Work", "work", []string{"work", "Work"}, TagRename{Kind: TagRenameRename, To: "Work", Merged: true})
	for _, bad := range []string{"", "   ", "#", " # ", "##工作", "# 工作", "工作 紧急", "工作,紧急", "工作，紧急", "工作、紧急", "工作;紧急", "工作；紧急", "工作#紧急", "工作#", "工作\n紧急", "工作\t紧急"} {
		check(bad, "work", known, TagRename{Kind: TagRenameInvalid})
	}
}
