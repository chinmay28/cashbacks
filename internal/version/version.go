// Package version carries the application version.
//
// The scheme is calendar-based: vYEAR.MONTH.PATCH. YEAR.MONTH is the month of
// the commit being built (its committer date, in UTC), and PATCH is the
// repository's commit count, so every commit is a patch release and the
// version moves to a new month by itself with the first commit made in it.
// The month is not zero-padded, which keeps the string valid semver.
//
// Both halves come from the commit, never from the build clock: building the
// same commit twice yields the same version, which is what lets the release
// workflow refuse a tag that is not the version its commit builds. A compiled
// binary cannot ask git, so the values are stamped at link time;
// scripts/version.sh assembles them:
//
//	go build -ldflags "$(scripts/version.sh --ldflags)" ./cmd/cashbacksd
//
// A plain `go build` inside a git checkout still gets YEAR.MONTH right, from
// the commit time Go records in the binary (vcs.time). Only the commit count
// is missing then, and patch 0 marks the build as unstamped.
package version

import (
	"runtime/debug"
	"strconv"
	"time"
)

// Year, Month and Patch are stamped at link time (see the package comment).
// Unstamped, Year and Month fall back to the commit time Go embedded, then to
// "0"; Patch stays "0", the mark of a development build.
var (
	Year  = ""
	Month = ""
	Patch = "0"
)

// String renders the full version, v-prefixed as releases are tagged
// (v2027.1.42). It is the one rendering: what the command prints, what
// /health reports and what the dashboard shows.
func String() string {
	year, month := Year, Month
	if year == "" || month == "" {
		year, month = yearMonthOf(buildSettings())
	}
	return "v" + year + "." + month + "." + Patch
}

func buildSettings() []debug.BuildSetting {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return nil
	}
	return info.Settings
}

// yearMonthOf reads YEAR and MONTH, in UTC, from the commit time among a
// binary's build settings; "0", "0" when there is none (go run, go test, a
// build outside a checkout).
func yearMonthOf(settings []debug.BuildSetting) (year, month string) {
	for _, s := range settings {
		if s.Key != "vcs.time" {
			continue
		}
		t, err := time.Parse(time.RFC3339, s.Value)
		if err != nil {
			break
		}
		t = t.UTC()
		return strconv.Itoa(t.Year()), strconv.Itoa(int(t.Month()))
	}
	return "0", "0"
}
