// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Efficiency/Matrix.swift.
//
// The four quadrants (四象限): open tasks sorted by importance and urgency.
// New in the Swift version (roadmap M5); see `docs/apple.md` (效率模块).
//
// Each quadrant is a name and a filter rule (filters.go). By default they go
// by priority: high, medium, low, none. The person can change any
// quadrant's rule; the four are kept on this device in `key_values` under
// `matrix.prefs`, each rule as the same JSON text a saved filter stores.
//
// The stored JSON is Swift's: MatrixPrefs.JSON writes what its
// JSONEncoder writes (sorted keys, `/` unescaped, `manualOrder` only when
// true), and DecodeMatrixPrefs reads field by field as its decoder does: a
// quadrant's missing or unreadable name or rule takes that quadrant's
// default, missing quadrants take the defaults, extra ones are dropped, and
// text that isn't a JSON object is the standard. JSON that no version
// writes can read differently from Swift's JSONDecoder, as with
// calendar_prefs.go: a key written twice (Swift takes the first, here the
// last), a string with a lone surrogate (Swift drops that field, here it
// reads as U+FFFD), and two things JSONDecoder lets through that ParseJSON
// doesn't, so they read as the standard here: a comma after the last item
// of an object or array, and a byte order mark in front.
//
// Swift's defaulted parameters are explicit here:
//
//	MatrixPrefs()                         StandardMatrixPrefs()
//	MatrixPrefs(quadrants: q)             NewMatrixPrefs(q, false)
//	MatrixQuadrant(name: n, rule: r)      NewMatrixQuadrant(n, r)          // r a FilterRule
//	MatrixQuadrant(name: n, rule: text)   MatrixQuadrant{Name: n, Rule: text}
//	MatrixPrefs.decode(json)              DecodeMatrixPrefs(json)          // Opt[string]
//	matrixCells(tasks, now: now)          MatrixCells(tasks, StandardMatrixPrefs(), now)

package domain

import (
	"errors"
	"slices"
)

// MatrixPrefsStorageKey is the `key_values` key the quadrants are kept
// under (Swift's `MatrixPrefs.storageKey`).
const MatrixPrefsStorageKey = "matrix.prefs"

// MatrixQuadrant is one quadrant: its name and which tasks it gathers.
// Comparable with `==`.
type MatrixQuadrant struct {
	Name string
	// Rule is the rule's JSON text, as TaskFilter.Rule stores it.
	Rule string
}

// NewMatrixQuadrant returns a quadrant with rule encoded (Swift's
// `init(name:rule: FilterRule)`).
func NewMatrixQuadrant(name string, rule FilterRule) MatrixQuadrant {
	return MatrixQuadrant{Name: name, Rule: rule.Encode()}
}

// FilterRule returns the rule read from its text (an unreadable text is the
// empty rule, which matches everything).
func (q MatrixQuadrant) FilterRule() FilterRule { return ParseFilterRule(q.Rule) }

// MatrixPrefs are the four quadrants, top left, top right, bottom left,
// bottom right. Build them with NewMatrixPrefs (or StandardMatrixPrefs),
// which makes it four; compare with Equal.
type MatrixPrefs struct {
	// Quadrants are always four.
	Quadrants []MatrixQuadrant
	// ManualOrder sorts each quadrant in 自定义 order (SortOrder, set by
	// dragging a task's handle) instead of by time. Swift version only;
	// missing is false.
	ManualOrder bool
}

// DefaultMatrixQuadrants returns the quadrants out of the box: by
// priority, high, medium, low, none (Swift's
// `MatrixPrefs.defaultQuadrants`).
func DefaultMatrixQuadrants() []MatrixQuadrant {
	byPriority := func(name, value string) MatrixQuadrant {
		return NewMatrixQuadrant(name, NewFilterRule(NewFilterCondition(FilterFieldPriority, []string{value}, false)))
	}
	return []MatrixQuadrant{
		byPriority("重要且紧急", "high"),
		byPriority("重要不紧急", "medium"),
		byPriority("不重要但紧急", "low"),
		byPriority("不重要不紧急", "none"),
	}
}

// NewMatrixPrefs returns prefs with quadrants: missing ones take the
// defaults, extra ones are dropped.
func NewMatrixPrefs(quadrants []MatrixQuadrant, manualOrder bool) MatrixPrefs {
	defaults := DefaultMatrixQuadrants()
	filled := make([]MatrixQuadrant, 4)
	for i := range filled {
		if i < len(quadrants) {
			filled[i] = quadrants[i]
		} else {
			filled[i] = defaults[i]
		}
	}
	return MatrixPrefs{Quadrants: filled, ManualOrder: manualOrder}
}

// StandardMatrixPrefs returns the prefs out of the box (Swift's
// `MatrixPrefs.standard`, and `MatrixPrefs()`).
func StandardMatrixPrefs() MatrixPrefs { return NewMatrixPrefs(DefaultMatrixQuadrants(), false) }

// Equal reports whether p and q have the same quadrants and order.
func (p MatrixPrefs) Equal(q MatrixPrefs) bool {
	return p.ManualOrder == q.ManualOrder && slices.Equal(p.Quadrants, q.Quadrants)
}

// MatrixPrefsFromJSON reads the stored object as Swift's decoder does
// (see the top of the file); None if v isn't an object.
func MatrixPrefsFromJSON(v JSONValue) Opt[MatrixPrefs] {
	o, ok := v.ObjectValue().Get()
	if !ok {
		return None[MatrixPrefs]()
	}
	defaults := DefaultMatrixQuadrants()
	var quadrants []MatrixQuadrant
	// Swift's `try? decodeIfPresent([Lenient].self)`: anything but an
	// array is no quadrants; an element that isn't an object has no
	// fields.
	items := o.Get("quadrants").V.ArrayValue().V
	for i, item := range items {
		d := MatrixQuadrant{Name: "", Rule: "{}"}
		if i < 4 {
			d = defaults[i]
		}
		quadrants = append(quadrants, MatrixQuadrant{
			Name: item.Get("name").V.StringValue().Or(d.Name),
			Rule: item.Get("rule").V.StringValue().Or(d.Rule),
		})
	}
	return Some(NewMatrixPrefs(quadrants, o.Get("manualOrder").V.BoolValue().Or(false)))
}

// DecodeMatrixPrefs reads the stored JSON text, or gives the standard if
// there is none or it isn't a JSON object. Swift's `MatrixPrefs.decode(_:)`.
func DecodeMatrixPrefs(json Opt[string]) MatrixPrefs {
	if text, ok := json.Get(); ok {
		if v, ok := ParseJSON(text).Get(); ok {
			return MatrixPrefsFromJSON(v).OrElse(StandardMatrixPrefs)
		}
	}
	return StandardMatrixPrefs()
}

// ToJSON returns the prefs as Swift encodes them, keys sorted:
// `manualOrder` only when true, then `quadrants`, each `{"name","rule"}`.
func (p MatrixPrefs) ToJSON() JSONValue {
	quadrants := make([]JSONValue, len(p.Quadrants))
	for i, q := range p.Quadrants {
		quadrants[i] = JSONFields(JSONField("name", JSONString(q.Name)), JSONField("rule", JSONString(q.Rule)))
	}
	var pairs []JSONPair
	if p.ManualOrder {
		pairs = append(pairs, JSONField("manualOrder", JSONBool(true)))
	}
	pairs = append(pairs, JSONField("quadrants", JSONArray(quadrants...)))
	return JSONFields(pairs...)
}

// JSON returns the text to store: Swift's `json` (sorted keys, `/` not
// escaped).
func (p MatrixPrefs) JSON() string { return p.ToJSON().Encoded() }

// MarshalJSON writes ToJSON.
func (p MatrixPrefs) MarshalJSON() ([]byte, error) { return p.ToJSON().EncodedBytes(), nil }

// UnmarshalJSON reads with MatrixPrefsFromJSON; anything but an object is
// an error, as in Swift.
func (p *MatrixPrefs) UnmarshalJSON(data []byte) error {
	v, ok := ParseJSONBytes(data).Get()
	if !ok {
		return ErrNotJSON
	}
	read, ok := MatrixPrefsFromJSON(v).Get()
	if !ok {
		return errors.New("matrix prefs: not an object")
	}
	*p = read
	return nil
}

// MatrixCell is one quadrant's tasks, as the screen shows them.
type MatrixCell struct {
	// Index is 0–3: top left, top right, bottom left, bottom right.
	Index int
	Name  string
	Tasks []Task
}

// MatrixCells returns the open tasks (not finished, not in the trash, not
// deleted) in the quadrants as of now. A task that fits several goes in
// the first; one that fits none isn't shown. Each quadrant is ordered like
// a list by date: pinned ones first, then by date and time, priority,
// newest (or in 自定义 order with ManualOrder).
func MatrixCells(tasks []Task, prefs MatrixPrefs, now LocalDateTime) []MatrixCell {
	tests := make([]func(Task) bool, len(prefs.Quadrants))
	for i, q := range prefs.Quadrants {
		tests[i] = q.FilterRule().Matcher(now)
	}
	buckets := make([][]Task, len(prefs.Quadrants))
	for _, t := range tasks {
		if t.DeletedAt.OK || !IsOpen(t) {
			continue
		}
		if i := slices.IndexFunc(tests, func(test func(Task) bool) bool { return test(t) }); i >= 0 {
			buckets[i] = append(buckets[i], t)
		}
	}
	sort := TaskSortDue
	if prefs.ManualOrder {
		sort = TaskSortManual
	}
	compare := sort.Compare()
	cells := make([]MatrixCell, len(prefs.Quadrants))
	for i, q := range prefs.Quadrants {
		cells[i] = MatrixCell{Index: i, Name: q.Name, Tasks: sortedBy(buckets[i], compare)}
	}
	return cells
}

// MovedIntoQuadrant returns the task after being dragged into quadrant: it
// takes the list, date, tag and priority the quadrant's rule asks for,
// where it asks for exactly one (the same hints a filter's quick-add field
// uses). Dropped on a different day it keeps its time and span. Nothing
// else changes; the caller stamps UpdatedAt. If the rule can't be met this
// way the task may not end up in that quadrant.
func MovedIntoQuadrant(task Task, quadrant MatrixQuadrant, today Day) Task {
	h := quadrant.FilterRule().QuickAddHints(today)
	t := task
	if p, ok := h.Priority.Get(); ok {
		t.Priority = p
	}
	if list, ok := h.ListID.Get(); ok && list != t.ListID {
		t.ListID = list
		t.SectionID = None[string]()
	}
	if tag, ok := h.Tag.Get(); ok && !slices.Contains(t.Tags, tag) {
		// A new slice: the caller's task keeps its own.
		t.Tags = append(slices.Clip(t.Tags), tag)
	}
	if date, ok := h.Date.Get(); ok {
		t.DueDate = Some(date)
	}
	return t
}
