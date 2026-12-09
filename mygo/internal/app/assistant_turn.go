package app

// One command to the assistant as the panel shows it (AssistantTurn.swift):
// what was said, the steps as they run, the rows it changed, a
// confirmation or a question it waits on, suggestions, its answer, and how
// it ended. assistantState builds it from the session's events (apply), so
// the translation is a plain function of the events, tested on its own.

import (
	"slices"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// stepState is a tool call as a chip: running or done.
type stepState struct {
	step    assistant.AgentStep
	running bool
}

// exchange is a question asked in a turn and what was answered.
type exchange struct{ question, answer string }

// turn is one command. It is a value: assistantState replaces it in its
// signal on every event, so its slices and maps are copied before they
// change (clone).
type turn struct {
	// key names it for the panel's actions.
	key string
	// command is the words as typed; sent what went to the model when it
	// isn't command (a button's fixed request).
	command string
	sent    string
	// session is the one it ran on: its undo goes back there.
	session *assistant.Session
	steps   []stepState
	// changes are the result card's rows, in order; undone the rows
	// undone (unticked, or 撤销全部).
	changes []assistant.RecordedChange
	undone  map[int]bool
	// text is the model's words (streamed, then its final answer).
	text string
	// confirmation and picked: a batch waiting, the rows still ticked.
	confirmation *assistant.ConfirmationRequest
	picked       map[int]bool
	question     *assistant.QuestionRequest
	exchanges    []exchange
	suggestions  []assistant.SuggestionCard
	// suggestionPicked are the ticked items per card; suggestionsDone the
	// cards taken or turned down.
	suggestionPicked map[string]map[int]bool
	suggestionsDone  map[string]bool
	err              domain.Opt[assistant.AssistantError]
	// savedTaskID is the command kept in 收集箱 by quick add because the
	// assistant couldn't take it.
	savedTaskID string
	turnID      assistant.TurnID
	finished    bool
	// undoNote is what undoing said (有 1 个任务之后改过，没有撤回).
	undoNote string
	// navigated: the turn opened something (`navigate`).
	navigated bool
	undoing   bool
	// focus is the focus the turn started (and hadn't stopped).
	focus domain.Opt[assistant.FocusRequest]
}

// clone copies what apply and the actions change in place.
func (t turn) clone() turn {
	t.steps = slices.Clone(t.steps)
	t.changes = slices.Clone(t.changes)
	t.undone = cloneIntSet(t.undone)
	t.picked = cloneIntSet(t.picked)
	t.exchanges = slices.Clone(t.exchanges)
	t.suggestions = slices.Clone(t.suggestions)
	sp := make(map[string]map[int]bool, len(t.suggestionPicked))
	for k, v := range t.suggestionPicked {
		sp[k] = cloneIntSet(v)
	}
	t.suggestionPicked = sp
	done := make(map[string]bool, len(t.suggestionsDone))
	for k, v := range t.suggestionsDone {
		done[k] = v
	}
	t.suggestionsDone = done
	return t
}

func cloneIntSet(m map[int]bool) map[int]bool {
	out := make(map[int]bool, len(m))
	for k, v := range m {
		if v {
			out[k] = true
		}
	}
	return out
}

// active are the rows not undone.
func (t turn) active() []assistant.RecordedChange {
	var out []assistant.RecordedChange
	for _, c := range t.changes {
		if !t.undone[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

func (t turn) allUndone() bool { return len(t.changes) > 0 && len(t.active()) == 0 }

// unavailable: the assistant couldn't be used at all this time (the words
// went to quick add instead).
func (t turn) unavailable() bool {
	e, ok := t.err.Get()
	return ok && fallsBack(e)
}

// fallsBack reports the errors after which the words go to 收集箱: the
// assistant couldn't be reached or used at all (AssistantModel.fallsBack;
// not cancelled, too many steps, or busy with another command).
func fallsBack(e assistant.AssistantError) bool { return assistant.BackgroundFallsBack(e) }

// apply takes in one event of the session.
func (t *turn) apply(e assistant.AgentEvent) {
	switch e.Kind {
	case assistant.EventStepStarted, assistant.EventStepFinished:
		running := e.Kind == assistant.EventStepStarted
		st := stepState{step: e.Step, running: running}
		if i := slices.IndexFunc(t.steps, func(x stepState) bool { return x.step.ID == e.Step.ID }); i >= 0 {
			t.steps[i] = st
		} else {
			t.steps = append(t.steps, st)
		}
		if !running && e.Step.Tool == string(assistant.ToolNavigate) && !e.Step.IsError {
			t.navigated = true
		}
	case assistant.EventChanged:
		if !slices.ContainsFunc(t.changes, func(c assistant.RecordedChange) bool { return c.ID == e.Change.ID }) {
			t.changes = append(t.changes, e.Change)
		}
	case assistant.EventNeedsConfirmation:
		r := e.Confirmation
		t.confirmation = &r
		t.picked = map[int]bool{}
		for _, it := range r.Items {
			t.picked[it.ID] = true
		}
	case assistant.EventQuestion:
		q := e.Question
		t.question = &q
	case assistant.EventSuggestion:
		t.suggestions = append(t.suggestions, e.Suggestion)
		if t.suggestionPicked == nil {
			t.suggestionPicked = map[string]map[int]bool{}
		}
		picked := map[int]bool{}
		for _, it := range e.Suggestion.Items {
			picked[it.ID] = true
		}
		t.suggestionPicked[e.Suggestion.ID] = picked
	case assistant.EventText:
		t.text += e.Text
	case assistant.EventRemaining:
	case assistant.EventFailed:
		t.err = domain.Some(e.Err)
	case assistant.EventTurnFinished:
		r := e.Result
		t.finished = true
		t.turnID = r.Turn
		t.changes = r.ChangeSet.Changes()
		t.undone = map[int]bool{}
		for _, id := range r.ChangeSet.UndoneIDs() {
			t.undone[id] = true
		}
		// The streamed text may hold words said before tool calls; the
		// last answer is what counts.
		if r.Text != "" {
			t.text = r.Text
		}
		t.err = r.Err
		t.focus = r.Focus
		t.confirmation = nil
		t.question = nil
		for i := range t.steps {
			t.steps[i].running = false
		}
	}
}
