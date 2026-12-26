package widgets

// The buttons pressed on a widget, as Kotlin queues them, and the clicks
// that open the app. A button is written down with the moment it was
// pressed and shown at once (Kotlin draws the snapshot's After, or takes a
// done task's line away); Go carries it out when it runs: at once while it
// does (Listen), otherwise the next time the app starts, before the focus
// timer is made, so the timer goes on from the press (internal/app's
// widgets.go). A click on a widget opens MyGoActivity with MyGo's
// notification extra, so it comes back as App.OnNotificationClick with one
// of the IDs below.

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// The buttons.
const (
	// ActionDone ticks a task off (the circle on 今天's line).
	ActionDone = "done"
	// The focus timer's, as the 专注 screen's buttons.
	ActionStart      = "start"
	ActionStartBreak = "startBreak"
	ActionPause      = "pause"
	ActionResume     = "resume"
	ActionSkipBreak  = "skipBreak"
)

// Action is a button pressed, as Kotlin queued it.
type Action struct {
	// Seq numbers the presses, for Acknowledge.
	Seq    int64  `json:"seq"`
	Action string `json:"action"`
	// TaskID is the task of ActionDone.
	TaskID string `json:"taskId,omitempty"`
	// At is when it was pressed, epoch milliseconds.
	At int64 `json:"at"`
}

// IsFocus reports whether a is one of the focus timer's.
func (a Action) IsFocus() bool {
	switch a.Action {
	case ActionStart, ActionStartBreak, ActionPause, ActionResume, ActionSkipBreak:
		return true
	}
	return false
}

// Actions is the answer of homescreen.Widgets.Actions.
type Actions struct {
	Actions []Action `json:"actions"`
}

// ParseActions reads Actions' JSON, oldest first; nothing from what doesn't
// read.
func ParseActions(s string) []Action {
	var a Actions
	if err := json.Unmarshal([]byte(s), &a); err != nil {
		return nil
	}
	out := slices.Clone(a.Actions)
	slices.SortStableFunc(out, func(x, y Action) int {
		if x.Seq < y.Seq {
			return -1
		}
		if x.Seq > y.Seq {
			return 1
		}
		return 0
	})
	return out
}

// LastSeq is the seq to acknowledge actions up to: the highest; 0 for none.
func LastSeq(actions []Action) int64 {
	var n int64
	for _, a := range actions {
		n = max(n, a.Seq)
	}
	return n
}

// ApplyFocus presses a focus button on t at the moment at, as the 专注
// screen's buttons do; it returns what that recorded (none of these
// records anything today, but a timer may).
func ApplyFocus(t *domain.FocusTimer, action string, at int64) domain.Opt[domain.FocusSession] {
	switch action {
	case ActionStart:
		t.Start(at, domain.None[string](), domain.None[string]())
	case ActionStartBreak:
		t.StartBreak(at)
	case ActionPause:
		t.Pause(at)
	case ActionResume:
		t.Resume(at)
	case ActionSkipBreak:
		t.SkipBreak(at)
	}
	return domain.None[domain.FocusSession]()
}

// MARK: - Clicks

// ClickPrefix starts the ID of every click on a widget.
const ClickPrefix = "widget:"

// The clicks: 今天's title, its + (and the 快速添加 widget), the 习惯, 倒数日
// and 专注 widgets. Kotlin knows ClickAdd too: 快速添加 needs no snapshot.
const (
	ClickToday      = ClickPrefix + "today"
	ClickAdd        = ClickPrefix + "add"
	ClickHabits     = ClickPrefix + "habits"
	ClickCountdowns = ClickPrefix + "countdowns"
	ClickFocus      = ClickPrefix + "focus"
)

// ClickTask is the click on a task's line.
func ClickTask(id string) string { return ClickPrefix + "task:" + id }

// Click is what a click opens.
type Click struct {
	// Kind is "today", "add", "habits", "countdowns", "focus" or "task".
	Kind string
	// TaskID is the task of a "task".
	TaskID string
}

// ParseClick reads a click's ID; false if it isn't a widget's.
func ParseClick(id string) (Click, bool) {
	rest, ok := strings.CutPrefix(id, ClickPrefix)
	if !ok {
		return Click{}, false
	}
	if task, ok := strings.CutPrefix(rest, "task:"); ok {
		if task == "" {
			return Click{}, false
		}
		return Click{Kind: "task", TaskID: task}, true
	}
	switch rest {
	case "today", "add", "habits", "countdowns", "focus":
		return Click{Kind: rest}, true
	}
	return Click{}, false
}
