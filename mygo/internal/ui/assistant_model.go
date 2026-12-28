package ui

// What the assistant's screens show and do (AssistantModel.swift's
// surface): the panel's conversation as plain values (AssistantView), the
// 今日计划 card's buttons, 设置 → AI 助手, and 回顾. internal/app fills it
// from the session (assistant.Session) and the snapshot; the screens only
// draw it and call its functions, on the main thread.

import mui "github.com/egoist/mygo/ui"

// AssistantModel is the assistant in a window; nil: none (no entries, no
// card, no 设置 tab).
type AssistantModel struct {
	// Enabled: 设置 → AI 助手 is on, so its entries show (Ctrl+K, the
	// sidebar's button, the phone's bar).
	Enabled func() bool
	// Shown: the panel is open (Ctrl+K toggles it).
	Shown *mui.Signal[bool]
	// Route asks the window to show a view, a task, the calendar or 回顾.
	Route *mui.Signal[AssistantRoute]
	// Input is the text field.
	Input *mui.Signal[string]
	// View is the conversation as the panel shows it.
	View func() AssistantView
	// Preview tints what quick add would read in the words (dates, #tags):
	// the command as said, and the field.
	Preview func(text string) QuickAddPreview

	// Submit is Return: runs a confirmation when nothing is typed, else
	// sends what is (an answer while a question waits).
	Submit func()
	// Stop stops the running command (停止); what it wrote stays.
	Stop func()
	// Closed: the panel went; the context chip comes back.
	Closed func()
	// DismissContext is the chip's ×: commands go without the view until
	// the panel closes.
	DismissContext func()
	// NewConversation is 新对话.
	NewConversation func()

	// The confirmation card: 执行 N 项, 取消, a row ticked or unticked,
	// 全选 / 全不选.
	Confirm        func()
	Decline        func()
	ToggleConfirm  func(item int)
	PickAllConfirm func(all bool)
	// Answer answers the question with an option or what was typed.
	Answer func(text string)

	// The result card: 撤销全部 of a turn (TurnView.Key), and one row.
	UndoAll  func(turn string)
	UndoItem func(turn string, change int)
	// OpenRecord opens a habit's, countdown's, list's or filter's row.
	OpenRecord func(turn string, change int)

	// Suggestion cards (SuggestionCardView.ID): tick a row, 全选 / 全不选,
	// 采纳 (items nil: the ticked ones), 不用了.
	ToggleSuggestion  func(card string, item int)
	PickAllSuggestion func(card string, all bool)
	ApplySuggestion   func(card string, items []int)
	DismissSuggestion func(card string)

	// StopFocus and OpenFocus are the focus card's 停止专注 and 打开专注.
	StopFocus func()
	OpenFocus func()
	// OpenSettings is 打开 AI 设置 (and 去登录或设置 AI 服务); the shell
	// fills it in.
	OpenSettings func()
	// Retry sends a failed command's words again.
	Retry func(turn string)

	// Plan is the 今日计划 card's 帮我排一下 ("today") and N 个过期 · 整理
	// ("overdue"): worked out on the device, the panel opens on it.
	Plan func(kind string)
	// ClosePlan is the card's ×: away for the rest of the day.
	ClosePlan func()

	// Settings is 设置 → AI 助手; nil leaves the tab out.
	Settings *AssistantSettingsModel
	// Review is 回顾; nil leaves it out.
	Review *ReviewModel

	// typing: the panel opens to type, the cursor in its field (the
	// phone's bar, assistant_bar.go).
	typing bool
}

// AssistantView is the conversation: the last few commands, the current
// one last.
type AssistantView struct {
	// Running: a command runs (new ones wait, undo waits).
	Running bool
	// Context is 正在看：工作 · 已选 3 个, "" without one.
	Context string
	// Placeholder is the field's.
	Placeholder string
	// Action is the field's button: "send", "stop" or "" (nothing to do).
	Action string
	Turns  []TurnView
}

// TurnView is one command.
type TurnView struct {
	// Key names the turn for the card's actions.
	Key string
	// Command is what was said; Marks tint what quick add reads in it
	// (byte ranges).
	Command string
	Marks   []Mark
	// Outcome is the earlier commands' one line's end: 已撤回, 新建 1 个任务…
	Outcome   string
	Exchanges []Exchange
	Steps     []StepChip
	// Thinking is 正在理解… / 正在想下一步…, "" when not waiting.
	Thinking     string
	Confirmation *ConfirmCard
	Question     *QuestionCard
	// Answer is the model's words.
	Answer      string
	Changes     *ChangeCard
	Focus       *FocusCard
	Suggestions []SuggestionCardView
	Error       *ErrorView
	// Nothing: it finished having done and said nothing (没有需要改的。).
	Nothing bool
	// Remaining is 今天还能用 N 次, "" when not shown.
	Remaining string
}

// Exchange is a question asked in the turn and its answer.
type Exchange struct{ Question, Answer string }

// StepChip is a tool call: running (a spinner), done or failed.
type StepChip struct {
	ID, Label, Icon string
	Running, Failed bool
}

// ConfirmCard is a batch held back: every row can be unticked.
type ConfirmCard struct {
	Title  string
	Items  []ConfirmItem
	Picked int
}

// ConfirmItem is a row of a ConfirmCard.
type ConfirmItem struct {
	ID             int
	Title, Summary string
	Picked         bool
}

// QuestionCard is the assistant asking; Options may be empty (type it).
type QuestionCard struct {
	Question string
	Options  []string
}

// ChangeCard is what a command changed, each row with what happened to it.
type ChangeCard struct {
	Rows []ChangeRow
	// Footer is 新建 2 个任务 / 已全部撤回; Note what undoing said (有 1 个
	// 任务之后改过，没有撤回), in its place.
	Footer, Note string
	AllUndone    bool
	// Undoing: an undo runs; CanUndo: undo can be used now.
	Undoing, CanUndo bool
}

// ChangeRow is a row of a ChangeCard.
type ChangeRow struct {
	ID int
	// Task is the task as it is now (or as it was, undone away); nil for
	// what isn't a task, which shows Title beside Icon.
	Task  *TaskRow
	Title string
	Icon  string
	Marks []string
	// Undone: taken back; Opens: a click opens it.
	Undone, Opens bool
}

// FocusCard is the focus the command started: 停止专注 while it runs.
type FocusCard struct {
	Running bool
	Detail  string
}

// SuggestionCardView is a suggestion card: a few one-click follow-ups
// (Quick: 接着做), or a list to tick.
type SuggestionCardView struct {
	ID     string
	Title  string
	Quick  bool
	Items  []SuggestionRow
	Picked int
}

// SuggestionRow is a suggestion.
type SuggestionRow struct {
	ID              int
	Summary, Reason string
	Picked          bool
}

// ErrorView is how a command ended badly.
type ErrorView struct {
	Message string
	// Card: the assistant couldn't be used at all (a card with why, and
	// the words kept in 收集箱); otherwise one line.
	Card bool
	// Cancelled: 停止 was pressed (a quiet line).
	Cancelled bool
	Icon      string
	// Saved is 正在把原话存进收集箱… / 原话已经存进收集箱，没有丢。; SavedTask
	// the task it became.
	Saved     string
	SavedTask *TaskRow
	// Settings is the button's words (打开 AI 设置, 去登录或设置 AI 服务), ""
	// for none.
	Settings string
	// Retry: 重试 sends the words again.
	Retry bool
}

// AssistantSettingsModel is 设置 → AI 助手.
type AssistantSettingsModel struct {
	Values func() AssistantSettingsValues
	// SetEnabled is 使用 AI 助手.
	SetEnabled func(on bool)
	// SetProvider is 服务: "server" or "custom".
	SetProvider func(id string)
	// SetField sets one of the custom service's fields: "url", "fast",
	// "smart", "fastExtra", "smartExtra".
	SetField func(field, value string)
	// SetKey keeps the custom service's key ("" removes it); KeyStored
	// tells whether one is kept (never the key itself).
	SetKey    func(key string)
	KeyStored func() bool
	// SetThreshold is 改动多个已有任务前先确认.
	SetThreshold func(id string)
	// SetPlanCard and SetWeeklyReview are 今日计划和回顾's switches.
	SetPlanCard     func(on bool)
	SetWeeklyReview func(on bool)
	// Refresh asks the server for today's requests again.
	Refresh func()
	// MCP is 外部 agent（MCP）; nil takes the section away (phones).
	MCP *MCPSettings
}

// AssistantSettingsValues are what 设置 → AI 助手 shows.
type AssistantSettingsValues struct {
	Enabled bool
	// Provider is "server" or "custom".
	Provider string
	// Status is the server's 今天 line (还剩 12 次（每天 20 次）); StatusWarn
	// tints it.
	Status     string
	StatusWarn bool
	// The custom service's fields.
	URL, Fast, Smart, FastExtra, SmartExtra string
	// FastExtraBad, SmartExtraBad: not a JSON object, won't apply.
	FastExtraBad, SmartExtraBad bool
	// KeysAvailable: this device can keep a key.
	KeysAvailable bool
	// CustomNote is the custom section's footer.
	CustomNote   string
	Thresholds   []Choice
	PlanCard     bool
	WeeklyReview bool
}
