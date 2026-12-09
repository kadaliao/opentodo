package app

// The session's UIBridge (AssistantModel's UIBridge, AssistantBridge.swift):
// opening views, tasks, the calendar and 回顾 (`navigate`), focus (`focus`)
// and settings (`change_settings`, after the person confirmed). Each does
// what the app's own controls do. The methods are called on the turn's
// goroutine: each posts its work to the main thread and waits there for
// the answer (assistantState.onMain). A method returns None when it's done,
// else why not, in words the model reads.

import (
	"strconv"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// bridge is assistant.UIBridge over a window's assistant.
type bridge struct{ a *assistantState }

var _ assistant.UIBridge = (*bridge)(nil)

func none() domain.Opt[string] { return domain.None[string]() }

// reveal asks the window to show id ("smart:today", "task:<id>",
// "module:calendar", "review").
func (a *assistantState) reveal(id string) {
	r := a.route.Peek()
	a.route.Set(ui.AssistantRoute{ID: id, Seq: r.Seq + 1})
}

// Navigate implements assistant.UIBridge.
func (b *bridge) Navigate(target assistant.NavigationTarget) domain.Opt[string] {
	a := b.a
	return a.onMain(func() domain.Opt[string] {
		d := a.l.derived.Peek()
		switch target.Kind {
		case assistant.NavigateView:
			v := target.View
			switch v.Kind {
			case domain.ViewKindList:
				if !d.hasList(v.Value) {
					return domain.Some("找不到这个清单")
				}
				a.reveal("list:" + v.Value)
			case domain.ViewKindFilter:
				if !d.hasFilter(v.Value) {
					return domain.Some("找不到这个过滤器")
				}
				a.reveal("filter:" + v.Value)
			case domain.ViewKindTag:
				a.reveal("tag:" + v.Value)
			default:
				a.reveal("smart:" + v.Value)
			}
		case assistant.NavigateTask:
			if _, ok := d.tasks[target.TaskID]; !ok {
				return domain.Some("找不到这个任务")
			}
			a.reveal("task:" + target.TaskID)
		case assistant.NavigateCalendar:
			if name, ok := target.Mode.Get(); ok {
				if name == "threeDay" {
					name = string(domain.CalendarModeThreeDays)
				}
				if !domain.CalendarModeOf(name).OK {
					return domain.Some("日历没有“" + name + "”这种视图")
				}
				a.l.cal.setMode(name)
			}
			a.l.cal.anchor.Set(target.Day.Or(a.l.today()))
			a.reveal("module:calendar")
		case assistant.NavigateReview:
			a.reveal("review")
		}
		return none()
	})
}

// MARK: Focus

// focusOn reports whether 专注 is on and its timer runs here.
func (a *assistantState) focusTimer() (domain.FocusTimer, bool) {
	e := a.l.eff
	if e == nil || e.store.Load() == nil {
		return domain.FocusTimer{}, false
	}
	return e.timer.Peek(), true
}

// StartFocus implements assistant.UIBridge.
func (b *bridge) StartFocus(request assistant.FocusRequest) domain.Opt[string] {
	a := b.a
	return a.onMain(func() domain.Opt[string] {
		e := a.l.eff
		if !mui.Untrack(func() bool { return e.on(domain.FeatureModuleFocus) }) {
			return domain.Some("专注模块没开")
		}
		task := domain.None[string]()
		if id, ok := request.TaskID.Get(); ok {
			t, ok := a.l.derived.Peek().tasks[id]
			if !ok || t.TrashedAt.OK {
				return domain.Some("找不到这个任务")
			}
			task = domain.Some(id)
		}
		timer, ok := a.focusTimer()
		if !ok {
			return domain.Some(assistant.UIBridgeUnavailable)
		}
		switch timer.Phase().Kind {
		case domain.FocusFocusing, domain.FocusPaused:
			// Already on it: only what it's on can change.
			if !task.OK {
				minutes := timer.Elapsed(e.nowMs()) / 60
				return domain.Some("已经在专注了（进行了 " + strconv.Itoa(minutes) + " 分钟），没有重新开始")
			}
			e.change(func(t *domain.FocusTimer, _ int64) domain.Opt[domain.FocusSession] {
				t.TaskID, t.HabitID = task, domain.None[string]()
				return domain.None[domain.FocusSession]()
			}, nil)
			return none()
		}
		settings := e.focusSettings.Peek()
		if m, ok := request.Minutes.Get(); ok && m > 0 {
			settings.PomodoroMinutes = min(m, 240)
		}
		e.change(func(t *domain.FocusTimer, now int64) domain.Opt[domain.FocusSession] {
			if t.Phase().Kind == domain.FocusResting {
				t.SkipBreak(now)
			}
			t.Settings = settings
			if request.Stopwatch {
				t.SetMode(domain.FocusStopwatch)
			} else {
				t.SetMode(domain.FocusPomodoro)
			}
			t.Start(now, task, domain.None[string]())
			return domain.None[domain.FocusSession]()
		}, nil)
		return none()
	})
}

// StopFocus implements assistant.UIBridge: the screen's own 停止 (a
// stopwatch finishes, a pomodoro is given up).
func (b *bridge) StopFocus() domain.Opt[string] {
	return b.a.onMain(b.a.stopFocus)
}

func (a *assistantState) stopFocus() domain.Opt[string] {
	timer, ok := a.focusTimer()
	if !ok {
		return domain.Some(assistant.UIBridgeUnavailable)
	}
	switch timer.Phase().Kind {
	case domain.FocusIdle:
		return domain.Some("现在没有在专注")
	case domain.FocusResting:
		return domain.Some("现在是休息时间，没有在专注")
	}
	finish := timer.Mode == domain.FocusStopwatch
	a.l.eff.change(func(t *domain.FocusTimer, now int64) domain.Opt[domain.FocusSession] {
		if finish {
			return t.Complete(now)
		}
		return t.Abandon(now)
	}, nil)
	return none()
}

// isFocusing: a focus runs or is paused (the card's 停止专注).
func (a *assistantState) isFocusing() bool {
	e := a.l.eff
	if e == nil || e.store.Load() == nil {
		return false
	}
	k := e.timer.Get().Phase().Kind
	return k == domain.FocusFocusing || k == domain.FocusPaused
}

// stopFocusFromCard is 停止专注 on a result card.
func (a *assistantState) stopFocusFromCard() {
	if why, ok := a.stopFocus().Get(); ok {
		a.l.notice(why, nil)
		return
	}
	a.l.notice("已停止专注", nil)
}

// openFocus is 打开专注 on a result card.
func (a *assistantState) openFocus() {
	a.l.eff.show(domain.FeatureModuleFocus, "")
	a.shown.Set(false)
}

// MARK: Settings

// SetModule implements assistant.UIBridge.
func (b *bridge) SetModule(module domain.FeatureModule, on bool) domain.Opt[string] {
	a := b.a
	return a.onMain(func() domain.Opt[string] {
		if !on && module == domain.FeatureModuleFocus && a.isFocusingNow() {
			return domain.Some("专注计时还没结束，先停止专注再关专注模块")
		}
		a.l.st.change(func(s *data.LocalSettings) { s.SetModule(module, on) })
		return none()
	})
}

func (a *assistantState) isFocusingNow() bool {
	t, ok := a.focusTimer()
	k := t.Phase().Kind
	return ok && (k == domain.FocusFocusing || k == domain.FocusPaused)
}

// SetTaskDefaults implements assistant.UIBridge.
func (b *bridge) SetTaskDefaults(defaults domain.TaskDefaults) domain.Opt[string] {
	a := b.a
	return a.onMain(func() domain.Opt[string] {
		a.l.st.change(func(s *data.LocalSettings) { s.SetDefaults(defaults) })
		return none()
	})
}

// MARK: Rows that aren't tasks

// openRecord opens a habit's, countdown's, list's or filter's row of a
// result card.
func (a *assistantState) openRecord(key string, change int) {
	t, ok := a.find(key)
	if !ok {
		return
	}
	for _, c := range t.changes {
		if c.ID != change || t.undone[change] {
			continue
		}
		switch c.Subject {
		case assistant.ChangeHabit:
			a.l.eff.show(domain.FeatureModuleHabits, "detail:"+c.TargetID)
		case assistant.ChangeCountdown:
			a.l.eff.show(domain.FeatureModuleCountdowns, "detail:"+c.TargetID)
		case assistant.ChangeList:
			a.reveal("list:" + c.TargetID)
		case assistant.ChangeFilter:
			a.reveal("filter:" + c.TargetID)
		default:
			return
		}
		a.shown.Set(false)
	}
}
