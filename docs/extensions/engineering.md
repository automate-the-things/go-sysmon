# Desktop extensions — implementation contract

> **Status: NORMATIVE** · Scope: `extensions/`, `cmd/sysmon/tray_*.go` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

What the applet and the tray do for a user, and their settings, are in
[user.md](user.md).

## Cinnamon applet

### Layout

```text
extensions/cinnamon/sysmon-go@sysmon/
    applet.js              Platform glue: libsoup, St, PopupMenu
    metadata.json          UUID, version, Cinnamon compatibility
    settings-schema.json   The settings

extensions/shared/         installed alongside applet.js
    format.js              Byte, rate, temperature and duration formatting
    snapshot.js            Snapshot parsing and aggregation
    sse.js                 Server-sent events parser
    sections.js            The popup's section model

extensions/tests/          Node unit tests over the above
    harness/cinnamon.js    Stand-in Cinnamon platform for loading applet.js
```

Everything that can be tested without a desktop lives in `extensions/shared/`.
`applet.js` holds only the platform glue.

### How it works

1. On init it opens `GET http://<server-address>/api/events`, a server-sent
   events stream. GJS has no `EventSource`, so the applet reads the response body
   through libsoup and feeds each line to the parser in `sse.js`.
2. It `POST`s the configured rate to `/api/interval`.
3. Each `snapshot` event repaints the Cairo drawing area, updates the tooltip and,
   while the popup is open, refreshes its sections.
4. The drawing area sizes itself to whichever gauges are enabled. A gauge toggle
   resizes and repaints it, and sends nothing to the server.
5. Left-clicking opens the popup; the last item launches the `sysmon` GUI.

### Invariants

- **The stream callback only parses.** A snapshot is applied from an idle source
  at `G_PRIORITY_DEFAULT_IDLE`, below Clutter's redraw priority, and a snapshot
  that arrives before the last one was applied replaces it. A slow host therefore
  cannot starve Cinnamon's frame clock. A stream that ends shows its last
  snapshot before reporting the disconnect.
- **The popup is brought up to date only while it is open.** A snapshot that
  arrives while it is closed marks it stale. It catches up in `open()`, before
  Cinnamon sizes and positions it, which covers a click, the keyboard and the
  menu manager alike.
- **Popup rows are updated in place.** An unchanged row is not touched, and items
  are created or destroyed only when a section grows or shrinks.
- **The interval choices are the ones the server accepts**
  (`config.AllowedIntervalMs`); a test in `pkg/config` fails if the two drift
  apart. The setting is a dropdown rather than a number box because of how
  Cinnamon upgrades settings when an applet's schema changes: it keeps a dropdown
  value that is still one of the options, but drops a number-box value that sits
  exactly on the minimum or maximum.
- **One instance** (`"max-instances": 1`), so Cinnamon names the settings file
  after the UUID rather than a numeric instance id.
- **Removing the applet** cancels any pending timer and closes the stream, so the
  server is not left holding a subscriber slot.

### Reconnecting

When a stream ends, the first reconnect waits for the delay the server
advertised in its `retry` field, or three seconds if it sent none. Attempts that
fail after that wait for the applet's own delay, which doubles each time up to 30
seconds. A `snapshot` event resets that delay to three seconds; an accepted
connection alone does not.

Only one reconnect timer runs at a time. An `event: bye` means the monitor
stopped deliberately. The applet shows "Server stopped" and schedules a reconnect
like any other.

### Working on it

The platform APIs that matter:

- `Soup` (libsoup 3) for HTTP, and `Gio.DataInputStream` to read the stream
- `St.DrawingArea` for Cairo
- `imports.ui.popupMenu` for the section menus
- `imports.ui.settings.AppletSettings` for settings binding

Cinnamon's `require()` resolves against the applet directory and **rejects a path
containing a subdirectory**: `require("./lib/format.js")` fails with "Path does
not exist" pointing at the applet root. That is why the shared modules are
installed flat next to `applet.js`. They use CommonJS exports, the form Node
needs to test them. The tier 2 harness enforces the same restriction, so a
subdirectory import fails in CI rather than on a panel.

Edit in place, run `make test-extensions`, reinstall with
`make install-extension-cinnamon`, then restart Cinnamon: Alt+F2, type `r`,
Enter. There is no hot reload, and a syntax error shows up only in
`~/.xsession-errors`.

## System tray

### Build constraints

| File              | Constraint             | Purpose                 |
|-------------------|------------------------|-------------------------|
| `tray_desktop.go` | `desktop && systray`   | The real implementation |
| `tray_stub.go`    | `!desktop \|\| !systray` | No-ops                  |

`make build` includes the `systray` tag by default; `WITH_SYSTRAY=0` leaves it
out.

### How it works

1. `startSystray` runs the tray in a goroutine via `fyne.io/systray`.
2. It subscribes to the monitor.
3. Each snapshot triggers `trayMenu.update`, which rewrites the title of every
   reading and adds an item for each GPU the first time it is reported.
4. "Open Monitor" calls the Wails `WindowShow`. "Quit" records that the user
   asked to quit, then calls the Wails `Quit`, so the close hook ends the
   application instead of hiding the window.
5. On shutdown, `stopSystray` calls `systray.Quit()`.

The menu text uses the CLI's own formatters (`cli.FormatBytes`,
`cli.FormatPercent`, `cli.FormatMeanCPUUsage`), so the tray and `sysmon memory`
print the same value the same way.

### The icon

Drawn at runtime in Go: a 22x22 PNG, green monitor, grey stand. There
are no icon files to install, so nothing goes missing when the binary is copied
to another machine.

If the PNG encoder rejects the drawn image, the failure is logged as a warning
carrying a `types.TrayIconEncodeError`, and the tray shows
`cmd/sysmon/trayicon.png` instead, which is compiled into the binary. That file
is the same icon, pixel for pixel, and a test fails if the drawing and the file
ever differ.

## Test strategy

```bash
make test-extensions          # tiers 1 and 2: fast, hermetic, part of make ci
make test-extensions-desktop  # tier 3: real Cinnamon in a container
```

The applet has three tiers, described in
[testing/engineering.md](../testing/engineering.md#desktop-tests). The tray's Go
tests are `tray_stub_test.go` and `tray_desktop_test.go`, run in every build
shape by `make test-cmd-sysmon`.
