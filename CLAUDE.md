# Notes for Claude

## Android: leave room for the system bars exactly once

The owner has had this bug fixed several times, in several apps: an empty
band above the header and below the bottom bar. Do not ship it again, here
or in any new app.

The cause is always the same. An app that targets Android 15 or later is
drawn edge to edge, and two layers each leave room for the status bar and
the navigation bar:

- the native side pads its root view by the window insets, and
- the content leaves the same room again: a page in a WebView through
  `env(safe-area-inset-*)`, a Compose screen through `Scaffold` or
  `safeDrawingPadding` inside an already padded parent, a layout through
  `fitsSystemWindows` on a child of a padded parent.

Rules:

1. Pick one owner of the insets per screen and write down which it is.
2. If a native view pads for them, it returns `WindowInsets.CONSUMED` from
   its listener, so no child sees them again.
3. A page shown in a WebView that the app has already padded must not read
   `env(safe-area-inset-*)`. Here the page gets the class `native` and
   `app.css` zeroes `--safe-top` and `--safe-bottom`; `web_test.go` checks
   it.
4. Before calling an Android screen done, look at it on a phone or an
   emulator with gesture navigation and with three-button navigation, and
   check that the header touches the status bar and the bottom bar touches
   the navigation bar. If it cannot be run, say so plainly.
