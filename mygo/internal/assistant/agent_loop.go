// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/AgentLoop.swift.
//
// One conversation with the assistant (Session): every command runs as a
// loop on the device — system prompt + history + the moment's context +
// the command → the model → its tool calls run here → their results back
// to the model → … until it answers without calling a tool, at most 8
// requests. Writes go through data.TaskRepo, so sync, reminders and widgets
// follow as for any other change.
//
//	session := assistant.NewSession(client, repo, config, assistant.SessionOptions{Bridge: bridge})
//	session.Send("明天下午3点开会 #工作", snapshot, assistant.TierFast, func(e assistant.AgentEvent) {
//		switch e.Kind {
//		case assistant.EventStepStarted, assistant.EventStepFinished: … // e.Step: 查找 · 本周 #工作（12）
//		case assistant.EventChanged: …                                // e.Change: a row of the result card
//		case assistant.EventNeedsConfirmation: … // later: session.Confirm(e.Confirmation.ID, picked)
//		case assistant.EventQuestion: …          // later: session.Answer(e.Question.ID, "写周报")
//		case assistant.EventSuggestion: …        // later: session.Apply(ctx, e.Suggestion.ID, picked, …)
//		case assistant.EventText: …              // e.Text: more of the answer
//		case assistant.EventRemaining: …         // e.Remaining
//		case assistant.EventFailed: …            // e.Err.Message()
//		case assistant.EventTurnFinished: …      // always last; e.Result.ChangeSet for 撤销全部
//		}
//	})
//
// Several tool calls in one reply run in order (writes depend on each
// other) and their results go back together. A batch the policy holds back
// (Policy) waits for Confirm / Decline; `ask_user` waits for Answer;
// Cancel stops waiting and the request. Undo (Undo, UndoItem) isn't taken
// while a turn runs. A conversation idle for 10 minutes starts afresh at
// the next command (Reset does it at once); refs (`t1` …) last as long as
// the conversation.
//
// The system prompt never changes and the context goes in its own message
// after the history, so the provider's prefix cache keeps hitting. On the
// smart tier the model's thinking (`reasoning_content`) is kept on its
// assistant messages and sent back, as DeepSeek's thinking mode requires.
//
// # Threads
//
// Session is safe for use from any goroutine. Send and Offer return at
// once; the turn runs on a goroutine of its own, and the onEvent callback
// is called on that goroutine, one event at a time, in order, never while
// the session holds a lock — so it may call Confirm, Answer, Cancel or any
// other method; EventTurnFinished is always the last call for a turn, and
// by then the session takes the next command. A callback that touches the
// screens hops to the UI thread itself. UIBridge methods are called on the
// turn's goroutine too. Every turn's goroutine ends with the turn (Cancel
// ends a turn that waits for a model, a confirmation or an answer).
//
// Differences from Swift, where an actor allows interleaving: Apply holds
// the session like a turn while it runs (a Send meanwhile is refused with
// ErrInProgress), and Reset during a turn forgets the refs when the next
// turn starts rather than at once.

package assistant

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// MARK: - Events

// AgentStep is one tool call as a chip: 查找 · 本周 #工作 未完成（12）.
type AgentStep struct {
	// ID is the tool call's id.
	ID      string
	Tool    string
	Label   string
	IsError bool
}

// ConfirmationRequest is a batch held back for the person to confirm:
// every row can be unticked.
type ConfirmationRequest struct {
	ID string
	// Title: 修改 · 8 个任务.
	Title string
	Items []ConfirmationItem
}

// ConfirmationItem is one row of a ConfirmationRequest.
type ConfirmationItem struct {
	// ID is what to pass back to Confirm.
	ID int
	// TargetID is the task (list …) id, to open it.
	TargetID domain.Opt[string]
	Title    string
	// Summary is what will happen: 日期 → 下周一.
	Summary string
}

// QuestionRequest is the model asking something (`ask_user`); answer with
// Answer.
type QuestionRequest struct {
	ID       string
	Question string
	// Options are buttons; may be empty (free text).
	Options []string
}

// SuggestionCard holds suggestions (`suggest_changes`): nothing is written
// until Apply.
type SuggestionCard struct {
	ID    string
	Title string
	Items []SuggestionItem
}

// SuggestionItem is one row of a SuggestionCard.
type SuggestionItem struct {
	ID      int
	Summary string
	Reason  domain.Opt[string]
}

// TurnResult is how a turn ended.
type TurnResult struct {
	Turn TurnID
	// ChangeSet is everything it changed, for the card and 撤销全部.
	ChangeSet ChangeSet
	// Remaining is the requests left today (server only), when the server
	// said.
	Remaining domain.Opt[int]
	// Text is the model's last words.
	Text string
	// Err is set when the turn failed or was cancelled; the changes made
	// before that stay (and can be undone).
	Err domain.Opt[AssistantError]
	// Focus is a focus the turn started and left running (the `focus`
	// tool): not undoable, so the card offers 停止 (UIBridge.StopFocus)
	// instead.
	Focus domain.Opt[FocusRequest]
}

// AgentEventKind is which case of AgentEvent it is.
type AgentEventKind int

const (
	// EventStepStarted: Step.
	EventStepStarted AgentEventKind = iota
	// EventStepFinished: Step.
	EventStepFinished
	// EventChanged: a change was written (Change), a row for the result card.
	EventChanged
	// EventNeedsConfirmation: the loop waits for Confirm / Decline
	// (Confirmation).
	EventNeedsConfirmation
	// EventQuestion: the loop waits for Answer (Question).
	EventQuestion
	// EventSuggestion: Suggestion.
	EventSuggestion
	// EventText: more of the model's text (Text).
	EventText
	// EventRemaining: requests left today, server only (Remaining).
	EventRemaining
	// EventFailed: Err.
	EventFailed
	// EventTurnFinished: always the last event of a turn (Result).
	EventTurnFinished
)

// AgentEvent is one thing that happened in a turn: Swift's enum with
// associated values, as a kind and the payload that kind uses.
type AgentEvent struct {
	Kind         AgentEventKind
	Step         AgentStep
	Change       RecordedChange
	Confirmation ConfirmationRequest
	Question     QuestionRequest
	Suggestion   SuggestionCard
	Text         string
	Remaining    int
	Err          AssistantError
	Result       TurnResult
}

// MARK: - The session

// Session defaults.
const (
	DefaultMaxSteps           = 8
	DefaultSmartMaxTokens     = 8192
	DefaultIdleTimeout        = 10 * time.Minute
	DefaultMaxHistoryMessages = 60
)

// SessionOptions are a Session's settings; zero values are the defaults.
type SessionOptions struct {
	// Bridge is the screens' bridge (nil: none, as in a shortcut).
	Bridge UIBridge
	// Clock is now (time.Now when nil): the idle timeout counts with it.
	Clock func() time.Time
	// MaxSteps is the most requests a turn makes (DefaultMaxSteps).
	MaxSteps int
	// MaxTokens is the output budget of a fast request (DefaultMaxTokens).
	MaxTokens int
	// SmartMaxTokens is a smart one's (DefaultSmartMaxTokens): its thinking
	// counts against it, and a plan or a review thinks long enough to run
	// out of 2048 and come back empty. The server caps it (8192 by
	// default).
	SmartMaxTokens int
	// IdleTimeout is how long a conversation may idle before it starts
	// afresh (DefaultIdleTimeout).
	IdleTimeout time.Duration
	// MaxHistoryMessages is the messages of past turns kept for follow-ups,
	// at turn boundaries (DefaultMaxHistoryMessages).
	MaxHistoryMessages int
}

// Session is one conversation with the assistant (Swift's
// AssistantSession). Make it with NewSession.
type Session struct {
	repo           *data.TaskRepo
	client         LLMClient
	clock          func() time.Time
	maxSteps       int
	maxTokens      int
	smartMaxTokens int
	idleTimeout    time.Duration
	maxHistory     int

	// exec belongs to whoever holds busy: the turn's goroutine, or Apply.
	exec *toolExecutor
	// undoMu keeps undos one at a time (they read and write turns' sets).
	undoMu sync.Mutex

	mu            sync.Mutex
	busy          bool
	cancel        context.CancelFunc
	history       []LLMMessage
	lastActivity  domain.Opt[time.Time]
	resetRefs     bool
	confirmations map[string]chan intSet
	questions     map[string]chan string
	suggestions   map[string][]suggestionDraft
	turns         map[TurnID]ChangeSet
}

// NewSession returns a conversation with client over repo. config gives the
// confirmation threshold.
func NewSession(client LLMClient, repo *data.TaskRepo, config AIConfig, options SessionOptions) *Session {
	s := &Session{
		repo: repo, client: client, clock: options.Clock,
		maxSteps: options.MaxSteps, maxTokens: options.MaxTokens, smartMaxTokens: options.SmartMaxTokens,
		idleTimeout: options.IdleTimeout, maxHistory: options.MaxHistoryMessages,
		confirmations: map[string]chan intSet{}, questions: map[string]chan string{},
		suggestions: map[string][]suggestionDraft{}, turns: map[TurnID]ChangeSet{},
	}
	if s.clock == nil {
		s.clock = time.Now
	}
	if s.maxSteps == 0 {
		s.maxSteps = DefaultMaxSteps
	}
	if s.maxTokens == 0 {
		s.maxTokens = DefaultMaxTokens
	}
	if s.smartMaxTokens == 0 {
		s.smartMaxTokens = DefaultSmartMaxTokens
	}
	if s.idleTimeout == 0 {
		s.idleTimeout = DefaultIdleTimeout
	}
	if s.maxHistory == 0 {
		s.maxHistory = DefaultMaxHistoryMessages
	}
	s.exec = newToolExecutor(repo, Policy{Threshold: config.ConfirmThreshold}, options.Bridge, s.clock)
	return s
}

// Repo returns the session's repository.
func (s *Session) Repo() *data.TaskRepo { return s.repo }

// SetBridge sets the screens' bridge (nil: none, as in a shortcut). It
// counts from the next tool call.
func (s *Session) SetBridge(bridge UIBridge) {
	s.exec.settings.mu.Lock()
	defer s.exec.settings.mu.Unlock()
	s.exec.settings.bridge = bridge
}

// SetConfirmThreshold sets a new confirmation threshold
// (AIConfig.ConfirmThreshold).
func (s *Session) SetConfirmThreshold(threshold int) {
	s.exec.settings.mu.Lock()
	defer s.exec.settings.mu.Unlock()
	s.exec.settings.policy = Policy{Threshold: threshold}
}

// IsRunning reports whether a turn (or Apply) is running.
func (s *Session) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy
}

// MARK: Commands

// Send runs one command and returns at once; the turn's events go to
// onEvent on the turn's goroutine (see Threads). c: where the person is.
// tier: fast for commands; smart for plans and reviews. While another turn
// runs, the command is refused: EventFailed with ErrInProgress, then
// EventTurnFinished.
func (s *Session) Send(text string, c AssistantContext, tier LLMTier, onEvent func(AgentEvent)) {
	if onEvent == nil {
		onEvent = func(AgentEvent) {}
	}
	ctx, ok := s.begin()
	if !ok {
		go refuse(onEvent)
		return
	}
	go s.runTurn(ctx, NewTurnID(), text, c, tier, onEvent)
}

// begin takes the session for a turn; false when one runs.
func (s *Session) begin() (context.Context, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		return nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.busy, s.cancel = true, cancel
	return ctx, true
}

// end gives the session back after a turn.
func (s *Session) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	s.busy, s.cancel = false, nil
}

func refuse(onEvent func(AgentEvent)) {
	turn := NewTurnID()
	onEvent(AgentEvent{Kind: EventFailed, Err: ErrInProgress})
	onEvent(AgentEvent{Kind: EventTurnFinished, Result: TurnResult{Turn: turn, ChangeSet: NewChangeSet(turn),
		Err: domain.Some(ErrInProgress)}})
}

// Cancel stops the running turn: the request, and any wait for a
// confirmation or an answer. Changes already made stay (undo them with the
// result).
func (s *Session) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	clear(s.confirmations)
	clear(s.questions)
}

// Confirm runs the accepted items (ConfirmationItem.ID) of a held-back
// batch.
func (s *Session) Confirm(id string, accepted []int) {
	s.mu.Lock()
	ch, ok := s.confirmations[id]
	delete(s.confirmations, id)
	s.mu.Unlock()
	if ok {
		ch <- intSetOf(accepted)
	}
}

// Decline runs none of a held-back batch.
func (s *Session) Decline(id string) { s.Confirm(id, nil) }

// Answer gives the person's answer to a question.
func (s *Session) Answer(id string, text string) {
	s.mu.Lock()
	ch, ok := s.questions[id]
	delete(s.questions, id)
	s.mu.Unlock()
	if ok {
		ch <- text
	}
}

// Reset starts a new conversation: history and refs go (the turns stay
// undoable).
func (s *Session) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked()
}

func (s *Session) resetLocked() {
	s.history = nil
	s.lastActivity = domain.None[time.Time]()
	if s.busy {
		s.resetRefs = true
	} else {
		s.exec.refs = RefTable{}
	}
}

// MARK: Undo

// Undo undoes everything turn changed and isn't undone yet. ErrInProgress
// while a turn runs; an empty report for a turn it doesn't know.
func (s *Session) Undo(ctx context.Context, turn TurnID) (data.RestoreReport, error) {
	return s.undo(turn, func(set *ChangeSet) (data.RestoreReport, error) { return set.UndoAll(ctx, s.repo) })
}

// UndoItem undoes one row (RecordedChange.ID) of turn's card.
func (s *Session) UndoItem(ctx context.Context, turn TurnID, change int) (data.RestoreReport, error) {
	return s.undo(turn, func(set *ChangeSet) (data.RestoreReport, error) { return set.Undo(ctx, change, s.repo) })
}

func (s *Session) undo(turn TurnID, f func(*ChangeSet) (data.RestoreReport, error)) (data.RestoreReport, error) {
	s.undoMu.Lock()
	defer s.undoMu.Unlock()
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return data.RestoreReport{}, ErrInProgress
	}
	set, ok := s.turns[turn]
	s.mu.Unlock()
	if !ok {
		return data.RestoreReport{}, nil
	}
	set = set.Clone()
	report, err := f(&set)
	s.mu.Lock()
	s.turns[turn] = set
	s.mu.Unlock()
	return report, err
}

// ChangeSet returns turn's changes as they stand (rows undone so far in
// UndoneIDs).
func (s *Session) ChangeSet(turn TurnID) domain.Opt[ChangeSet] {
	s.mu.Lock()
	defer s.mu.Unlock()
	if set, ok := s.turns[turn]; ok {
		return domain.Some(set.Clone())
	}
	return domain.None[ChangeSet]()
}

// MARK: Suggestions

// Apply carries out the accepted items (SuggestionItem.ID) of suggestion
// card id, as a turn of its own (undo it like any other), on the calling
// goroutine. None if there is no such card; ErrInProgress while a turn
// runs. c, when given, is the moment's context.
func (s *Session) Apply(ctx context.Context, id string, accepted []int, c domain.Opt[AssistantContext]) (domain.Opt[TurnResult], error) {
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return domain.None[TurnResult](), ErrInProgress
	}
	drafts, ok := s.suggestions[id]
	if !ok {
		s.mu.Unlock()
		return domain.None[TurnResult](), nil
	}
	s.busy = true
	s.takeResetLocked()
	s.mu.Unlock()

	ex := s.exec
	if moment, ok := c.Get(); ok {
		ex.context = &moment
	}
	turn := NewTurnID()
	set := NewChangeSet(turn)
	picked := intSetOf(accepted)
	var notes []string
	for i, draft := range drafts {
		if !picked[i] {
			continue
		}
		if plan := ex.plan(ctx, draft.call); plan.kind == planWrite {
			outcome := ex.run(ctx, plan.batch, domain.None[intSet](), set.nextID())
			for _, c := range outcome.changes {
				set.append(c)
			}
		}
		notes = append(notes, draft.summary)
	}

	s.mu.Lock()
	delete(s.suggestions, id)
	s.turns[turn] = set.Clone()
	if len(notes) > 0 {
		s.history = append(s.history, UserMessage("（我采纳了这些建议："+strings.Join(notes, "；")+"）"),
			AssistantMessage(domain.Some("好的，已经照做了。"), nil, domain.None[string]()))
	}
	s.busy = false
	s.mu.Unlock()
	return domain.Some(TurnResult{Turn: turn, ChangeSet: set, Text: set.Summary()}), nil
}

// takeResetLocked forgets the refs when Reset asked for it during a turn.
// The caller holds mu and has just taken busy.
func (s *Session) takeResetLocked() {
	if s.resetRefs {
		s.exec.refs = RefTable{}
		s.resetRefs = false
	}
}

// startLocked starts the conversation afresh when it idled too long, and
// notes the activity. The caller holds mu and busy.
func (s *Session) startLocked() {
	now := s.clock()
	if last, ok := s.lastActivity.Get(); ok && now.Sub(last) > s.idleTimeout {
		s.resetLocked()
	}
	s.takeResetLocked()
	s.lastActivity = domain.Some(now)
}

// MARK: Plans worked out on the device

// Offer shows 帮我排一下 / 整理过期 from a button: the plan (local_plan.go)
// as a turn of its own, a suggestion card and a sentence, without asking
// the model. command is what the panel shows for it; the history gets it
// and the card in words, for what is said next. Events as for Send.
func (s *Session) Offer(kind LocalPlanKind, command string, c AssistantContext, onEvent func(AgentEvent)) {
	if onEvent == nil {
		onEvent = func(AgentEvent) {}
	}
	ctx, ok := s.begin()
	if !ok {
		go refuse(onEvent)
		return
	}
	s.mu.Lock()
	s.startLocked()
	s.mu.Unlock()
	s.exec.context = &c
	go s.runOffer(ctx, NewTurnID(), kind, command, onEvent)
}

func (s *Session) runOffer(ctx context.Context, turn TurnID, kind LocalPlanKind, command string, onEvent func(AgentEvent)) {
	ex := s.exec
	var failure domain.Opt[AssistantError]
	text := ""
	var events []AgentEvent
	var detail string
	d, err := s.repo.DB().ReadTaskData(context.WithoutCancel(ctx))
	if err != nil {
		failure = domain.Some(AsAssistantError(err))
	} else {
		ex.data = d
		ex.ctx = context.WithoutCancel(ctx)
		plan := ex.localPlan(kind)
		step := AgentStep{ID: "plan-" + string(turn), Tool: string(ToolPlanDay), Label: plan.label}
		events = append(events, AgentEvent{Kind: EventStepStarted, Step: step}, AgentEvent{Kind: EventStepFinished, Step: step})
		if len(plan.drafts) > 0 {
			events = append(events, AgentEvent{Kind: EventSuggestion, Suggestion: s.card(plan.title, plan.drafts)})
		}
		text = plan.summary
		events = append(events, AgentEvent{Kind: EventText, Text: text})
		detail = plan.detail
	}
	for _, e := range events {
		onEvent(e)
	}
	changes := NewChangeSet(turn)
	s.mu.Lock()
	if !failure.OK {
		s.history = append(s.history, UserMessage(command), AssistantMessage(domain.Some(detail), nil, domain.None[string]()))
		s.trimHistoryLocked()
	}
	s.lastActivity = domain.Some(s.clock())
	s.turns[turn] = changes.Clone()
	s.mu.Unlock()
	s.end()
	if e, ok := failure.Get(); ok {
		onEvent(AgentEvent{Kind: EventFailed, Err: e})
	}
	onEvent(AgentEvent{Kind: EventTurnFinished, Result: TurnResult{Turn: turn, ChangeSet: changes, Text: text, Err: failure}})
}

// MARK: The loop

func (s *Session) runTurn(ctx context.Context, turn TurnID, text string, c AssistantContext, tier LLMTier, onEvent func(AgentEvent)) {
	// Writes and reads aren't cut short by a cancel; the model's request is.
	db := context.WithoutCancel(ctx)
	ex := s.exec
	s.mu.Lock()
	s.startLocked()
	history := slices.Clone(s.history)
	s.mu.Unlock()
	ex.context = &c
	ex.changedWithoutConfirmation = map[string]bool{}
	ex.focusStarted = domain.None[FocusRequest]()
	ex.moduleOverrides = map[domain.FeatureModule]bool{}
	contextText := ContextText(c, &ex.refs)

	messages := []LLMMessage{UserMessage(text)}
	changes := NewChangeSet(turn)
	var remaining domain.Opt[int]
	finalText := ""
	var failure domain.Opt[AssistantError]

	maxTokens := s.maxTokens
	if tier == TierSmart {
		maxTokens = max(s.maxTokens, s.smartMaxTokens)
	}
	for step := 1; step <= max(s.maxSteps, 1); step++ {
		all := make([]LLMMessage, 0, len(history)+len(messages)+2)
		all = append(all, SystemMessage(SystemPrompt))
		all = append(all, history...)
		all = append(all, SystemMessage(contextText))
		all = append(all, messages...)
		request := LLMRequest{Tier: tier, Messages: all, Tools: domain.Some(ToolDefinitions()), MaxTokens: maxTokens}
		var reply, reasoning strings.Builder
		var calls []LLMToolCall
		err := s.client.Stream(ctx, request, func(e LLMEvent) {
			switch e.Kind {
			case LLMRemaining:
				remaining = domain.Some(e.Remaining)
				onEvent(AgentEvent{Kind: EventRemaining, Remaining: e.Remaining})
			case LLMText:
				reply.WriteString(e.Text)
				onEvent(AgentEvent{Kind: EventText, Text: e.Text})
			case LLMReasoning:
				reasoning.WriteString(e.Text)
			case LLMToolCallEvent:
				calls = append(calls, e.ToolCall)
			}
		})
		if err == nil && ctx.Err() != nil {
			err = ErrCancelled
		}
		if err != nil {
			if ctx.Err() != nil {
				failure = domain.Some(ErrCancelled)
			} else {
				failure = domain.Some(AsAssistantError(err))
			}
			break
		}

		thinking := domain.None[string]()
		if reasoning.Len() > 0 {
			thinking = domain.Some(reasoning.String())
		}
		if len(calls) == 0 {
			finalText = reply.String()
			messages = append(messages, AssistantMessage(domain.Some(finalText), nil, thinking))
			break
		}
		said := domain.None[string]()
		if reply.Len() > 0 {
			said = domain.Some(reply.String())
		}
		messages = append(messages, AssistantMessage(said, calls, thinking))
		for _, call := range calls {
			content := `{"error":"已取消"}`
			if ctx.Err() == nil {
				content = s.runCall(ctx, db, call, &changes, onEvent)
			}
			messages = append(messages, ToolMessage(call.ID, content))
		}
		if ctx.Err() != nil {
			failure = domain.Some(ErrCancelled)
			break
		}
		if step == s.maxSteps {
			failure = domain.Some(ErrTooManySteps)
		}
	}

	// History: the whole exchange, or for a turn that didn't finish the
	// command and a note of what was done.
	focus := ex.focusStarted
	s.mu.Lock()
	if f, ok := failure.Get(); ok {
		note := "没有改动。"
		if done := changes.Summary(); done != "" {
			note = "已经做了：" + done + "。"
		}
		s.history = append(s.history, UserMessage(text),
			AssistantMessage(domain.Some("（这一轮没有完成："+f.Message()+"。"+note+"）"), nil, domain.None[string]()))
	} else {
		s.history = append(s.history, messages...)
	}
	s.trimHistoryLocked()
	s.lastActivity = domain.Some(s.clock())
	s.turns[turn] = changes.Clone()
	s.mu.Unlock()
	s.end()
	if f, ok := failure.Get(); ok {
		onEvent(AgentEvent{Kind: EventFailed, Err: f})
	}
	onEvent(AgentEvent{Kind: EventTurnFinished, Result: TurnResult{Turn: turn, ChangeSet: changes, Remaining: remaining,
		Text: finalText, Err: failure, Focus: focus}})
}

// runCall runs one tool call and returns its result for the model. ctx is
// the turn's (cancelled by Cancel); db is for the database work.
func (s *Session) runCall(ctx, db context.Context, call LLMToolCall, changes *ChangeSet, onEvent func(AgentEvent)) string {
	ex := s.exec
	label := call.Name
	if tool, ok := ParseToolName(call.Name); ok {
		label = toolVerb(tool)
	}
	onEvent(AgentEvent{Kind: EventStepStarted, Step: AgentStep{ID: call.ID, Tool: call.Name, Label: label}})
	plan := ex.plan(db, call)
	var outcome toolOutcome
	switch plan.kind {
	case planDone:
		outcome = plan.outcome
	case planWrite:
		batch := plan.batch
		accepted := domain.None[intSet]()
		if batch.needsConfirmation && len(batch.items) > 0 {
			request := ConfirmationRequest{ID: newUUID(), Title: batch.label}
			for _, item := range batch.items {
				request.Items = append(request.Items, ConfirmationItem{ID: item.index, TargetID: item.targetID, Title: item.title,
					Summary: item.summary})
			}
			decision, ok := s.waitConfirmation(ctx, request, onEvent)
			if !ok {
				label := batch.label + " · 已取消"
				onEvent(AgentEvent{Kind: EventStepFinished, Step: AgentStep{ID: call.ID, Tool: call.Name, Label: label, IsError: true}})
				return `{"error":"已取消，没有执行"}`
			}
			accepted = domain.Some(decision)
		}
		outcome = ex.run(db, batch, accepted, changes.nextID())
		for _, c := range outcome.changes {
			changes.append(c)
			onEvent(AgentEvent{Kind: EventChanged, Change: c})
		}
	case planAsk:
		request := QuestionRequest{ID: newUUID(), Question: plan.question, Options: plan.options}
		reply, ok := s.waitAnswer(ctx, request, onEvent)
		content := `{"error":"用户没有回答"}`
		if ok {
			content = domain.JSONFields(domain.JSONField("answer", domain.JSONString(reply))).Encoded()
		}
		outcome = toolOutcome{content: content, isError: !ok, label: "追问 · " + plan.question}
	case planSuggest:
		onEvent(AgentEvent{Kind: EventSuggestion, Suggestion: s.card(plan.title, plan.drafts)})
		note := "建议已经显示给用户，用户采纳后才会执行；不要再用写工具去执行它们"
		if n, ok := plan.note.Get(); ok {
			note += "。" + n
		}
		outcome = toolOutcome{
			content: domain.JSONFields(domain.JSONField("shown", domain.JSONInt(len(plan.drafts))),
				domain.JSONField("note", domain.JSONString(note))).Encoded(),
			label: "建议 · " + strconv.Itoa(len(plan.drafts)) + " 条",
		}
	}
	onEvent(AgentEvent{Kind: EventStepFinished, Step: AgentStep{ID: call.ID, Tool: call.Name, Label: outcome.label, IsError: outcome.isError}})
	return outcome.content
}

// waitConfirmation shows request and waits for Confirm or Decline; false
// when the turn was cancelled first.
func (s *Session) waitConfirmation(ctx context.Context, request ConfirmationRequest, onEvent func(AgentEvent)) (intSet, bool) {
	ch := make(chan intSet, 1)
	s.mu.Lock()
	s.confirmations[request.ID] = ch
	s.mu.Unlock()
	onEvent(AgentEvent{Kind: EventNeedsConfirmation, Confirmation: request})
	select {
	case d := <-ch:
		return d, true
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.confirmations, request.ID)
		s.mu.Unlock()
		return nil, false
	}
}

// waitAnswer asks request and waits for Answer; false when the turn was
// cancelled first.
func (s *Session) waitAnswer(ctx context.Context, request QuestionRequest, onEvent func(AgentEvent)) (string, bool) {
	ch := make(chan string, 1)
	s.mu.Lock()
	s.questions[request.ID] = ch
	s.mu.Unlock()
	onEvent(AgentEvent{Kind: EventQuestion, Question: request})
	select {
	case a := <-ch:
		return a, true
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.questions, request.ID)
		s.mu.Unlock()
		return "", false
	}
}

// card returns a suggestion card for drafts, kept until it's applied.
func (s *Session) card(title string, drafts []suggestionDraft) SuggestionCard {
	card := SuggestionCard{ID: newUUID(), Title: title}
	for i, d := range drafts {
		card.Items = append(card.Items, SuggestionItem{ID: i, Summary: d.summary, Reason: d.reason})
	}
	s.mu.Lock()
	s.suggestions[card.ID] = drafts
	s.mu.Unlock()
	return card
}

// trimHistoryLocked drops the oldest turns beyond maxHistory, whole turns
// only (a turn starts at a user message), so tool results never lose their
// call. The caller holds mu.
func (s *Session) trimHistoryLocked() {
	if len(s.history) <= s.maxHistory {
		return
	}
	start := len(s.history) - s.maxHistory
	for start < len(s.history) && s.history[start].Role != RoleUser {
		start++
	}
	s.history = slices.Clone(s.history[start:])
}
