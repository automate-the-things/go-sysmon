# Configuration — implementation contract

> **Status: NORMATIVE** · Scope: `pkg/config` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

The keys, their defaults and how to reload are in the [user guide](user.md).
This page is the contract of the package that loads, checks, publishes and
watches them.

## Exported surface

### Settings

| Symbol | Contract |
|---|---|
| `Config` | The decoded settings: `Server`, `Alerts`, `Fleet`, `Prometheus`, `BMC` |
| `Override`, `FleetTLS`, `Peer` | One alert override, the fleet's TLS settings, one peer |
| `Defaults` | The built-in defaults |
| `Fleet.PollInterval`, `Fleet.Timeout` | The setting as a duration. Loading has already replaced an unusable value |
| `Fleet.HeadroomTarget` | The target, or `DefaultHeadroomTarget` when the field is zero |
| `Prometheus.WriteEnabled`, `Prometheus.QueryEnabled`, `Prometheus.SampleInterval`, `Prometheus.FlushInterval`, `Prometheus.Timeout` | Whether each direction is configured, and its timings |
| `BMC.Timeout` | The timeout of a BMC request |
| `Config.LocalName` | This node's fleet name: the configured one, else the host name, else `local` |
| `Config.ValidateLocalName(local)` | Refuses a local name that breaks the naming rule or equals a peer's. Separate from loading, because loading must not depend on the machine |

### Loading and reloading

| Symbol | Contract |
|---|---|
| `NewLoader(path)` | A loader for one file. An empty path means `DefaultPath` |
| `Loader.SetFlag(key, value)` | Sets the top layer. Call it only for flags the user gave |
| `Loader.Load` | Merges the layers. Returns the settings and the source of each key |
| `Loader.Path`, `Loader.FileLoaded` | The file, and whether the last load found it |
| `NewManager(loader)` | Loads once and records the boot values. Runs no validators |
| `Manager.Current` | The published settings. Read-only |
| `Manager.Sources`, `Manager.Path` | A copy of the sources, and the file |
| `Manager.OnValidate(Validator)`, `Manager.Validate` | Register a check that can refuse settings, and run the registered checks on the configuration passed in. `sysmon serve` passes the current one at startup |
| `Manager.OnReload(Applier)` | Registers a function that pushes published settings into a component |
| `Manager.Reload` | Loads, checks, publishes and applies. Returns the changed keys that need a restart |
| `Manager.Watch(done, logger, onReload)` | Reloads when the file changes, until `done` closes |
| `Manager.View` | The settings view: every scalar key and peer, with its source |
| `Manager.BootOnly` | The keys that need a restart |

### Checks and constants

| Symbol | Contract |
|---|---|
| `ParseTrustedProxies` | Parses CIDR prefixes and masks them. A lone address is refused |
| `CheckHistoryCadence(c, lookback)` | Refuses intervals too long for history charts to draw. See [below](#history-cadence) |
| `ReservedLabelNames` | The names an external label may not use, sorted |
| `RedactPeerView` | Redacts a peer's settings view before it is relayed |
| `EnvPrefix`, `DefaultPath` | `SYSMON` and `/etc/go-sysmon/sysmon.yaml` |
| `MinIntervalMs`, `AllowedIntervalMs` | The lowest collection interval, and those the dashboard offers |
| `DefaultHeadroomTarget` | 0.8 |
| `ExporterTickMs`, `SlowestDashboardIntervalMs` | 1000 and 60000. Inputs of the history cadence check |
| `ValueConfigured`, `ValueNotSet` | What the view shows in place of a withheld value |

## Invariants

### Layers

- **Order.** Defaults, file, environment, flags; the later layer wins. The
  [user guide](user.md#settings-and-precedence) describes the naming.
- **Missing file.** A file that does not exist is not an error. A file that
  exists and cannot be read is.
- **Strict file.** An unknown key in the file is refused. A retired key gets its
  own error. An environment variable that matches no key is ignored without a
  message.
- **Empty is not set.** An empty environment variable is not a source.
- **Label case.** The names under `prometheus.external_labels` are read in lower
  case.
- **One loader at a time.** `Loader` is not safe for concurrent use. `Manager`
  serialises its own loads.

### Repaired and refused values

These are replaced by their default when they are not usable, and their source
becomes `default`: `server.interval_ms` at 0 or less, an empty `server.addr`,
`fleet.poll_interval_ms`, `fleet.timeout_ms`, `prometheus.sample_interval_ms`,
`prometheus.flush_interval_ms`, `prometheus.batch_size`,
`prometheus.timeout_ms` and `bmc.timeout_ms`.

Every other failed check refuses the whole configuration. Loading stops at the
first one, so a file with two mistakes reports one. Alert thresholds are not
range-checked ([Alerts](../alerts/engineering.md#error-semantics)).

### Publishing

- **One atomic swap.** Values and sources are published together and are never
  changed afterwards. To pair a value with its source use `View`. Separate
  calls to `Current` and `Sources` can straddle a reload.
- **Read each cycle.** A long-lived component calls `Current` every cycle and
  keeps no copy.

### Reload

One reload runs at a time, in this order:

1. Load the layers. The watcher also refuses an empty file here.
2. Find the changed keys that need a restart.
3. Run the validators on the new settings.
4. Put the boot values and sources back for the restart-only keys.
5. Publish.
6. Run every applier, in the order registered.

- An error in steps 1 to 3 leaves the running settings as they were.
- A failing applier does not stop the others and nothing is rolled back. The
  new values are already published and shown in the settings view.
- `Reload`, `Validate`, `OnValidate` and `OnReload` take the same lock. A
  validator or applier that calls one of them deadlocks.
- The restart-only keys are in one table, `bootSettings`. Both the comparison
  and the pinning use it. `fleet.tls.require_tls` is not in it and reloads.

`sysmon serve` registers a validator for the local name and, in builds with
Prometheus support, one for the history cadence. Its appliers run in this order:

1. Set the collection interval.
2. In builds with Prometheus support, ask for a background history cadence
   check.
3. Restamp the current reading with the node's name. This does not evaluate its
   alerts again.

### History cadence

`CheckHistoryCadence` does nothing unless remote write is configured. It adds
up the longest gap between two stored samples and compares it with the lookback
of the Prometheus server:

- This node: the sample interval rounded up to whole seconds, plus the larger
  of `server.interval_ms` and 60 s, plus `prometheus.timeout_ms`.
- Peers, when there are any: the larger of `fleet.poll_interval_ms` and 60 s,
  plus four times `fleet.timeout_ms`, plus `prometheus.timeout_ms`.

It is not part of loading, because it needs an answer from that server.

### Settings view

- Scalar keys come in a fixed order, then peers by name as
  `fleet.peers.<name>`.
- The withheld keys are listed once, in `withheld` in `pkg/config/keys.go`. What
  that means for a reader is in the
  [user guide](user.md#what-the-settings-view-withholds).
- `alerts.overrides` and `prometheus.external_labels` are not in the view.
- A new scalar key goes into `scalarKeys`, `defaultMap` and `raw`. It also goes
  into `withheld` or `bootSettings` when it is private or restart-only.

### File watcher

The watcher uses inotify. It follows the path link by link and watches the
directory of each link and of the file. What triggers a reload, and when, is in
the [user guide](user.md#what-the-file-watcher-reloads-and-when).

- `Watch` returns once the watch is set up, or with a `ConfigWatchError`.
- A reload starts 250 ms after the last completed change.
- A file held open for writing with no change for 30 s is logged as a warning.
- If the configuration directory disappears or reading events fails, the watcher
  logs a warning and stops. The service keeps its settings.

## Error semantics

All are pointer types in `pkg/config/errors.go`.

| Error | Meaning |
|---|---|
| `ConfigUnreadableError` | The file's state could not be read |
| `ConfigParseError` | The file could not be read, is not valid YAML or has an unknown key; or a value from any layer has the wrong type |
| `ConfigEmptyError` | The watcher found an empty file |
| `ConfigWatchError` | The watch could not be set up |
| `RetiredConfigKeyError` | The file uses a key that was removed |
| `IntervalBelowFloorError` | `server.interval_ms` is above 0 and below `MinIntervalMs` |
| `HeadroomTargetError` | The headroom target is not above 0 and at most 1 |
| `TrustedProxyError` | A trusted proxy is not a CIDR prefix |
| `PeerUnnamedError` | A peer has no name. `Position` counts from 1 |
| `PeerNameError`, `DuplicatePeerError` | A peer's name breaks the naming rule, or is used twice |
| `PeerURLError`, `PeerCredentialsError` | A peer's URL is not an absolute http or https URL, or carries credentials |
| `LocalNameError`, `PeerIsLocalNameError` | This node's name breaks the naming rule, or a peer has it |
| `PrometheusURLError`, `PrometheusCredentialsError` | A Prometheus URL is unusable, or carries credentials |
| `PrometheusLabelError` | An external label's name is malformed or reserved |
| `BMCURLError`, `BMCCredentialsError` | The BMC settings are incomplete or not https, or the URL carries credentials |
| `HistoryCadenceError` | The intervals add up to more than the lookback |
| `ApplyError` | One or more appliers failed. `Reasons` has their messages; it wraps nothing |

`ConfigParseError`, `ConfigUnreadableError`, `ConfigWatchError`,
`PeerNameError`, `LocalNameError` and `TrustedProxyError` unwrap to their cause.

`ApplyError` is the only reload error that comes after the new settings are
published. `Reload` still returns the restart-only keys with it.

## Persistence

The package writes no file. The settings view is read-only, and a restart loads
the layers again.

## Test strategy

| Command | What it does |
|---|---|
| `make test-config` | Runs the package's tests once for each distinct build of it |
| `make coverage-config` | Enforces the 90% coverage floor |
| `make integration-test-config` | Runs the integration suite in the devcontainer ([Integration tests](../testing/engineering.md#integration-tests)) |

- `TestLoad_ShippedExampleLoads` loads the example file that ships with the
  service.
- `TestView_NeverPairsValuesFromDifferentGenerations` and
  `TestManagerReload_ConcurrentReloadsStayConsistent` cover publishing under
  concurrent reloads.
- The `watch*`, `chain` and `inotify` tests cover the watcher.
- `test/integration/config` drives a running service through the layers, a
  reload by signal, a reload by file change, and refused files.
- Tests in other packages hold values copied here to their originals:
  `pkg/metrics` the reserved label names, `pkg/prom` `ExporterTickMs` and
  `pkg/server` `SlowestDashboardIntervalMs`.

## Observability

`Manager.Reload` logs nothing; its caller does. The watcher logs to the logger
passed to `Watch`:

| Level | Message |
|---|---|
| Info | `config: reloaded from disk` |
| Warn | `config: reload failed, keeping previous settings` |
| Warn | `config: reload applied, but some settings were rejected` |
| Warn | `config: file is still open for writing and has not changed; reload waits until it is closed` |
| Warn | `config: the config directory is gone, changes are no longer watched` |
| Warn | `config: watching the config file failed, changes are no longer reloaded` |
| Warn | `config: cannot watch a directory the config path resolves through, changes there are not seen` |
| Debug | `config: file is being written, reload waits until it is closed` |
| Debug | `config: stopped watching the config file` |
| Debug | `config: closing the watch` |

`sysmon serve` adds `config: reloaded on SIGHUP`,
`config: SIGHUP reload failed, keeping previous settings`,
`config: reload applied, but some settings were rejected` after a signal,
`config: these settings need a restart to take effect` and, when `Watch` fails
at start, `config: cannot watch the config file`. The service then runs without
the watcher.
