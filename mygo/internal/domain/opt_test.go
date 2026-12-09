// Opt has no Swift counterpart (it is Swift's `T?`); these check it behaves
// like one.

package domain

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
)

func TestOptBasics(t *testing.T) {
	some, none := Some(0), None[int]()
	expectTrue(t, some.OK && !none.OK, "Some has a value, None hasn't")
	expectTrue(t, some != none, "0 is not none")
	expectEqual(t, none, Opt[int]{})
	expectEqual(t, Some(540), Some(540))
	if v, ok := Some("x").Get(); !ok || v != "x" {
		t.Errorf("Get = %q, %v", v, ok)
	}
	expectEqual(t, none.Or(15), 15)
	expectEqual(t, some.Or(15), 0)
	expectEqual(t, none.OrElse(func() int { return 7 }), 7)
	expectEqual(t, Some(1).OrElse(func() int { panic("not called") }), 1)
	expectEqual(t, fmt.Sprint(Some(NewDay(2026, 11, 15))), "Some(2026-11-15)")
	expectEqual(t, fmt.Sprint(None[Day]()), "None")
}

func TestOptMap(t *testing.T) {
	expectEqual(t, MapOpt(Some(540), TimeLabel), Some("上午9:00"))
	expectEqual(t, MapOpt(None[int](), TimeLabel), None[string]())
	atoi := func(s string) Opt[int] {
		n, err := strconv.Atoi(s)
		if err != nil {
			return None[int]()
		}
		return Some(n)
	}
	expectEqual(t, FlatMapOpt(Some("12"), atoi), Some(12))
	expectEqual(t, FlatMapOpt(Some("x"), atoi), None[int]())
	expectEqual(t, FlatMapOpt(None[string](), atoi), None[int]())
}

func TestOptJSON(t *testing.T) {
	type box struct {
		A Opt[int]    `json:"a"`
		B Opt[string] `json:"b,omitzero"`
		C Opt[Day]    `json:"c,omitzero"`
	}
	data, err := json.Marshal(box{A: None[int](), B: None[string](), C: Some(NewDay(2026, 11, 15))})
	if err != nil {
		t.Fatal(err)
	}
	expectEqual(t, string(data), `{"a":null,"c":"2026-11-15"}`)

	var b box
	if err := json.Unmarshal([]byte(`{"a":0,"b":null}`), &b); err != nil {
		t.Fatal(err)
	}
	expectEqual(t, b, box{A: Some(0)})
	if err := json.Unmarshal([]byte(`{"c":"2026-02-30"}`), &b); err == nil {
		t.Errorf("a bad day inside an Opt should fail to decode")
	}
}
