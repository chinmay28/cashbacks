# Cashbacks for Android

A home-screen widget for a cashbacks server (requirement S3): the dollars at
risk this week and the next deadline, read from `GET /api/v1/summary`.

The app is the widget and one setup screen. It holds no offers and makes no
decisions; the server ranks the queue and the widget shows its summary.

```
SetupActivity ── server address + token ──> private preferences
                                                  │
RefreshWorker (hourly, and on a tap) ── GET /api/v1/summary ──> last good summary
                                                  │
SummaryWidgetProvider ── draws what is stored ──> home screen
```

**Push alerts are not this app's job.** The server pushes the weekly digest
and the lead-time alerts through ntfy, and the ntfy Android app shows them.
This app asks for no notification permission.

## What the widget shows

| Line | Example | Notes |
| --- | --- | --- |
| Figure | `$123` at risk this week | Whole dollars from $100 up, dollars and cents below. Red when money is at risk and the next deadline is two days away or less. `3 items due this week` when the week's items have no known value; `Nothing at risk this week` when there are none. |
| Next deadline | `Next: Example Store: $15 back on $75` · `2 days (Jan 12)` | The head of the server's queue. Hidden when the queue is empty. |
| Stale cards | `1 card needs a fresh capture` | Hidden when every card is fresh. |
| Status | `Updated 14:05` | Or `Server unreachable · last updated Jan 10, 14:05`, `Token rejected · …`, `Unexpected server reply · …`. |

- **Tap the widget** to open the dashboard (the server's root page) in the
  browser. Before a server is set, the tap opens the setup screen.
- **Tap the refresh arrow** to fetch now.
- It refreshes **hourly** while it is on the home screen, and only when the
  phone has a network (WorkManager; Android may delay a run to save battery).
- **When the server can't be reached** the widget keeps the last good
  summary and says when it is from. The days-left count on a kept summary
  moves with the phone's date, so `2 days` becomes `tomorrow` overnight.
- It starts three cells wide and two tall. Resized to one row it shows the
  figure, what it counts and the next deadline.
- Light or dark follows the system.

## Build

```bash
cd android
./gradlew --no-daemon :core:test :app:testDebugUnitTest :app:lintDebug :app:assembleDebug
# → app/build/outputs/apk/debug/app-debug.apk

./gradlew --no-daemon -PcoreOnly :core:test   # the rules and the words; no Android SDK
```

Needs JDK 17 or newer and the Android SDK: platform `android-36` and
build-tools `35.0.0`. Point Gradle at the SDK with `ANDROID_HOME`, or with
`sdk.dir=…` in `local.properties` (not committed). From nothing:

```bash
mkdir -p /opt/android-sdk/cmdline-tools && cd /opt/android-sdk
curl -fsSLO https://dl.google.com/android/repository/commandlinetools-linux-11076708_latest.zip
unzip -q commandlinetools-linux-11076708_latest.zip -d cmdline-tools
mv cmdline-tools/cmdline-tools cmdline-tools/latest
yes | cmdline-tools/latest/bin/sdkmanager --sdk_root=/opt/android-sdk --licenses
cmdline-tools/latest/bin/sdkmanager --sdk_root=/opt/android-sdk \
  "platform-tools" "platforms;android-36" "build-tools;35.0.0"
export ANDROID_HOME=/opt/android-sdk
```

A release build (`:app:assembleRelease`) is signed with the key named by
`CASHBACKS_KEYSTORE`, `CASHBACKS_KEYSTORE_PASSWORD`, `CASHBACKS_KEY_ALIAS`
and `CASHBACKS_KEY_PASSWORD`; without them it is signed with the debug key.
`-Pcashbacks.versionName=…` and `-Pcashbacks.versionCode=…` set the version.

## Install and set up

1. Install the APK: `adb install -r app/build/outputs/apk/debug/app-debug.apk`,
   or open the file on the phone (allow "install unknown apps" for your
   browser or file manager).
2. Open **Cashbacks**. Enter the server address (the one you open the
   dashboard at, for example `http://192.168.1.20:8080`; a bare
   `pi.local:8080` means http) and the server's bearer token.
3. **Save & test** stores both and asks the server for a summary. It
   answers with the headline the widget will show, or with what went wrong.
4. **Add the widget to the home screen**, or long-press the home screen,
   choose Widgets and pick Cashbacks.

The phone must be able to reach the server: on the same network, or on the
same tailnet.

## Permissions and privacy

- **`INTERNET` is the only permission the app declares**, and the only one
  its own code uses. It makes one kind of request:
  `GET {server}/api/v1/summary` with `Authorization: Bearer <token>`, to the
  address on the setup screen. Ten-second timeouts; redirects are not
  followed, so the token goes nowhere else.
- **WorkManager adds three more to the built APK** through its library
  manifest: `WAKE_LOCK` (to finish a refresh), `ACCESS_NETWORK_STATE` (to
  wait for a network) and `RECEIVE_BOOT_COMPLETED` (to keep the hourly
  refresh after a restart). All are install-time permissions with no
  prompt. Its `FOREGROUND_SERVICE` is removed in the manifest, since the app
  starts no foreground work. `aapt2 dump badging app-debug.apk` lists them.
- **Cleartext http is allowed** (`res/xml/network_security_config.xml`)
  because the server listens only on its private network address, where it
  is usually plain http. https works too, including a certificate from a
  private CA installed on the phone.
- **The token is kept in the app's private preferences** (`MODE_PRIVATE`),
  not in `EncryptedSharedPreferences`: `androidx.security:security-crypto`
  is deprecated, and the token is a bearer token for a server on your own
  network. Other apps cannot read it; `allowBackup="false"` and
  the backup rule files keep it out of cloud backups and device transfers. Someone with root on the phone can.
- The token never appears in a log line or an error message.
- The app follows the project's safety rules by doing very little: it reads
  one summary, writes nothing to the server, stores no bank credentials and
  buys nothing.

## How the pieces fit

| Piece | Role |
| --- | --- |
| `:core` `Summary`, `SummaryParser`, `Json` | The wire contract and a small JSON reader. Unknown fields are ignored. |
| `:core` `WidgetState`, `WidgetText` | Which state the widget is in, and every word it shows. |
| `:core` `Money`, `ServerConfig` | Dollars from cents; the server address and token rules. |
| `SummaryClient` | The one HTTP request (`HttpURLConnection`). |
| `WidgetRepository`, `KeyValueStore` | Settings, the last good summary and its time, the latest problem. |
| `RefreshWorker` | The hourly refresh and the one-off refresh (WorkManager, network-constrained). |
| `SummaryWidgetProvider` | Draws the widget (RemoteViews) from what is stored; taps. |
| `SetupActivity` | The address and token, Save & test. |

## Tests

- `core/src/test`: table tests for the JSON reader, the summary parser, money,
  the address rules and the widget's words in every state. Plain JVM.
- `app/src/test`: JVM unit tests. `SummaryClientTest` runs the client against
  a loopback HTTP server (the header, error bodies, timeouts, redirects);
  `WidgetRepositoryTest` runs fetch, store and words end to end, including
  the server going away.
- There are no instrumented tests: the widget's layout and WorkManager
  scheduling are checked on a phone by hand.
