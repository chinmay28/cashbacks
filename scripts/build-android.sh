#!/usr/bin/env bash
# Build the Cashbacks Android app.
#
#   scripts/build-android.sh [gradle tasks…]      (default: assembleDebug)
#
# Two stages, the first feeding the second:
#
#   1. the Go engine, cross-compiled into the app's jniLibs/ as
#      libcashbacks_engine.so. It is the server itself (dashboard embedded),
#      as a static linux/arm64 binary: Android's kernel runs it directly from
#      the app's native library directory, the one place Android lets an app
#      run a binary it ships. A second copy is built for this machine, so
#      that the JVM tests drive the real engine through the real launcher.
#   2. Gradle, with the calendar version passed in (scripts/version.sh).
#
# Needs Go, a JDK 17+ and the Android SDK (ANDROID_HOME, or sdk.dir in
# android/local.properties). No NDK and no Node: the engine is pure Go
# (CGO_ENABLED=0) and the dashboard has no build step.
#
# arm64 only. x86_64 (emulators, ChromeOS) is not built: there Android's
# seccomp filter kills the legacy system calls that the pure-Go SQLite's C
# runtime makes, and the patch that avoids them is not carried here. arm64
# has no legacy system calls, so phones are unaffected.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

tasks=("$@")
[ ${#tasks[@]} -gt 0 ] || tasks=(assembleDebug)

version="$(scripts/version.sh)"
patch="$(scripts/version.sh --patch)"
ldflags="-s -w $(scripts/version.sh --ldflags)"
echo "==> Cashbacks $version for Android"

jni="android/app/src/main/jniLibs"
rm -rf "$jni"
mkdir -p "$jni/arm64-v8a"
echo "==> engine for arm64-v8a (static linux/arm64)"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$ldflags" \
  -o "$jni/arm64-v8a/libcashbacks_engine.so" ./cmd/cashbacks-engine

echo "==> engine for this machine (JVM tests)"
CGO_ENABLED=0 go build -trimpath -o android/app/build/host-engine/cashbacks-engine ./cmd/cashbacks-engine

echo "==> gradle ${tasks[*]}"
cd android
./gradlew --no-daemon \
  -Pcashbacks.versionName="${version#v}" \
  -Pcashbacks.versionCode="$patch" \
  -Pcashbacks.requireEngine=true \
  "${tasks[@]}"

find app/build/outputs -name '*.apk' -newer "$root/scripts/build-android.sh" -print 2>/dev/null | sed 's/^/==> built android\//' || true
