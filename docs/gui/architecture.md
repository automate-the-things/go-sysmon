# GUI architecture

> **Status: NORMATIVE** · Scope: the desktop window and the web frontend it shares with the server · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

A Wails v2 application wrapping the same web frontend the server ships. The CLI,
the dashboard and the desktop window show the same data from one codebase.

## Build tags

Code that touches Wails compiles only under the `desktop` tag, and the tray
needs `systray` as well. Stubs stand in otherwise, so the server build has no
reference to GTK or WebKit at all:

| File              | Tag                    | Purpose                            |
|-------------------|------------------------|------------------------------------|
| `gui_desktop.go`  | `desktop`              | Wails setup and lifecycle          |
| `gui_stub.go`     | `!desktop`             | Returns `GUIUnavailableError`      |
| `emit_desktop.go` | `desktop`              | Wails event emitter                |
| `emit_stub.go`    | `!desktop`             | No-op emitter                      |
| `tray_desktop.go` | `desktop && systray`   | The tray icon and its menu         |
| `tray_stub.go`    | `!desktop \|\| !systray` | No-op tray                       |

`bindings.go`, which holds `MonitorBinding`, has no tag and compiles in every
build.

This split is why there are two binaries. The dynamic linker resolves GTK and
WebKit before `main()` runs, so a desktop binary on a headless host dies with a
loader error that no Go code can catch and explain. The server build links
neither and runs on a headless host.

## Lifecycle

1. `launchGUI()` builds a `SystemCollector` and a `Monitor`.
2. A `MonitorBinding` is bound into Wails. [api.md](api.md) lists its methods
   and events.
3. Wails calls `OnStartup`, which stores the Wails context, starts the monitor,
   launches `streamToFrontend` in a goroutine, and starts the tray unless
   `--no-tray` was passed.
4. `streamToFrontend` runs the delta stream and emits each frame as a
   `sysmon:full` or `sysmon:delta` event.
5. `OnBeforeClose` hides the window rather than quitting, when the tray is up
   and the user has not chosen the tray's **Quit**.
6. `OnShutdown` stops the tray, then the frame stream, then the monitor.

`SetInterval` adjusts the cadence in place, as the server does, and keeps every
reading the monitor has accumulated. A control named "polling interval" that
also restarted collection would be a second, unnamed action. The binding's
`RWMutex` guards `ctx`, the stream's cancel function and the channel that closes
when the stream has exited; the monitor pointer does not change.

## Assets

Built from `cmd/sysmon/frontend/` and embedded at compile time via
`//go:embed all:frontend/dist`. The window is 1400x900 and titled
"System Monitor".

The embed directive needs `dist/` to exist in a fresh clone, so the build output
is committed rather than ignored. Three rules follow:

- **`dist/` is excluded from Tailwind's scan.** Tailwind's automatic source
  detection skips gitignored paths, so a tracked `dist/` would be scanned as
  source and turn class-like strings in the last minified bundle into real
  utilities in the next one. The CSS would grow on every rebuild, and a clean
  build and an incremental build would disagree. `src/app.css` excludes it with
  `@source not "../dist"`.
- **A frontend change is complete only when `dist/` is rebuilt and committed
  with it.** `make check-bundle-current` builds the frontend to a scratch
  directory and compares it against the committed copy. CI runs it as its own
  **Bundle Currency** job, which `CI Passed` gates on.
  - It builds to a scratch directory because a check that rebuilt the committed
    copy would destroy the evidence it reports and leave a dirty tree.
  - It compares output, not timestamps. A whitespace-only change to a Svelte
    template compiles to the identical bundle and is not flagged.
  - It is not part of `make lint`, because it is a build rather than a check of
    source. `make lint` does need node, for `make check-ts`, which type-checks
    and builds nothing.
- **The application chunk and its stylesheet have fixed names**,
  `assets/index.js` and `assets/index.css`. A content hash would rename a
  committed file on every build, so any two branches touching the frontend would
  collide on add, delete and `index.html`, with nothing to merge. With fixed
  names the conflict is in one bundle and the resolution is always "rebuild".
  Cache correctness is the server's job: see `assetHeaders` in
  `pkg/server/assets.go` and
  [Static assets](../server/architecture.md#static-assets).

Two builds of an unchanged tree are byte-identical, so an unneeded rebuild
produces no diff.

## Wire types and frame validation

The interfaces the page reads a snapshot with, and the schema each arriving
frame is checked against, are **generated** from `pkg/types/types.go`:

| File | Contents |
|---|---|
| `src/lib/types.generated.ts` | The interfaces. Do not edit. |
| `src/lib/schema.generated.ts` | The runtime schema. Do not edit. |
| `src/lib/types.ts` | A barrel over both, imported as `$lib/types` |
| `src/lib/schema.ts` | The walk over the schema, and how strict it is |

`make generate` rewrites the generated pair. `make lint` generates into a
temporary directory and diffs, so the committed copies cannot drift. The
generator is Go only, with no npm and no node, so it runs in the same builds the
embedded bundle exists to serve. Hand-written mirrors were rejected: they drift
silently, and neither the page nor `svelte-check` notices a field it never
declared.

**How strict the validation is.** Presence is required only for the snapshot's
timestamp and for the sections and lists the store walks with no guard. Two
kinds of section may be missing, because an older server does not send them:
`sensors.psi`, and the runtime and hypervisor detection under `virtualization`.
Everywhere below that, a value is checked only if it is present, including inside
array elements. There, a null list reads as an empty one. A null `cpus`, `disks`
or `networks` is refused.

That asymmetry is the design. A field added on the Go side is an unknown key and
is ignored. A renamed field is absent, and one cell renders `undefined`. Neither
refuses the frame, because a validator that refuses every frame blanks the whole
dashboard and looks like a connection that will not stay up. What is refused is
a value of the wrong kind: `flags: "x"` where a list belongs, or
`bytes_sent_rate: "x"`, which would otherwise coerce through arithmetic and
render as a plausible number.

Every refusal names its path (`networks[3].flags: expected array, got string`).
The desktop window logs every refusal to its console as a warning. A page fed by
the event stream reopens the stream without logging for the first three refusals
in a row, then logs each further one until a delta applies: a refused shape as
an error that names a mismatch between the page and its server, anything else as
a warning.

## Charts

`src/lib/echarts.ts` is the only module that imports ECharts. It pulls from
`echarts/core` and registers exactly what the dashboard draws: gauge and line
series, the grid and tooltip components, and the canvas renderer. The package's
default entry point registers everything it ships, which costs roughly twice the
bundle.

Anything added to a chart option later (another series type, a legend, a data
zoom) has to be registered there first, or ECharts silently renders nothing for
it. Vendor code is emitted as its own content-hashed chunk, so redeploying the
application does not invalidate the charting library in returning browsers, and
it is served `immutable`.

The stock ECharts `dark` theme is not used: it ships as a UMD bundle that
re-imports the full build, which would undo the tree shaking. Instead
`chartPalette()` (`src/lib/palette.ts`) returns the chart colours for the
current theme: the surface colours (axes, gridlines, tooltip chrome, the gauge
track), the usage colours and the default series colours. On a live chart, a
panel can override a line's colour with `SeriesConfig.color`. The chart components
take the palette as an input and rebuild their option when it changes. The
contrast each colour must meet is in
[engineering.md](engineering.md#chart-colours).

A tooltip formatter returns `tooltipContent(rows, title)`
(`src/lib/tooltip.ts`), an element, never an HTML string. ECharts assigns a
string to `innerHTML`, so a `style="…"` swatch in it is refused by the server's
Content-Security-Policy and a series name in it is parsed as markup. The element
sets its swatch colour through `element.style` and every name as text.
`tests/csp.spec.ts` guards this.

A chart with more than one series lists their names in a visually hidden list,
which a screen reader reads and the specs assert against: the canvas has no text
of its own. The list is labelled "Chart lines", or "Chart areas, stacked" on a
stacked history chart.

### Naming CPU cores

Every package numbers its cores from 0, so a two-socket host has two "Core 0".
`src/lib/cores.ts` names a core in the CPU panel's temperature chart, its
history lines and the history search. On a host with more than one package the
label carries the package, numbered from 0 as the kernel does and as the CPU
panel's Package column shows it ("P1 · Core 0"). A single-package host keeps
the driver's label ("Core 0", or k10temp's "Tccd1"). The per-core usage bars
and the per-core history chart label each logical CPU by its index instead
(`Core 3`).

A core's history series is named `package:core` ("1:0") by the server (see
`GET /api/history` in the [HTTP API](../server/api.md)). A chart matches each
historical line to its live series through `SeriesConfig.historyName`, so a line
keeps its live label when a range is picked. The search offers cores by the same
key and titles them by name, so typing "P1" finds the second socket's cores.

## Theming

`src/lib/theme.svelte.ts` owns the choice between light and dark; the control is
one icon button in the navbar. Two things about it are easy to break:

- **It is applied before first paint**, by `public/theme-init.js`, which
  duplicates the storage key and the resolution rule. The two change together.
- **Canvases inherit nothing from the stylesheet**, so the charts take their
  palette as an input.

`tests/theme.spec.ts` covers both, including the timing of the first
`data-theme` write. The rules, and why there is no "follow the operating system"
state, are in [engineering.md](engineering.md#theme-state).

## The date range

`src/stores/history.svelte.ts` holds the selected range for the whole dashboard,
and `MetricChart` chooses between live and history for every panel. A panel
declares which catalogued metrics its series correspond to and which device or
interface it draws, and never which mode it is in. Panels that each held their
own range would not be comparable with each other, and would put state into the
real-time path that it does not need. With no range selected, `MetricChart`
renders the live `TimeSeriesChart`.

**Whenever a range is applied, the picker's inputs describe that range.** Three
behaviours follow:

- Choosing `Custom…` carries the applied window into the inputs and leaves it
  applied. The control, the banner and the charts all say the same thing.
- Choosing it with nothing applied opens the inputs on the last hour and stays
  live. `Custom…` is the state of specifying a window, not a request for one
  nobody has typed.
- Editing the pair into something that is not a window (an emptied field, an end
  before its start) un-applies whatever was applied. The charts go back to live
  and the picker says why.

Every panel's chart heading carries the window it draws, such as `CPU Usage
(60s)`. The wording comes from `history.windowLabel`, so the headings cannot
drift from each other or from what is applied. An explicit window reads `custom
range`; the dates are in the picker and the banner. A chart pinned from the
history search is headed by its metric, and its resource when it has one.

### Is it live?

The history banner says that the charts are not live, and what the rest of the
page is showing instead. A gauge has no historical value, so it keeps rendering
whatever the dashboard last received. That second sentence follows the actual
freshness: a dropped stream freezes every panel on its last frame, and an
unreachable peer keeps its last snapshot under a `stale` badge.

`monitor.showingLiveData` answers "is what is on screen current?" for the whole
dashboard. The Overview's Live/Disconnected badge and the banner both consult it,
so those two cannot disagree. The navbar's Connected/Disconnected indicator
reports only this host's event stream. Which fact settles `showingLiveData`
depends on `selectedNode`:

- **This host's** panels are fed by the event stream, so `connected` is the
  question.
- **A selected peer's** panels are refreshed by an independent HTTP poll, so the
  stream being down says nothing about them. A peer with nothing back yet is not
  live. Neither is one whose poll fails outright (a non-2xx from the aggregator,
  a refused connection, a body that is not JSON), which marks the peer
  unreachable.

The check reads `selectedNode` rather than whether `peerFreshness` is null,
because selecting a peer clears the freshness until the first poll returns.

### Fetching

Charts ask for what they need through `history.need()` rather than fetching, so
a metric wanted by nine disk cards is fetched once. `history.get()` returns what
arrived. The store discards everything it holds whenever the window or the node
changes, and **replaces the range object when it does**. That replacement is what
makes every chart's effect run again and ask. Without it the data would be
cleared and never fetched again, and every chart would sit on "Loading…".

A range or node change **aborts** the requests it makes stale, rather than only
discarding what they return. A request left running keeps the server on a
Prometheus range query nobody is looking at and occupies the browser's per-origin
connections, so the charts on screen would queue behind abandoned ones.

**Every line or none.** A chart built from more than one metric (disk read and
write, network in and out) waits for all of them to settle, then requires each to
have contributed a line. A partial chart says so instead of drawing one line
under a heading that names two. A window with nothing in it has its own message,
because "no history here" and "half a chart" are different facts.

### Units

The server answers in the unit it records, so network traffic arrives in
`bytes_per_second`, as disk and swap rates do. The dashboard draws `net_rx` and
`net_tx` in bits per second, to agree with the live rates. `chartUnit` in
`src/lib/history.ts` decides that by the metric's key, and `chartPoints` converts
the points before the chart gets them, so the axis ticks fall on round numbers of
bits. Every other metric is drawn in the unit it arrives in.

### Gaps

**A gap in the data is a break in the line.** A range query answers on a grid:
Prometheus evaluates it at `start`, `start + step`, `start + 2*step` and so on,
and leaves out an evaluation with no sample within the database's lookback before
it. ECharts joins whatever points it is given, so a gap would be drawn as a
straight line across the time the node was gone. `lineWithBreaks` in
`src/lib/history.ts` puts a null at the first missing evaluation wherever two
consecutive points are more than `1.5 * step_ms` apart.

Adjacent points on the grid are one step apart and the nearest gap is two, so the
threshold sits midway, and a decoded timestamp that is off by a millisecond tips
neither way. The collection cadence does not enter into it: a node is refused any
cadence slower than the lookback, so every evaluation finds a sample and a
missing one is always an absence. The step comes from each response's `step_ms`
and travels with every line (`HistoryLine`), because one chart can combine
metrics. A response without a usable step is a failed read (`HistoryStepError`),
not a line with guessed breaks.

A reading with a break on both sides, or the only one in the range, is drawn as a
dot: a line needs two points and the chart draws no markers. The axis tooltip
leaves a line out at a break rather than formatting a null as a value.

In a live 60-sample chart (`TimeSeriesChart`) a null is a break too, and the
same `isLone` decides the dots. A CPU reading that was not measured (before the
monitor's second collection, or for a core whose `/proc/stat` line could not be
read, `usage_available` false) goes into the store's history as null, never 0.
The CPU usage and memory composition histories start as null. The others,
including CPU temperature, start at 0, so their charts show zeros until 60
readings have arrived.

## Tabs

The tab list is derived, not fixed. Fleet appears only when the node has peers,
GPU only when the viewed snapshot has a non-empty `gpus`, and NPU only when it
has a non-empty `npus`. Most hosts have neither accelerator, so they get no tab
that would open onto "none detected". The check follows the node being viewed, so
drilling into a peer shows that peer's hardware.

Containers and Virtualization follow the same rule for software, with a stricter
test. They hide only when `virtualization.container_runtime.state` or
`virtualization.hypervisor.state` is `absent`: the node checked everywhere a
runtime or VM stack could be and found none. `unknown`, and a peer on a build too
old to send the field, keep the tab. Each panel lists the runtimes or stacks it
found, with the binaries, sockets and modules that proved them, or the reason the
node could not tell. The detection is described in
[collector/architecture.md](../collector/architecture.md#virtualization).

When the active tab disappears, the dashboard shows the Overview. That happens
when fleet mode is switched off or a peer lacks the previous node's GPU, NPU,
container runtime or hypervisor.

The Overview draws one gauge per GPU and per NPU. The NPU gauge is
`util_percent`, fdinfo compute time. Residency is time the device was awake, not
work it did, so it stays on the NPU tab under its own label.

## Fleet view

The Fleet tab opens on the **roll-up**, and the node cards follow it. The server
computes every roll-up figure. `FleetRollup.svelte` renders them and
`src/lib/rollup.ts` holds the wording, so the rule is in one place: *show the
worst and name the node, or show a sum with its denominator, never a mean.*

- **Headline**: a count by state, every term always present, unreachable among
  them, and how long the longest absence has lasted: `11 nodes: 7 healthy,
  2 warning, 1 critical, 1 unreachable (no reading for 2h 14m)`. A node that
  never answered reads `never answered`, not a zero-second gap.
- **Needs attention**: the worst five non-healthy nodes, critical first, with
  their alert messages, then `and N more`. The server sends only those five; the
  count comes from the state totals. Choosing a node opens it. If it is
  unreachable, the search narrows to its card, which says why.
- **Figures**: the highest CPU, memory, filesystem, load per core and swap-out
  rate, each with its node (a highest swap-out of zero reads `no paging`), and
  the hottest component with its node and kind (`83.0°C node-a (GPU)`). Every
  component that reports a temperature counts: CPU cores, drives, GPUs and NPUs.
  Power is shown with its node count (`579.0 W across 3 of 10 nodes`), network
  (measured at each node's physical devices) with how many nodes measure it, and
  SMART and RAID in devices with the nodes they were found on. Once any node is
  unreachable, a denominator says `reachable nodes`. CPU and swap-out say on how
  many nodes they are unknown. A figure no reachable node could report is left
  out, never shown as 0.
- **Builds**: which commit each node runs, the largest group first and the others
  named (every group, when the largest is tied). A group larger than the five
  names the server sends says `and N more`, and groups beyond the five sent read
  `and N other builds`. It is never coloured, because a rollout is not a fault.

### Paging

**The node list is paged by the server.** The view asks
`GET /api/fleet?q=&offset=&limit=` for the page it shows and draws the answer:
the cards in the order sent, `Showing 26–50 of 180 (filtered from 10000)` and the
page controls from the response's `page` counts. It never sorts or filters a list
itself, because a page re-sorted in the browser could only disagree with the
order the pages were cut from. `src/lib/fleetpage.ts` holds the request and the
page arithmetic. The store (`fleetRequest`, `setFleetRequest`) owns the request,
so the poll that keeps the tab alive and the view's controls ask for the same
page.

- A new search or page size goes back to page one and is fetched at once, not on
  the next tick. Search and page size are kept in `localStorage`; the page index
  is not.
- A request superseded while in flight is aborted, and a response is applied only
  if no request has been issued since. A slow answer to an old search cannot
  replace the page for the new one.
- If the list shrinks under the page on screen, the view moves to the new last
  page rather than showing an empty one.
- Against a server that does not page (a tab left open across a rollback), which
  sends every node and no `page`, the view shows what it was sent and says search
  is unavailable. A roll-up without `count` or `build_groups` takes its sizes
  from the names, which that server sends in full.
- Choosing an unreachable node from the attention list searches for its name and
  sends it as the `anchor`, so the view opens the page that holds its card: many
  nodes whose names or hostnames contain it can sort first.

### Trees of aggregators

A card for a node of a child's subtree shows `via <child>`, and opening it asks
this node, which routes the request. An aggregator's card shows `aggregates N`. A
child whose subtree is not current, or is refused, says why on its card. A node
whose name another node in the tree also carries says so and cannot be opened.
Below the headline, the roll-up states how many subtrees are missing and how many
nodes share a name. An unreachable child's attention entry says how many nodes
below it are unknown. A node whose summary was not fetched for the view
(`source: "index"`) says its figures are not loaded, with the error when there
is one, rather than showing zeros.

### Cards and drill-in

The cards keep the per-node figures an operator checks before deciding to drill
in. Max temp names the component kind it came from. A node with no physical
network device has no Network cell rather than a zero. The swap cell shows
occupancy and, under it, the paging rate: `no paging`, `out 4.0 MB/s, in
1.0 MB/s`, or `paging unknown` when the node could not measure it. The cell
appears for an unknown rate even on a node with no swap in use, because an
unknown is worth stating. Occupancy is not coloured as usage, because full swap
that nothing touches is not pressure. A peer that does not serve `/api/summary`
gets a neutral *polled by full snapshot* badge.

A selected peer whose drill-in answers `404` has left the fleet, and the
dashboard returns to this node.

A drilled-into peer's reading is added to the charts once. The aggregator answers
a drill-in from its last fetch for the whole fleet interval, so a page refreshing
faster receives each reading several times. `liveReading` (`src/lib/peer.ts`)
keeps only current envelopes, and `isNewReading` (`src/lib/reading.ts`) keeps one
point per reading timestamp.

## Tables

Processes, containers, container images and SMART attributes use the shared
`DataTable` component, so search, sorting and pagination behave the same in
each. The NPU panel's client list is a plain table.

A caller supplies columns (each with an optional `sortValue`) and a snippet that
renders one row's cells. The component owns filtering, ordering and paging.
Controls are a search box, a 10/25/50/100 page-size selector, and a `«  n / m  »`
pager with a "Showing 1–25 of 84" range.

- Numeric columns sort largest-first on the first click. For CPU, memory and
  size, that is the end you are looking for.
- Searching or changing the page size resets to page one, and a page that would
  land past the end of a filtered list is clamped.
- Sortable headers are buttons inside the header cell, and the active sort column
  carries `aria-sort`, so ordering is reachable from the keyboard and reaches
  assistive technology.
- A paged table sets `aria-rowcount` to the filtered count plus the header
  row, and `aria-rowindex` on each row counting the header as row 1, so a
  row on page two carries its position in the whole list.
- Rows the collector dropped upstream are disclosed in the footer, so a truncated
  list is never mistaken for the whole set.

Tables bounded by physical hardware (DIMMs, GPUs, disks, CPU cores, network
interfaces) deliberately do not use it. A search box over four rows costs more
than it returns, and the per-core CPU bars are meant to be read together as a
shape rather than paged through.

### Selectable rows and the keyboard

A caller that passes `onRowClick` (and `isSelected`) makes the table an ARIA
grid; the container listing is the only one. A grid needs a name, so pass `label`
when the table has no `title`. The grid is one tab stop, using a roving tabindex:
Tab enters on the last focused row, or the first, and the next Tab leaves for the
pager.

| key | effect |
|---|---|
| Up / Down | previous / next row on the page |
| Home / End | first / last row on the page |
| PageUp / PageDown | previous / next page, same position; on the first or last page, the first or last row |
| Enter / Space | the same as a click, so selects or deselects the row |

The selected row carries `aria-selected`. Tables without `onRowClick`, such as
processes, stay plain tables whose rows take no tab stop.

Focus survives a live refresh. Rows are keyed by `rowKey`, but a refresh that
reorders them moves the elements, and moving a focused element blurs it. The
table notes the focused row before each update and, if focus was lost, puts it
back by these rules, in order:

1. The row is still on the page: focus returns to that row, wherever it moved.
   This holds for a user's sort too. Focus stays with the item, not the position,
   so Enter never lands on a different container.
2. The row is off the page because a refresh moved it (sorted onto another page,
   or past a page the table clamped away after rows disappeared): the pager
   follows the row.
3. The row has gone, or the user changed the view (page, sort, search or page
   size) and it is now on another page: focus goes to the row now in its
   position, and the user's page stands.

A user change is read from that state, not from which control has focus, so it
holds in Safari, where clicking a sort header leaves focus on the row. The table
never takes focus the user moved elsewhere.
