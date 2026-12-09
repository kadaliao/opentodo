// Keys of the local-only key_values table, ported from Keys.swift. The
// values are text (often JSON); unreadable or unknown contents fall back to
// defaults where they are read.

package data

const (
	KeyServer = "account.server"
	// KeyToken holds the sign-in token on platforms without a system
	// keychain to put it in (see TokenStore).
	KeyToken        = "account.token"
	KeyEmail        = "account.email"
	KeyUserID       = "account.userId"
	KeyCursor       = "sync.cursor"
	KeyLastSyncedAt = "sync.lastSyncedAt"

	// KeySnoozes holds reminders put off with 稍后提醒: task id → epoch
	// milliseconds (JSON).
	KeySnoozes = "reminders.snoozed"

	// KeyReminderFormat is what the notifications the system holds look
	// like; when it changes, they are all handed over again.
	KeyReminderFormat = "reminders.format"

	// KeySettings holds the person's settings (JSON); see AppSettings.
	KeySettings = "settings"

	// KeyListPrefs holds list or board, grouping and order for each view
	// (JSON); see ViewPrefs. (The name is from when it held only lists'
	// layouts.)
	KeyListPrefs = "list.layouts"

	// KeyCalendarPrefs holds calendar mode and display choices (JSON).
	KeyCalendarPrefs = "calendar.prefs"

	// KeyTimelinePrefs holds timeline scale and display choices (JSON).
	KeyTimelinePrefs = "timeline.prefs"

	// KeySeedIDs holds the ids of the welcome items a fresh install
	// creates; dropped on first sign-in if untouched, so every device
	// doesn't add its own copy.
	KeySeedIDs = "seed.ids"

	// KeyFocusTimer holds the focus timer as it stands (JSON), so a run
	// goes on after the app is killed and opened again.
	KeyFocusTimer = "focus.timer"

	// KeyPlanCardClosed is the day (YYYY-MM-DD) the 今日计划 card on 今天
	// was closed.
	KeyPlanCardClosed = "plan.closed"

	// KeyRecentSearches holds what was searched for lately, newest first
	// (JSON array of strings).
	KeyRecentSearches = "search.recent"
)
