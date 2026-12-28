# Server architecture

> **Status: NORMATIVE** · Scope: `pkg/server`, its routes, deadlines, TLS, assets and headers · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

`pkg/server` puts the metrics on HTTP. It collects nothing itself — every
response comes from the monitor.

## Endpoints

| Method | Path | What it does |
|---|---|---|
| GET | `/` | The dashboard, or a plain status line when no assets are embedded |
| GET | `/api/snapshot` | The latest snapshot as JSON |
| GET | `/api/snapshot/history` | The latest snapshot without process list or CPU flags, for fleet history |
| GET | `/api/summary` | This node's fleet summary, from its two latest snapshots |
| GET | `/api/events` | A server-sent events stream of snapshots |
| GET | `/api/interval` | The monitor's current polling interval |
| POST | `/api/interval` | Changes the polling interval |
| GET | `/api/fleet` | A page of the fleet's cached peer summaries |
| GET | `/api/fleet/rollup` | The whole-fleet roll-up |
| GET | `/api/fleet/subtree` | This aggregator's node index and composable roll-up, for its parent |
| GET | `/api/fleet/nodes` | Named nodes of this fleet, for a parent filling a page |
| GET | `/api/fleet/{name}/snapshot` | A peer's published snapshot, fetched from the peer |
| GET | `/api/fleet/{name}/config` | A peer's settings view, fetched from the peer |
| GET | `/api/config` | This node's settings view |
| GET | `/api/history` | A metric's history from the Prometheus backend |
| GET | `/api/history/metrics` | The metrics history can be queried for |
| GET | `/api/version` | Build version, commit and date |
| GET | `/metrics` | Prometheus exposition of the latest snapshot |
| GET | `/healthz` | Liveness |
| GET | `/readyz` | Readiness |

Request and response shapes are in the [API reference](api.md).

## Every response is the poll the monitor last published

The poller updates a state, and every API request and stream serves from that
state until the next poll. No endpoint queries fresh host state per request.
`Monitor.Consecutive()` returns the last completed collection paired with the one
before it, from one atomic pointer read (`m.latest.Load()`), and
`Monitor.Snapshot()` returns the current one of the two. `/api/snapshot`,
`/api/snapshot/history`, the event stream, the delta hub's first frame and the
Prometheus exporter at `/metrics` use `Snapshot()`; `/api/summary` uses
`Consecutive()`.

The fleet endpoints serve what the fleet poller cached: `/api/fleet` a page of
peer summaries, and `/api/fleet/rollup` the roll-up over all of them. On a tree
of aggregators, a parent serves ordering, search, counts and routing from the
child indexes it polled. Three requests go to another process, and none of them
reads fresh host state:

- `/api/fleet/{name}/snapshot` and `/api/fleet/{name}/config` ask the peer, which
  answers from its own last poll;
- a page's subtree summaries are fetched from their children on request, and
  reused for the poll interval;
- `/api/history` queries storage, and history for a subtree node is relayed to
  the child that records it.

**`pkg/server` does not import a collector at all.** Otherwise two clients would
measure the machine twice for one poll, and a slow read — a disk that has spun
down, a slow `smartctl` — would block a response that had a
perfectly good reading available.

### The rule is enforced, not described

`pkg/server/architecture_test.go` walks the first-party import graph and fails
if `pkg/server` can reach `pkg/collector` through **any** chain. Transitively,
not just directly: the question is what the request path can do, and a package
two hops away reads the host just as easily as one imported here. When it fails
it prints the shortest chain, so the answer arrives with the finding.

A second test asserts the graph actually loaded: every check of the form "X
cannot reach Y" passes when nothing was read.

### Every path serves the same decorated snapshot

The fields that belong to the service rather than the hardware — `version`,
`git_commit`, `build_date`, `node_name` and `alerts` — are attached in one
place: the server's `snapshotDecorator` (`pkg/server/decorate.go`), which the
server installs on its monitor with `Monitor.SetDecorator` when it is
constructed. The monitor applies it to each collection before publishing, so
`/api/snapshot`, both event stream protocols, the fleet's view of this node,
`/metrics` and the exporter all read one decorated value. This holds for a
server built by `sysmon serve` and for one embedded with `server.New` or
`NewWithConfig` alike; the build fields come from `server.Config` (empty for
`server.New`), and alert thresholds from `Config.Config`, or the built-in
defaults without one.

A monitor carries **one** decorator, because its snapshots describe one node.
A second server built over the same monitor with the same build, configuration
and fleet shares the first's decorator — and its alert evaluator, so a
condition's duration is not restarted. One that describes the node differently
is refused by `NewWithConfig` with `DecoratorInstalledError` rather than
silently overwriting the first's build, name and alert history. `server.New`,
which describes nothing of its own, serves whatever decoration the monitor
already has, or installs the default one. `sysmon serve` starts its monitor
only after the server is built, so no collection is ever published
undecorated; a server built over an already-running monitor decorates the
published snapshot before its constructor returns.

The monitor also dates a reading whose Snapshotter left `timestamp` unset,
since a reading is identified by its timestamp (below).

`pkg/server/served_snapshots_test.go` builds a server with `sysmon serve`'s wiring and an embedded one and fails
if any path's snapshot differs from another's in any field.

A reload calls `Monitor.Restamp`, which re-applies the decorator's `Identify`
to the published snapshot **before returning**, so a rename of the node
(`fleet.local_name`) is reported on every path at once rather than at the next
collection — which may be a minute away, or never while a collector is hung.
Publishing is serialised by a lock the collection itself is outside of, so a
restamp can neither overwrite a newer collection nor be overwritten by one
identified under the old configuration, and a hung collector cannot delay it.
A reload that changes nothing `Identify` reads publishes nothing.

A restamp is broadcast, so streams carry the new name too, but it is the
**same reading**: same `timestamp`, same counters, alerts as evaluated (the
evaluator keeps state between readings and sees each exactly once). A stream
client keeping history must therefore key it by `timestamp` and add one point
per reading; the dashboard does (`src/lib/reading.ts`). Installing a decorator
on a monitor that has already published decorates that snapshot the same way,
evaluating too, so a server built after its monitor started serves nothing
undecorated.

## Why server-sent events rather than WebSocket

The data flow is one-way. The server pushes snapshots; the only thing a client
ever needed to send was a rate change, and that is a request/response operation
that belongs on a REST endpoint. Nothing here needs a duplex channel.

Choosing SSE buys three things:

- **The stream stays inside the normal handler chain.** It is an ordinary HTTP
  response, so the same-origin policy, CORS, ordinary middleware and response
  compression all apply without special cases. A WebSocket handshake is not subject to
  the same-origin policy, so a WebSocket server must check `Origin` itself.
- **Compression that actually pays.** Consecutive snapshots are nearly
  identical — same JSON keys, same process names, same interface names, only
  the numbers move. Because the deflate dictionary carries across flushes, each
  snapshot after the first compresses against the one before it.
- **Less machinery.** No ping/pong keepalive, no close frames, no third-party
  dependency. The keepalive is a comment line and the shutdown signal is an
  event.

The costs are real but do not bite here: SSE is UTF-8 text only, so a binary
payload would need base64, and over HTTP/1.1 the stream occupies one of the
browser's six connections per origin. The payload is JSON and there is one
stream per tab.

## The event stream

`GET /api/events` returns `text/event-stream` and starts sending immediately.
Frame types, compression and reconnect semantics are documented in the
[API reference](api.md#get-apievents).

Two details worth knowing here:

**The first snapshot is the cached one.** The handler sends
`monitor.Snapshot()` before entering the subscription loop, so a reconnecting
client renders straight away instead of waiting a full poll interval. At a 60s
interval that is the difference between an instant dashboard and a blank one.

**Write deadlines are per-event.** `http.ResponseController.SetWriteDeadline`
bounds each write to 10 seconds, and resetting it before every event is what
exempts the stream from the server-wide response deadline below. A writer that
does not support deadlines is not an error — the deadline is hardening against
a stalled peer, not a correctness requirement.

### Shutdown

When the monitor stops it closes every subscriber's `Done` channel. Each stream
handler sends `event: bye` and returns.

This ordering matters: an event stream never ends on its own, so
`http.Server.Shutdown` would block on those handlers until its timeout expired.
Stopping the monitor first releases them, and `serveUntilSignal` does exactly
that before calling `Stop`.

## Delta streaming

`GET /api/events?deltas=1` sends what changed instead of a whole snapshot.

Most of a snapshot is the process list, and most of the rest is hardware
description that rarely changes: CPU flags, DIMM part numbers, disk models,
interface addresses. The
diff is computed once per tick and the same bytes go to every client. It runs
only while someone is watching: the hub subscribes to the monitor on the first
delta client and stops when the last one disconnects.

### The protocol

Two protocols share the endpoint. Without the parameter the stream carries
`event: snapshot`, whose payload is the bare snapshot. With `?deltas=1` the
client declares it can apply patches:

```
event: full
data: {"seq": 41, "snapshot": { ... }}

event: delta
data: {"seq": 42, "patch": { ... }}

event: delta
data: {"seq": 43}
```

The event names differ from `snapshot` deliberately. A client that negotiated
one protocol and is reading the other fails at once rather than parsing an
envelope as a snapshot and rendering a page of undefined values.

A `delta` frame with no `patch` means nothing measurable moved. The sequence
still advances, and the client must accept it — treating it as a gap would
reconnect every time an idle machine stayed idle.

### When a whole snapshot is sent

A patch applies to exactly one frame: the one before it. The server sends a
`full` frame to any client that is not exactly one behind:

- on connection, before anything else;
- after a frame that client missed, which the server knows because it tracks
  what it wrote to each connection;
- every 60 frames regardless, so a copy that has drifted for a reason nobody
  predicted is corrected.

The client checks too. A gap in the sequence, a patch that does not fit what it
holds, a patch arriving with no snapshot to apply it to, **or a frame that is
not a frame** all cause it to drop the stream and reopen — which begins with a
whole snapshot. It reopens at once for three failures in a row
(`MAX_IMMEDIATE_RESYNCS`), then waits 3 s before each reopen until a delta
applies. While the connection itself cannot be made, that wait doubles to 30 s.

**A missed frame never leaves stale values rendering as current.** Applying a
patch across a gap produces a snapshot that never existed on the server and
looks plausible, so it is refused: the applier throws rather than merging what
it can, and the transport resyncs.

### The patch format

A patch is a tree mirroring the snapshot's shape, holding only what changed.
Absence means unchanged. Exactly one field of a node says how to apply it:

| Field | Meaning |
|---|---|
| `{"r": value}` | replace this node outright |
| `{"o": {...}}` | an object: apply each named sub-patch, leave the rest |
| `{"i": {...}}` | an array of equal length: apply by position |
| `{"a": {...}}` | an array whose elements have an identity: apply by it |

**Exactly one** is a rule both receivers enforce, not a description of what the
sender happens to emit. A node carrying two operations is refused rather than
having one of them applied: a receiver that dispatched on the first field it
recognised would apply that one, discard the other, and report a tree the
sender never described as current. Which one won would depend on the order of
the branches, so the two implementations could disagree while both reported
success. Every pair is in the refusal fixture.

A field present and holding `null` is **not** an operation, and does not count
towards the one: `{"r": 1, "o": null}` says one thing to do and is applied. The
rule refuses two things to do, not two keys. `"r"` is the exception, because
`"r": null` is a replacement *with* null and a real change. It must be
distinguished from `"r"` being absent, which is why the Go type carries a value
`json.RawMessage` rather than a pointer: `encoding/json` decodes `null` into a
pointer field by setting it to nil, which is also how "no replacement" is
spelled.

A keyed array patch is:

```json
{"a": {"k": "pid",
       "ord": ["3", "9", "1"],
       "p": {"3": {"o": {"cpu_percent": {"r": 30}}}},
       "n": {"9": {"pid": 9, "name": "new-process"}}}}
```

**An element must be the element the patch says it is**, on both paths. A
survivor's own key field has to still render to the identity it was addressed
under after its sub-patch is applied — a sub-patch can rewrite the key itself,
and the differ represents an identity change as a removal plus a new element,
never as a survivor changing its key.

An element in `n` must **be** the element it is filed under: its own key field
has to render to the identity it is placed at, and that identity must not
already be in the array. `{"ord":["2"],"n":{"2":{"pid":999}}}` is refused.

`ord` is the authoritative membership when present: anything not named in it is
gone. It is sent only when the order changed — which, since adding or removing
an element changes it too, means it is present whenever membership did.

**`"ord": []` and no `ord` at all are different frames.** The first says the
array is now empty; the second says its membership did not change. That is why
`KeyedPatch.Order` is a `*[]string` on the Go side: a slice with `omitempty`
would encode both the same way. Both fixtures cover it, and a property test
applies random keyed-array patches through the wire encoding, membership
included.

**Elements are matched by identity rather than position.** The process list is
ordered by CPU usage and reorders on almost every tick. Matched by position, a
rotation makes every surviving process look changed. `arrayKeys` in
`pkg/delta/delta.go` names the identity field for each array — `pid`, `name`,
`index`, `id` — and everything else falls back to position, then to wholesale
replacement. Those fallbacks are always correct; the table only decides how
small the result is.

`k` travels in the patch rather than being looked up on both sides. A client
with its own copy of the table would apply the wrong key the moment the two
drifted, and would do it silently.

### What the client checks before rendering

A frame that parsed is not a measurement. `JSON.parse(data) as FullFrame` checks
nothing at runtime: `null`, a number, `{}` or an envelope with no payload all
pass it. So `transport.ts` validates the envelope strictly, and then the payload
of every `full` frame **and the result of every delta** (`src/lib/schema.ts`),
against the shape of the whole `Snapshot` type: every section, every list, and
every field of every list element.

Both are checked because a patch whose root operation is a replacement produces
a new snapshot without a `full` frame ever arriving:
`{"seq":2,"patch":{"r":null}}` is contiguous and well formed, and a cast rather
than a check would render the `null`.

`gpus` and `alerts` are deliberately **not** required; the store reads both
through `?? []`. The server never sends `null` for any list (see
[Lists are never null](../types/engineering.md#lists-are-never-null)), and a
patch that empties a list describes it as `[]`: an empty keyed order, or a
replacement with `[]`.

The shape is `src/lib/schema.generated.ts`, generated from `pkg/types/types.go`
by `make generate`. What must be present is named in `src/lib/schema.ts`:

| What | Rule |
|---|---|
| `timestamp` | must be present and a string |
| required sections (`REQUIRED_SECTIONS`) | must be present and objects |
| required arrays (`REQUIRED_ARRAYS`) | `cpus`, `disks`, `networks` — must BE arrays; the store spreads and reduces them with no guard at all |
| every other declared field | may be absent; when present its value must be of the declared kind. A `null` list is read as `[]`, and `null` passes for a field whose Go type is a pointer |

**The check covers elements, not only containers.** A string where a number
belongs, at any depth, refuses the frame, and the refusal names the path:
`networks[3].bytes_sent_rate: expected number, got string`. A shape refusal that
outlasts the immediate retries is logged as an error that says the page and the
server do not match.

`sensors.psi` is the one required section allowed to be missing entirely. The
server always sends it, with `available` false on a kernel without
pressure-stall information, and the page guards for both. It is not optional in
halves: `psiRows` reads `some_avg10` off
whatever it is handed, so `cpu`, `memory` and `io` must all be there when
`psi` is.

A field the server adds is ignored rather than refused, and one it renames is
simply absent under its old name, so neither refuses the frame. A required
section or array that is renamed or removed does.

**A connecting client is given the newest frame, and nothing older behind it.**
`subscribe()` starts queueing immediately, so the handler drains its queue
before it reads the cached frame. `fanOut` stores the cache before it queues,
so in that order nothing newer than the cached frame is discarded, and the
client never steps back to an older reading.

### When the monitor is gone

A stopped monitor still answers `Snapshot()` with the last thing it collected,
and still hands out subscriptions that nothing will write to. Both protocols
therefore check that the monitor is collecting before they serve a client. When
it is not, the stream ends, and the dashboard reconnects on its backoff showing
the last reading labelled disconnected.

A connecting delta client is served the cached frame only when all of these
hold; otherwise it waits for the next frame, which reaches it whole:

- the monitor is running;
- the frame belongs to the monitor's current run. Each run has a number
  (`Monitor.Generation()`), and a frame carries the number of the run that
  collected it, so a stop followed by a start cannot serve a reading from
  before the gap;
- the frame encodes the monitor's current reading (`Monitor.Snapshot()`). A
  rename publishes a restamped reading, and the cache may be one behind it.

The hub clears its cache before it closes its subscribers, and `Monitor.Start`
discards the previous run's snapshot. A frame whose run ended before it was
published is dropped: its sequence number has been used, so every client is
behind and the next frame reaches them as a whole snapshot.

A frame that was current when it was published can still reach a socket just
after the monitor stops, because the check and the write are separate
operations. The `bye` follows on the same connection.

### Both windows get the same stream

The browser and the desktop window run the same Svelte application and receive
the same protocol through the hub.

`server.DeltaStream` is the hub without HTTP: `Run(ctx, emit)` delivers `full`
and `delta` frames to any caller, and the desktop binding emits them as
`sysmon:full` and `sysmon:delta`.

**Recovery differs because the transports differ.** A browser that cannot apply
a frame reopens the socket, and a new connection begins with a whole snapshot.
The desktop has no socket to reopen, so the frontend calls
`MonitorBinding.Resync()`, which restarts the stream; its first frame is a full.
Resync returns at once and hands off on its own goroutine: the new stream
starts only once the old one has exited and released the stream flag, however
long an in-flight emit takes, so the window is never left without a stream.

The sequencing itself is not duplicated. `clientStream` in `pkg/server` holds
one client's position and answers "what does this client get next" for both
transports, and `createFrameApplier` in `lib/transport.ts` holds the other half
for both of the frontend's.

### Keeping the two implementations in step

`pkg/delta` and `cmd/sysmon/frontend/src/lib/delta.ts` apply the same format,
and nothing in either language connects them. A disagreement would not fail
anything: the server would go on sending correct patches and the dashboard would
go on rendering something subtly wrong, indefinitely.

Both are run against three committed fixtures, generated by the Go side and read
by `tests/delta.spec.ts`. A change to the format has to be made in both places,
or one of them fails.

| Fixture | What it holds |
|---|---|
| `pkg/delta/testdata/cases.json` | patches the differ emits, with the exact result |
| `pkg/delta/testdata/refusals.json` | patches that must be **refused** |
| `pkg/delta/testdata/accepted.json` | patches the differ never emits that a receiver must still handle, with the exact result |

```
go test ./pkg/delta -run TestFixture -update            # regenerate cases.json
go test ./pkg/delta -run TestRefusalFixture -update     # regenerate refusals.json
go test ./pkg/delta -run TestAcceptedFixture -update    # regenerate accepted.json
```

`cases.json` is generated from before/after pairs, so it can only hold what the
differ produces. The wire is not the differ: `accepted.json` is where a frame
some other sender could emit is pinned to one answer.

Every case in `refusals.json` is proved to fail in Go before it is written
out, so the fixture never asks the browser to reject something the server
accepts.

`pkg/delta` also has a property test: three thousand random trees, randomly
mutated, each of which must survive diff-encode-decode-apply unchanged.

## Connection deadlines

Three deadlines, each bounding a different phase, and the gaps between them are
deliberate.

| Setting | Value | Bounds |
|---|---|---|
| `ReadHeaderTimeout` | 10s | how long a client may take to send request headers |
| `IdleTimeout` | 120s | how long an idle keep-alive connection is held open |
| `WriteTimeout` | 30s | a whole ordinary response: the handler's work plus the body reaching the socket |

There is deliberately **no `ReadTimeout`**: it would cap the request body *and*
the response, and nothing inside a handler can lift it, so `/api/events` could
not exist.

`WriteTimeout` looks like the same problem and is not, because a handler *can*
replace it. The event stream resets its own write deadline before every frame,
so a stream is bounded per event rather than in total — which is the property a
stream actually wants. Every other handler inherits the 30 seconds. This holds
over HTTP/2 as well as HTTP/1.1: `SetWriteDeadline` is supported on an HTTP/2
response and resetting it replaces the server-wide deadline the same way.

The reason it is there at all: without a write deadline, a peer that goes away
without sending an RST leaves the response parked in TCP retransmission for as
long as the kernel will retry, holding a goroutine and a connection with nothing
to release either.

30 seconds is a release valve, not a service-level target. The slowest
legitimate response is a history query. It is bounded by `prometheus.timeout_ms`
(10s by default) and never by more than 27s, a tenth inside the write
deadline, so a slow backend is answered with an error rather than cut off.

## TLS

The server speaks plain HTTP unless configured otherwise. `NewWithConfig`
accepts a `TLS` value supporting three cases, which compose:

```go
srv, err := server.NewWithConfig(server.Config{
    Monitor: mon,
    Addr:    ":8443",
    Assets:  assets,
    TLS: &server.TLS{
        CertFile: "/etc/ssl/sysmon.crt",
        KeyFile:  "/etc/ssl/sysmon.key",
    },
})
```

| Field                | Use                                                        |
|----------------------|------------------------------------------------------------|
| `CertFile`, `KeyFile`| The classic static case: a PEM pair on disk. Both or neither |
| `Config`             | A caller-supplied `*tls.Config`, cloned before use          |
| `GetConfigForClient` | Resolves the configuration per handshake                    |

**TLS is negotiated once per connection, before any HTTP request exists**, so
the dynamic hook fires per handshake rather than per request. It receives the
`tls.ClientHelloInfo`, which carries the SNI server name, the offered ALPN
protocols, the cipher suites and the client address — enough to pick a
certificate per tenant. Returning a non-nil config replaces the base
configuration for that connection entirely, so it must carry its own
certificates; include `h2` and `http/1.1` in its `NextProtos` to keep HTTP/2
available.

A caller-supplied `Config` is cloned, never mutated. A configuration with no way
to produce a certificate is rejected at construction with a
`types.TLSConfigError` rather than failing later as an opaque handshake error.

### TLS 1.3 only

Every connection the server accepts is TLS 1.3. `internal/tlsconf` builds the
configuration, and applies the same rules to a static certificate, to a caller's
`Config` and to each configuration the hook returns:

- **The version is not a choice.** A `MinVersion` below TLS 1.3 is raised. A
  `MaxVersion` below TLS 1.3 cannot be served: in `Config` it is a
  `types.TLSConfigError` at construction, and from the hook it fails that
  handshake.
- **A client that does not offer TLS 1.3 is refused** before the hook runs. The
  client receives a `protocol_version` alert. The server's log line for the
  handshake is a `types.TLSVersionError` with the client's address.
- **No early data.** Go's server accepts none, and no ticket it issues offers
  any.
- **No resumption where a client certificate is checked.** When `ClientAuth` is
  set, no session ticket is issued or accepted. A returning client gets a full
  handshake and its certificate is checked again.
- **Hybrid post-quantum key exchange is preferred**, because Go's default groups
  are left as they are. A caller's own `CurvePreferences` is kept.

The connections the monitor makes follow the same rules; see
[Clients](../fleet/engineering.md#pkgoutbound). No https request leaves before
TLS 1.3 is certain. An embedder's own transport, for example one installed with
`Poller.SetClient`, must be an `*http.Transport`. Its own dialer is kept, and
each connection it returns is checked before use. Any other `RoundTripper`
carries plain http only, and refuses https with a `types.TLSTransportError`.
That is a breaking change for embedders (#181). `make check-tls` holds both in
place ([TLS 1.3 only](../testing/architecture.md#tls-13-only)).

## Static assets

The dashboard is served from an embedded filesystem by `assetHeaders` in
`pkg/server/assets.go`. Two cache policies, split on whether the filename is
content-addressed:

- A name matching `<base>-<hash>.<ext>` under `/assets/` is `immutable` with a
  long max-age. A new build of it
  produces a new name, so a cached copy can never be the wrong one.
- Everything else is `no-cache, must-revalidate`: `index.html`, and the
  application chunk `/assets/index.js` and its stylesheet `/assets/index.css`,
  which carry fixed names.
  A stale copy of any of these runs old code against a new server, so they must
  be revalidated on every load.

Revalidation is only cheap if there is something to revalidate against. An
embedded filesystem reports a zero modification time, so `Last-Modified` is
useless and a conditional request would carry no validator at all — every
reload would re-download the whole bundle. `assetETags` therefore hashes every
embedded file once at construction and the middleware sets a strong `ETag`,
which `http.ServeContent` reads back to answer `If-None-Match` with a 304.

## Security headers

`securityHeaders` in `pkg/server/headers.go` wraps the whole mux, so every
response gets the browser security headers listed in
[the API reference](api.md#security-headers). It sits outside the mux on
purpose: a route added later, the mux's own 404 and 405 answers, the static
files and the event stream all pass through it without having to remember
anything. It sets headers before the handler runs, so a handler still sets its
own `Content-Type` and `Cache-Control`, and it does not wrap the
`ResponseWriter`, so the event stream keeps its flushing and per-event write
deadlines.

`Strict-Transport-Security` follows the request, not the configuration: it is
sent when `r.TLS` is set. That covers both of the server's own TLS modes and an
embedding application that terminates TLS and mounts the server as an
`http.Handler`. Behind a TLS-terminating proxy the request really is plain
HTTP and the proxy owns HSTS, unless the proxy is in `Config.TrustedProxies`.

`Config.TrustedProxies` (`[]netip.Prefix`, empty by default) is read by a
middleware outside the security headers (`pkg/server/forwarded.go`). For a
request whose immediate peer is in it, it parses `Forwarded`, else
`X-Forwarded-For` and `X-Forwarded-Proto`, and stores the client's address and
scheme in the request context. `requestSecure` (HSTS) and `clientAddr` (the
`remote` attribute of log lines) read it; nothing else does. With the list
empty the middleware is not installed at all. `config.ParseTrustedProxies`
turns `server.trusted_proxies` into the prefixes. Rules and threat model:
[Trusted proxies](user.md#trusted-proxies).

### The policy and the dashboard

The Content-Security-Policy allows no inline script or style, and the dashboard
works under it with nothing hashed or exempted:

- The pre-paint theme bootstrap is `public/theme-init.js`, loaded as a classic
  script from `<head>`. Vite copies files in `public/` verbatim; a bundled
  module would run after first paint, which is the flash it exists to prevent.
- Chart tooltips are built as DOM nodes (`src/lib/tooltip.ts`) and returned to
  ECharts as an element, not as an HTML string. `style-src` governs style
  attributes parsed from markup, so a `<span style="color:…">` swatch would be
  refused; a colour set through the CSSOM (`element.style.color`) is not
  governed by it. Series names are set as text, never parsed as markup.
- Svelte applies dynamic `style` bindings through `element.style.cssText`, and
  ECharts sizes its canvas and tooltip the same way — both CSSOM writes.
- `img-src` allows `data:` because daisyUI draws its select arrows and checkbox
  marks as `data:` SVG images from the stylesheet. An image cannot run script.

`tests/csp.spec.ts` opens every tab, hovers every chart, opens the date range,
settings and alert surfaces, and fails on any `securitypolicyviolation` event
or any Chromium console warning about the policy headers.

### Changing them

An embedder changes the set through `Config.SecurityHeaders`. Each header named
there replaces the default of the same name (names are matched canonically) or
is added; a header named with no values is removed. `DefaultSecurityHeaders`
returns a fresh copy to start from.

```go
headers := server.DefaultSecurityHeaders()
// Frame the dashboard inside the platform's own UI.
headers.Set("Content-Security-Policy", strings.Replace(
    headers.Get("Content-Security-Policy"),
    "frame-ancestors 'none'", "frame-ancestors https://platform.example", 1))

srv, err := server.NewWithConfig(server.Config{
    Monitor:         mon,
    Assets:          assets,
    SecurityHeaders: headers,
})
```

A name that is not a valid field name, a value with a control character, or one
header named twice under two spellings fails construction with a
`types.SecurityHeaderError` rather than being rewritten on the wire.

## Constructing one

```go
// Plain HTTP, the common case.
func New(mon *monitor.Monitor, addr string, assets fs.FS) *Server

// Everything else, including TLS.
func NewWithConfig(cfg Config) (*Server, error)
```

Pass `nil` for `assets` to run API-only. Both constructors install the
[security headers](#security-headers). The server implements `http.Handler`,
so it drops straight into `httptest.Server`, and an application embedding
go-sysmon can mount it on its own router and terminate TLS itself, ignoring
`Start` entirely; see [Embedding](engineering.md#embedding).

## A word on access control

The server authenticates no request. Every route answers any client that can
reach the listener.

The event stream is subject to the same-origin policy, so a random web page
cannot read it cross-origin. That is not a substitute for authentication:
anything that can route to the port and is not a browser reads everything —
hostnames, the full process list, disk serial numbers, network configuration.

Bind it to an interface you trust, or put an authenticating proxy in front of
it. Do not expose it to a network you do not control.

The [security headers](#security-headers) protect a browser viewing the
dashboard -- against framing, content sniffing and injected script. They do not
restrict who can read the API.
