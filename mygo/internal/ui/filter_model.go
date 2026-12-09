package ui

// What the filter editor shows and asks of the model (FilterEditorModel,
// held in internal/app's filters.go). The dialog calls a session's methods
// as the form changes and shows its View after each; 保存 writes.

import "time"

// FilterSession is one opening of the filter editor.
type FilterSession interface {
	View() FilterView
	// Fields are the condition fields, in the form's order.
	Fields() []FilterField
	SetName(name string)
	// SetAdvanced switches 普通 / 高级; 普通 is refused while it can't
	// show the conditions.
	SetAdvanced(on bool)
	SetMatchAll(all bool)
	// The 普通 form: a field's values, 内容包含, and the priority chips
	// ("" is 所有).
	SetSimpleValues(field string, values []string)
	SetKeyword(text string)
	SetPriority(key string, on bool)
	// The 高级 rows, by index.
	SetField(i int, field string)
	SetExclude(i int, exclude bool)
	SetValues(i int, values []string)
	SetRowKeyword(i int, text string)
	Remove(i int)
	Add()
	// Options are the choices for field with values ticked; Toggle is
	// values with value ticked or unticked.
	Options(field string, values []string) []FilterOption
	Toggle(field string, values []string, value string) []string
	// Range is a date condition's custom range; SetRange gives the values
	// with it set (on, from start to end; a zero start: the coming week) or
	// taken out.
	Range(values []string) (start, end time.Time, ok bool)
	SetRange(values []string, on bool, start, end time.Time) []string
	// Save writes the filter (a new one is shown); false without a name.
	Save() bool
}

// FilterView is what the filter editor shows.
type FilterView struct {
	Title     string
	Name      string
	Advanced  bool
	CanSimple bool
	CanSave   bool
	MatchAll  bool
	// Simple are 清单, 标签 and 日期 of the 普通 form.
	Simple []FilterValues
	// Priorities are the chips on (none: 所有); Keyword is 内容包含.
	Priorities []string
	Keyword    string
	Rows       []FilterRow
	// Count is 现在有 3 个未完成任务符合条件.
	Count string
}

// FilterValues are a field's chosen values and what they read as.
type FilterValues struct {
	Field, Label string
	Values       []string
	Summary      string
}

// FilterRow is a condition of the 高级 form. Known false: one from a newer
// version, which can only be removed.
type FilterRow struct {
	Key     int
	Known   bool
	Field   string
	Exclude bool
	Values  []string
	Summary string
	Keyword string
}

// FilterField is a field a condition can be on.
type FilterField struct{ ID, Label string }

// FilterOption is a choice in a value picker.
type FilterOption struct {
	Value, Label string
	On           bool
}
