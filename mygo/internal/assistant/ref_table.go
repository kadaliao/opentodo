// Ported from apple/OpenTodoKit/Sources/OpenTodoAssistant/RefTable.swift.
//
// Short numbers for what the model talks about: tasks `t1`, `t2` …, lists
// `l1` …, sections `s1` …, filters `f1` …, subtasks `c1` …, habits `h1` …,
// countdowns `d1` …, each standing for a UUID. Short ids cost fewer tokens
// than UUIDs and the model can't copy them wrong. A ref stays the same for
// the whole conversation (Session), so “the second one” a turn ago is still
// `t2`. 收集箱 is always `inbox`.
//
//	var refs assistant.RefTable
//	refs.Ref(assistant.RefTask, id)      // "t1" (the same every time)
//	refs.ID("t1", assistant.RefTask)     // id, true
//
// PlainRefTable's refs are the ids themselves: an agent outside the app
// (external_tools.go) keeps them longer than any conversation, and a short
// ref handed out before a restart could stand for another task after it.

package assistant

import (
	"maps"
	"strconv"
	"strings"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// RefKind is what a ref stands for; its value is the ref's letter.
type RefKind string

const (
	RefTask      RefKind = "t"
	RefList      RefKind = "l"
	RefSection   RefKind = "s"
	RefFilter    RefKind = "f"
	RefSubtask   RefKind = "c"
	RefHabit     RefKind = "h"
	RefCountdown RefKind = "d"
)

// RefTable hands out refs and reads them back. The zero value is empty and
// ready. Not safe for concurrent use; copy it with Clone.
type RefTable struct {
	refsByID map[string]string
	idsByRef map[string]string
	counts   map[RefKind]int
	// plain: the refs are the ids themselves (PlainRefTable).
	plain bool
}

// PlainRefTable returns a table whose refs are the ids themselves. ID knows
// none of them, so whoever looks a ref up falls back to matching ids.
func PlainRefTable() RefTable { return RefTable{plain: true} }

// Ref returns id's ref, given one if it has none yet.
func (t *RefTable) Ref(kind RefKind, id string) string {
	if t.plain || kind == RefList && id == domain.InboxListID {
		return id
	}
	if r, ok := t.refsByID[refKey(kind, id)]; ok {
		return r
	}
	if t.refsByID == nil {
		t.refsByID, t.idsByRef, t.counts = map[string]string{}, map[string]string{}, map[RefKind]int{}
	}
	n := t.counts[kind] + 1
	t.counts[kind] = n
	r := string(kind) + strconv.Itoa(n)
	t.refsByID[refKey(kind, id)] = r
	t.idsByRef[r] = id
	return r
}

// ExistingRef returns id's ref if it has one.
func (t *RefTable) ExistingRef(kind RefKind, id string) domain.Opt[string] {
	if kind == RefList && id == domain.InboxListID {
		return domain.Some(domain.InboxListID)
	}
	if r, ok := t.refsByID[refKey(kind, id)]; ok {
		return domain.Some(r)
	}
	return domain.None[string]()
}

// ID returns the id ref stands for (`t3`, `T3`, ` t3 `); None if it isn't
// one of kind's refs.
func (t *RefTable) ID(ref string, kind RefKind) domain.Opt[string] {
	r := domain.SwiftLowercased(domain.FoundationTrimmed(ref))
	if kind == RefList && (r == domain.InboxListID || r == "收集箱") {
		return domain.Some(domain.InboxListID)
	}
	if !strings.HasPrefix(r, string(kind)) {
		return domain.None[string]()
	}
	if id, ok := t.idsByRef[r]; ok {
		return domain.Some(id)
	}
	return domain.None[string]()
}

// IsEmpty reports whether no ref was handed out.
func (t *RefTable) IsEmpty() bool { return len(t.idsByRef) == 0 }

// Clone returns a copy that changes apart from t.
func (t *RefTable) Clone() RefTable {
	return RefTable{refsByID: maps.Clone(t.refsByID), idsByRef: maps.Clone(t.idsByRef), counts: maps.Clone(t.counts), plain: t.plain}
}

// Equal reports whether t and u hand out the same refs.
func (t *RefTable) Equal(u *RefTable) bool {
	return t.plain == u.plain && maps.Equal(t.refsByID, u.refsByID) && maps.Equal(t.idsByRef, u.idsByRef) && maps.Equal(t.counts, u.counts)
}

func refKey(kind RefKind, id string) string { return string(kind) + ":" + id }
