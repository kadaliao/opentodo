// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/BackgroundCommand.swift.
//
// One command run with no window: a shortcut's “用 OpenTodo 记一下”. A whole
// Session turn, fast tier, no UIBridge (navigation and the like answer
// “这里做不了”), the context only the data, now and the modules (no view,
// nothing open or picked). What it comes to is something a voice
// assistant can say:
//
//	outcome := assistant.RunBackgroundCommand(ctx, "明天下午3点开会",
//		func() (assistant.LLMClient, error) { return assistant.MakeLLMClient(ctx, config, account, keys) },
//		repo, config, context, assistant.BackgroundOptions{Defaults: domain.Some(defaults)})
//	switch outcome.Kind {
//	case assistant.BackgroundDone: …          // read outcome.Reply out
//	case assistant.BackgroundNeedsApp: …      // read it, offer to open the app
//	case assistant.BackgroundSavedToInbox: …  // “AI 暂时用不了，已经存进收集箱”
//	case assistant.BackgroundFailed: …
//	}
//
// The rules are the app's, without anyone to tap:
//
//   - A batch that waits for confirmation is never run here, and a
//     question is never answered: the turn stops there and the reply says
//     it needs the app (the question itself included). What the turn wrote
//     before that stays and is mentioned. Suggestions (采纳前什么都不写) are
//     the same: they're taken in the app.
//   - When the assistant can't be used at all — not set up, signed out, the
//     day's requests used up, the server off, offline, the provider failing
//     — and nothing was changed, the words go to 收集箱 by quick add, as the
//     app does (SaveToInbox): nothing said is lost.
//   - A turn that runs longer than the timeout is stopped (a voice
//     assistant won't wait for ever); with nothing written yet that counts
//     as unusable too.

package assistant

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// BackgroundOutcomeKind is which case of BackgroundOutcome it is.
type BackgroundOutcomeKind int

const (
	// BackgroundDone: the model's last words (or what changed).
	BackgroundDone BackgroundOutcomeKind = iota
	// BackgroundNeedsApp: waiting for the person in the app — a
	// confirmation, a question, suggestions to take. Nothing of that part
	// was done.
	BackgroundNeedsApp
	// BackgroundSavedToInbox: the assistant couldn't be used (Reason); the
	// words went to 收集箱 as task TaskID (None if even that failed — Reply
	// then says so).
	BackgroundSavedToInbox
	// BackgroundFailed: something else went wrong (too many steps,
	// cancelled).
	BackgroundFailed
)

// BackgroundOutcome is what a background command came to. Comparable with
// `==`.
type BackgroundOutcome struct {
	Kind BackgroundOutcomeKind
	// Reply is what to say.
	Reply string
	// Reason and TaskID are BackgroundSavedToInbox's.
	Reason AssistantError
	TaskID domain.Opt[string]
}

// BackgroundSavedReply is what to say when the words went to 收集箱.
const BackgroundSavedReply = "AI 暂时用不了，已经存进收集箱"

// DefaultBackgroundTimeout is how long a turn may take: a voice assistant
// gives up on a command after about half a minute.
const DefaultBackgroundTimeout = 25 * time.Second

// BackgroundOptions are RunBackgroundCommand's settings; zero values are
// the defaults.
type BackgroundOptions struct {
	// Defaults are the person's task defaults, for the reminders of a task
	// saved to 收集箱 (None: domain.StandardTaskDefaults).
	Defaults domain.Opt[domain.TaskDefaults]
	// Timeout is how long the turn may take (DefaultBackgroundTimeout).
	Timeout time.Duration
	// Clock is now (time.Now when nil).
	Clock func() time.Time
}

// RunBackgroundCommand runs text as one turn and waits for it. makeClient
// returns an AssistantError when the assistant isn't set up or no one is
// signed in (as MakeLLMClient does). ctx done stops the turn as the
// timeout does.
func RunBackgroundCommand(ctx context.Context, text string, makeClient func() (LLMClient, error), repo *data.TaskRepo,
	config AIConfig, c AssistantContext, options BackgroundOptions) BackgroundOutcome {
	defaults := options.Defaults.Or(domain.StandardTaskDefaults())
	timeout := options.Timeout
	if timeout == 0 {
		timeout = DefaultBackgroundTimeout
	}
	words := domain.FoundationTrimmed(text)
	if words == "" {
		return BackgroundOutcome{Kind: BackgroundFailed, Reply: "没听到要记什么"}
	}
	client, err := makeClient()
	if err != nil {
		reason := ErrNotConfigured
		var e AssistantError
		if errors.As(err, &e) {
			reason = e
		}
		return SaveToInbox(ctx, words, reason, repo, c.Now, defaults)
	}
	session := NewSession(client, repo, config, SessionOptions{Clock: options.Clock})
	collected := collectTurn(ctx, session, words, c, timeout)
	return backgroundOutcome(ctx, collected, words, repo, c.Now, defaults)
}

// MARK: Running the turn

// collectedTurn is what a turn came to, as far as a voice assistant cares.
type collectedTurn struct {
	result       domain.Opt[TurnResult]
	confirmation domain.Opt[ConfirmationRequest]
	question     domain.Opt[QuestionRequest]
	suggestions  []SuggestionCard
	timedOut     bool
}

// collectTurn runs words and reads the turn's events; stops the turn at a
// confirmation or a question (nobody here to answer), at timeout and when
// ctx is done.
func collectTurn(ctx context.Context, session *Session, words string, c AssistantContext, timeout time.Duration) collectedTurn {
	var fired atomic.Bool
	timer := time.AfterFunc(timeout, func() {
		fired.Store(true)
		session.Cancel()
	})
	defer timer.Stop()
	// Only the turn's goroutine writes out, before it closes done.
	var out collectedTurn
	done := make(chan struct{})
	session.Send(words, c, TierFast, func(e AgentEvent) {
		switch e.Kind {
		case EventNeedsConfirmation:
			out.confirmation = domain.Some(e.Confirmation)
			session.Cancel()
		case EventQuestion:
			out.question = domain.Some(e.Question)
			session.Cancel()
		case EventSuggestion:
			out.suggestions = append(out.suggestions, e.Suggestion)
		case EventTurnFinished:
			out.result = domain.Some(e.Result)
			close(done)
		}
	})
	select {
	case <-done:
	case <-ctx.Done():
		session.Cancel()
		<-done
	}
	out.timedOut = fired.Load()
	return out
}

// backgroundOutcome returns the outcome of a collected turn.
func backgroundOutcome(ctx context.Context, c collectedTurn, words string, repo *data.TaskRepo, now domain.LocalDateTime,
	defaults domain.TaskDefaults) BackgroundOutcome {
	changes := NewChangeSet(NewTurnID())
	if r, ok := c.result.Get(); ok {
		changes = r.ChangeSet
	}
	done := domain.None[string]()
	if !changes.IsEmpty() {
		done = domain.Some("已经" + changes.Summary() + "。")
	}
	if r, ok := c.confirmation.Get(); ok {
		return BackgroundOutcome{Kind: BackgroundNeedsApp, Reply: joinReply(done, "“"+r.Title+"”需要在应用里确认。")}
	}
	if q, ok := c.question.Get(); ok {
		options := ""
		if len(q.Options) > 0 {
			options = "（" + strings.Join(q.Options, "、") + "）"
		}
		return BackgroundOutcome{Kind: BackgroundNeedsApp, Reply: joinReply(done, spoken(q.Question)+options+"请在应用里接着说。")}
	}
	failure := domain.FlatMapOpt(c.result, func(r TurnResult) domain.Opt[AssistantError] { return r.Err })
	if c.timedOut {
		failure = domain.Some(ErrNetwork)
	}
	if err, ok := failure.Get(); ok {
		if changes.IsEmpty() && (c.timedOut || BackgroundFallsBack(err)) {
			return SaveToInbox(ctx, words, err, repo, now, defaults)
		}
		if c.timedOut {
			return BackgroundOutcome{Kind: BackgroundFailed, Reply: joinReply(done, "AI 太慢了，剩下的没做完。")}
		}
		return BackgroundOutcome{Kind: BackgroundFailed, Reply: joinReply(done, err.Message()+"。")}
	}
	said := ""
	if r, ok := c.result.Get(); ok {
		said = spoken(r.Text)
	}
	if len(c.suggestions) > 0 {
		first := done
		if said != "" {
			first = domain.Some(said)
		}
		return BackgroundOutcome{Kind: BackgroundNeedsApp, Reply: joinReply(first, "建议要在应用里采纳。")}
	}
	if said != "" {
		return BackgroundOutcome{Kind: BackgroundDone, Reply: said}
	}
	return BackgroundOutcome{Kind: BackgroundDone, Reply: done.Or("好的。")}
}

// BackgroundFallsBack reports whether after error the words go to 收集箱 (as
// the app does): the assistant couldn't be reached or used at all.
func BackgroundFallsBack(err AssistantError) bool {
	switch err.kind {
	case errCancelled, errInProgress, errTooManySteps:
		return false
	}
	return true
}

// MARK: 收集箱

// SaveToInbox puts words as a task in 收集箱, by quick add: a date, time,
// #tag, priority or repeat in them is read; a dated task gets the default
// reminders. Words that are all date (“明天”) are kept as the title.
func SaveToInbox(ctx context.Context, words string, reason AssistantError, repo *data.TaskRepo, now domain.LocalDateTime,
	defaults domain.TaskDefaults) BackgroundOutcome {
	id, err := addToInbox(context.WithoutCancel(ctx), words, repo, now, defaults)
	if err != nil {
		return BackgroundOutcome{Kind: BackgroundSavedToInbox, Reply: "AI 暂时用不了，也没能存进收集箱", Reason: reason}
	}
	return BackgroundOutcome{Kind: BackgroundSavedToInbox, Reply: BackgroundSavedReply, Reason: reason, TaskID: domain.Some(id)}
}

func addToInbox(ctx context.Context, words string, repo *data.TaskRepo, now domain.LocalDateTime, defaults domain.TaskDefaults) (string, error) {
	parsed := domain.ParseQuickAdd(words, now)
	if parsed.Title == "" {
		return repo.AddTask(ctx, data.AddTaskArgs{Title: words, ListID: domain.InboxListID})
	}
	duration := domain.None[int]()
	if parsed.Time.OK {
		duration = parsed.Duration
	}
	return repo.AddTask(ctx, data.AddTaskArgs{
		Title: parsed.Title, ListID: domain.InboxListID,
		DueDate: parsed.Date, DueTime: parsed.Time, Duration: duration,
		Tags: parsed.Tags, Priority: parsed.Priority.Or(domain.PriorityNone),
		Reminders:  data.NewTaskReminders(parsed.Date, parsed.Time, defaults),
		RepeatRule: domain.MapOpt(parsed.Repeat, domain.RepeatRule.String),
	})
}

// MARK: Words

// spoken returns the model's text made fit to be read out: no Markdown
// marks, list bullets or blank lines.
func spoken(text string) string {
	var lines []string
	for _, raw := range strings.FieldsFunc(text, isNewline) {
		line := trimWhitespaces(raw)
		for _, mark := range []string{"**", "__", "`"} {
			line = strings.ReplaceAll(line, mark, "")
		}
		line = strings.TrimLeft(line, "#>")
		for _, bullet := range []string{"- ", "* ", "• "} {
			line = strings.TrimPrefix(line, bullet)
		}
		line = trimWhitespaces(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	// Lines run together when read out; all but the last get a stop.
	var b strings.Builder
	for i, line := range lines {
		b.WriteString(line)
		if i < len(lines)-1 {
			runes := []rune(line)
			if !strings.ContainsRune("。！？!?；;：:，,、…", runes[len(runes)-1]) {
				b.WriteString("。")
			}
		}
	}
	return b.String()
}

// isNewline is Swift's Character.isNewline.
func isNewline(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', '\u0085', ' ', ' ':
		return true
	}
	return false
}

func joinReply(first domain.Opt[string], second string) string {
	if f, ok := first.Get(); ok && f != "" {
		return f + second
	}
	return second
}
