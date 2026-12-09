package app

// The filter editor (FilterEditorModel.swift, FilterActions.swift): its
// state and every change the form can make, the choices of a condition's
// values, and saving (a new filter is added and shown, an existing one
// updated). The dialog drives it through ui.FilterSession.

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/data"
	"github.com/kadaliao/opentodo/mygo/internal/domain"
	"github.com/kadaliao/opentodo/mygo/internal/ui"
)

// filterEditor is FilterEditorModel.
type filterEditor struct {
	// filterID is "" when adding a filter.
	filterID string
	name     string
	rule     domain.FilterRule
	// advanced is the 高级 form rather than 普通.
	advanced bool
	// rowKeys are the advanced rows' stable ids, parallel to the
	// conditions.
	rowKeys []int
	nextKey int
}

// newFilterEditor edits filter, or adds one when it is nil. A stored rule
// the simple form can't show opens in 高级.
func newFilterEditor(filter domain.Opt[domain.TaskFilter]) filterEditor {
	rule := domain.NewFilterRule()
	var name, id string
	if f, ok := filter.Get(); ok {
		rule, name, id = domain.ParseFilterRule(f.Rule), f.Name, f.ID
	}
	return newRuleEditor(rule, name, id)
}

func newRuleEditor(rule domain.FilterRule, name, id string) filterEditor {
	e := filterEditor{filterID: id, name: name, rule: rule, advanced: !rule.IsSimple(), nextKey: len(rule.Conditions)}
	for i := range rule.Conditions {
		e.rowKeys = append(e.rowKeys, i)
	}
	return e
}

func (e *filterEditor) title() string {
	if e.filterID == "" {
		return "添加过滤器"
	}
	return "编辑过滤器"
}

// canSave: 保存 waits for a name.
func (e *filterEditor) canSave() bool { return strings.TrimSpace(e.name) != "" }

// canSimple: 普通 can show what's there; when not, it's greyed out.
func (e *filterEditor) canSimple() bool { return e.rule.Tidy().IsSimple() }

// setAdvanced switches between 普通 and 高级. Going to 高级 with nothing yet
// gives one empty 清单 row; going back drops the rows with nothing chosen.
func (e *filterEditor) setAdvanced(on bool) {
	if on == e.advanced {
		return
	}
	if on {
		if len(e.rule.Conditions) == 0 {
			e.setConditions([]domain.FilterCondition{domain.NewFilterCondition(domain.FilterFieldList, nil, false)}, nil)
		} else if len(e.rowKeys) != len(e.rule.Conditions) {
			// 普通 changed the conditions without keys: a key each now
			// (Swift's zip would drop the rows past its keys).
			e.setConditions(e.rule.Conditions, nil)
		}
	} else {
		if !e.canSimple() {
			return
		}
		e.setConditions(e.rule.Tidy().Conditions, nil)
	}
	e.advanced = on
}

func (e *filterEditor) setConditions(conditions []domain.FilterCondition, keys []int) {
	e.rule = e.rule.Copy(domain.None[bool](), domain.Some(conditions))
	if keys != nil {
		e.rowKeys = keys
		return
	}
	e.rowKeys = nil
	for i := range conditions {
		e.rowKeys = append(e.rowKeys, e.nextKey+i)
	}
	e.nextKey += len(conditions)
}

// 普通

func (e *filterEditor) simpleValues(f domain.FilterField) []string { return e.rule.ValuesOf(f) }

func (e *filterEditor) setSimpleValues(f domain.FilterField, values []string) {
	e.rule = e.rule.WithValues(f, values)
}

// simpleKeyword is 内容包含 as typed; blank removes the row.
func (e *filterEditor) simpleKeyword() string {
	if v := e.simpleValues(domain.FilterFieldKeyword); len(v) > 0 {
		return v[0]
	}
	return ""
}

func (e *filterEditor) setSimpleKeyword(text string) {
	if strings.TrimSpace(text) == "" {
		e.setSimpleValues(domain.FilterFieldKeyword, nil)
		return
	}
	e.setSimpleValues(domain.FilterFieldKeyword, []string{text})
}

// setPriority: the chips toggle, kept in 高中低无 order.
func (e *filterEditor) setPriority(key string, on bool) {
	chosen := e.simpleValues(domain.FilterFieldPriority)
	var next []string
	for _, p := range domain.PriorityChoices {
		if (p.Key == key && on) || (p.Key != key && slices.Contains(chosen, p.Key)) {
			next = append(next, p.Key)
		}
	}
	e.setSimpleValues(domain.FilterFieldPriority, next)
}

// 高级

func (e *filterEditor) setMatchAll(all bool) {
	e.rule = e.rule.Copy(domain.Some(all), domain.None[[]domain.FilterCondition]())
}

// setField: another field starts the row afresh (keeping 包含 / 不包含).
func (e *filterEditor) setField(i int, f domain.FilterField) {
	c := e.rule.Conditions[i]
	if c.Field == domain.Some(f) {
		return
	}
	e.replace(i, domain.NewFilterCondition(f, nil, c.Exclude))
}

func (e *filterEditor) setExclude(i int, exclude bool) {
	if c := e.rule.Conditions[i]; c.IsKnown() {
		e.replace(i, c.Copy(domain.None[domain.FilterField](), domain.None[[]string](), domain.Some(exclude)))
	}
}

func (e *filterEditor) setValues(i int, values []string) {
	if c := e.rule.Conditions[i]; c.IsKnown() {
		e.replace(i, c.Copy(domain.None[domain.FilterField](), domain.Some(values), domain.None[bool]()))
	}
}

func (e *filterEditor) setKeyword(i int, text string) { e.setValues(i, []string{text}) }

func (e *filterEditor) replace(i int, c domain.FilterCondition) {
	conditions := slices.Clone(e.rule.Conditions)
	conditions[i] = c
	e.setConditions(conditions, e.rowKeys)
}

func (e *filterEditor) removeCondition(i int) {
	conditions := slices.Delete(slices.Clone(e.rule.Conditions), i, i+1)
	keys := slices.Delete(slices.Clone(e.rowKeys), i, i+1)
	if keys == nil {
		keys = []int{}
	}
	e.setConditions(conditions, keys)
}

// addCondition: 添加条件, a row for the first field not used yet (清单 when
// all are).
func (e *filterEditor) addCondition() {
	field := domain.FilterFieldList
	for _, f := range domain.AllFilterFields() {
		if !slices.ContainsFunc(e.rule.Conditions, func(c domain.FilterCondition) bool { return c.Field == domain.Some(f) }) {
			field = f
			break
		}
	}
	conditions := append(slices.Clone(e.rule.Conditions), domain.NewFilterCondition(field, nil, false))
	keys := append(slices.Clone(e.rowKeys), e.nextKey)
	e.nextKey++
	e.setConditions(conditions, keys)
}

// savedRule is the rule as it's saved: rows with nothing chosen left out,
// keyword text trimmed.
func (e *filterEditor) savedRule() domain.FilterRule {
	var conditions []domain.FilterCondition
	for _, c := range e.rule.Tidy().Conditions {
		if c.Field == domain.Some(domain.FilterFieldKeyword) {
			var vs []string
			for _, v := range c.Values {
				if v = strings.TrimSpace(v); v != "" {
					vs = append(vs, v)
				}
			}
			c = c.Copy(domain.None[domain.FilterField](), domain.Some(vs), domain.None[bool]())
		}
		conditions = append(conditions, c)
	}
	r := domain.NewFilterRule(conditions...)
	return r.Copy(domain.Some(e.rule.MatchAll), domain.None[[]domain.FilterCondition]())
}

// result is the name (trimmed) and the rule to save; false without a name.
func (e *filterEditor) result() (string, domain.FilterRule, bool) {
	name := strings.TrimSpace(e.name)
	if name == "" {
		return "", domain.FilterRule{}, false
	}
	return name, e.savedRule(), true
}

// matchingCount is how many open tasks the rule takes right now.
func (e *filterEditor) matchingCount(tasks []domain.Task, now domain.LocalDateTime) int {
	matches := e.rule.Tidy().Matcher(now)
	n := 0
	for _, t := range tasks {
		if domain.IsOpen(t) && matches(t) {
			n++
		}
	}
	return n
}

func filterCountText(n int) string {
	if n == 0 {
		return "现在没有符合条件的未完成任务"
	}
	return "现在有 " + strconv.Itoa(n) + " 个未完成任务符合条件"
}

// filterValueOption is one choice in a value picker.
type filterValueOption struct{ value, label string }

// filterValueOptions are the choices for field: 收集箱 and the lists, 无标签
// and the tags, the date choices, the priorities. Something chosen earlier
// that's gone now stays at the end so it can be unticked. A date's custom
// range isn't among them.
func filterValueOptions(field domain.FilterField, values []string, lists []domain.TaskList, tags []string) []filterValueOption {
	var options []filterValueOption
	switch field {
	case domain.FilterFieldList:
		options = append(options, filterValueOption{domain.InboxListID, "收集箱"})
		for _, l := range lists {
			if !l.DeletedAt.OK {
				options = append(options, filterValueOption{l.ID, listLabel(l)})
			}
		}
	case domain.FilterFieldTag:
		options = append(options, filterValueOption{domain.NoTag, "无标签"})
		for _, t := range tags {
			options = append(options, filterValueOption{t, t})
		}
	case domain.FilterFieldDate:
		for _, c := range domain.AllDateChoices() {
			options = append(options, filterValueOption{string(c), c.Label()})
		}
	case domain.FilterFieldPriority:
		for _, p := range domain.PriorityChoices {
			options = append(options, filterValueOption{p.Key, p.Label})
		}
	}
	live := liveLists(lists)
	for _, v := range values {
		if slices.ContainsFunc(options, func(o filterValueOption) bool { return o.value == v }) {
			continue
		}
		if field == domain.FilterFieldDate && domain.FilterDateRangeOf(v).OK {
			continue
		}
		options = append(options, filterValueOption{v, domain.DescribeValues(field, []string{v}, live, domain.None[domain.Day]())})
	}
	return options
}

// toggling is values with value ticked or unticked, in the options' order;
// values not among the options (a custom range) stay at the end.
func toggling(value string, values []string, options []filterValueOption) []string {
	on := !slices.Contains(values, value)
	var listed, rest []string
	for _, o := range options {
		if (o.value == value && on) || (o.value != value && slices.Contains(values, o.value)) {
			listed = append(listed, o.value)
		}
	}
	for _, v := range values {
		if !slices.ContainsFunc(options, func(o filterValueOption) bool { return o.value == v }) {
			rest = append(rest, v)
		}
	}
	return append(listed, rest...)
}

// listLabel is `💼 工作`, or just the name.
func listLabel(l domain.TaskList) string {
	return strings.TrimSpace(l.TextEmoji().Or("") + " " + l.Name)
}

func liveLists(lists []domain.TaskList) map[string]domain.TaskList {
	out := map[string]domain.TaskList{}
	for _, l := range lists {
		if _, ok := out[l.ID]; !ok && !l.DeletedAt.OK {
			out[l.ID] = l
		}
	}
	return out
}

// editFilter opens the filter editor on filter id, "" to add one.
func (l *Live) editFilter(id string) ui.FilterSession {
	d := l.derived.Peek()
	f := domain.None[domain.TaskFilter]()
	if x, ok := d.filters[id]; ok {
		f = domain.Some(x)
	}
	return &filterSession{l: l, e: newFilterEditor(f)}
}

// saveFilter adds the filter and shows it, or updates it.
func (l *Live) saveFilter(id, name string, rule domain.FilterRule) {
	if id != "" {
		l.write(func(ctx context.Context) error {
			return l.repo.UpdateFilter(ctx, id, data.FilterPatch{Name: domain.Some(name), Rule: domain.Some(rule.Encode())})
		}, nil)
		return
	}
	var added string
	l.write(func(ctx context.Context) (err error) {
		added, err = l.repo.AddFilter(ctx, name, rule.Encode(), domain.None[string]())
		return err
	}, func() {
		l.current.Set("filter:" + added)
		l.selected.Set("")
	})
}

// filterSession is the dialog's handle on a filterEditor.
type filterSession struct {
	l *Live
	e filterEditor
	// title and save stand in for the filter's when the editor edits
	// something else's rule (a quadrant's: efficiency_matrix.go).
	title string
	save  func(name string, rule domain.FilterRule)
}

func fieldOf(s string) domain.FilterField { return domain.FilterField(s) }

func (s *filterSession) context() ([]domain.TaskList, []string, domain.Day) {
	d := s.l.derived.Peek()
	return d.data.Lists, d.tags, s.l.today()
}

func (s *filterSession) summary(field domain.FilterField, values []string) string {
	lists, _, today := s.context()
	return domain.DescribeValues(field, values, liveLists(lists), domain.Some(today))
}

func (s *filterSession) View() ui.FilterView {
	e := &s.e
	v := ui.FilterView{
		Title: cmp.Or(s.title, e.title()), Name: e.name, Advanced: e.advanced, CanSimple: e.canSimple(), CanSave: e.canSave(),
		MatchAll: e.rule.MatchAll, Keyword: e.simpleKeyword(), Priorities: slices.Clone(e.simpleValues(domain.FilterFieldPriority)),
		Count: filterCountText(e.matchingCount(s.l.derived.Peek().data.Tasks, s.l.now.Peek())),
	}
	for _, f := range []domain.FilterField{domain.FilterFieldList, domain.FilterFieldTag, domain.FilterFieldDate} {
		vs := e.simpleValues(f)
		v.Simple = append(v.Simple, ui.FilterValues{Field: string(f), Label: f.Label(), Values: slices.Clone(vs), Summary: s.summary(f, vs)})
	}
	for i, c := range e.rule.Conditions {
		if !e.advanced || i >= len(e.rowKeys) {
			break
		}
		row := ui.FilterRow{Key: e.rowKeys[i], Known: c.IsKnown(), Exclude: c.Exclude, Values: slices.Clone(c.Values)}
		if f, ok := c.Field.Get(); ok {
			row.Field = string(f)
			row.Summary = s.summary(f, c.Values)
			if len(c.Values) > 0 {
				row.Keyword = c.Values[0]
			}
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

func (s *filterSession) Fields() []ui.FilterField {
	var out []ui.FilterField
	for _, f := range domain.AllFilterFields() {
		out = append(out, ui.FilterField{ID: string(f), Label: f.Label()})
	}
	return out
}

func (s *filterSession) SetName(name string)  { s.e.name = name }
func (s *filterSession) SetAdvanced(on bool)  { s.e.setAdvanced(on) }
func (s *filterSession) SetMatchAll(all bool) { s.e.setMatchAll(all) }
func (s *filterSession) SetSimpleValues(field string, values []string) {
	s.e.setSimpleValues(fieldOf(field), values)
}
func (s *filterSession) SetKeyword(text string) { s.e.setSimpleKeyword(text) }
func (s *filterSession) SetPriority(key string, on bool) {
	if key == "" {
		s.e.setSimpleValues(domain.FilterFieldPriority, nil)
		return
	}
	s.e.setPriority(key, on)
}

func (s *filterSession) valid(i int) bool { return i >= 0 && i < len(s.e.rule.Conditions) }

func (s *filterSession) SetField(i int, field string) {
	if s.valid(i) {
		s.e.setField(i, fieldOf(field))
	}
}

func (s *filterSession) SetExclude(i int, exclude bool) {
	if s.valid(i) {
		s.e.setExclude(i, exclude)
	}
}

func (s *filterSession) SetValues(i int, values []string) {
	if s.valid(i) {
		s.e.setValues(i, values)
	}
}

func (s *filterSession) SetRowKeyword(i int, text string) {
	if s.valid(i) {
		s.e.setKeyword(i, text)
	}
}

func (s *filterSession) Remove(i int) {
	if s.valid(i) {
		s.e.removeCondition(i)
	}
}

func (s *filterSession) Add() { s.e.addCondition() }

func (s *filterSession) Options(field string, values []string) []ui.FilterOption {
	lists, tags, _ := s.context()
	var out []ui.FilterOption
	for _, o := range filterValueOptions(fieldOf(field), values, lists, tags) {
		out = append(out, ui.FilterOption{Value: o.value, Label: o.label, On: slices.Contains(values, o.value)})
	}
	return out
}

func (s *filterSession) Toggle(field string, values []string, value string) []string {
	lists, tags, _ := s.context()
	return toggling(value, values, filterValueOptions(fieldOf(field), values, lists, tags))
}

func (s *filterSession) Range(values []string) (start, end time.Time, ok bool) {
	r, ok := domain.NewFilterCondition(domain.FilterFieldDate, values, false).DateRange().Get()
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	return s.l.dayTime(r.Start), s.l.dayTime(r.End), true
}

// SetRange sets the custom range (on: from start to end, the other end
// following when they cross; off: none), as the picker's 自定义范围 does.
func (s *filterSession) SetRange(values []string, on bool, start, end time.Time) []string {
	c := domain.NewFilterCondition(domain.FilterFieldDate, values, false)
	if !on {
		return c.ValuesSettingRange(domain.None[domain.FilterDateRange]())
	}
	today := s.l.today()
	if start.IsZero() {
		return c.ValuesSettingRange(domain.Some(domain.NewFilterDateRange(today, today.AddDays(6))))
	}
	a, b := s.l.dayOf(start), s.l.dayOf(end)
	return c.ValuesSettingRange(domain.Some(domain.NewFilterDateRange(a, b)))
}

func (s *filterSession) Save() bool {
	name, rule, ok := s.e.result()
	if !ok {
		return false
	}
	if s.save != nil {
		s.save(name, rule)
		return true
	}
	s.l.saveFilter(s.e.filterID, name, rule)
	return true
}
