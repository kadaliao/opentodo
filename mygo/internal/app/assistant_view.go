package app

// The assistant's turns as the panel draws them (AssistantPanel.swift's
// TurnView, PreviousTurnLine; AssistantCards.swift): plain values with the
// words and icons worked out here, and AssistantModel, what the screens
// call.

import (
	"strconv"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// quickSuggestions: up to this many follow-ups without reasons are
// one-click buttons (SuggestionsCard.quickLimit).
const quickSuggestions = 3

// view is the conversation, read in a binding.
func (a *assistantState) view() ui.AssistantView {
	turns := a.turns.Get()
	running := a.running.Get()
	phone := a.l.c.Size().Get().Width < ui.PhoneWidth
	v := ui.AssistantView{Running: running, Context: a.contextLabel()}
	var current *turn
	if len(turns) > 0 {
		current = &turns[len(turns)-1]
	}
	switch {
	case current != nil && current.question != nil:
		v.Placeholder = "点选项，或者输入回答"
		if len(current.question.Options) == 0 {
			v.Placeholder = "输入回答"
		}
	case current != nil && current.confirmation != nil:
		v.Placeholder = "回车执行，Esc 取消，或者说要怎么改"
		if phone {
			v.Placeholder = "点“执行”，或者说要怎么改"
		}
	case running:
		v.Placeholder = "正在处理…"
	case len(turns) == 0 && phone:
		v.Placeholder = "说一句要做的事，比如“明天下午3点开会 #工作”"
	case len(turns) == 0:
		v.Placeholder = "说一件事，或者问一个问题"
	default:
		v.Placeholder = "接着说，或者说一件新的事"
	}
	waiting := current != nil && (current.question != nil || current.confirmation != nil)
	switch {
	case running && !waiting:
		v.Action = "stop"
	case strings.TrimSpace(a.input.Get()) != "":
		v.Action = "send"
	}
	remaining := a.remaining.Get()
	for i, t := range turns {
		if i < len(turns)-1 {
			v.Turns = append(v.Turns, ui.TurnView{Key: t.key, Command: t.command, Outcome: outcome(t)})
			continue
		}
		v.Turns = append(v.Turns, a.turnView(t, remaining))
	}
	return v
}

// outcome is an earlier command's line's end.
func outcome(t turn) string {
	switch {
	case t.allUndone():
		return "已撤回"
	case len(t.changes) > 0:
		return changesSummary(t)
	case t.savedTaskID != "":
		return "存进了收集箱"
	}
	if e, ok := t.err.Get(); ok {
		return e.Message()
	}
	if t.navigated {
		return "已打开"
	}
	return ""
}

// stepIcon is a tool's chip icon.
func stepIcon(tool string) string {
	switch tool {
	case "find_tasks", "get_stats":
		return "search"
	case "get_task":
		return "file-text"
	case "create_tasks":
		return "plus"
	case "update_tasks":
		return "pencil"
	case "complete_tasks":
		return "check"
	case "trash_tasks":
		return "trash-2"
	case "restore_tasks":
		return "undo-2"
	case "edit_subtasks":
		return "list-checks"
	case "manage_lists":
		return "list"
	case "navigate":
		return "navigation"
	case "ask_user":
		return "circle-question-mark"
	case "suggest_changes":
		return "lightbulb"
	}
	return "sparkles"
}

// changeIcon is a row's icon for what isn't a task.
func changeIcon(subject assistant.ChangeSubject) string {
	switch subject {
	case assistant.ChangeList:
		return "list"
	case assistant.ChangeSection:
		return "square-stack"
	case assistant.ChangeFilter:
		return "list-filter"
	case assistant.ChangeHabit:
		return "leaf"
	case assistant.ChangeCountdown:
		return "hourglass"
	}
	return "circle"
}

func errorIcon(e assistant.AssistantError) string {
	switch e {
	case assistant.ErrNetwork:
		return "wifi-off"
	case assistant.ErrQuota:
		return "hourglass"
	case assistant.ErrSignedOut:
		return "circle-user"
	}
	return "triangle-alert"
}

// turnView is the current command.
func (a *assistantState) turnView(t turn, remaining int) ui.TurnView {
	l := a.l
	d := l.derived.Get()
	now := l.now.Get()
	v := ui.TurnView{Key: t.key, Command: t.command, Marks: l.preview(t.command).Marks, Answer: strings.TrimSpace(t.text)}
	for _, x := range t.exchanges {
		v.Exchanges = append(v.Exchanges, ui.Exchange{Question: x.question, Answer: x.answer})
	}
	anyRunning := false
	for _, st := range t.steps {
		anyRunning = anyRunning || st.running
		v.Steps = append(v.Steps, ui.StepChip{ID: st.step.ID, Label: st.step.Label, Icon: stepIcon(st.step.Tool),
			Running: st.running, Failed: st.step.IsError})
	}
	if !t.finished && t.confirmation == nil && t.question == nil && !anyRunning {
		v.Thinking = "正在理解…"
		if len(t.steps) > 0 {
			v.Thinking = "正在想下一步…"
		}
	}
	if c := t.confirmation; c != nil {
		card := &ui.ConfirmCard{Title: c.Title}
		for _, it := range c.Items {
			picked := t.picked[it.ID]
			if picked {
				card.Picked++
			}
			card.Items = append(card.Items, ui.ConfirmItem{ID: it.ID, Title: it.Title, Summary: it.Summary, Picked: picked})
		}
		v.Confirmation = card
	}
	if q := t.question; q != nil {
		v.Question = &ui.QuestionCard{Question: q.Question, Options: q.Options}
	}
	if len(t.changes) > 0 {
		card := &ui.ChangeCard{AllUndone: t.allUndone(), Undoing: t.undoing, CanUndo: !a.running.Get() && t.turnID != "",
			Note: t.undoNote}
		if card.AllUndone {
			card.Footer = "已全部撤回"
		} else {
			card.Footer = changesSummary(t)
		}
		for _, c := range t.changes {
			undone := t.undone[c.ID]
			row := ui.ChangeRow{ID: c.ID, Title: c.Title, Icon: changeIcon(c.Subject), Marks: c.Marks, Undone: undone}
			if c.Subject == assistant.ChangeTask {
				task, live := d.tasks[c.TargetID]
				if !live {
					task, live = c.Task().Get()
				}
				if live {
					r := l.row(d, task, now, true)
					row.Task = &r
				}
				_, exists := d.tasks[c.TargetID]
				row.Opens = exists
			} else {
				row.Opens = !undone && c.Subject != assistant.ChangeSection
			}
			card.Rows = append(card.Rows, row)
		}
		v.Changes = card
	}
	if f, ok := t.focus.Get(); ok {
		parts := []string{}
		if title, ok := f.TaskTitle.Get(); ok && title != "" {
			parts = append(parts, title)
		}
		if f.Stopwatch {
			parts = append(parts, "正计时")
		} else {
			minutes := f.Minutes.Or(l.eff.focusSettings.Get().PomodoroMinutes)
			parts = append(parts, strconv.Itoa(minutes)+" 分钟")
		}
		v.Focus = &ui.FocusCard{Running: a.isFocusing(), Detail: strings.Join(parts, " · ")}
	}
	for _, c := range t.suggestions {
		if t.suggestionsDone[c.ID] {
			continue
		}
		card := ui.SuggestionCardView{ID: c.ID, Title: c.Title, Quick: len(c.Items) <= quickSuggestions}
		for _, it := range c.Items {
			reason := it.Reason.Or("")
			if reason != "" {
				card.Quick = false
			}
			picked := t.suggestionPicked[c.ID][it.ID]
			if picked {
				card.Picked++
			}
			card.Items = append(card.Items, ui.SuggestionRow{ID: it.ID, Summary: it.Summary, Reason: reason, Picked: picked})
		}
		v.Suggestions = append(v.Suggestions, card)
	}
	if e, ok := t.err.Get(); ok {
		ev := &ui.ErrorView{Message: e.Message(), Icon: errorIcon(e)}
		switch {
		case t.unavailable() && len(t.changes) == 0:
			ev.Card = true
			if t.sent == "" {
				ev.Saved = "正在把原话存进收集箱…"
				if t.savedTaskID != "" {
					ev.Saved = "原话已经存进收集箱，没有丢。"
				}
			}
			if task, ok := d.tasks[t.savedTaskID]; ok && t.savedTaskID != "" {
				r := l.row(d, task, now, true)
				ev.SavedTask = &r
			}
			switch {
			case e == assistant.ErrSignedOut:
				ev.Settings = "去登录或设置 AI 服务"
			case e == assistant.ErrNotConfigured, e == assistant.ErrQuota, e.IsUpstream():
				ev.Settings = "打开 AI 设置"
			}
			ev.Retry = t.finished && e != assistant.ErrSignedOut && e != assistant.ErrNotConfigured
		case e == assistant.ErrCancelled:
			ev.Message = "已停止，做了的改动可以撤销"
			ev.Cancelled = true
		default:
			ev.Retry = t.finished && len(t.changes) == 0
		}
		v.Error = ev
	}
	v.Nothing = t.finished && len(t.changes) == 0 && v.Answer == "" && !t.err.OK && len(t.suggestions) == 0 && !t.navigated && !t.focus.OK
	if t.finished && remaining >= 0 && remaining <= 20 {
		v.Remaining = "今天还能用 " + strconv.Itoa(remaining) + " 次"
	}
	return v
}

// model is the assistant for the screens.
func (a *assistantState) model() *ui.AssistantModel {
	return &ui.AssistantModel{
		Enabled:           a.enabled,
		Shown:             a.shown,
		Route:             a.route,
		Input:             a.input,
		View:              a.view,
		Preview:           a.l.preview,
		Submit:            a.submit,
		Stop:              a.stop,
		Closed:            a.closed,
		DismissContext:    func() { a.contextOff.Set(true) },
		NewConversation:   a.newConversation,
		Confirm:           a.confirm,
		Decline:           a.decline,
		ToggleConfirm:     a.toggleConfirm,
		PickAllConfirm:    a.pickAllConfirm,
		Answer:            a.answer,
		UndoAll:           a.undoAll,
		UndoItem:          a.undoItem,
		OpenRecord:        a.openRecord,
		ToggleSuggestion:  a.toggleSuggestion,
		PickAllSuggestion: a.pickAllSuggestion,
		ApplySuggestion:   a.applySuggestion,
		DismissSuggestion: a.dismissSuggestion,
		StopFocus:         a.stopFocusFromCard,
		OpenFocus:         a.openFocus,
		Retry:             a.retry,
		Plan:              a.runPlan,
		ClosePlan:         a.closePlan,
		Settings:          a.settingsModel(),
		Review:            a.review.model(),
	}
}
