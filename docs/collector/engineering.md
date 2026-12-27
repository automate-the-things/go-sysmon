# Collector — implementation contract

> **Status: NORMATIVE** · Scope: `pkg/collector` · Last verified: 2026-12-27
> Conflicts with this document are defects. Fix them here first.

What is read from where, and why, is in [architecture](architecture.md). This
page is the contract.

## Exported surface

| Symbol | Contract |
|---|---|
| `Collector` | `Collect() error` — implemented by each sub-collector (`HostCollector`, `CPUCollector`, `NPUCollector`, `MemoryCollector`, `DiskCollector`, `NetworkCollector`, `ProcessCollector`, `LoadCollector`, `SensorCollector`, `VirtCollector`, `RuntimeCollector`, `RuntimeDiskCollector`, `DriveSlotCollector`); `GPUCollector.Collect(ctx)` takes a context |
| `NewSystemCollector(logger *slog.Logger) *SystemCollector` | Builds every sub-collector. A nil logger means `slog.Default()`. Tiering is on |
| `(*SystemCollector).Snapshot(ctx) (types.Snapshot, error)` | Runs the collectors due this tick and assembles one `types.Snapshot` |
| `(*SystemCollector).SetTiering(bool)` | Off runs every collector on every call (CLI `--refresh`, one-shot) |
| `(*SystemCollector).WaitForRuntimeDiskUsage(ctx) error` | Waits for the container runtime's disk-usage query; see [below](#waiting-for-the-runtimes-disk-usage) |
| `(*SystemCollector).ConfigureDriveSlots(DriveSlotConfig) error` | Points the drive-slot collector at the node's BMC. Until it is called, only in-band IPMI (`DefaultIPMIDevice`) is read. `sysmon serve` is the only caller |
| `(*SystemCollector).WaitDriveSlots(ctx) error` | Blocks until the drive-slot poll in flight ends, at most `driveSlotPollTimeout` |

The monitor reaches the collector only through its `Snapshotter` interface
([monitor/engineering.md](../monitor/engineering.md)).

## Invariants

- **Tiers.** `host`, `cpu`, `memory`, `network`, `load`, virtualization
  detection and the drive slots run every tick; the drive slots poll at most
  once a minute. `gpu`, `process`, `sensor`, `virt` and the free space on the
  runtime's data root run every 5th tick. `disk`, `npu` and the runtime
  inventory (`runtime`) run every 30th; the runtime's disk-usage query, which
  supplies the images and their sizes, starts at most once every 5 minutes. The
  first snapshot runs everything.
  Skipped sub-collectors keep serving their last result, held in atomic
  pointers, so the snapshot is complete but not always new.
- **Failure isolation.** A sub-collector error is logged as `collector warning`
  with the collector's name and the snapshot is still assembled from what
  succeeded.
- **Cancellation.** The context is checked between sub-collectors. A cancelled
  one returns a snapshot that holds only its `timestamp`, and a
  `types.CollectorError{Collector: "system"}`.
- **Read-only.** Nothing is installed, written, bound or loaded on the host.
  A reading that is unavailable (a DIMM sensor driver not bound, SMART
  refused) is reported as unavailable, not as zero.
- **BMC access is read-only.** Redfish requests are GET only. IPMI requests go
  through one function that refuses any command outside its three-command list.
- **Only `RuntimeCollector` opens a container runtime socket.** It uses the
  first socket the process can open; there is no switch.
- **SMART transports.** An ATA drive's SMART data is read with
  `HDIO_DRIVE_CMD`, then with SG_IO ATA PASS-THROUGH(16). ATA IDENTIFY DEVICE,
  which asks whether a drive has SMART at all, uses SG_IO only. The privileges
  are in [architecture](architecture.md#privileges-by-transport).
- Rates are derived from counters between two readings; the first reading has
  none and reports 0. For a CPU core, `UsageAvailable` is false whenever its
  usage was not measured, so that 0 is not taken for an idle core.

## Error semantics

Errors are typed values: `CollectorError` from `pkg/types`, and the per-source
errors declared in this package. Sub-collector errors are logged and not propagated beyond the snapshot
assembly, except the cancellation case above.

### Waiting for the runtime's disk usage

`RuntimeCollector.WaitForDiskUsage` never polls. Each query carries a completion
channel that the query's goroutine closes once it has stored the result or
recorded the failure. Waiters block on that channel and on their context:

| State when called | Returns |
|---|---|
| A result is already stored | `nil` at once, even while a refresh runs |
| No query has ever started (no runtime, or nothing collected yet) | `nil` at once, since no result can arrive |
| A query succeeds | `nil` as the result lands |
| A query fails | that query's runtime `CollectorError`, as it fails |
| The context ends first | a runtime `CollectorError` wrapping `ctx.Err()` |

Every concurrent waiter is released together. A later refresh gets its own
channel, so a waiter never gets an earlier query's outcome. `sysmon images`
reports a failed query as an error rather than printing zero-sized images.

## Configuration

The package reads no go-sysmon configuration file or flag itself. The `bmc.*`
keys reach it through `ConfigureDriveSlots`
([drive slots](architecture.md#configuration)). Otherwise behaviour is selected
by build tags and by the privileges of the process.

### Build tags

| Tag | Effect |
|---|---|
| `nvml` | Compiles the NVML reader. Without it `gpu_nonvml.go` stands in ([why](architecture.md#nvidia-gpus-and-the-nvml-build-tag)) |
| `nomegaraid` | Compiles `megaraid_unsupported.go` in place of the MegaRAID passthrough, on a target that supports the passthrough |

The MegaRAID passthrough is built only for
`linux && (amd64 || arm64) && !nomegaraid`. The `nomegaraid` tag exists so that the stub for every other target is compiled,
vetted, linted and tested: checking which files a target *selects* is not the
same as compiling them. No shipped build sets it.

Anything shared between the two paths belongs in an untagged file.
`megaraid_config.go` holds the pure decoders, the error types they raise, and
the mapping onto `RAIDInfo` for that reason.

The full list of builds is in
[Build shapes](../testing/architecture.md#build-shapes).

## Test strategy

Unit tests run against fixtures under `pkg/collector/testdata` and in-package
test doubles, so they need no hardware, privilege or runtime socket.

| Command | What it does |
|---|---|
| `make test-collector` | Runs the package's tests in every build shape |
| `make coverage-collector` | Enforces the 90% coverage floor |
| `make bench-collector` | Runs the benchmarks against the real host |
| `make integration-test-collector` | Runs the integration suite in the devcontainer ([Integration tests](../testing/engineering.md#integration-tests)) |

### What has no automated coverage

The MegaRAID ioctl path cannot run in CI: it needs the hardware. What **is**
covered by tests is everything either side of it — the packet layout against the
offsets a C compiler produced from the driver's structures, the controller
configuration decoder against **a real 1120-byte controller reply**, the SCSI
log page and INQUIRY decoders, and the mapping onto `RAIDInfo`. The ioctl itself
is verified only by running the built binary on a host with the controller, as
the service's own user; a green test suite does not exercise that path.

The gopsutil boot-time cache is not testable either: gopsutil has a setter and no
getter. `make bench-collector` is the guard.

## Observability

`slog` records from the logger passed to `NewSystemCollector`, notably the
`collector warning` event above.
