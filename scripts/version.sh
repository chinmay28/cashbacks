#!/usr/bin/env bash
# The one place the app's version number is assembled.
#
# Scheme: vYEAR.MONTH.PATCH, taken entirely from the commit being built and
# never from the build clock:
#
#   - YEAR.MONTH is the month of HEAD's committer date, in UTC (the same
#     reading Go makes of the vcs.time it embeds). The version moves to a new
#     month by itself, with the first commit made in it. The month is not
#     zero-padded, which keeps the string valid semver.
#   - PATCH is `git rev-list --count HEAD`, the commit count, so every commit
#     is a patch release and the number only grows (the Android versionCode
#     relies on that).
#
# A shallow clone answers the count with a small wrong number, so it is
# refused: patch 0 is the mark of an unstamped build, as in the Go package.
# Anything building a release needs the full commit graph (fetch-depth: 0 in
# GitHub Actions; --filter=blob:none rather than --depth 1 for a cheap clone).
#
#   scripts/version.sh            print e.g. v2027.1.42
#   scripts/version.sh --patch    print just the commit count
#   scripts/version.sh --ldflags  the -X flags that stamp the Go binaries
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pkg="github.com/chinmay28/cashbacks/internal/version"

year=0 month=0 patch=0
if seconds="$(git -C "$root" log -1 --format=%ct HEAD 2>/dev/null)" && [ -n "$seconds" ]; then
  year="$(date -u -d "@$seconds" +%Y 2>/dev/null || date -u -r "$seconds" +%Y)"
  month="$(date -u -d "@$seconds" +%-m 2>/dev/null || date -u -r "$seconds" +%-m)"
  if [ "$(git -C "$root" rev-parse --is-shallow-repository 2>/dev/null)" = true ]; then
    echo "version.sh: shallow git clone, so the commit count is not the real one; reporting patch 0." >&2
  else
    patch="$(git -C "$root" rev-list --count HEAD 2>/dev/null || echo 0)"
  fi
fi

case "${1:-}" in
  "")        echo "v$year.$month.$patch" ;;
  --patch)   echo "$patch" ;;
  --ldflags) echo "-X $pkg.Year=$year -X $pkg.Month=$month -X $pkg.Patch=$patch" ;;
  *)         echo "usage: version.sh [--patch|--ldflags]" >&2; exit 2 ;;
esac
