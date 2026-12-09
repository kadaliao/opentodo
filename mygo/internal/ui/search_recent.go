package ui

// The recent searches on the search page before anything is typed
// (SearchPage.swift's 最近搜索 section, SearchRecentRow): newest first, 清除
// at the section's end, a row types its query, its × takes it out.

import (
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// hasRecent reports whether the recent searches show: nothing typed, and
// some kept.
func hasRecent(r *RecentSearches, typed func() string) bool {
	return r != nil && r.Queries != nil && typed != nil && trimmed(typed()) == "" && len(r.Queries()) > 0
}

// recentSection is 最近搜索 with its rows; choose types a query.
func recentSection(r *RecentSearches, choose func(q string), m *Metrics) {
	mui.Row().Style(s.Align(s.Center), s.Margin(16, 0, 4, 0), s.NoShrink(true)).Children(func() {
		mui.Text("最近搜索").Style(s.Grow(1), s.FontSize(m.Sub), s.FontWeight(s.Semibold), s.TextColor(TextSecondary)).Role(mui.RoleHeading)
		if r.Clear != nil {
			PlainButton("清除", r.Clear, func() { mui.Text("清除").Style(s.FontSize(m.Sub), s.TextColor(Accent)) })
		}
	})
	mui.For(r.Queries, func(q string) string { return q }, func(q string) {
		// The query and its × are two buttons side by side in the row.
		mui.Row().Style(searchRow, s.Align(s.Center), s.Padding(0, 8, 0, 0)).Children(func() {
			mui.ButtonBase().Label(q).OnClick(func() { choose(q) }).
				Style(s.Grow(1), s.MinWidth(0), s.Gap(10), s.Padding(7, 0, 7, 8), s.Align(s.Center), s.Cursor(s.CursorDefault)).
				Children(func() {
					mui.Box().Style(s.Width(22), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						Icon("rotate-ccw-clock", m.Icon, TextSecondary)
					})
					mui.Text(q).Style(s.Grow(1), s.MinWidth(0), s.FontSize(m.Body), s.TextColor(TextPrimary), s.SingleLine(true))
				})
			if r.Remove != nil {
				PlainButton("从最近搜索中移除", func() { r.Remove(q) }, func() { Icon("x", 12, TextSecondary) }).
					Style(s.Width(22), s.Height(22), s.Justify(s.Center)).Tooltip("从最近搜索中移除")
			}
		})
	})
}

func trimmed(v string) string {
	start, end := 0, len(v)
	for start < end && (v[start] == ' ' || v[start] == '\t' || v[start] == '\n') {
		start++
	}
	for end > start && (v[end-1] == ' ' || v[end-1] == '\t' || v[end-1] == '\n') {
		end--
	}
	return v[start:end]
}
