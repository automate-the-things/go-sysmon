# Alerts — implementation contract

> **Status: NORMATIVE** · Scope: `pkg/alert` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

What each rule means to an operator, its threshold and its defaults are in the
[user guide](user.md#rules). This page is the contract of the package that
evaluates them.

## Exported surface

| Symbol | Contract |
|---|---|
| `New() *Evaluator` | Returns an evaluator with no state |
| `Evaluator` | Holds the state that spans snapshots. Safe for concurrent use |
| `(*Evaluator).Evaluate(cfg config.Alerts, snap *types.Snapshot, now time.Time) []types.Alert` | Applies every rule to one snapshot and returns the firing alerts, standing ones included. A nil snapshot returns nil and changes no state |
| `(*Evaluator).Raise(rule, severity, category, resource, message, value, threshold)` | Sets a standing alert: a condition decided outside a snapshot. It replaces any standing alert of the same rule |
| `(*Evaluator).Clear(rule)` | Removes the standing alert of that rule |
| `RAIDNotOperational(state string) bool` | Reports whether an array state means it serves no I/O: `inactive`, `suspended`, `clear`, `broken` or empty. The fleet summary uses the same function |
| `Rule*` constants | The rule names. They appear in alert IDs and in the metrics |
| `CategoryHost` | The Host tab's category, for callers of `Raise` |

`sysmon serve` creates one evaluator and passes it to the server as
`server.Config.Alerts`. A server given none creates its own. The server calls
`Evaluate` once per reading, with the snapshot's timestamp as `now`. A
configuration reload does not evaluate the current reading again.

`Raise` has one production caller: the history cadence check in `cmd/sysmon`,
which raises `history_cadence_unchartable`.

## Invariants

### Identity and lifetime

- **ID.** An alert's ID is `rule`, or `rule:resource` when it has a resource.
  It stays the same while the condition holds.
- **Since.** `Since` is the time of the evaluation that first saw the
  condition. It is forgotten when the alert clears, so a condition that returns
  gets a new `Since`.
- **One standing alert per rule.** A second `Raise` for a rule replaces the
  first, even for a different resource. A standing alert is in the result of
  every `Evaluate` until it is cleared. `Raise` publishes nothing itself.
- **No hold time.** Except for `swap_high`, an alert appears on the first
  evaluation that meets its condition and goes on the first that does not. A
  value moving around its threshold raises and clears each time.
- **Only what the snapshot carries.** A device missing from a snapshot raises
  nothing, and its alerts clear. The evaluator does not tell "recovered" from
  "no longer reported".
- **Order.** Critical first, then warning, then info; by ID within a severity.
  With no alerts the result is a nil slice.

### Thresholds

- Zero or less turns a threshold off. A rule with a warning and a critical
  threshold loses only the severity that is turned off.
- When both severities are met, only the critical alert is raised.
- An override applies when its `resource` equals the evaluated name exactly.
  Only its fields above 0 replace the global value. When several match, a later
  one wins field by field.
- Overrides reach disks and RAID members. Network, GPU, container, CPU and
  memory rules use the global thresholds.
- An override that matches no resource has no effect and is not reported.

### Storage

- `raid_not_active`, `raid_degraded` and `raid_resync` exclude each other, in
  that order. `raid_mismatch` is independent of them.
- A RAID member's resource is `<volume>/<enclosure>:<slot>`. Its overrides are
  looked up under that name, not under the volume's.
- `smart_unreadable` is raised for a RAID member only after that member has
  answered once in this process.
- `disk_temp` needs a temperature above 0, because 0 means not read.
- `nvme_spare_low` and `nvme_wear_high` need a device name starting with `nvme`
  and SMART enabled. There a spare of 0 is a real reading and fires.
- `disk_full` tests one figure per block device: used over total, summed over
  its mounted filesystems. A small full filesystem beside a large empty one on
  the same device does not raise it. The resource is the device name, not the
  mount point.

### Drive slots

- The resource is the slot ID. A fault or a critical health state is critical.
  A predicted failure or a warning health state is a warning.
- Whether a drive is present is not considered.

### CPU and memory

- `cpu_temp` uses the hottest core. `cpu_high` uses the mean over the cores that
  were measured.
- `cpu_throttle` has no threshold. It counts the CPUs whose throttle counters
  rose since the previous evaluation.
- `swap_high` needs two consecutive intervals at or over the rate. A counter
  that goes backwards, an unavailable counter or a disabled threshold starts the
  count again.
- `psi_full` is evaluated separately for CPU, memory and I/O. Each alert is
  filed under the tab of its resource.
- `load_high` is the one-minute load divided by the number of threads.

### Network

- Loopback interfaces are skipped.
- `iface_down` fires when an interface is administratively down and has an
  address. An interface that is set up but has no carrier does not raise it.
- `iface_util` compares the busier direction with the link speed. It is skipped
  when the speed is unknown.
- `iface_errors` adds errors and drops of both directions. A counter that goes
  backwards counts as no change. The baseline is rebuilt on every pass, so an
  interface that disappears and returns starts afresh.

### GPUs and containers

- A GPU's resource is `gpu<index>`. Its temperature must be above 0, and its
  memory total and power limit must be known, for the matching rule to apply.
- A container's resource is its short ID, or its name when it has none.
  `container_memory_high` needs a memory limit. `container_cpu_high` is a share
  of all the host's threads.

## Error semantics

No function in the package returns an error. A reading that is absent raises
no alert, except where a rule is about the absence: `smart_unreadable`,
`container_runtime_unreachable`, and `raid_not_active` for an array whose state is
empty.

Alert thresholds are not range-checked when the configuration loads. A negative
value acts as 0, and a percentage above 100 is accepted.

## Configuration

`Evaluate` takes the thresholds as an argument and keeps no copy. The server
passes `Manager.Current().Alerts` each time, so a reload applies at the next
collection, without a restart. A server with no configuration manager uses the built-in defaults. The
keys are in [Configuration](../configuration/user.md#every-key).

## Persistence

All state is in memory: first-seen times, counter baselines, the swap run, the
members that have answered, and standing alerts. A restart empties it, so:

- `Since` restarts for every condition that still holds.
- Rules that compare counters need a second snapshot. `swap_high` needs a third.
- `smart_unreadable` waits until the member answers again.

The throttle baselines and the record of members that answered are not pruned
while the process runs.

## Test strategy

| Command | What it does |
|---|---|
| `make test-alert` | Runs the package's tests once for each distinct build of it |
| `make coverage-alert` | Enforces the 90% unit coverage floor |
| `make integration-test-alert` | Runs the integration suite in the devcontainer ([Integration tests](../testing/engineering.md#integration-tests)). The package has an approved exception from the integration coverage floor, at 65.0%, because many rules need hardware or host states a container host does not have |

`alert_test.go` covers the rules, thresholds, overrides, `Since` and standing
alerts on built snapshots. `driveslot_test.go` covers the drive slots.
`test/integration/server/alerts_test.go` raises `memory_high` from a real host's
reading, clears it by a reload that turns the threshold off, and checks that
unusable alert settings stop the service. `test/integration/prom/cadence_test.go` covers the history
cadence alert.

### What has no automated coverage

No test in `pkg/alert` names `raid_resync`, `raid_mismatch`, `nvme_wear_high`,
`disk_util`, `cpu_temp` or `load_high`.

## Observability

The package logs nothing. Its result is published in:

- `alerts[]` in the snapshot
- `alerts[]` and the severity counts in the node summary, `/api/summary`, for
  critical and warning alerts only
- `sysmon_alert{rule,severity,resource,category}`, 1 for each firing alert
- `sysmon_alerts_firing{severity}`, a count for `critical` and `warning`. There
  is no series for `info`

The metrics are described in
[Prometheus metrics](../prometheus-metrics/user.md).
