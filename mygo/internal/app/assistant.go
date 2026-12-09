package app

// The AI assistant of a window (AssistantModel.swift): the conversation
// (assistant.Session), its events turned into what the panel shows (turn,
// assistant_view.go), a snapshot of where the person is for each command,
// and the session's UIBridge (opening views, focus, settings).
//
// Threads. The session runs a command on a goroutine of its own and calls
// back there; every event is posted to the main thread (Context.Post) and
// only there does it change the turns' signal. The bridge's methods, also
// on the turn's goroutine, post their work to the main thread and wait for
// its answer. Undo and applying a suggestion run on a goroutine of their
// own (they write through the repository: never on the main thread), their
// outcome posted back. Live.Wait waits for all of it (wait).
//
// When the assistant can't be used — no sign-in and no service of one's
// own, offline, the day's requests used up, the provider failing — the
// words go to 收集箱 as quick add reads them and the card says why:
// nothing said is lost (assistant.SaveToInbox).

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/assistant"
	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// AIOptions are the assistant's (Options.AI); the zero value is the app's.
type AIOptions struct {
	// Prefs keep AIConfig (设置 → AI 助手); nil reads them from the
	// database's key_values as the view is made (LoadAIPrefs).
	Prefs assistant.Prefs
	// Keys keep the custom service's key (OpenAIKeyStore); nil: this
	// device can't keep one, so the custom service can't be used.
	Keys data.TokenStore
	// MakeClient makes the model's client for a command; nil is
	// assistant.MakeLLMClient. Tests put a scripted model here.
	MakeClient func(config assistant.AIConfig, account domain.Opt[data.Account], keys data.TokenStore) (assistant.LLMClient, error)
	// FetchStatus asks the server for today's requests; nil is
	// assistant.FetchAIStatus.
	FetchStatus func(ctx context.Context, account data.Account) (assistant.AIStatus, error)
}

// assistantShownTurns are the commands of a conversation shown at most;
// assistantIdleReset is how long one may idle before it starts afresh.
const (
	assistantShownTurns = 4
	assistantIdleReset  = 10 * time.Minute
)

// assistantState is the assistant of a Live.
type assistantState struct {
	l     *Live
	prefs assistant.Prefs
	keys  data.TokenStore
	make  func(assistant.AIConfig, domain.Opt[data.Account], data.TokenStore) (assistant.LLMClient, error)
	fetch func(context.Context, data.Account) (assistant.AIStatus, error)

	// config mirrors the prefs on the main thread.
	config *mui.Signal[assistant.AIConfig]
	shown  *mui.Signal[bool]
	input  *mui.Signal[string]
	turns  *mui.Signal[[]turn]
	// running: a command (or an undo, or a suggestion taken) runs.
	running *mui.Signal[bool]
	// contextOff: the chip's × (until the panel closes).
	contextOff *mui.Signal[bool]
	// remaining is today's requests left on the server, -1 unknown.
	remaining *mui.Signal[int]
	// route asks the window to open something (assistant_host.go).
	route *mui.Signal[ui.AssistantRoute]
	// closedDay is the day the 今日计划 card was closed (LocalSettings').
	closedDay *mui.Signal[domain.Opt[domain.Day]]
	// keyStored: a key for the custom service is kept.
	keyStored *mui.Signal[bool]
	// status is 设置 → AI 助手's 今天 line.
	status *mui.Signal[aiStatusLine]
	// review is 回顾 (review.go).
	review *review

	// Main thread only.
	session      *assistant.Session
	sessionKey   string
	lastActivity time.Time
	// cancelRequested: 停止 before the session started the turn.
	cancelRequested bool
	// queued are words said over a confirmation, sent once the declined
	// turn ends.
	queued   string
	sequence int

	// busy counts the goroutines and posts under way (idle).
	busy atomic.Int64
}

// newAssistant starts the assistant's state; it reads the prefs now.
func newAssistant(l *Live, o AIOptions) *assistantState {
	a := &assistantState{l: l, prefs: o.Prefs, keys: o.Keys, make: o.MakeClient, fetch: o.FetchStatus}
	if a.prefs == nil {
		a.prefs = LoadAIPrefs(context.Background(), l.db)
	}
	if a.make == nil {
		a.make = func(c assistant.AIConfig, acct domain.Opt[data.Account], keys data.TokenStore) (assistant.LLMClient, error) {
			return assistant.MakeLLMClient(context.Background(), c, acct, keys)
		}
	}
	if a.fetch == nil {
		a.fetch = func(ctx context.Context, acct data.Account) (assistant.AIStatus, error) {
			return assistant.FetchAIStatus(ctx, nil, acct.ServerURL, acct.Token)
		}
	}
	a.config = mui.NewSignal(assistant.LoadAIConfig(a.prefs))
	a.shown = mui.NewSignal(false)
	a.input = mui.NewSignal("")
	a.turns = mui.NewSignalFunc[[]turn](nil, nil)
	a.running = mui.NewSignal(false)
	a.contextOff = mui.NewSignal(false)
	a.remaining = mui.NewSignal(-1)
	a.route = mui.NewSignal(ui.AssistantRoute{})
	a.closedDay = mui.NewSignal(l.opts.Settings.PlanCardClosed())
	a.keyStored = mui.NewSignal(false)
	a.status = mui.NewSignal(aiStatusLine{})
	unsubscribe := l.opts.Settings.Subscribe(func() {
		day := l.opts.Settings.PlanCardClosed()
		l.c.Post(func() { a.closedDay.Set(day) })
	})
	mui.OnCleanup(unsubscribe)
	a.review = newReview(l, a)
	a.loadKeyState()
	return a
}

func (a *assistantState) begin() { a.busy.Add(1) }
func (a *assistantState) end()   { a.busy.Add(-1) }

// idle reports whether no command, undo, key or bridge call is under way
// and nothing they posted waits for the main thread. Tests run frames
// until it is: what is under way may wait for the main thread, so
// waiting on it there would never end.
func (a *assistantState) idle() bool { return a.busy.Load() == 0 }

// post runs fn on the main thread, counted for wait.
func (a *assistantState) post(fn func()) {
	a.begin()
	a.l.c.Post(func() {
		defer a.end()
		fn()
	})
}

// onMain runs fn on the main thread and waits for its answer: the bridge,
// called on the turn's goroutine. A window gone answers that it is.
func (a *assistantState) onMain(fn func() domain.Opt[string]) domain.Opt[string] {
	ch := make(chan domain.Opt[string], 1)
	a.post(func() { ch <- fn() })
	select {
	case r := <-ch:
		return r
	case <-time.After(10 * time.Second):
		return domain.Some("界面已经关闭了")
	}
}

// MARK: - Derived

func (a *assistantState) enabled() bool { return a.config.Get().Enabled }

func (a *assistantState) current() (turn, bool) {
	ts := a.turns.Get()
	if len(ts) == 0 {
		return turn{}, false
	}
	return ts[len(ts)-1], true
}

// peekCurrent is current, untracked.
func (a *assistantState) peekCurrent() (turn, bool) {
	ts := a.turns.Peek()
	if len(ts) == 0 {
		return turn{}, false
	}
	return ts[len(ts)-1], true
}

// update changes the turn with key in place (a copy, so the signal sees a
// new value).
func (a *assistantState) update(key string, fn func(*turn)) {
	ts := slices.Clone(a.turns.Peek())
	for i := range ts {
		if ts[i].key == key {
			t := ts[i].clone()
			fn(&t)
			ts[i] = t
			a.turns.Set(ts)
			return
		}
	}
}

// find is the turn with key.
func (a *assistantState) find(key string) (turn, bool) {
	for _, t := range a.turns.Peek() {
		if t.key == key {
			return t, true
		}
	}
	return turn{}, false
}

// account is the signed-in account, read on the main thread.
func (a *assistantState) account() domain.Opt[data.Account] {
	if a.l.opts.Sync == nil {
		return domain.None[data.Account]()
	}
	return a.l.opts.Sync.State().Account
}

// canAsk: a request can go somewhere — signed in for the server, or a
// service of one's own filled in (TodayPlanCard.canAsk).
func (a *assistantState) canAsk() bool {
	c := a.config.Get()
	if c.Provider == assistant.ProviderCustom {
		return c.IsCustomComplete() && a.keyStored.Get()
	}
	acct, ok := a.account().Get()
	return ok && acct.Token != ""
}

// MARK: - The context

// openTaskID is the task open where the person is (the detail, or the
// calendar's).
func (a *assistantState) openTaskID() string {
	if strings.HasPrefix(a.l.current.Peek(), "module:") {
		return ""
	}
	return a.l.selected.Peek()
}

// picked are the tasks picked together (多选).
func (a *assistantState) picked() []string {
	if a.l.picks == nil {
		return nil
	}
	return pickedIDs(a.l.picks.Peek().picked)
}

// pickedIDs are the tasks picked, sorted (the order shown isn't known
// here).
func pickedIDs(sel domain.TaskSelection) []string {
	return slices.Sorted(maps.Keys(sel.IDs))
}

// contextLabel is 正在看：工作 · 已选 3 个; "" when the person took it away.
func (a *assistantState) contextLabel() string {
	if a.contextOff.Get() {
		return ""
	}
	parts := []string{a.viewName()}
	if n := len(a.pickedTracked()); n > 0 {
		parts = append(parts, "已选 "+strconv.Itoa(n)+" 个")
	} else if id := a.openTaskIDTracked(); id != "" {
		if t, ok := a.l.derived.Get().tasks[id]; ok {
			title := t.Title
			if len([]rune(title)) > 14 {
				title = domain.CharacterPrefix(title, 13) + "…"
			}
			parts = append(parts, title)
		}
	}
	return "正在看：" + strings.Join(parts, " · ")
}

func (a *assistantState) pickedTracked() []string {
	if a.l.picks == nil {
		return nil
	}
	return pickedIDs(a.l.picks.Get().picked)
}

func (a *assistantState) openTaskIDTracked() string {
	if strings.HasPrefix(a.l.current.Get(), "module:") {
		return ""
	}
	return a.l.selected.Get()
}

// viewName is what the window shows, in words (回顾, 日历, 今天, 工作).
func (a *assistantState) viewName() string {
	id := a.l.current.Get()
	if mod, ok := strings.CutPrefix(id, "module:"); ok {
		return moduleName(mod)
	}
	if a.review.shown.Get() && id == "smart:completed" {
		return "回顾"
	}
	v, ok := parseView(id)
	if !ok {
		return ""
	}
	d := a.l.derived.Get()
	return domain.ViewTitle(v, d.lists, d.filters)
}

func moduleName(mod string) string {
	switch mod {
	case "calendar":
		return "日历"
	case string(domain.FeatureModuleMatrix):
		return "四象限"
	case string(domain.FeatureModuleFocus):
		return "专注"
	case string(domain.FeatureModuleHabits):
		return "习惯"
	case string(domain.FeatureModuleCountdowns):
		return "倒数日"
	}
	return mod
}

// snapshot is where the person is, taken now on the main thread.
func (a *assistantState) snapshot() assistant.AssistantContext {
	l := a.l
	var modules []domain.FeatureModule
	settings := l.opts.Settings.Settings()
	for _, m := range domain.AllFeatureModules() {
		if settings.IsOn(m) {
			modules = append(modules, m)
		}
	}
	c := assistant.AssistantContext{Data: l.snap.Peek(), Now: l.now.Peek(), Location: l.loc, Modules: modules}
	if a.contextOff.Peek() {
		return c
	}
	c.ViewName = domain.Some(mui.Untrack(a.viewName))
	if v, ok := parseView(l.current.Peek()); ok {
		c.View = domain.Some(v)
	}
	if id := a.openTaskID(); id != "" {
		c.OpenTaskID = domain.Some(id)
	}
	c.SelectedTaskIDs = a.picked()
	return c
}

// MARK: - Opening and closing

// toggle is Ctrl+K.
func (a *assistantState) toggle() {
	if !a.config.Peek().Enabled {
		return
	}
	a.shown.Set(!a.shown.Peek())
}

// closed: the panel went; the context chip comes back.
func (a *assistantState) closed() { a.contextOff.Set(false) }

// submit is Return: a confirmation runs when nothing is typed.
func (a *assistantState) submit() {
	t, ok := a.peekCurrent()
	if ok && t.confirmation != nil && strings.TrimSpace(a.input.Peek()) == "" {
		a.confirm()
		return
	}
	a.send(a.input.Peek())
}

// MARK: - Commands

// send sends words. While a question waits they're the answer; over a
// confirmation they turn it down and go next; while a command runs
// otherwise they're dropped.
func (a *assistantState) send(text string) {
	words := strings.TrimSpace(text)
	if words == "" {
		return
	}
	t, ok := a.peekCurrent()
	if ok && t.question != nil {
		a.answer(words)
		return
	}
	if a.running.Peek() && ok && t.confirmation != nil {
		a.queued = words
		a.input.Set("")
		a.decline()
		return
	}
	if a.running.Peek() {
		return
	}
	a.input.Set("")
	a.run(turn{command: words}, nil)
}

// ask is a request made by a button (让 AI 看看): the panel opens on it, in
// a new conversation; shown is what the panel shows for it.
func (a *assistantState) ask(request, shown string) {
	a.shown.Set(true)
	if a.running.Peek() {
		return
	}
	if len(a.turns.Peek()) > 0 {
		a.newConversation()
	}
	a.run(turn{command: shown, sent: request}, nil)
}

// plan is 帮我排一下 / 整理过期: worked out on the device
// (Session.Offer), no model involved; the panel opens on its suggestion
// card, and what is said next goes to the model with the card in its
// history.
func (a *assistantState) plan(kind assistant.LocalPlanKind, shown string) {
	a.shown.Set(true)
	if a.running.Peek() {
		return
	}
	if len(a.turns.Peek()) > 0 {
		a.newConversation()
	}
	a.run(turn{command: shown}, func(s *assistant.Session, words string, c assistant.AssistantContext, on func(assistant.AgentEvent)) {
		s.Offer(kind, words, c, on)
	})
}

// run runs t on the conversation's session; start is how (nil: Send, to
// the model).
func (a *assistantState) run(t turn, start func(*assistant.Session, string, assistant.AssistantContext, func(assistant.AgentEvent))) {
	now := a.l.opts.Now()
	if !a.lastActivity.IsZero() && now.Sub(a.lastActivity) > assistantIdleReset {
		a.turns.Set(nil)
	}
	a.lastActivity = now
	a.sequence++
	t.key = "turn-" + strconv.Itoa(a.sequence)
	config := a.config.Peek()
	session, err := a.sessionFor(config, start != nil)
	if err != nil {
		t.finished = true
		t.err = domain.Some(assistant.AsAssistantError(err))
		a.push(t)
		a.finish(t.key)
		return
	}
	t.session = session
	a.push(t)
	key := t.key
	words := t.command
	if t.sent != "" {
		words = t.sent
	}
	context := a.snapshot()
	a.running.Set(true)
	a.cancelRequested = false
	session.SetConfirmThreshold(config.ConfirmThreshold)
	a.begin()
	var once sync.Once
	on := func(e assistant.AgentEvent) {
		a.post(func() { a.receive(e, key) })
		if e.Kind == assistant.EventTurnFinished {
			once.Do(a.end)
		}
	}
	if start == nil {
		session.Send(words, context, assistant.TierFast, on)
	} else {
		start(session, words, context, on)
	}
}

func (a *assistantState) push(t turn) {
	ts := append(slices.Clone(a.turns.Peek()), t)
	if len(ts) > assistantShownTurns {
		ts = ts[len(ts)-assistantShownTurns:]
	}
	a.turns.Set(ts)
}

// receive takes in an event, on the main thread.
func (a *assistantState) receive(e assistant.AgentEvent, key string) {
	if e.Kind == assistant.EventRemaining {
		a.remaining.Set(e.Remaining)
	}
	if e.Kind == assistant.EventTurnFinished {
		if n, ok := e.Result.Remaining.Get(); ok {
			a.remaining.Set(n)
		}
	}
	a.update(key, func(t *turn) { t.apply(e) })
	if e.Kind != assistant.EventTurnFinished {
		return
	}
	a.running.Set(false)
	a.lastActivity = a.l.opts.Now()
	a.finish(key)
	if next := a.queued; next != "" {
		a.queued = ""
		a.send(next)
	}
}

// finish is what follows a command: quick add when the assistant couldn't
// be used, the note with its undo, closing when it only opened something.
func (a *assistantState) finish(key string) {
	t, ok := a.find(key)
	if !ok {
		return
	}
	if e, failed := t.err.Get(); failed && fallsBack(e) && len(t.changes) == 0 {
		a.saveToInbox(t, e)
		return
	}
	if len(t.changes) > 0 && t.turnID != "" && !a.phoneShown() {
		turnID, session := t.turnID, t.session
		a.l.notice("AI："+changesSummary(t), func() { a.undoTurn(turnID, session) })
		return
	}
	if t.navigated && !t.err.OK && len(t.suggestions) == 0 && len(t.exchanges) == 0 {
		a.shown.Set(false)
	}
}

// phoneShown: the phone's panel covers the window; its card has the undo
// the note would offer, and the note would cover its field.
func (a *assistantState) phoneShown() bool {
	return a.shown.Peek() && mui.Untrack(a.l.c.Size().Get).Width < ui.PhoneWidth
}

// saveToInbox keeps the words of a command the assistant couldn't take.
func (a *assistantState) saveToInbox(t turn, reason assistant.AssistantError) {
	l := a.l
	words, now, defaults, key := t.command, l.now.Peek(), l.opts.Defaults(), t.key
	if t.sent != "" {
		// A button's request isn't a task: nothing to keep.
		return
	}
	a.begin()
	l.w.do(func(ctx context.Context) {
		defer a.end()
		out := assistant.SaveToInbox(ctx, words, reason, l.repo, now, defaults)
		id, ok := out.TaskID.Get()
		if !ok {
			return
		}
		a.post(func() {
			a.update(key, func(t *turn) { t.savedTaskID = id })
			if a.phoneShown() {
				return
			}
			l.notice("已存进收集箱", func() { l.write(func(ctx context.Context) error { return l.repo.TrashTask(ctx, id) }, nil) })
		})
	})
}

// sessionFor is the conversation's session, made anew when the service
// settings or the account changed. plan: a local plan, which needs no
// model: when no client can be made, the session gets one that says why
// at the first request (what is said next goes there).
func (a *assistantState) sessionFor(config assistant.AIConfig, plan bool) (*assistant.Session, error) {
	acct := a.account()
	keyConfig := config
	keyConfig.ConfirmThreshold = 0
	key := fmtConfigKey(keyConfig, acct)
	if a.session != nil && key == a.sessionKey {
		return a.session, nil
	}
	client, err := a.make(config, acct, a.keys)
	if err != nil {
		if !plan {
			return nil, err
		}
		client = failingClient{err: assistant.AsAssistantError(err)}
		key += "|failing"
	}
	a.session = assistant.NewSession(client, a.l.repo, config, assistant.SessionOptions{Bridge: &bridge{a: a}, Clock: a.l.opts.Now})
	a.sessionKey = key
	return a.session, nil
}

func fmtConfigKey(c assistant.AIConfig, acct domain.Opt[data.Account]) string {
	var b strings.Builder
	b.WriteString(strconv.FormatBool(c.Enabled) + "|" + string(c.Provider) + "|" + c.CustomBaseURL + "|" + c.CustomFastModel + "|" +
		c.CustomSmartModel + "|" + c.CustomFastExtra + "|" + c.CustomSmartExtra)
	if x, ok := acct.Get(); ok {
		b.WriteString("|" + x.ServerURL + "|" + x.Token)
	}
	return b.String()
}

// failingClient is the model when none can be made: every request ends
// with why (signed out, not set up).
type failingClient struct{ err assistant.AssistantError }

func (c failingClient) Stream(context.Context, assistant.LLMRequest, func(assistant.LLMEvent)) error {
	return c.err
}

// stop is 停止: the request and waiting stop; what was written stays.
func (a *assistantState) stop() {
	t, ok := a.peekCurrent()
	if !a.running.Peek() || !ok || t.session == nil {
		return
	}
	a.cancelRequested = true
	t.session.Cancel()
}

// confirm runs the ticked rows of the confirmation.
func (a *assistantState) confirm() {
	t, ok := a.peekCurrent()
	if !ok || t.confirmation == nil || t.session == nil {
		return
	}
	id := t.confirmation.ID
	var picked []int
	for _, it := range t.confirmation.Items {
		if t.picked[it.ID] {
			picked = append(picked, it.ID)
		}
	}
	a.update(t.key, func(t *turn) { t.confirmation = nil })
	t.session.Confirm(id, picked)
}

// decline runs none of it.
func (a *assistantState) decline() {
	t, ok := a.peekCurrent()
	if !ok || t.confirmation == nil || t.session == nil {
		return
	}
	id := t.confirmation.ID
	a.update(t.key, func(t *turn) { t.confirmation = nil })
	t.session.Decline(id)
}

func (a *assistantState) toggleConfirm(item int) {
	t, ok := a.peekCurrent()
	if !ok || t.confirmation == nil {
		return
	}
	a.update(t.key, func(t *turn) { t.picked[item] = !t.picked[item] })
}

func (a *assistantState) pickAllConfirm(all bool) {
	t, ok := a.peekCurrent()
	if !ok || t.confirmation == nil {
		return
	}
	a.update(t.key, func(t *turn) {
		t.picked = map[int]bool{}
		if all {
			for _, it := range t.confirmation.Items {
				t.picked[it.ID] = true
			}
		}
	})
}

// answer answers the question.
func (a *assistantState) answer(text string) {
	t, ok := a.peekCurrent()
	if !ok || t.question == nil || t.session == nil {
		return
	}
	q := *t.question
	a.input.Set("")
	a.update(t.key, func(t *turn) {
		t.question = nil
		t.exchanges = append(t.exchanges, exchange{question: q.Question, answer: text})
	})
	t.session.Answer(q.ID, text)
}

// newConversation: the turns go (their changes stay undoable from the
// note and Ctrl+Z), the model forgets.
func (a *assistantState) newConversation() {
	a.queued = ""
	if a.running.Peek() {
		return
	}
	a.turns.Set(nil)
	a.input.Set("")
	a.lastActivity = time.Time{}
	if a.session != nil {
		a.session.Reset()
	}
}

// retry sends a failed command's words again; one kept in 收集箱 goes
// back out of it first (the trash), so it isn't there twice.
func (a *assistantState) retry(key string) {
	t, ok := a.find(key)
	if !ok || a.running.Peek() {
		return
	}
	if id := t.savedTaskID; id != "" {
		a.l.write(func(ctx context.Context) error { return a.l.repo.TrashTask(ctx, id) }, nil)
	}
	words := t.command
	if t.sent != "" {
		a.run(turn{command: t.command, sent: t.sent}, nil)
		return
	}
	a.run(turn{command: words}, nil)
}

// MARK: - Suggestions

func (a *assistantState) cardTurn(card string) (turn, assistant.SuggestionCard, bool) {
	for _, t := range a.turns.Peek() {
		for _, c := range t.suggestions {
			if c.ID == card {
				return t, c, true
			}
		}
	}
	return turn{}, assistant.SuggestionCard{}, false
}

func (a *assistantState) toggleSuggestion(card string, item int) {
	t, _, ok := a.cardTurn(card)
	if !ok {
		return
	}
	a.update(t.key, func(t *turn) {
		p := t.suggestionPicked[card]
		if p == nil {
			p = map[int]bool{}
		}
		p[item] = !p[item]
		t.suggestionPicked[card] = p
	})
}

func (a *assistantState) pickAllSuggestion(card string, all bool) {
	t, c, ok := a.cardTurn(card)
	if !ok {
		return
	}
	a.update(t.key, func(t *turn) {
		p := map[int]bool{}
		if all {
			for _, it := range c.Items {
				p[it.ID] = true
			}
		}
		t.suggestionPicked[card] = p
	})
}

func (a *assistantState) dismissSuggestion(card string) {
	t, _, ok := a.cardTurn(card)
	if !ok {
		return
	}
	a.update(t.key, func(t *turn) { t.suggestionsDone[card] = true })
}

// applySuggestion carries out the ticked items of a card (items: these
// instead), as a command of its own with its own card and undo.
func (a *assistantState) applySuggestion(card string, items []int) {
	if a.running.Peek() {
		return
	}
	t, c, ok := a.cardTurn(card)
	if !ok || t.session == nil {
		return
	}
	accepted := items
	if accepted == nil {
		for _, it := range c.Items {
			if t.suggestionPicked[card][it.ID] {
				accepted = append(accepted, it.ID)
			}
		}
	}
	a.update(t.key, func(t *turn) { t.suggestionsDone[card] = true })
	if len(accepted) == 0 {
		return
	}
	var summary []string
	for _, it := range c.Items {
		if slices.Contains(accepted, it.ID) {
			summary = append(summary, it.Summary)
		}
	}
	a.sequence++
	applied := turn{key: "turn-" + strconv.Itoa(a.sequence), command: strings.Join(summary, "；"), session: t.session}
	a.push(applied)
	key, session, context := applied.key, t.session, a.snapshot()
	a.running.Set(true)
	a.begin()
	go func() {
		defer a.end()
		result, err := session.Apply(context2(), card, accepted, domain.Some(context))
		a.post(func() {
			switch r, ok := result.Get(); {
			case err != nil:
				a.update(key, func(t *turn) { t.err, t.finished = domain.Some(assistant.AsAssistantError(err)), true })
				a.running.Set(false)
			case ok:
				a.receive(assistant.AgentEvent{Kind: assistant.EventTurnFinished, Result: r}, key)
			default:
				a.update(key, func(t *turn) { t.text, t.finished = "这条建议已经过期了", true })
				a.running.Set(false)
			}
		})
	}()
}

func context2() context.Context { return context.Background() }

// MARK: - Undo

// undoAll undoes everything turn key changed (撤销全部).
func (a *assistantState) undoAll(key string) {
	t, ok := a.find(key)
	if !ok || t.turnID == "" {
		return
	}
	a.undoTurn(t.turnID, t.session)
}

// undoTurn undoes a turn by its session's id: the note and Ctrl+Z come
// here too, also after its card scrolled away.
func (a *assistantState) undoTurn(turnID assistant.TurnID, session *assistant.Session) {
	if session == nil {
		session = a.session
	}
	if session == nil {
		return
	}
	if a.running.Peek() {
		a.l.notice("上一句还没处理完，稍后再撤销", nil)
		return
	}
	key := ""
	for _, t := range a.turns.Peek() {
		if t.turnID == turnID {
			if t.allUndone() || t.undoing {
				return
			}
			key = t.key
		}
	}
	if key != "" {
		a.update(key, func(t *turn) { t.undoing = true })
	}
	a.begin()
	go func() {
		defer a.end()
		report, err := session.Undo(context.Background(), turnID)
		set := session.ChangeSet(turnID)
		a.post(func() {
			if key != "" {
				a.update(key, func(t *turn) {
					t.undoing = false
					if err != nil {
						return
					}
					if s, ok := set.Get(); ok {
						t.undone = map[int]bool{}
						for _, id := range s.UndoneIDs() {
							t.undone[id] = true
						}
					}
					t.undoNote = report.Message()
				})
			}
			switch {
			case err != nil:
				a.l.notice(assistant.AsAssistantError(err).Message(), nil)
			case report.Message() == "":
				a.l.notice("已撤销", nil)
			default:
				a.l.notice("已撤销。"+report.Message(), nil)
			}
		})
	}()
}

// undoItem undoes one row (unticked on the card).
func (a *assistantState) undoItem(key string, change int) {
	t, ok := a.find(key)
	if !ok || a.running.Peek() || t.turnID == "" || t.session == nil || t.undone[change] {
		return
	}
	a.update(key, func(t *turn) { t.undone[change] = true })
	session, turnID := t.session, t.turnID
	a.begin()
	go func() {
		defer a.end()
		report, err := session.UndoItem(context.Background(), turnID, change)
		a.post(func() {
			if err != nil {
				a.update(key, func(t *turn) { delete(t.undone, change) })
				a.l.notice(assistant.AsAssistantError(err).Message(), nil)
				return
			}
			if m := report.Message(); m != "" {
				a.update(key, func(t *turn) { t.undoNote = m })
			}
		})
	}()
}

// changesSummary is 新建 2 个任务，修改 1 个任务: the note's and the card's
// words for a turn's rows not undone (ChangeSetSummary), as its session
// keeps them.
func changesSummary(t turn) string {
	active := t.active()
	if len(active) == 0 {
		return "没有改动"
	}
	if t.session != nil && t.turnID != "" {
		if set, ok := t.session.ChangeSet(t.turnID).Get(); ok && len(set.Active()) == len(active) {
			if s := set.Summary(); s != "" {
				return s
			}
		}
	}
	return "改了 " + strconv.Itoa(len(active)) + " 项"
}
