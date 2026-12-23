# Server — implementation contract

> **Status: NORMATIVE** · Scope: `pkg/server`, `cmd/sysmon/cmd_serve.go`, `serve_*.go`, `pkg/config` · Last verified: 2026-12-23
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
| `server.NewDeltaStream(mon, log) *DeltaStream` | The delta protocol without HTTP; nothing runs until `Run`. See [delta-streaming.md](delta-streaming.md) |
| `(*DeltaStream).Run(ctx, emit)` | Subscribes and passes each frame to `emit`; blocks until `ctx` is cancelled or the monitor stops. A nil `emit` returns at once |
| `(*DeltaStream).Shutdown()` | Stops the publishing loop and releases every subscriber |
| `server.Emit` | `func(name string, payload []byte)`: `name` is `full` or `delta`, `payload` the encoded JSON envelope |

A worked example of embedding the server is in [embedding.md](embedding.md).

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

Precedence, highest first: command-line flag, `SYSMON_*` environment variable
(key path upper-cased with dots as underscores, e.g. `SYSMON_SERVER_ADDR`,
`SYSMON_ALERTS_DISK_FULL_PCT`), the YAML file (`/etc/go-sysmon/sysmon.yaml` or
`--config`; missing is not an error), built-in defaults (`config.Defaults()`).

| Key | Default | Applied |
|---|---|---|
| `server.addr` | `:8080` | restart |
| `server.interval_ms` | `1000` | live on reload |
| `server.tls_cert`, `server.tls_key` | *(none)* | restart |
| `server.trusted_proxies` | *(none)* | restart; see [deployment.md](deployment.md#trusted-proxies) |
| `server.watch` | `false` | restart; re-reads the file when it changes on disk; an empty file seen by the watcher is refused and the running configuration kept |
| `bmc.redfish_url` | *(none)* | restart; the BMC's `https` origin. Needs `bmc.username` and `bmc.password_file` |
| `bmc.username`, `bmc.password_file` | *(none)* | restart; the password is read from the file on each poll |
| `bmc.ca_file` | *(none)* | restart; the authority that verifies the BMC's certificate |
| `bmc.insecure_skip_verify` | `false` | restart; accepts any BMC certificate |
| `bmc.timeout_ms` | `10000` | restart; bounds each request to the BMC |
| `fleet.*`, `alerts.*`, `prometheus.*` | see [configuration.md](configuration.md) | per key; settings needing a restart are logged as deferred |

## Persistence

None in the server. History, when enabled, is written to an external
Prometheus-compatible store and queried back; see
[prometheus.md](prometheus.md).

## Test strategy

Unit tests (`pkg/server/*_test.go`, `cmd/sysmon/serve_*_test.go`) drive handlers
in-process (`httptest` and real loopback listeners), with the TLS pairs
generated in the test. `architecture_test.go` guards the import rule;
`served_snapshots_test.go` fails if two paths serve different snapshots;
`sseclient_test.go` exercises the stream. Run `make test-server` and
`make test-cmd-sysmon`; integration and Playwright:
`make integration-test-server`, `make test-e2e`
([testing/integration.md](../testing/integration.md)).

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
