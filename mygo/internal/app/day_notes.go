package app

// The lunar day, the festival and 休 / 班 under each number of the date
// dialogs' month (ui.MonthCalendar), from the domain's calendar.

import (
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

func init() { ui.DayNotes = dayNote }

// dayNote is what the day says under its number (ScheduleDayNote).
func dayNote(day time.Time) ui.DayNote {
	n := domain.DayNoteOn(domain.NewDay(day.Year(), int(day.Month()), day.Day()))
	out := ui.DayNote{Label: n.Label, Special: n.Special}
	if off, ok := n.Off.Get(); ok {
		out.Off = -1
		if off {
			out.Off = 1
		}
	}
	return out
}
