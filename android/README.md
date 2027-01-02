# Cashbacks for Android

The cashbacks dashboard as a phone app, with a home-screen widget and
arrival alerts. It runs one of two ways, chosen on its first screen and
changed later under **More → Settings → App settings**:

- **Run on this phone.** The server itself runs on the phone, as a child
  process of the app, with its database in the app's private storage. No
  server and no network are needed. You enter offers and credits yourself:
  the browser extension needs a server to send captures to, and so do ntfy
  pushes and the SimpleFIN feed.
- **Connect to a server.** The app shows the dashboard of a cashbacks server
  on your private network, given its address and token.

Each mode keeps its own data, and switching touches neither: the server's
address and token stay saved while the phone is in use, and the phone's
database stays on disk while a server is.

```
MainActivity (WebView) ── the dashboard, same page either way
      │                         ▲
      │ asks                    │ http://127.0.0.1:<port>   or   http://your-server:8484
      ▼                         │
Connection ── this phone ──> EngineHost ── starts ──> libcashbacks_engine.so (the Go server)
      │   └── a server ────> the saved address and token
      │
      ├── RefreshWorker ── GET /api/v1/summary ──> SummaryWidgetProvider (home screen)
      └── PlacesWorker ─── GET /api/v1/places ───> Android geofencing
                                                        │ on entering a saved place
          ArrivalWorker ── GET /api/v1/places/{id}/advice ──> a notification: which card to use
```

Nothing here decides anything about offers. The server (on the phone or
elsewhere) ranks the queue and picks the card; the app shows its answers.

## The engine on the phone

`cmd/cashbacks-engine` is the server with a launcher contract: flags for the
data directory and time zone, the launch's secret in the environment, one
`CASHBACKS_ENGINE_READY {"port":…}` line on stdout once it listens on
loopback, and exit when its stdin closes. `scripts/build-android.sh` builds
it as a static `linux/arm64` binary into `app/src/main/jniLibs/arm64-v8a/`
under the name `libcashbacks_engine.so`: Android lets an app run a binary
from its native library directory and nowhere else.

- **The secret is the API token.** The app makes a new 64-character secret
  for each launch and hands it to the engine; the page, the widget and the
  arrival alerts use it as the bearer token. Nothing is typed.
- **The engine cannot outlive the app.** It exits when its stdin closes,
  which happens however the app process ends.
- **It runs while the app process does**: while the app is open, and for
  the moments a widget refresh or an arrival needs it. The server's
  once-a-minute jobs (marking offers expired, and so on) therefore run when
  the app does; dates are reckoned on every request, so nothing shown is
  stale.
- **The time zone is passed in**, since Go cannot read Android's. A zone
  change restarts the engine.
- **arm64 only.** On x86_64 (emulators, ChromeOS) Android's seccomp filter
  kills the legacy system calls that the pure-Go SQLite's C runtime makes,
  and the patch that avoids them is not carried here. An APK with the
  engine inside installs only on arm64; one built without it
  (`./gradlew assembleDebug` alone) installs anywhere and can only connect
  to a server.
- **Its data is not in Android's cloud backup** (`allowBackup="false"`): a
  live SQLite file copied mid-write is not a backup. Uninstalling the app
  deletes it. Export the catalog from the dashboard if you want a copy of
  the rules you entered; a fuller export is not built.

## The page and the token

The web view loads one origin, the engine's or the server's, and opens any
other link in the browser. That is what makes it safe to hand the page its
token: the dashboard asks `window.CashbacksNative.token()` instead of
showing its sign-in form, and the bridge answers only while the page on
screen is on that origin. The bridge has three more calls: `openSetup()`
for the settings screen, `saveFile(name, text)`, which lets you pick where
an export is saved, since a web view cannot download a blob, and
`serverBack()`, below.

When the server does not answer, the app loads the page from the web
view's cache, once, in place of the "cannot be reached" screen. The page
then shows the data it saved at its last read, says so, and looks for the
server itself: after five minutes, then after twice as long each time, up
to an hour. When it finds it, it calls `serverBack()` and the web view
loads from the network again. A phone that never opened the page has
nothing cached and gets the "cannot be reached" screen as before. This
matters only for a server elsewhere; the engine on the phone is always
there.

An intent may name a page to open (`#/advise`, from an arrival
notification). Only a plain fragment is accepted, so nothing from outside
can send the web view to another address.

## Arrival alerts

Off until switched on in the app's settings. Then:

1. The app fetches the places you saved in the dashboard (**More →
   Places**: a store, a latitude, a longitude and a radius) and hands them
   to Android's geofencing (Google Play services).
2. Android watches for them on the phone. On entering one it wakes the app
   with that place's id.
3. The app asks `GET /api/v1/places/{id}/advice` and shows a notification:
   the card to use, the layers that stack, and roughly what comes back on
   $100. Once a day per place; a store where no card earns stays quiet.

**The app never reads the phone's position and never sends it anywhere.**
The only thing that leaves the phone is the id of the saved place reached,
to your own server, and on the phone not even that.

It needs "Allow all the time" location access (so that a place is noticed
with the app closed), notification permission, and Google Play services.
Android forgets the watched places on a restart and on an app update; the
app hands them over again. Places are fetched again twice a day.

## What the widget shows

| Line | Example | Notes |
| --- | --- | --- |
| Figure | `$123` at risk this week | Whole dollars from $100 up, dollars and cents below. Red when money is at risk and the next deadline is two days away or less. `3 items due this week` when the week's items have no known value; `Nothing at risk this week` when there are none. |
| Next deadline | `Next: Example Store: $15 back on $75` · `2 days (Jan 12)` | The head of the server's queue. Hidden when the queue is empty. |
| Stale cards | `1 card needs a fresh capture` | Hidden when every card is fresh. |
| Status | `Updated 14:05` | Or `Server unreachable · last updated Jan 10, 14:05`, `Token rejected · …`, `Unexpected server reply · …`. |

- **Tap the widget** to open the app.
- **Tap the refresh arrow** to fetch now.
- It refreshes **hourly** while it is on the home screen (WorkManager;
  Android may delay a run to save battery). Connected to a server, a refresh
  waits for a network; on the phone it needs none.
- **When the server can't be reached** the widget keeps the last good
  summary and says when it is from. The days-left count on a kept summary
  moves with the phone's date, so `2 days` becomes `tomorrow` overnight.
- It starts three cells wide and two tall. Resized to one row it shows the
  figure, what it counts and the next deadline.
- Light or dark follows the system.

## Build

```bash
scripts/build-android.sh                      # the engine, then assembleDebug
# → android/app/build/outputs/apk/debug/app-debug.apk

scripts/build-android.sh :core:test :app:testDebugUnitTest :app:lintDebug :app:assembleDebug

cd android && ./gradlew --no-daemon -PcoreOnly :core:test   # the rules and the words; no Android SDK
```

The script builds the engine for the phone and a copy for this machine (so
that the JVM tests drive the real engine through the real launcher), then
runs Gradle with the version from `scripts/version.sh`: `versionName` is
the calendar version and `versionCode` the commit count, which only grows.

Needs Go, and no NDK and no Node: the engine is pure Go and the dashboard
has no build step. Needs JDK 17 or newer and the Android SDK: platform `android-36` and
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

## Releases that upgrade

Android installs an update only when it is the same package, signed with
the same key, with a version code that is not lower. Then the app's data
(the on-phone database, the saved server, the widget, the arrival alerts
switch) carries over untouched. The release is built so that this always
holds:

- **The version code is the commit count**, which only grows.
  `scripts/build-android.sh` refuses a release build from a shallow clone,
  where the count would be wrong.
- **A release is never signed with a debug key.** Every machine has its own,
  so nothing would install over such an APK. The build script refuses a
  release build without `CASHBACKS_KEYSTORE`
  (`CASHBACKS_ALLOW_DEBUG_KEY=1` builds a throwaway one), and the release
  workflow publishes no APK without the signing secrets.
- **Every release is checked against the one before it.** The workflow
  downloads the last published APK and runs `scripts/check-apk.sh new.apk
  previous.apk`: same package, same certificate, higher version code, or
  nothing is published. Run the same script by hand before sideloading.
- **The key can be pinned.** After the first release, commit the
  certificate's SHA-256 (the script prints it) as
  `android/release-cert.sha256`. From then on an APK signed with any other
  key fails the check, on a laptop as well as in the workflow.
- **The data upgrades itself.** The engine applies the numbered database
  migrations when it starts, and an install from before the two modes
  existed keeps the server it had.

One-time setup: make a key, and add it as repository secrets.

```bash
keytool -genkeypair -keystore cashbacks-release.keystore -storetype PKCS12 \
  -alias cashbacks -keyalg RSA -keysize 4096 -validity 36500
base64 -w0 cashbacks-release.keystore   # → CASHBACKS_ANDROID_KEYSTORE_BASE64
```

| Secret | Value |
| --- | --- |
| `CASHBACKS_ANDROID_KEYSTORE_BASE64` | the base64 line above |
| `CASHBACKS_ANDROID_KEYSTORE_PASSWORD` | the keystore password |
| `CASHBACKS_ANDROID_KEY_ALIAS` | `cashbacks` |
| `CASHBACKS_ANDROID_KEY_PASSWORD` | the key password (with PKCS12, the same) |

Instead of these four, the release also accepts the shared pair
`ANDROID_KEYSTORE_BASE64` and `ANDROID_KEYSTORE_PASSWORD` (a PKCS12
keystore, alias `harbor`, whose key password is the store password).

To build a release by hand, point the same four settings at the keystore
file: `CASHBACKS_KEYSTORE`, `CASHBACKS_KEYSTORE_PASSWORD`,
`CASHBACKS_KEY_ALIAS` and `CASHBACKS_KEY_PASSWORD`, then
`scripts/build-android.sh assembleRelease`.

**Keep the keystore safe, and keep it forever.** A lost key means
uninstalling to move to the next release, and for someone running on the
phone that deletes their data. The keystore never goes in the repository
(`*.keystore` and `*.jks` are ignored).

A debug build (`assembleDebug`) is signed with the machine's debug key and
is for trying things: it will not install over a release, nor a release
over it.

## Install and set up

1. Install the APK: `adb install -r android/app/build/outputs/apk/debug/app-debug.apk`,
   or open the file on the phone (allow "install unknown apps" for your
   browser or file manager).
2. Open **Cashbacks** and choose **Use this phone**, or enter a server's
   address (the one you open the dashboard at, for example
   `http://192.168.1.20:8484`; a bare `pi.local:8484` means http) and its
   token, and **Save & test**. Either answers with what went wrong if it
   did not work.
3. **Open Cashbacks** for the dashboard. **Add the widget to the home
   screen** and **Turn on arrival alerts** are on the same screen.

For a server, the phone must be able to reach it: on the same network, or
on the same tailnet.

## Permissions and privacy

| Permission | Why |
| --- | --- |
| `INTERNET` | The page, the summary, the places and the advice: from the engine on loopback, or from the server at the address you gave. Redirects are not followed, so the token goes nowhere else. |
| `ACCESS_FINE_LOCATION`, `ACCESS_COARSE_LOCATION`, `ACCESS_BACKGROUND_LOCATION` | Arrival alerts, asked for only when you switch them on. Android's geofencing does the watching; the app receives a place's id, not a position. |
| `POST_NOTIFICATIONS` | The arrival notification. Asked for with the above. |
| `RECEIVE_BOOT_COMPLETED` | To hand the places to Android again after a restart, and to keep the hourly widget refresh. |
| `WAKE_LOCK`, `ACCESS_NETWORK_STATE` | Added by WorkManager: to finish a background job, and to wait for a network. |

- **Cleartext http is allowed** (`res/xml/network_security_config.xml`):
  the engine is on loopback, and a server on a private network is usually
  plain http. https works too, including a certificate from a private CA
  installed on the phone.
- **A server's token is kept in the app's private preferences**
  (`MODE_PRIVATE`). Other apps cannot read it; backups and device transfers
  do not carry it. Someone with root on the phone can read it.
- No token appears in a log line or an error message.
- The app follows the project's safety rules: it stores no bank
  credentials, and it buys nothing and adds no offers.

## How the pieces fit

| Piece | Role |
| --- | --- |
| `:core` `AppMode`, `ModeSwitch`, `Origins` | Which mode a launch lands in; same-origin and page-address rules. |
| `:core` `EngineCommand`, `ReadyLine` | The Kotlin half of the engine's launcher contract. |
| `:core` `Summary`, `WidgetState`, `WidgetText`, `Money` | The summary's wire contract, the widget's state and every word it shows. |
| `:core` `Place`, `ArrivalAdvice`, `ArrivalText`, `ArrivalLog` | Saved places, the advice on reaching one, its words, and the once-a-day rule. |
| `:core` `ServerConfig`, `Json` | Address and token rules; a small JSON reader. |
| `engine/EngineProcess`, `EngineHost` | One engine child process; its lifetime for the app. |
| `Connection` | The one place that knows the mode. Everything else asks it where to send requests. |
| `MainActivity` | The dashboard in a web view, the bridge, and the screen shown when it cannot load. |
| `SetupActivity` | The first screen and settings: mode, widget, arrival alerts. |
| `WidgetRepository`, `RefreshWorker`, `SummaryWidgetProvider` | The widget: fetch, keep the last good summary, draw. |
| `Arrivals`, `Geofences`, `PlacesWorker`, `ArrivalReceiver`, `ArrivalWorker` | Arrival alerts. |

## Tests

- `core/src/test`: table tests for the mode and origin rules, the launcher
  contract, the JSON reader, the parsers, money, the address rules, and the
  widget's and the arrival notification's words. Plain JVM.
- `app/src/test`: JVM unit tests. `EngineProcessTest` runs the launcher
  against stand-in engines that keep or break the contract, and against the
  real engine built for this machine. `SummaryClientTest` runs the client
  against a loopback HTTP server. `WidgetRepositoryTest` and `ArrivalsTest`
  run fetch, store and words end to end, including the server going away.
- `cmd/cashbacks-engine` has Go tests for its half of the contract.
- **Nothing here has been run on a phone or an emulator.** There are no
  instrumented tests. The web view, the engine starting under Android, the
  widget's layout, geofencing and the permission prompts are unchecked
  until someone installs the APK.
