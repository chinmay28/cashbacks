#!/usr/bin/env bash
# Says whether a release APK will install as an upgrade, before it is published.
#
#   scripts/check-apk.sh <new.apk> [<previous.apk>]
#
# Android installs an update only when it is the same package, signed with
# the same key, with a version code that is not lower. This checks the new
# APK for each of those:
#
#   - its signature verifies;
#   - it is not signed with a debug key, which differs on every machine;
#   - its signing certificate is the one pinned in android/release-cert.sha256,
#     when that file exists (commit it after the first release, and a changed
#     or lost key can never ship unnoticed);
#   - its version code is the commit count of the commit it was built from;
#   - given the previous release's APK: same package, same certificate, and a
#     higher version code.
#
# Needs the Android SDK's build-tools (ANDROID_HOME, or sdk.dir in
# android/local.properties). Prints what it found; exits non-zero on a problem.
set -euo pipefail

new="${1:?usage: check-apk.sh <new.apk> [<previous.apk>]}"
old="${2:-}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pin="$root/android/release-cert.sha256"
package="io.github.chinmay28.cashbacks"

sdk="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
[ -n "$sdk" ] || sdk="$(sed -n 's/^sdk\.dir=//p' "$root/android/local.properties" 2>/dev/null || true)"
tools="$(ls -d "$sdk"/build-tools/*/ 2>/dev/null | sort -V | tail -n 1)"
[ -x "${tools}apksigner" ] || { echo "check-apk: no Android build-tools found (set ANDROID_HOME)" >&2; exit 2; }

problems=0
bad() { echo "  PROBLEM: $*"; problems=$((problems + 1)); }

# Prints "package versionCode certSha256 certSubject" for an APK, or fails.
describe() {
  local apk="$1" certs badging
  [ -f "$apk" ] || { echo "check-apk: no such file: $apk" >&2; exit 2; }
  certs="$("${tools}apksigner" verify --print-certs "$apk" 2>&1)" || { echo "check-apk: $apk does not verify:" >&2; echo "$certs" >&2; exit 1; }
  badging="$("${tools}aapt2" dump badging "$apk")"
  printf '%s\t%s\t%s\t%s\n' \
    "$(sed -n "s/^package: name='\([^']*\)'.*/\1/p" <<<"$badging")" \
    "$(sed -n "s/^package: .*versionCode='\([0-9]*\)'.*/\1/p" <<<"$badging")" \
    "$(cert_field 'SHA-256 digest' <<<"$certs")" \
    "$(cert_field 'DN' <<<"$certs")"
}

# The first signer's value for a field of apksigner's --print-certs output.
# The text before "certificate" differs between build-tools versions
# ("Signer #1 certificate", "V2 Signer: certificate"), so only the part from
# "certificate" on is matched.
cert_field() {
  sed -n "s/^.*Signer.* certificate $1: //p" | head -n 1
}

IFS=$'\t' read -r n_pkg n_code n_cert n_dn < <(describe "$new")
# An unread certificate is this script's failure, not a verdict on the APK.
if ! [[ "$n_cert" =~ ^[0-9a-f]{64}$ ]]; then
  echo "check-apk: could not read the signing certificate of $new from apksigner:" >&2
  "${tools}apksigner" verify --print-certs "$new" >&2 || true
  exit 2
fi
echo "$new"
echo "  package       $n_pkg"
echo "  version code  $n_code"
echo "  signed by     $n_dn"
echo "  certificate   $n_cert"

[ "$n_pkg" = "$package" ] || bad "the package is $n_pkg, not $package"
case "$n_dn" in
  *"Android Debug"*) bad "signed with a debug key. Every machine has its own, so no later build will install over this one. Set CASHBACKS_KEYSTORE (see android/README.md)." ;;
esac
if [ -f "$pin" ]; then
  want="$(grep -v '^#' "$pin" | tr -d '[:space:]' || true)"
  if [ -z "$want" ]; then
    bad "android/release-cert.sha256 is empty; it should hold the release certificate's SHA-256"
  fi
  [ -z "$want" ] || [ "$n_cert" = "$want" ] || bad "the certificate is not the one pinned in android/release-cert.sha256 ($want). An APK signed with another key will not install over earlier releases."
else
  echo "  note: no android/release-cert.sha256 yet. To pin this key: echo $n_cert > android/release-cert.sha256"
fi
count="$("$root/scripts/version.sh" --patch 2>/dev/null || echo 0)"
if [ "$count" = 0 ]; then
  bad "the commit count is unknown here (a shallow clone?), so the version code cannot be checked"
elif [ "$n_code" != "$count" ]; then
  bad "the version code is $n_code but this commit is number $count. Build with scripts/build-android.sh from this commit."
fi

if [ -n "$old" ]; then
  IFS=$'\t' read -r o_pkg o_code o_cert o_dn < <(describe "$old")
  echo "over $old (version code $o_code)"
  [ "$n_pkg" = "$o_pkg" ] || bad "a different package ($o_pkg): it would install beside the old app, not over it"
  [ "$n_cert" = "$o_cert" ] || bad "a different signing key from the previous release ($o_dn): Android will refuse the update"
  if [ "$n_code" -lt "$o_code" ]; then
    bad "the version code goes down ($o_code → $n_code): Android will refuse the update as a downgrade"
  elif [ "$n_code" -eq "$o_code" ]; then
    bad "the version code is the previous release's ($o_code): a new release must be built from a later commit"
  fi
fi

if [ "$problems" -gt 0 ]; then
  echo "NOT upgradable: $problems problem(s)."
  exit 1
fi
echo "OK: installs as an upgrade${old:+ over the previous release}, keeping the app's data."
