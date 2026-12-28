# GUI — implementation contract

> **Status: NORMATIVE** · Scope: `cmd/sysmon/gui_*.go`, `bindings.go`, `emit_*.go`, `tray_*.go`, `window_*.go`, `cmd/sysmon/frontend/` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Design, lifecycle, asset embedding and frame validation are in
[architecture.md](architecture.md); visual rules are under
[House style](#house-style).

## Exported surface

`package main` exports nothing to Go callers. The surface the frontend calls is
the Wails binding `MonitorBinding` (`NewMonitorBinding(mon *monitor.Monitor)`),
listed in [api.md](api.md). Other pieces:

| Piece | Contract |
|---|---|
| `launchGUI() error` | `desktop` build: builds a `SystemCollector` and a monitor at `defaultInterval`, binds `MonitorBinding`, runs Wails (title "System Monitor", 1400x900). Other builds: returns `types.GUIUnavailableError` |
| `startSystray` / `stopSystray` / `trayRunning` | Tray lifecycle; started in `OnStartup` unless `--no-tray`; stubs in builds without `systray` |
| Event emitter (`emit_desktop.go` / `emit_stub.go`) | Wails events in the desktop build; no-op otherwise |

## Invariants

- Code that touches Wails compiles only under the `desktop` tag, and the tray
  only with `systray` as well; the server build links no GTK or WebKit.
- `SetInterval` retunes the running monitor in place and never replaces it, so
  retuning does not discard accumulated readings.
- Closing the window hides it while the tray is running (`trayRunning()`), and
  quits otherwise. The tray's **Quit** always ends the application. Wails asks
  `OnBeforeClose` on `Quit` too, so `windowControl` (`window_desktop.go`)
  records the request before it calls `Quit`, and the hook then lets the close
  through.
- `OnShutdown` stops the tray before the binding stops the stream and the
  monitor.
- `Resync` cancels the current stream, waits for it to exit, then starts a new
  one; the call returns immediately.
- The frontend and the server share one bundle. `dist/` is committed;
  `make check-bundle-current` fails when it does not match the sources.
- `src/lib/types.generated.ts` and `schema.generated.ts` are generated from
  `pkg/types/types.go` (`make generate`); never edit them.
- CSP-safe: no inline script or style (see
  [server/architecture.md](../server/architecture.md#security-headers)).

## Error semantics

| Error | When |
|---|---|
| `types.GUIUnavailableError` | `launchGUI` in a non-desktop build; the root command falls back to `overview` |
| `types.InvalidIntervalError` | `MonitorBinding.SetInterval` with `ms <= 0` |
| Frame refused by the schema | The stream is reopened. The desktop window logs each refusal as a console warning that names the path (`networks[3].flags: expected array, got string`). On the event stream the first three in a row are not logged; each further one is a console error that names the path and a mismatch between the page and the server |

## Configuration

No GUI configuration file. Flags: `--no-tray` ([cli.md](cli.md)). The window
polls at `defaultInterval` until the dropdown changes it.

## Test strategy

- Go: `bindings_test.go`, `gui_stub_test.go`, `tray_stub_test.go`,
  `tray_desktop_test.go`, `window_desktop_test.go` (`make test-cmd-sysmon`,
  which runs every build shape).
- Frontend: `svelte-check` (`npm run check` in `cmd/sysmon/frontend`) and
  Playwright specs (`npm run test:e2e`, `make test-e2e`) against a real browser,
  including `tests/csp.spec.ts`.
- Visual rules: `tests/contrast.spec.ts`, `tests/forced-colors.spec.ts` and
  `tests/theme.spec.ts`.
- Extensions and desktop tiers:
  [testing/engineering.md](../testing/engineering.md#desktop-tests).

## Observability

The GUI logs through the process `slog` default (see the `--log-*` flags).

## House style

The visual decisions the dashboard makes, with the measurements behind them.
The stack is Tailwind 4 plus daisyUI 5. The palette values, the ratios and the
measuring rules apply to any implementation.

### Colour rule

**Every colour that carries text meets WCAG AA: 4.5:1 against the surface it
sits on.** Graphical objects that are not text, such as a line stroke or a gauge
arc, meet 3:1. Measure; do not choose by eye.

`usageColor()` and `tempColor()` return `text-success` / `text-warning` /
`text-error`, so the number telling an operator a disk is at 94% is rendered in
a semantic colour. If that colour is unreadable, the most important figure on
the page is the least legible one.

### Light palette

daisyUI's stock light status colours are made to sit on a coloured chip, not to
be read as text. All four fail against `base-200` (`#f8f8f8`), the card
background most text sits on:

| token | stock | contrast |
|---|---|---|
| `success` | `#00d390` | 1.84:1 |
| `warning` | `#fcb700` | 1.66:1 |
| `error` | `#ff627d` | 2.71:1 |
| `info` | `#00bafe` | 2.09:1 |

`src/app.css` overrides them. Hue and chroma are preserved and lightness is
reduced until each passes, so a reading still reads as green, amber or red:

| token | value | hex | on `base-200` | on `base-100` |
|---|---|---|---|---|
| `success` | `oklch(52% 0.15 163.223)` | `#00824f` | 4.59:1 | 4.88:1 |
| `warning` | `oklch(55% 0.189 84.429)` | `#a36200` | 4.59:1 | 4.88:1 |
| `error` | `oklch(57% 0.194 13.428)` | `#d03155` | 4.65:1 | 4.94:1 |
| `info` | `oklch(53.5% 0.136 232.661)` | `#0078ae` | 4.60:1 | 4.89:1 |

The matching `-content` tokens are white. The stock ones are dark, for dark text
on a light chip; against these values they would be dark on dark.

### Dark palette

The stock dark status colours pass and are not overridden. Against dark
`base-200` (`#191e24`):

| token | hex | contrast |
|---|---|---|
| `success` | `#00d390` | 8.56:1 |
| `warning` | `#fcb700` | 9.51:1 |
| `error` | `#ff627d` | 5.82:1 |
| `info` | `#00bafe` | 7.55:1 |
| `base-content` | `#ecf9ff` | 15.62:1 |

The four status values are the ones that fail on white. A palette is only
readable relative to a surface, so each theme carries its own.

**`primary` is a text colour in both themes**: the active tab label is
`text-primary`. daisyUI's dark `primary`, `#605dff`, measures 3.40:1 on dark
`base-100` and 3.60:1 on `base-200`, so the dark theme lightens it (hue and
chroma kept) and darkens `primary-content` so a primary badge stays readable:

| token | value | hex | on `base-100` | on `base-200` |
|---|---|---|---|---|
| `primary` (dark) | `oklch(68% 0.233 277.117)` | `#7b7fff` | 4.77:1 | 5.05:1 |
| `primary-content` (dark) | `oklch(22% 0.07 277.117)` | `#14153a` | 5.28:1 on `primary` | |
| `primary` (light, stock) | `oklch(45% 0.24 277.023)` | `#422ad5` | 8.32:1 | 7.84:1 |

The charts draw nothing in `primary`.

### Surfaces

The light margins on a card are thin, 0.09 to 0.15 over AA, so a darker surface undoes
them. The contrast suite measures the tokens on every surface the rule covers:

| surface | where | light |
|---|---|---|
| `base-100` | navbar, tab strip, footer | 4.88:1 and up |
| `base-200` | cards | 4.59:1 and up |
| a clickable table row, hovered or selected | `DataTable` | same as its card |
| `base-300` | the page behind the cards, a table header | **4.20:1, fails**: carries no semantic text |

**`base-300` carries no semantic text.** The four status colours measure
4.20-4.26:1 on it in the light theme. A tile nested inside a card (the GPU, NPU
and SMART detail tiles, the Overview pressure tiles) sits on `base-100` with a
`base-300` border, not on a `base-300` fill. A SMART tile that reports a problem
has a `warning` or `error` border at `/50` instead. Text on `base-300`, such as a
`DataTable` header or text placed directly on the page, must be `base-content`
at `/70` or stronger: `/60` is 4.45:1 there. The contrast suite walks the
content of every tab except Fleet and fails on any semantic colour painted over
`base-300`, or any text there below AA.

Surfaces are three deep and no deeper: `base-300` page, `base-200` card,
`base-100` nested tile with a `base-300` border. A fourth level stops reading as
depth.

### Row states

**Mark row state with a rule, not a fill.** A `base-300` fill takes status cells
below AA, so a row stays on its card's surface.

| state | how it shows |
|---|---|
| hover | a 3px `base-content`/40 rule down the left edge, only on devices that can hover |
| selected | a 3px `primary` rule on the left, and a `primary` hairline along the top and bottom of every cell, so the row stays visibly selected when a wide table is scrolled sideways |
| keyboard focus | a 2px `base-content` outline around the whole row, only under `:focus-visible`, so a click does not add it on top of the selection |

The selection marker and the focus outline are held to the 3:1 non-text floor;
the outline measures 16.7:1 on a light card and 15.6:1 on a dark one. A focused,
selected row shows both the outline and the primary edges.

### Forced colours

In Windows High Contrast the browser drops box-shadows, fills and author
colours, so every state is restated in system colours under
`@media (forced-colors: active)`:

| state | how it shows |
|---|---|
| row hover | 1px dashed `CanvasText` outline |
| row selected | `Highlight` fill, `HighlightText` for every cell's text |
| row keyboard focus | 3px solid outline over either of the above: `CanvasText`, or `HighlightText` on a selected row |
| sort header focus | the browser's own focus ring; direction is the ▲/▼ glyph |
| active tab | `Highlight` fill, `HighlightText` label; focus is a `CanvasText` ring outside it |
| alert dot | `CanvasText` fill, `HighlightText` on the active tab |

`forced-color-adjust: none` is set only where a system pair is painted on
purpose (a selected row's cells, the active tab, the dot), so the browser does
not force it back to `Canvas`. `tests/forced-colors.spec.ts` emulates the mode
and asserts that each state renders differently from its neighbours.

### Text hierarchy by opacity

One text colour, several levels of emphasis:

| class | role | light | dark |
|---|---|---|---|
| `text-base-content` | primary values, table cells | 16.68:1 | 15.62:1 |
| `text-base-content/80` | the CPU, GPU and NPU detail lines, the interval and range selects | 9.02:1 | 10.37:1 |
| `text-base-content/70` | card and section titles, `DataTable` headers | 6.40:1 | 8.19:1 |
| `text-base-content/60` | labels, units, descriptions, empty states | **4.58:1** | 6.36:1 |
| `text-base-content/30` | decoration only: the `/` between two values | 1.95:1 | 2.62:1 |

**`/60` is the floor for anything a reader must read.** Below it is decoration:
the separator. There is no level in between. Composited over the
card, `/50` is 3.35:1 in the light theme, and no colour rescues it: pure black at
`/50` over `#f8f8f8` is about 3.96:1. For a fourth level of muting, use size,
weight or letterform. Labels differ from descriptions by being uppercase, not by
being darker.

### Chart colours

**A canvas inherits nothing from the stylesheet.** A theme switch repaints every
daisyUI surface and leaves an ECharts axis the colour it was built with. So the
axis, gridline, tooltip, gauge and default series colours live in a palette keyed
by theme (`src/lib/palette.ts`), and the components take it as an input. That
includes text: a gauge letters its own percentage through `usageEchartsColor()`,
which no CSS rule can reach. On a live chart, a panel can set a line's colour
itself (`SeriesConfig.color`). Some GPU and NPU lines pass a palette colour; the
others name a fixed colour, which is the same in both themes.

| kind | bar | why |
|---|---|---|
| usage colours (gauge value, its arc) | **4.5:1** | the gauge letters its number in them |
| series strokes (lines) | **3:1** | a stroke is a graphical object, not text |

Light values, measured on `#f8f8f8`:

```text
usage    ok #1d805b  warn #906b0f  crit #b65252     4.58:1 and up
series   #27a073 #2b97c7 #cf7830 #977de3
         #da65a2 #aa8a0a #e26767 #1f9f8e           3.09:1 and up
```

The dark theme has its own usage and series values. Axes, gridlines, tooltip
chrome and the gauge track are theme-keyed too, and are set explicitly rather
than taken from a stock ECharts theme so the chart bundle stays tree-shaken.

### Type

The failure to avoid is several kinds of information rendered at one weight and
one colour, so that a reader has to parse the layout to tell a label from a
measurement. `StatCard` is the unit of composition. It separates four kinds of
information by size, weight, opacity and letterform:

| role | classes | what sets it apart |
|---|---|---|
| label | `text-xs text-base-content/60 uppercase tracking-wider font-medium` | small, muted, uppercase |
| value | `text-2xl font-bold` + semantic colour | large, bold, coloured |
| unit | `text-sm text-base-content/60`, baseline-aligned with the value | smaller, muted, adjacent |
| description | `text-xs text-base-content/60` | small, muted, sentence case, on its own line |

The unit sits in `flex items-baseline gap-1` with the value, so "52.6" and "%"
read as one measurement.

These sizes carry the dashboard. The one exception is the uppercase sub-labels
in the Overview pressure tiles, at `text-[0.65rem]`. Needing another usually means a hierarchy
problem, not a size problem.

| size | role | frequency |
|---|---|---|
| `text-2xl` | the one headline number on a stat card | rare |
| `text-lg` | the host name, and the figures on the SMART detail tiles | rare |
| `text-base` | the application name, a GPU or NPU name, the configuration dialog's title | rare |
| `text-sm` | card titles, units, tab labels; also the size a card body sets for text without a class | common |
| `text-xs` | labels, captions, badges, the navbar controls; table cells are this size in a `table-sm` and one step smaller, 0.6875rem, in a `table-xs` | very common |

Card titles are `card-title text-sm text-base-content/70`.

### Spacing

| token | role |
|---|---|
| `p-4` | card body |
| `p-3` | nested card body |
| `p-2` | a card that holds a small gauge |
| `space-y-4` | between the sections of a page |
| `space-y-1` | between rows inside a group |
| `gap-4` / `gap-3` | grid and flex gutters |
| `gap-2` / `gap-1` | items that belong together (value + unit) |
| `mb-3` / `mb-2` | title to content |

### Theme state

There are two states, light and dark, behind one icon button. **There is no
"follow the operating system" state**: on a light-mode machine "system" and
"light" render identically, so a user cannot tell which one is active. With
nothing stored, the first load takes its theme from `prefers-color-scheme`. The
first explicit choice replaces that for good.

- `data-theme` on `<html>`; every surface derives from it.
- The choice is stored under the key `sysmon.theme`. Any value other than
  `light` or `dark`, including `system`, counts as no choice.
- Charts read the theme directly; they draw to a canvas and inherit nothing.

### Pre-paint bootstrap

Applying the theme from the application alone flashes the wrong one on every
load, because a module script runs after first paint. A small classic script in
`<head>`, `public/theme-init.js`, sets it before `<body>` is parsed. It is a
file, not inline, because the server's Content-Security-Policy allows no inline
script. It duplicates the storage key and the resolution rule in
`src/lib/theme.svelte.ts`; change the two together.

Its `try`/`catch` wraps **the storage read alone**. `localStorage` throws in a
sandboxed frame or with cookies blocked. The application treats that failure as
"nothing stored" and follows the operating system. A catch around the whole
block that defaulted to dark would disagree with it, and a light-preferring
machine would flash.

Test the timing, not just the outcome: applying the theme late is also
eventually correct. Hook `setAttribute` and assert that the first write happens
while `document.body` is still `null`.

### Overriding daisyUI tokens

Do not override theme tokens through `@plugin "daisyui/theme"`. The new values
appear in the built CSS, but daisyUI's own default-theme rule beats the plugin
block's selector, so the page keeps the stock colours. Use plain CSS with a
selector you control:

```css
:root[data-theme="light"] {
  --color-success: oklch(52% 0.15 163.223);
  /* ... */
}
```

**Verify a colour change by reading it back from a rendered page**, not by
reading the stylesheet.

### Measuring contrast

Do not parse the numbers out of `getComputedStyle(el).color`. The browser
resolves these colours as `oklch()`, so an RGB parser reads
`oklch(0.76 0.177 163.223)` as r=0.76, g=0.177, b=163.223 and returns a
plausible wrong ratio. Paint the colour onto a 1×1 canvas and read the pixel
back; the browser does the conversion:

```js
const ctx = document.createElement('canvas').getContext('2d');
ctx.fillStyle = getComputedStyle(el).color;
ctx.fillRect(0, 0, 1, 1);
const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
```

### Keeping tests out of the CSS

Tailwind scans files for class names, so a test that names a banned utility
would generate it. `src/app.css` excludes the tests:

```css
@source not "../tests";
```

### Where this lives

| what | file, under `cmd/sysmon/frontend/` |
|---|---|
| light palette and dark `primary` overrides | `src/app.css` |
| chart palette, both themes | `src/lib/palette.ts` |
| theme state | `src/lib/theme.svelte.ts` |
| pre-paint bootstrap | `public/theme-init.js` |
| the control | `src/components/ThemeToggle.svelte` |
| composition unit | `src/components/StatCard.svelte` |
| contrast tests | `tests/contrast.spec.ts` |
| theme and pre-paint tests | `tests/theme.spec.ts` |

`tests/contrast.spec.ts` measures both the palette data and what the browser
renders, so a daisyUI upgrade that moves these values fails the suite.
