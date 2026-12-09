// The time zone's name in the context text ("时区 Asia/Shanghai"). Swift
// writes `TimeZone.current.identifier`, an IANA name; Go's time.Local is
// always called "Local", which tells the model nothing. ZoneName finds the
// IANA name where the system says it (TZ, /etc/localtime, /etc/timezone)
// and otherwise writes the offset the way Foundation names a fixed zone
// (GMT+0800). Not in the Swift sources: Foundation does this itself.

package assistant

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// ZoneName is loc's name for the context: its own name when it has one
// (loaded by name), otherwise (time.Local, an unnamed fixed zone) the
// system's IANA name for time.Local when it can be found, otherwise the
// offset at now (GMT+0800, GMT-0330, GMT for zero).
func ZoneName(loc *time.Location, now time.Time) string {
	if loc == nil {
		loc = time.Local
	}
	if name := loc.String(); name != "Local" && name != "" {
		return name
	}
	if loc == time.Local {
		if name := systemZoneName(); name != "" {
			return name
		}
	}
	_, offset := now.In(loc).Zone()
	if offset == 0 {
		return "GMT"
	}
	sign := "+"
	if offset < 0 {
		sign, offset = "-", -offset
	}
	return fmt.Sprintf("GMT%s%02d%02d", sign, offset/3600, offset%3600/60)
}

// systemZoneName is the IANA name of the system's zone, "" when it can't
// be told (Windows, an Android without TZ).
func systemZoneName() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" && strings.Contains(tz, "/") && !strings.HasPrefix(tz, "/") {
		if _, err := time.LoadLocation(tz); err == nil {
			return tz
		}
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if i := strings.Index(target, "zoneinfo/"); i >= 0 {
			if name := target[i+len("zoneinfo/"):]; strings.Contains(name, "/") {
				return name
			}
		}
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		if name := strings.TrimSpace(string(b)); strings.Contains(name, "/") {
			return name
		}
	}
	return ""
}
