# Server — implementation contract

> **Status: NORMATIVE** · Scope: `pkg/server`, `cmd/sysmon/cmd_serve.go`, `serve_*.go`, `pkg/config`, `pkg/alert`, `pkg/metrics`, `pkg/prom`, and the exported surface of `pkg/fleet`, `pkg/nodename` and `pkg/outbound` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Design, TLS, headers and deadlines are in [architecture.md](architecture.md);
endpoints in [api.md](api.md). This page is the contract a change must keep.

## Exported surface

| Symbol | Contract |
|---|---|
| `server.New(mon, addr, assets) *Server` | Plain HTTP. `assets == nil` serves a status line at `/` and the API only |
| `server.NewWithConfig(cfg Config) (*Server, error)` | Everything else. Errors: `types.TLSConfigError`, `types.SecurityHeaderError`, `types.DecoratorInstalledError` |
| `server.Config` | `Monitor` (required), `Addr`, `Assets`, `TLS`, `Fleet`, `Config`, `Exporter`, `History`, `SecurityHeaders`, `TrustedProxies`, `Version`, `GitCommit`, `BuildDate`, `Alerts`. Every field except `Monitor` is optional |
| `server.TLS` | `CertFile`/`KeyFile` (both or neither), `Config *tls.Config` (cloned), `GetConfigForClient` (per handshake). The three compose |
| `(*Server).Listen() (net.Addr, error)` | Binds and returns the bound address (port 0 resolves here) |
| `(*Server).Start() error` | Serves on the bound listener, over TLS when configured; blocks. A clean shutdown returns nil |
| `(*Server).Stop(ctx) error` | Graceful shutdown within `ctx` |
| `(*Server).UsesTLS() bool`, `Addr() string` | Scheme and bound address (`""` before bind) |
| `(*Server).ServeHTTP` | The server is an `http.Handler`, so an embedder can mount it and terminate TLS itself |
| `server.DefaultSecurityHeaders()` | A fresh copy of the default header set |
| `server.NewDeltaStream(mon, log) *DeltaStream` | The delta protocol without HTTP; nothing runs until `Run`. See [Delta streaming](architecture.md#delta-streaming) |
| `(*DeltaStream).Run(ctx, emit)` | Subscribes and passes each frame to `emit`; blocks until `ctx` is cancelled or the monitor stops. A nil `emit` returns at once |
| `(*DeltaStream).Shutdown()` | Stops the publishing loop and releases every subscriber |
| `server.Emit` | `func(name string, payload []byte)`: `name` is `full` or `delta`, `payload` the encoded JSON envelope |

A worked example of embedding the server is under
[Embedding](#embedding).

### Configuration package

`pkg/config`:

| Name | Role |
|---|---|
| `Config`, `Server`, `Alerts`, `Override`, `Fleet`, `FleetTLS`, `Peer`, `Prometheus`, `BMC` | The decoded settings |
| `Defaults` | The built-in defaults |
| `NewLoader`, `Loader.SetFlag`, `Loader.Load` | Merge the layers and report which one supplied each key |
| `NewManager`, `Manager.Current`, `Manager.Reload`, `Manager.Watch`, `Manager.View` | Hold the live configuration, swap it, watch the file, and build the settings view. `Reload` returns the changed boot-only keys it deferred |
| `Manager.OnValidate`, `Manager.OnReload` | Register a `Validator`, which can refuse a configuration before it is published, and an `Applier`, which pushes it into a component after |
| `ParseTrustedProxies`, `RedactPeerView`, `CheckHistoryCadence`, `ReservedLabelNames` | Proxy parsing, peer-settings redaction, the history cadence check, and the names an external label may not use |

A reload swaps the pointer `Manager.Current` returns. Long-lived components
read it each cycle rather than keeping a copy. The configuration is published
before the appliers run, so an applier that refuses it returns an `ApplyError`
with the new values already in the settings view.

The withheld settings are listed once, in `withheld` in `pkg/config/keys.go`.

A file that cannot be used is reported as a typed error
(`pkg/config/errors.go`), such as `ConfigParseError`, `ConfigUnreadableError`,
`ConfigEmptyError`, `RetiredConfigKeyError`, `IntervalBelowFloorError` and
`TrustedProxyError`.

### Alert package

`pkg/alert` evaluates the [alert rules](../alerts/user.md#rules):

| Name | Role |
|---|---|
| `New`, `Evaluator` | The evaluator. It holds the state that spans snapshots, such as when an alert was first seen, and starts empty in each process |
| `Evaluator.Evaluate` | Takes the thresholds, a snapshot and the time, and returns the firing alerts |
| `Evaluator.Raise`, `Evaluator.Clear` | Raise and clear an alert decided outside a snapshot, such as `history_cadence_unchartable` |
| `RAIDNotOperational` | Whether an array state means it serves no I/O. The rule and the fleet roll-up share it |
| `Rule*` constants, `CategoryHost` | The rule names, and the Host tab's category |

### Fleet packages

The design is in [Fleet architecture](../fleet/architecture.md). `pkg/fleet`:

| Name | Role |
|---|---|
| `New`, `Poller`, `Poller.Run` | Poll the peers until told to stop. `ConfigFunc` and `LocalFunc` supply the configuration and this node's own readings |
| `Poller.View`, `Poller.Rollup`, `Poller.Nodes`, `Poller.Subtree` | Build the answers of the fleet endpoints |
| `Poller.PeerSnapshot`, `Poller.PeerConfig`, `Poller.RelayHistory`, `Poller.Resolve` | Drill in, and route a request to the child that owns a node |
| `Poller.Observe`, `Poller.GateHistory` | Hand each history reading to a `Reading` function, and let a `HistoryGate` refuse a peer |
| `Poller.SetClient`, `Poller.SetPollInterval` | Replace the HTTP client and override the poll interval, not below `MinPollInterval` |
| `ParseQuery`, `ParseNames`, `ParseAncestry`, `ParseBudget` | Parse the request parameters and tree headers |
| `Summarize`, `LocalSummary`, `HistorySnapshot` | Reduce a snapshot to a summary or a history payload |

Failures are typed: `UnknownPeerError`, `NoReadingError`, `PeerMovedError`,
`PeerStatusError`, `PeerRequestError`, `PlaintextPeerError`,
`NameConflictError`, `FleetLoopError`, `TreeTooDeepError`, `SubtreeInvalidError`,
`RelayStatusError` and others in the same package.

`pkg/nodename`: `Validate` checks a node name and returns an `InvalidError`;
`Rule` is the rule in words and `Quote` prints a refused name safely.

`pkg/outbound`: `NewClient` and `NewTLSClient` build the HTTP clients that refuse
a redirect off the configured endpoint, through `Check`, with a `RedirectError`.
`TLS` holds the certificate settings.

### Metrics packages

What the operator sees is in
[Prometheus and history](../prometheus-metrics/user.md).

`pkg/metrics`: `Write` emits every host series of a snapshot to a `Sink`, for
`/metrics` and remote write alike. `TextWriter` is the sink that renders the
text format, and `SampleSink` (`prometheus` tag) the one that feeds remote
write. `Bool01` turns a boolean into 0 or 1.

`pkg/prom`:

| Name | Role |
|---|---|
| `NewExporter`, `Exporter.Run`, `Exporter.Submit`, `Exporter.Stats` | Sample this node, queue peers' readings, push, and report delivery health |
| `NewWriter`, `Writer.Write`, `NewBuilder` | Send one remote-write request, and assemble its series |
| `NewQuerier`, `Querier.QueryRange`, `Querier.Lookback`, `Querier.RateGap` | Read a range back, and measure the lookback and the sample spacing |
| `Catalog`, `Lookup`, `Metric.Expr` | The fixed catalog and its PromQL |
| `ValidateRange`, `StepFor` | Check a range and choose its step |

Failures are typed: `RemoteWriteError` (with `Retryable`), `RequestError`,
`QueryError`, `DecodeError`, `UnknownMetricError`, `UnknownNodeError`,
`InvalidRangeError`, `LookbackUnpublishedError` and others in
`pkg/prom/errors.go`. A configuration whose readings would be too far apart to
chart is a `config.HistoryCadenceError`.

- **The text exposition is written directly**, not through the Prometheus client
  library. Every value is a plain gauge or counter already held in finished
  form, so the library would add a large dependency tree for no gain. Label
  values come from the host, so they are escaped as the format specifies:
  backslash, double quote and line feed become `\\`, `\"` and `\n`, and every
  other byte, including non-ASCII UTF-8, is written verbatim. `HELP` text
  escapes only backslash and line feed.
- **The remote-write protobuf is written by hand**, which keeps the Prometheus
  server module out of the build. The encoder is pinned against golden bytes
  produced by the real `prompb` encoder (`pkg/prom/testdata/`).
- **Peer readings are queued for the exporter** and dropped, counted, when the
  queue is full, so a slow Prometheus cannot slow the poller.
- **A redirect that changes the request's method is refused.** Go follows a 301,
  302 or 303 answering a `POST` with a `GET` and no body (RFC 9110 §15.4), so
  the write would be reported as successful and the batch lost. 307 and 308 keep
  the method and body and are followed.
- **The two build shapes are guarded.** One import in one untagged file would put
  `pkg/prom` back into the desktop binary and still compile.
  `TestPrometheusTagExcludesProm` walks the import graph with build constraints
  applied and fails if `cmd/sysmon`, `pkg/server` or `pkg/metrics` can reach
  `pkg/prom` without the tag. `TestPrometheusTagIncludesProm` requires
  `cmd/sysmon` to import `pkg/prom` directly when the tag is set, because it
  reaches the package through `pkg/server` regardless. `make test` runs the suite
  in both shapes and `make build-both` compiles both. See
  [Build shapes](../testing/architecture.md#build-shapes).

### Supervision packages

`sysmon serve` uses these three packages, and an embedding program can use them
the same way.

| Symbol | Contract |
|---|---|
| `memlimit.Detect(root, getenv) (Limits, error)` | Reads this process's cgroup v2 `memory.high` and `memory.max`, the tightest on the path to the cgroup root. `Limits.Applied` is 90% of `memory.high`, or of `memory.max` when no usable `memory.high` is set. A set `GOMEMLIMIT` wins: `Source` names it and `Applied` is 0. No cgroup v2, or no ceiling, is an empty `Limits` and no error |
| `memlimit.Apply(l)` | Sets the Go runtime's memory limit to `l.Applied`; does nothing when it is 0 |
| `Limits.Incoherent` | `memory.high` is at or above `memory.max`, so the limit is derived from `memory.max`; `serve` logs a warning |
| `sdnotify.New(getenv, pid) (*Notifier, error)` | Connects to `NOTIFY_SOCKET` and reads the watchdog interval. Without the variable it returns a nil `*Notifier` and no error; a socket that cannot be dialled is `types.NotifySocketError` |
| `(*Notifier).Ready`, `Status`, `Watchdog`, `Close` | Send `READY=1`, `STATUS=…` and `WATCHDOG=1`; close the socket |
| `(*Notifier).WatchdogInterval()` | How often to ping; 0 on a nil `Notifier` or when the unit sets no watchdog |
| `sdnotify.Unsetenv()` | Clears the notification variables so child processes do not inherit them. Call it after `New` |
| `watchdog.New(pinger, interval, probe, fresh, logger)` | Builds a `*Watchdog`. A nil pinger, a zero interval or a nil probe makes `Run` return at once |
| `(*Watchdog).Run(ctx)` | Each interval, pings only if `probe` (a request to the server's own listener) and `fresh` (the collection is current) both succeed. A failed check is logged and that ping is skipped |

## Invariants

- **Every response is the monitor's last published poll.** No handler collects
  host state per request. `pkg/server` must not import `pkg/collector`, directly
  or transitively; `architecture_test.go` enforces it.
- **One decorated snapshot.** Build, node name and alerts are attached by the
  monitor's decorator, so `/api/snapshot`, both stream protocols, the fleet view
  and `/metrics` agree field for field.
- **One decorator per monitor.** A second, different description of the node is
  refused rather than overwritten.
- **Events.** `GET /api/events` sends the cached snapshot first, then one event
  per publication; each write has its own 10 s deadline; `event: bye` is sent
  when the monitor stops, which is why shutdown stops the monitor first.
- **Timeouts.** `ReadHeaderTimeout` 10 s, `IdleTimeout` 120 s, `WriteTimeout`
  30 s for ordinary responses; no `ReadTimeout`.
- **Request bodies** to `POST /api/interval` are capped at 1 KiB.
- **Allowed intervals (ms):** 500, 1000, 5000, 10000, 15000, 30000, 60000.
- **Security headers** wrap the whole mux; HSTS follows `r.TLS`, or a trusted
  proxy's report of HTTPS (`server.trusted_proxies`).
- **Config is read-only over HTTP.** Reload happens through `SIGHUP` or the
  file watcher, never a request.
- **Startup order in `serve`:** signal handler installed first; config loaded;
  monitor built; reload applier registered; fleet poller started; server built
  (installs the decorator); monitor started; socket bound; serve until signal.
- **Shutdown order:** stop watchdog pings, stop the monitor (releasing streams),
  then `Stop` with a 10 s deadline.

## Error semantics

| Source | Result |
|---|---|
| Malformed or oversize interval body | 400 `malformed request body` |
| Interval not in the allowed set, unknown scope, `fleet` scope on a node without fleet | 400 with the `types.InvalidIntervalError` text |
| Unusable TLS configuration | Construction fails with `types.TLSConfigError`; the process does not start |
| `server.trusted_proxies` entry not a CIDR prefix | `config.TrustedProxyError`; the process does not start, and a bad reload keeps the previous settings |
| Malformed or oversized forwarding header from a trusted proxy | Ignored; the request is served as if it were absent |
| Address in use / unbindable | `Listen` fails before serving; `serve` exits 1 |
| Fleet peer CA file unreadable | Startup error (not reported later as "peers unreachable") |
| `fleet.tls.insecure_skip_verify` | Allowed, with a startup warning that peer verification is off |
| `--interval` ≤ 0 | `types.InvalidIntervalError`; the process does not start |
| `server.interval_ms` ≤ 0 | Replaced by the default, 1000, and reported with the source `default` |
| `--interval` or `server.interval_ms` from 1 to 499 | `config.IntervalBelowFloorError` (500ms floor); a bad reload keeps the previous settings |

Handler-level status codes for every endpoint are in [api.md](api.md).

## Configuration

Precedence, highest first: command-line flag, `SYSMON_*` environment variable,
the YAML file, built-in defaults (`config.Defaults()`). Every key, its default
and whether a reload applies it are in
[Configuration](../configuration/user.md#every-key). Changed settings that need
a restart are logged as deferred.

## Persistence

None in the server. History, when enabled, is written to an external
Prometheus-compatible store and queried back; see
[Prometheus metrics](../prometheus-metrics/user.md).

## Embedding

go-sysmon is a library as well as a binary. An application can collect the
host itself, serve the dashboard's API from its own process, or both. The
pieces are the ones `sysmon serve` wires together:

| Package | Role |
|---|---|
| `pkg/collector` | Reads the host. `SystemCollector.Snapshot` returns one `types.Snapshot` |
| `pkg/monitor` | Polls a `monitor.Snapshotter` on an interval and publishes the latest reading to every reader |
| `pkg/server` | Serves the published reading over HTTP: the API, the event stream and, when given assets, the dashboard |

`pkg/server` never reads the host itself. Every response comes from the
monitor ([architecture](architecture.md#every-response-is-the-poll-the-monitor-last-published)),
so the program decides what a snapshot is by choosing the `Snapshotter`.

`test/integration/server/embed_test.go` and `test/integration/library/` run
these shapes against a real host.

### A monitor over the host

`monitor.New` takes anything with `Snapshot() (*types.Snapshot, error)`. The
collector returns a value and takes a context, so a small adapter,
`hostSnapshotter` in the example below, connects the two.

`collector.NewSystemCollector` takes the `*slog.Logger` the collectors report
through. The monitor polls at the interval it is given until `Stop`.

### Mounting the server on your own router

`*server.Server` is an `http.Handler`. An application that owns its listener,
its TLS and its routes mounts it like any other handler and never calls
`Start`. Build the server before starting the monitor, so no reading is
published before the server has decorated it with its build and alert fields.

```go
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"time"

	"github.com/jeremyhahn/go-sysmon/pkg/collector"
	"github.com/jeremyhahn/go-sysmon/pkg/monitor"
	"github.com/jeremyhahn/go-sysmon/pkg/server"
	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

type hostSnapshotter struct{ sc *collector.SystemCollector }

func (h hostSnapshotter) Snapshot() (*types.Snapshot, error) {
	snap, err := h.sc.Snapshot(context.Background())
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

func main() {
	sc := collector.NewSystemCollector(slog.Default())
	mon, err := monitor.New(hostSnapshotter{sc: sc}, time.Second)
	if err != nil {
		log.Fatal(err)
	}

	// No address: this server is only ever used as a handler.
	// nil assets serves the API without the dashboard.
	srv := server.New(mon, "", nil)

	if err := mon.Start(); err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := mon.Stop(); err != nil {
			log.Print(err)
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/sysmon/", http.StripPrefix("/sysmon", srv))
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", mux))
}
```

`/sysmon/api/snapshot` then answers with the latest reading. The prefix is
stripped because the server routes at its own root; the dashboard's URLs are
relative, so it works under any prefix
([Under a sub-path](user.md#under-a-sub-path)).

Every response carries the [security headers](architecture.md#security-headers).
`server.Config.SecurityHeaders` replaces or removes them, starting from
`server.DefaultSecurityHeaders()`. HSTS is sent when the request reached the
handler over TLS, so an application that terminates TLS itself gets it with no
setting.

### Letting the server listen

`server.NewWithConfig` takes an address, TLS and the rest of `server.Config`
and returns an error for a configuration it cannot serve. `Listen` binds and
returns the address, which is how a program that asks for port 0 learns its
port; `Start` serves until `Stop`, and returns nil after a graceful stop.

```go
srv, err := server.NewWithConfig(server.Config{
	Monitor: mon,
	Addr:    "127.0.0.1:0",
})
if err != nil {
	return err
}
addr, err := srv.Listen()
if err != nil {
	return err
}
log.Printf("serving on %s", addr)

done := make(chan error, 1)
go func() { done <- srv.Start() }()

// On shutdown: stop the monitor first, so open event streams end,
// then stop the server.
_ = mon.Stop()
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
if err := srv.Stop(ctx); err != nil {
	return err
}
return <-done
```

Stopping the monitor first matters: an event stream never ends by itself, and
the monitor's stop is what tells each stream to send `bye` and return
([architecture](architecture.md#shutdown)).

`server.Config.TLS` takes a PEM pair, a `*tls.Config`, or a
`GetConfigForClient` hook resolved per handshake; the choices are described
under [TLS](architecture.md#tls). `srv.UsesTLS()` reports whether the server
will speak TLS.

### What an embedded server does not do

- It reads no configuration file and watches nothing. The application passes
  what it wants in `server.Config`, including `Config.Config` for alert
  thresholds.
- It does not start or stop the monitor. The application owns both lifetimes.
- It authenticates no request
  ([access control](architecture.md#a-word-on-access-control)). An application
  that mounts it decides who can reach the prefix.

## Make targets

The build and release targets are in [Building](user.md#building). These are the
targets for working on the code:

| Target | What it does |
|---|---|
| `make build-frontend` | Frontend assets only (`npm ci` when the install is out of date, check, build) |
| `make dev` | Wails dev mode, with hot reload |
| `make test` | The unit suite in every build shape, under `-race` |
| `make test-<pkg>`, `coverage-<pkg>`, `integration-test-<pkg>`, `bench-<pkg>` | One package; see [Coverage](../testing/engineering.md#coverage) |
| `make coverage` | Every package against the 90% floor |
| `make integration-test` | The full suite in the devcontainer (`build/docker/devcontainer`); needs Docker |
| `make test-e2e` | Playwright, against a real browser. `tests/subpath.spec.ts` checks the [sub-path](user.md#under-a-sub-path) layout through a real path-stripping proxy |
| `make tools` | Installs any analysis tool not at its Makefile pin |
| `make lint` | gofmt, `go vet` and golangci-lint in every build shape, actionlint, and the repository's `check-*` gates, among them the version pins, the frontend lockfile's registry and the Playwright spec type-check |
| `make check-latest` | Online: fails when any pin is behind its latest stable release; see [Toolchain](../testing/architecture.md#toolchain) |
| `make fmt` | Rewrites files with gofmt |
| `make vulncheck` | govulncheck across dependencies and the standard library |
| `make audit` | `npm audit` on the frontend |
| `make ci` | The whole local gate, from the targets the CI workflow calls |
| `make ci-fast` | The same, without containers and browsers |
| `make install-extension-cinnamon` | Installs the panel applet |
| `make clean` | Removes build artifacts |

Analysis tools are pinned once, in the Makefile, and every lint and scan target
refuses a binary at any other version.

## Test strategy

Unit tests (`pkg/server/*_test.go`, `cmd/sysmon/serve_*_test.go`) drive handlers
in-process (`httptest` and real loopback listeners), with the TLS pairs
generated in the test. `architecture_test.go` guards the import rule;
`served_snapshots_test.go` fails if two paths serve different snapshots;
`sseclient_test.go` exercises the stream. Run `make test-server` and
`make test-cmd-sysmon`; integration and Playwright:
`make integration-test-server`, `make test-e2e`
([Integration tests](../testing/engineering.md#integration-tests)).

## Observability

- Logs: `starting sysmon web server` (address, interval, config path, peer
  count, build), `server listening` with the bound address, `config:
  reloaded on SIGHUP`, deferred-setting and rejected-setting warnings, and
  shutdown lines.
- `GET /metrics` serves the latest snapshot in every build. A build with the
  `prometheus` tag adds the exporter's health while it is pushing.
- systemd: `READY=1`, status text and watchdog pings via `sd_notify` when the
  unit provides a notification socket; absent a socket the server runs
  unwatched and warns.
