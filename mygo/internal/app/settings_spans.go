package app

// 时间段默认时长 in 设置 (SettingsOptions.spans).

import (
	"strconv"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// spanChoices are 时间段默认时长's minutes.
var spanChoices = []int{15, 30, 45, 60, 90, 120, 180}

// spanValues are the choices, the one set checked (kept when it isn't one
// of them).
func spanValues(set int) []ui.Choice {
	var out []ui.Choice
	for _, m := range including(spanChoices, set, func(a, b int) bool { return a == b }) {
		out = append(out, ui.Choice{ID: strconv.Itoa(m), Title: minutesText(m), Checked: m == set})
	}
	return out
}

// setSpanMinutes is the choice made.
func (st *settingsState) setSpanMinutes(id string) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return
	}
	st.change(func(s *data.LocalSettings) {
		d := s.Settings().Defaults
		d.SpanMinutes = n
		s.SetDefaults(d)
	})
}
