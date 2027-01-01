package version

import (
	"regexp"
	"runtime/debug"
	"testing"
)

// The rendered form is a release tag, so its shape is a contract: v, a
// four-digit year, the month with no leading zero, then the commit count.
var calendar = regexp.MustCompile(`^v\d{4}\.([1-9]|1[0-2])\.\d+$`)

func TestStringIsCalendarVersionedOrUnstamped(t *testing.T) {
	// A test binary may carry no commit time, so v0.0.0 is legitimate here.
	if got := String(); got != "v0.0.0" && !calendar.MatchString(got) {
		t.Errorf("String() = %q, want vYEAR.MONTH.PATCH or v0.0.0", got)
	}
}

func TestStampedValuesWin(t *testing.T) {
	defer func(y, m, p string) { Year, Month, Patch = y, m, p }(Year, Month, Patch)
	Year, Month, Patch = "2027", "1", "42"
	if got := String(); got != "v2027.1.42" {
		t.Errorf("String() = %q", got)
	}
}

func TestYearMonthComesFromTheCommitTimeInUTC(t *testing.T) {
	cases := []struct {
		name        string
		settings    []debug.BuildSetting
		year, month string
	}{
		{"utc", []debug.BuildSetting{{Key: "vcs.time", Value: "2027-01-03T15:54:49Z"}}, "2027", "1"},
		{"offset crosses the month", []debug.BuildSetting{{Key: "vcs.time", Value: "2026-10-31T23:30:00-07:00"}}, "2026", "11"},
		{"no commit time", []debug.BuildSetting{{Key: "vcs", Value: "git"}}, "0", "0"},
		{"unreadable", []debug.BuildSetting{{Key: "vcs.time", Value: "yesterday"}}, "0", "0"},
		{"none", nil, "0", "0"},
	}
	for _, c := range cases {
		if y, m := yearMonthOf(c.settings); y != c.year || m != c.month {
			t.Errorf("%s: got %s.%s, want %s.%s", c.name, y, m, c.year, c.month)
		}
	}
}
