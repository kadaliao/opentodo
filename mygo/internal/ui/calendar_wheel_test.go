package ui

import (
	"testing"
	"time"
)

// The wheel's notches and a touchpad's swipes as pages of the month
// (issue #24).
func TestPageWheel(t *testing.T) {
	const (
		notch = false
		pad   = true
	)
	type scroll struct {
		after   int // ms since the scroll before
		dy      float32
		precise bool
		times   int
	}
	for _, c := range []struct {
		name    string
		scrolls []scroll
		want    []int // the pages turned, in order
	}{
		{"a notch down", []scroll{{0, 99, notch, 1}}, []int{1}},
		{"a notch up", []scroll{{0, -99, notch, 1}}, []int{-1}},
		{"a notch of one line", []scroll{{0, 33, notch, 1}}, []int{1}},
		{"notches in a row", []scroll{{20, 99, notch, 3}}, []int{1, 1, 1}},
		{"down and back up", []scroll{{20, 50, notch, 2}, {20, -50, notch, 1}}, []int{1, 1, -1}},
		{"nothing", []scroll{{0, 0, notch, 1}, {10, 0, pad, 1}}, nil},

		{"fingers resting", []scroll{{10, 2, pad, 10}}, nil},
		{"small moves with pauses", []scroll{{300, 30, pad, 5}}, nil},
		{"a swipe", []scroll{{10, 8, pad, 12}}, []int{1}},
		{"a swipe up", []scroll{{10, -8, pad, 12}}, []int{-1}},
		{"a swipe that goes on after the fingers", []scroll{{10, 40, pad, 10}, {16, 20, pad, 40}, {60, 1, pad, 30}}, []int{1}},
		{"two swipes", []scroll{{10, 20, pad, 20}, {250, 20, pad, 1}, {10, 20, pad, 19}}, []int{1, 1}},
		{"a swipe and back without a pause", []scroll{{10, 20, pad, 10}, {10, -20, pad, 10}}, []int{1, -1}},
		{"fingers slipping back as they lift", []scroll{{10, 20, pad, 10}, {10, -3, pad, 2}, {10, 20, pad, 20}}, []int{1}},
		{"a notch in eighths, on Linux", []scroll{{8, 50.0 / 8, pad, 8}}, []int{1}},
		{"notches in eighths, on Windows", []scroll{{8, 99.0 / 8, pad, 8}, {300, 99.0 / 8, pad, 1}, {8, 99.0 / 8, pad, 7}}, []int{1, 1}},
		{"a wheel after a touchpad", []scroll{{10, 20, pad, 10}, {10, 99, notch, 1}}, []int{1, 1}},
	} {
		var w pageWheel
		var got []int
		now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
		for _, s := range c.scrolls {
			for range s.times {
				now = now.Add(time.Duration(s.after) * time.Millisecond)
				if n := w.pages(s.dy, s.precise, now); n != 0 {
					got = append(got, n)
				}
			}
		}
		if len(got) != len(c.want) {
			t.Errorf("%s turned %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s turned %v, want %v", c.name, got, c.want)
				break
			}
		}
	}
}
