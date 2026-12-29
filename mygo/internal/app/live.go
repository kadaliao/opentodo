// Package app joins the interface (internal/ui) to the database
// (internal/data) and the rules (internal/domain): Live keeps the latest
// snapshot of the task tables and derives from it, with the rules, the
// plain values the screens draw (ui.Model); its actions write through the
// repository. It is the Swift version's AppModel (Model/AppModel.swift and
// AppModel+Actions.swift) for the task screens.
//
// Threading: the main thread never touches the database. Writes and reads
// run on the database's own goroutine, one after another (worker.go). A
// committed write, the app's or another's (sync), queues one read of the
// snapshot, which is handed to the main thread with Context.Post and set
// in a signal there; every screen is a memo of that signal. Results a
// screen needs from a write (an undo, the new task to open) come back the
// same way.
package app

import (
	"context"
	"reflect"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// Options are what Live takes besides the database; the zero value of
// each field is the app's default.
type Options struct {
	// Now is the clock; nil is time.Now. Tests and screenshots fix it.
	Now func() time.Time
	// Location is the time zone today's date is in; nil is time.Local.
	Location *time.Location
	// Defaults are the person's task defaults (reminders a new task gets);
	// nil is Settings' (LocalSettings.DefaultsProvider).
	Defaults func() domain.TaskDefaults
	// Settings are the settings kept on this device (显示选项, task
	// defaults, 设置); nil reads them from the database as the view is made
	// (main.go makes them before the window, for the repository too).
	Settings *data.LocalSettings
	// Appearance is 外观 as the window opens (LoadAppearance); "" is the
	// system's.
	Appearance string
	// Sync is the sync controller (account.go): the sidebar's foot, 设置 ›
	// 账号. Its writes go through the database like any other, so the
	// screens follow them with nothing more. Nil: no account, the foot
	// only shows 登录以同步.
	Sync *data.SyncController
	// Attachments handles background attachment uploads and on-demand
	// downloads; nil creates a local-only controller over db.
	Attachments *data.AttachmentTransfer
	// AttachmentPlatform overrides native file picker / opener / export
	// dialogs (for tests). Nil uses SystemAttachmentPlatform.
	AttachmentPlatform AttachmentPlatform
	// TokensInDatabase: this device has no credential store, the token
	// is in the database (TokensInDatabase); 设置 › 账号 says so.
	TokensInDatabase bool
	// Version is the app's version, for 关于.
	Version string
	// Focus is the focus timer (专注); nil: Live makes one over Settings
	// (efficiency_focus.go). Tests pass their own, on a clock they move.
	Focus *data.FocusTimerStore
	// PostFocusEnd posts the system notification that a focus or a break
	// is over (data.NewTimerFocusEndNotifier's post); nil posts none. Only
	// used for the timer Live makes itself. main.go passes
	// Reminders.PostFocusEnd, which stops with the reminders.
	PostFocusEnd func(data.Notification) error
	// Sounds plays the focus timer's sounds (focus_sound.go; main.go
	// passes NewFocusSounds): 结束提示音 when a pomodoro or a break ends,
	// while the setting is on (only for the timer Live makes itself), and
	// the background sound while a pomodoro runs. Nil plays nothing.
	Sounds FocusSounds
	// Reminders are the app's reminders (reminders.go): a notification
	// clicked opens its task, 设置 › 通知 shows the system's permission.
	// Nil: no reminders (tests and screenshots of other screens).
	Reminders *Reminders
	// Places keeps where the shell is for Android to give back after it
	// ended the app in the background (ui/restore.go); nil keeps nothing.
	Places *ui.Places
	// Desktop is the tray, the global shortcut and starting at login
	// (desktop.go), for 设置 › 通用; nil on phones and in most tests.
	Desktop *Desktop
	// AI is the assistant's (assistant.go): where its settings and key are
	// kept, the model's client.
	AI AIOptions
	// Updates is the app updating itself (updates.go), for 设置 › 关于;
	// nil on phones, in development builds and in most tests.
	Updates *Updates
	// MCP is the server for agents outside (mcp.go), for 设置 › AI 助手; nil
	// on phones and in most tests.
	MCP *MCP
	// Widgets are Android's home-screen widgets (widgets.go): what they
	// show follows the data and the focus timer, their buttons and clicks
	// come here. Nil elsewhere and in most tests.
	Widgets *Widgets
}

// Live is the task screens' state over a database. Make it in a view.
type Live struct {
	db   *data.DB
	repo *data.TaskRepo
	opts Options
	loc  *time.Location
	c    *mui.Context
	w    *worker

	// snap is the latest snapshot; loaded tells the first has come in.
	snap   *mui.Signal[data.TaskData]
	loaded *mui.Signal[bool]
	// now is the wall clock, a minute at a time.
	now *mui.Signal[domain.LocalDateTime]

	current *mui.Signal[string]
	// picks are the tasks picked together (batch.go).
	picks *mui.Signal[picking]
	// undo is what Ctrl+Z undoes (undo.go).
	undo func()
	// recent are the recent searches (recent.go).
	recent   *mui.Signal[domain.RecentSearches]
	selected *mui.Signal[string]
	search   *mui.Signal[string]
	// st are the settings (settings.go); acct the account, nil without a
	// sync controller (account.go); att manages task attachments (attachments.go).
	st   *settingsState
	acct *account
	att  *attachmentsState

	derived *mui.Memo[*derived]
	counts  *mui.Memo[domain.OpenCounts]

	// cal is the calendar module (calendar.go).
	cal *calendar
	// effData is the efficiency modules' rows, read with snap; eff the
	// modules (efficiency*.go).
	effData *mui.Signal[data.EfficiencyData]
	// logs are the work logs (work_logs.go), read with snap.
	logs *workLogs
	eff  *efficiency
	lay  *layouts

	// actions are what the shell does when asked from outside (a
	// notification, the tray, the global shortcut); rem the reminders,
	// nil without them (reminders.go).
	actions *ui.ShellActions
	rem     *reminderView
	// updates is the updater's state (updates_view.go).
	updates *mui.Signal[UpdateState]
	// ai is the assistant, 今日计划 and 回顾 (assistant.go).
	ai *assistantState
	// wid follows the home-screen widgets, nil without them (widgets.go).
	wid *widgetView
}

// viewPrefs are a view's 显示选项.
type viewPrefs struct {
	grouping domain.Opt[domain.TaskGrouping]
	sort     domain.Opt[domain.TaskSort]
	hideDone bool
}

// New makes the state over db, writing through repo, and starts reading
// the database; it stops as the view goes. Call it in a view.
func New(db *data.DB, repo *data.TaskRepo, opts Options) *Live {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	loc := opts.Location
	if loc == nil {
		loc = time.Local
	}
	if opts.Settings == nil {
		opts.Settings = data.NewLocalSettings(context.Background(), db)
	}
	if opts.Defaults == nil {
		opts.Defaults = opts.Settings.DefaultsProvider()
	}
	l := &Live{
		db: db, repo: repo, opts: opts, loc: loc, c: mui.Current(),
		snap:     mui.NewSignalFunc(data.TaskData{}, nil),
		effData:  mui.NewSignalFunc(data.EfficiencyData{}, nil),
		loaded:   mui.NewSignal(false),
		now:      mui.NewSignal(domain.LocalDateTimeIn(opts.Now(), loc)),
		current:  mui.NewSignal(opts.Places.View("smart:today")),
		selected: mui.NewSignal(opts.Places.Task()),
		search:   mui.NewSignal(""),
	}
	l.logs = newWorkLogs(l)
	l.st = newSettingsState(l, opts.Settings, opts.Appearance)
	l.att = newAttachmentsState(l, opts.Attachments, opts.AttachmentPlatform)
	if opts.Sync != nil {
		l.acct = newAccount(l, opts.Sync)
		l.acct.plain = opts.TokensInDatabase
	}
	l.derived = mui.NewMemoFunc(func() *derived { return derive(l.snap.Get()) }, nil)
	l.counts = mui.NewMemoFunc(func() domain.OpenCounts {
		return domain.OpenCountsFor(l.snap.Get().Tasks, l.now.Get(), l.derived.Get().filterRules)
	}, func(a, b domain.OpenCounts) bool { return reflect.DeepEqual(a, b) })

	l.w = newWorker(l.read)
	cancel := db.Subscribe(l.w.changed)
	l.w.changed()
	mui.OnCleanup(func() {
		cancel()
		l.w.close()
	})
	l.tick()
	l.watchData()
	l.cal = newCalendar(l)
	// Before the efficiency modules: the widgets' presses are taken before
	// the focus timer is made (widgets.go).
	l.wid = newWidgetView(l, opts.Widgets)
	l.eff = newEfficiency(l)
	l.wid.follow(l.eff)
	l.lay = newLayouts(l)
	l.ai = newAssistant(l, opts.AI)
	l.actions = &ui.ShellActions{}
	if opts.Reminders != nil {
		l.rem = newReminderView(l, opts.Reminders)
	}
	if opts.Desktop != nil {
		opts.Desktop.actions = l.actions
	}
	return l
}

// Actions are what the shell does when asked from outside its controls,
// filled in once the shell is made.
func (l *Live) Actions() *ui.ShellActions { return l.actions }

// Wait blocks until the database's goroutine has nothing left to do: what
// it read or wrote is then posted to the main thread, for the next frame
// to take in. For tests.
func (l *Live) Wait() {
	if l.acct != nil {
		l.acct.wait()
	}
	if l.att != nil {
		l.att.wait()
	}
	l.w.wait()
}

// read reads the snapshot, on the database's goroutine, and hands it to the
// main thread.
func (l *Live) read(ctx context.Context) {
	var d data.TaskData
	var e data.EfficiencyData
	var logs []domain.WorkLog
	err := l.db.Read(ctx, func(tx data.Tx) (err error) {
		if d, err = data.ReadTaskData(ctx, tx); err != nil {
			return err
		}
		if logs, err = data.ReadWorkLogs(ctx, tx); err != nil {
			return err
		}
		e, err = data.ReadEfficiencyData(ctx, tx)
		return err
	})
	if err != nil {
		if ctx.Err() == nil {
			l.c.Post(func() { l.fail("读取数据出错", err) })
		}
		return
	}
	// Modules in use that were never chosen come on (sync may have
	// brought the first habit).
	l.opts.Settings.AdoptModules(len(d.Tasks) > 0, len(e.Habits) > 0, len(e.Countdowns) > 0)
	l.c.Post(func() {
		l.snap.Set(d)
		l.effData.Set(e)
		l.logs.all.Set(logs)
		l.loaded.Set(true)
	})
}

// write runs fn on the database's goroutine; a failure shows as a note.
// then, when given, runs on the main thread after fn succeeded.
func (l *Live) write(fn func(ctx context.Context) error, then func()) {
	l.w.do(func(ctx context.Context) {
		err := fn(ctx)
		if ctx.Err() != nil {
			return
		}
		l.c.Post(func() {
			if err != nil {
				l.fail("没有成功", err)
				return
			}
			if then != nil {
				then()
			}
		})
	})
}

// fail shows what went wrong (AppModel.attempt's note).
func (l *Live) fail(what string, err error) {
	l.c.AddToast(mui.Toast{Title: what + "：" + err.Error(), Type: "error"})
}

// tick keeps now current: at each minute's turn, from the clock, until the
// view goes.
func (l *Live) tick() {
	var cancel func()
	var schedule func()
	schedule = func() {
		t := l.opts.Now()
		wait := time.Minute - time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond()) + 50*time.Millisecond
		cancel = l.c.After(wait, func() {
			l.now.Set(domain.LocalDateTimeIn(l.opts.Now(), l.loc))
			schedule()
		})
	}
	schedule()
	mui.OnCleanup(func() { cancel() })
}

// watchData keeps the choices pointing at what exists (AppModel.receive):
// a task deleted elsewhere closes, a list or filter deleted elsewhere
// leaves its view.
func (l *Live) watchData() {
	mui.WatchFunc(func() *derived { return l.derived.Get() }, func(d, _ *derived) {
		if !l.loaded.Peek() {
			return
		}
		if id := l.selected.Peek(); id != "" {
			if _, ok := d.tasks[id]; !ok {
				l.selected.Set("")
			}
		}
		v, ok := parseView(l.current.Peek())
		switch {
		case !ok:
		case v.Kind == domain.ViewKindList && !d.hasList(v.Value):
			l.current.Set("smart:inbox")
		case v.Kind == domain.ViewKindFilter && !d.hasFilter(v.Value):
			l.current.Set("smart:today")
		}
	}, nil)
}

// today is the clock's date.
func (l *Live) today() domain.Day { return l.now.Peek().Day() }

// dayTime is the day's midnight in the app's time zone, as the interface
// keeps dates.
func (l *Live) dayTime(d domain.Day) time.Time { return d.Start(l.loc) }

// dayOf is the day of a time the interface gives.
func (l *Live) dayOf(t time.Time) domain.Day { return domain.DayIn(t, l.loc) }

// Model is the state as the shell takes it.
func (l *Live) Model() *ui.Model {
	sidebar := mui.NewMemoFunc(l.sidebar, func(a, b ui.SidebarData) bool { return reflect.DeepEqual(a, b) })
	page := mui.NewMemoFunc(l.page, func(a, b ui.TaskPage) bool { return reflect.DeepEqual(a, b) })
	detail := mui.NewMemoFunc(l.detail, func(a, b *ui.TaskDetail) bool { return reflect.DeepEqual(a, b) })
	lists := mui.NewMemoFunc(l.listChoices, func(a, b []ui.ListChoice) bool { return reflect.DeepEqual(a, b) })
	tags := mui.NewMemoFunc(func() []string { return l.derived.Get().tags }, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	results := mui.NewMemoFunc(l.results, func(a, b ui.SearchResults) bool { return reflect.DeepEqual(a, b) })
	var account *ui.AccountModel
	if l.acct != nil {
		account = l.acct.model()
	}
	settings := l.st.model(l.opts.Version)
	if l.rem != nil {
		l.rem.settings(settings)
	}
	if d := l.opts.Desktop; d != nil {
		settings.Desktop = d.model(l)
	}
	settings.Updates = l.updatesModel()
	return &ui.Model{
		Sidebar:    sidebar.Get,
		Current:    l.current,
		Page:       page.Get,
		Selected:   l.selected,
		Detail:     detail.Get,
		Lists:      lists.Get,
		Tags:       tags.Get,
		Search:     l.search,
		Results:    results.Get,
		OpenResult: l.openResult,
		Recent:     l.recentModel(),

		Toggle:           l.toggle,
		QuickAdd:         l.quickAdd,
		Preview:          l.preview,
		ToggleSubtask:    l.toggleSubtask,
		AddSubtask:       l.addSubtask,
		RenameSubtask:    l.renameSubtask,
		DeleteSubtask:    l.deleteSubtask,
		PickAttachments:  l.att.pick,
		DropAttachments:  l.att.drop,
		OpenAttachment:   l.att.open,
		ExportAttachment: l.att.export,
		DeleteAttachment: l.att.delete,
		RetryAttachment:  l.att.retry,
		WorkLogs:         l.logs.model(),
		Rename:           l.rename,
		SetNotes:         l.setNotes,
		SetPinned:        l.setPinned,
		SetPriority:      l.setPriority,
		SetList:          l.setList,
		AddTag:           l.addTag,
		RemoveTag:        l.removeTag,
		RenameTag:        l.renameTag,
		CheckRenameTag:   l.checkRenameTag,

		EditSchedule: l.editSchedule,
		ScheduleOf:   l.scheduleOfTask,
		SetSchedule:  l.setSchedule,
		QuickDate:    l.quickDate,
		Skip:         l.skip,
		CopyTask:     l.copyTask,
		Duplicate:    l.duplicate,
		Trash:        l.trash,
		Restore:      l.restore,
		Purge:        l.purge,
		EmptyTrash:   l.emptyTrash,

		AddList:        l.addList,
		UpdateList:     l.updateList,
		DeleteList:     l.deleteList,
		CustomListIcon: customListIcon,
		DeleteFilter:   l.deleteFilter,
		EditFilter:     l.editFilter,
		Account:        account,
		Settings:       settings,
		TagSuggestions: l.tagSuggestions,

		Layouts:      l.lay.model(),
		SetGrouping:  l.setGrouping,
		SetSort:      l.setSort,
		SetShowsDone: l.setShowsDone,
		AddSection:   l.addSection,

		RenameSection: l.renameSection,
		MoveSection:   l.moveSection,
		DeleteSection: l.deleteSection,

		Calendar:   l.cal.model(),
		Efficiency: l.eff.model(),
		Batch:      l.batchModel(),
		Actions:    l.actions,
		Places:     l.opts.Places,
		Assistant:  l.ai.model(),
	}
}

// parseView reads a sidebar item's ID as a view.
func parseView(id string) (domain.ViewRef, bool) {
	kind, value, ok := cut(id)
	if !ok {
		return domain.ViewRef{}, false
	}
	switch kind {
	case "smart":
		k, ok := domain.SmartKindOf(value).Get()
		if !ok {
			return domain.ViewRef{}, false
		}
		return domain.SmartView(k), true
	case "list":
		if value == domain.InboxListID {
			return domain.SmartView(domain.SmartKindInbox), true
		}
		return domain.ListView(value), true
	case "tag":
		return domain.TagView(value), true
	case "filter":
		return domain.FilterView(value), true
	}
	return domain.ViewRef{}, false
}

func cut(id string) (kind, value string, ok bool) {
	for i := 0; i < len(id); i++ {
		if id[i] == ':' {
			return id[:i], id[i+1:], true
		}
	}
	return "", "", false
}
