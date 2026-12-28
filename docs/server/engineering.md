# Server — implementation contract

> **Status: NORMATIVE** · Scope: `pkg/server`, `cmd/sysmon/cmd_serve.go`, `serve_*.go`, `pkg/delta` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Design, TLS, headers and deadlines are in [architecture.md](architecture.md);
endpoints in [api.md](api.md). This page is the contract a change must keep.
The packages the server uses have their own contracts:
[configuration](../configuration/engineering.md),
[alerts](../alerts/engineering.md), [fleet](../fleet/engineering.md) and
[metrics](../prometheus-metrics/engineering.md).

## Exported surface

| Symbol | Contract |
|---|---|
| `server.New(mon, addr, assets) *Server` | Plain HTTP. `assets == nil` serves a status line at `/` and the API only |
| `server.NewWithConfig(cfg Config) (*Server, error)` | Everything else. Errors: `types.TLSConfigError`, `types.SecurityHeaderError`, `types.DecoratorInstalledError` |
| `server.Config` | `Monitor` (required), `Addr`, `Assets`, `TLS`, `Fleet`, `Config`, `Exporter`, `History`, `SecurityHeaders`, `TrustedProxies`, `Version`, `GitCommit`, `BuildDate`, `Alerts`. Every field except `Monitor` is optional |
| `server.TLS` | `CertFile`/`KeyFile` (both or neither), `Config *tls.Config` (cloned), `GetConfigForClient` (per handshake). The three compose, and all are [served at TLS 1.3 only](architecture.md#tls-13-only) |
| `(*Server).Listen() (net.Addr, error)` | Binds and returns the bound address (port 0 resolves here) |
| `(*Server).Start() error` | Serves on the bound listener, binding first when `Listen` was not called, over TLS when configured; blocks. A clean shutdown returns nil |
| `(*Server).Stop(ctx) error` | Graceful shutdown within `ctx`. Also releases a listener that was bound and never served |
| `(*Server).UsesTLS() bool`, `Addr() string` | Scheme and bound address (`""` before bind) |
| `(*Server).ServeHTTP` | The server is an `http.Handler`, so an embedder can mount it and terminate TLS itself |
| `server.DefaultSecurityHeaders()` | A fresh copy of the default header set |
| `server.NewDeltaStream(mon, log) *DeltaStream` | The delta protocol without HTTP; nothing runs until `Run`. See [Delta streaming](architecture.md#delta-streaming) |
| `(*DeltaStream).Run(ctx, emit)` | Subscribes and passes each frame to `emit`; blocks until `ctx` is cancelled or the monitor stops. A nil `emit` returns at once |
| `(*DeltaStream).Shutdown()` | Stops the publishing loop and releases every subscriber |
| `server.Emit` | `func(name string, payload []byte)`: `name` is `full` or `delta`, `payload` the encoded JSON envelope |

A worked example of embedding the server is under
[Embedding](#embedding).

### Delta package

`pkg/delta` compares two snapshots and describes the difference as a patch. The
format is in [The patch format](architecture.md#the-patch-format).

| Name | Contract |
|---|---|
| `Tree`, `Decode` | A decoded JSON value, and the function that reads one. Numbers keep their original text, so a large counter loses no precision |
| `Diff(before, after) (*Patch, error)` | Returns the patch that turns one tree into the other, or nil when they are equal |
| `Apply(tree, patch) (Tree, error)` | Returns the patched tree and leaves its input unchanged. A nil patch returns the input. A patch that does not fit is an `ApplyError`, never a partly patched tree; start again from a whole snapshot |
| `Encode(patch) ([]byte, error)` | Renders a patch as the JSON sent to clients |
| `Patch`, `KeyedPatch` | One node of a patch, and the patch of an array whose elements have an identity |
| `ArrayKeys()` | A copy of the table that names the identity field of each such array |

Failures are typed: `DecodeError`, `EncodeError` and `ApplyError`.

### Supervision packages

`sysmon serve` uses these three packages, and an embedding program can use them
the same way.

| Symbol | Contract |
|---|---|
| `memlimit.Detect(root, getenv) (Limits, error)` | Reads this process's cgroup v2 `memory.high` and `memory.max`, the tightest on the path to the cgroup root. `Limits.Applied` is 90% of `memory.high`, or of `memory.max` when no usable `memory.high` is set. A set `GOMEMLIMIT` wins: `Source` names it and `Applied` is 0. No cgroup v2, or no ceiling, is an empty `Limits` and no error; a file that cannot be read or parsed is `types.CgroupReadError` or `types.CgroupParseError` |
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
| Unusable TLS configuration, including one whose `MaxVersion` is below TLS 1.3 | Construction fails with `types.TLSConfigError`; the process does not start |
| A client that does not offer TLS 1.3 | The handshake ends with a `protocol_version` alert, and `types.TLSVersionError` is logged |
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
under [TLS](architecture.md#tls). None of them can lower the version below
TLS 1.3. `srv.UsesTLS()` reports whether the server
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
| `make build-frontend` | Frontend assets only: checks that the generated TypeScript is current, runs `npm ci` when the install is out of date, then type-checks and builds |
| `make dev` | Wails dev mode, with hot reload |
| `make test` | The unit suite in every build shape, under `-race` |
| `make test-<pkg>`, `coverage-<pkg>`, `integration-test-<pkg>`, `bench-<pkg>` | One package; see [Coverage](../testing/engineering.md#coverage) |
| `make test-fips` | The unit suite in FIPS mode |
| `make test-extensions` | The panel extensions' unit tests, under Node.js |
| `make coverage` | Every package against the 90% floor |
| `make integration-test` | The full suite in the devcontainer (`build/docker/devcontainer`); needs Docker |
| `make test-e2e` | Playwright, against a real browser. `cmd/sysmon/frontend/tests/subpath.spec.ts` checks the [sub-path](user.md#under-a-sub-path) layout through a real path-stripping proxy |
| `make tools` | Installs any analysis tool not at its Makefile pin |
| `make lint` | gofmt, `go vet` and golangci-lint in every build shape, actionlint, and the repository's `check-*` gates, among them the version pins, the frontend lockfile's registry and the Playwright spec type-check |
| `make check-latest` | Online: fails when any pin is behind its latest stable release; see [Toolchain](../testing/architecture.md#toolchain) |
| `make fmt` | Rewrites files with gofmt |
| `make check-bundle-current` | Fails when the committed dashboard bundle is not what the source builds |
| `make gosec` | Security analysis in every build shape |
| `make vulncheck` | govulncheck across dependencies and the standard library |
| `make audit` | `npm audit` on the frontend |
| `make ci` | The whole local gate, from the targets the CI workflow calls |
| `make ci-fast` | The same, without containers and browsers |
| `make install-extension-cinnamon` | Installs the panel applet |
| `make clean` | Removes build artifacts, `node_modules` and the frontend bundle in `cmd/sysmon/frontend/dist`, which is committed: restore it with `make build-frontend` |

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
  unit provides a notification socket. Without one the server runs unwatched
  and logs no warning. A socket it cannot open is logged as a warning, and the
  server runs unwatched.
