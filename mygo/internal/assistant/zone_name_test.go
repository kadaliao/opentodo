package assistant

import (
	"strings"
	"testing"
	"time"
)

func TestZoneName(t *testing.T) {
	now := time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC)
	if got := ZoneName(shanghai, now); got != "Asia/Shanghai" {
		t.Errorf("named zone: %q", got)
	}
	if got := ZoneName(time.FixedZone("", 8*3600), now); got != "GMT+0800" {
		t.Errorf("unnamed +8: %q", got)
	}
	if got := ZoneName(time.FixedZone("", -(3*3600+30*60)), now); got != "GMT-0330" {
		t.Errorf("unnamed -3:30: %q", got)
	}
	if got := ZoneName(time.FixedZone("", 0), now); got != "GMT" {
		t.Errorf("unnamed 0: %q", got)
	}
	// time.Local is never written as "Local".
	t.Setenv("TZ", "Asia/Tokyo")
	if got := ZoneName(time.Local, now); got == "Local" || got == "" {
		t.Errorf("time.Local: %q", got)
	}
	if got := systemZoneName(); got != "Asia/Tokyo" {
		t.Errorf("TZ: %q", got)
	}
	t.Setenv("TZ", "")
	if got := systemZoneName(); got != "" && !strings.Contains(got, "/") {
		t.Errorf("system zone %q", got)
	}
}
