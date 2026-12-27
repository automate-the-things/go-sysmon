# Types — implementation contract

> **Status: NORMATIVE** · Scope: the wire contract of `pkg/types`, and where each group of types lives · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

`pkg/types` holds every structure the rest of the project shares. The collector
fills them, the monitor passes them around, the server encodes them and the
dashboard decodes them. The package imports no other package of the project, so
any of them can import it.

**The fields of each type are documented in the source**, next to their
declarations in `pkg/types/types.go` and `pkg/types/errors.go`:

```bash
go doc github.com/jeremyhahn/go-sysmon/pkg/types.DiskInfo
```

This page states the rules that hold across all of them.

## Generated TypeScript

The dashboard's TypeScript is generated from these declarations. After changing
a struct, run `make generate` and commit the result; `make lint` fails
otherwise. Do not edit either file:

| File | What it is |
|---|---|
| `cmd/sysmon/frontend/src/lib/types.generated.ts` | The interfaces the page reads snapshots with |
| `cmd/sysmon/frontend/src/lib/schema.generated.ts` | The runtime schema each arriving frame is validated against |

[GUI architecture](../gui/architecture.md#wire-types-and-frame-validation)
describes how the schema is used and how strict it is.

`make generate` runs `cmd/tsgen` with its defaults:

| Flag | Default | Meaning |
|---|---|---|
| `-source` | `pkg/types/types.go` | Go file to read |
| `-out` | `cmd/sysmon/frontend/src/lib` | Directory to write both files to |

Both paths are relative to the directory you run it from.
`make check-generated` writes to a temporary directory with `-out` and compares
the result with the committed files. The command exits `0` when the files are
written, `1` when generation fails, and `2` for a bad command line.

## The wire contract

### Names

JSON names are `snake_case` and come from each field's `json` tag. A field that
is not in the JSON at all is absent. For most fields that is a different answer
from zero; a few counts and flags in the fleet and container runtime types, such
as `aggregates`, `name_conflicts` and `images_filtered`, are left out when they
are zero or false. See [Absent, zero and unknown](#absent-zero-and-unknown).

### Closed sets of strings

A field whose legal values are a closed set is a named Go type with typed
constants, and its TypeScript union is generated from those constants. Never
declare such a field as a plain `string`: the generator cannot see a set that no
type names.

| Type | Values |
|---|---|
| `Severity` | `info`, `warning`, `critical` |
| `NodeStatus` | `healthy`, `warning`, `critical`, `unreachable` |
| `SummarySource` | `local`, `summary`, `index`, `snapshot` |
| `BuildMatch`, `NameMatch` | `same`, `different`, `unknown` |
| `PeerHistoryState` | `recorded`, `refused`, `unverified` |
| `TempSource` | `cpu`, `drive`, `gpu`, `npu` |
| `ConfigSource` | `default`, `config file`, `env`, `flag`, `runtime` |
| `HistoryUnit` | `percent`, `bytes`, `bytes_per_second`, `celsius`, `watts`, `count` |
| `Presence` | `present`, `absent`, `unknown` |
| `SMARTStatus` | see [DiskInfo](#diskinfo) |
| `DriveSlotSource`, `DriveSlotHealth` | see [drive slots](../collector/architecture.md#drive-slots) |

### Units

The name carries the unit: `_bytes`, `_mib`, `_percent`, `_mhz`, `_celsius` and
`_c`, `_joules`, `_w` (watts), `_v` (volts), `_dbm`, `_ns`, `_us` and `_usec`
(microseconds), `_ms`, `_sec` and `_seconds`, `_minutes`, `_hours`, `_mts`
(megatransfers per second). A field ending in `_rate` is per second. A
percentage normally runs from 0 to 100, but some can pass those limits. The
`cpu_percent` of a container, a virtual machine or a process is a percentage of
one core and can exceed 100. An NVMe drive used past its rated endurance can
report a `wear_level_percent` above 100, and its `life_remaining_percent` is
then below 0. Times are RFC 3339 strings, except the Unix times in the table.
These fields need more than their name:

| Field | Unit |
|---|---|
| `host.uptime` | seconds |
| `host.boot_time` | Unix timestamp in seconds |
| `virtualization.runtime.images[].created_unix` | Unix timestamp in seconds |
| `start_ms`, `end_ms` and each point's `t` in a history response | Unix timestamp in milliseconds |
| `cpus[].cache_size` | kilobytes |
| `memory.swap_in_pages`, `memory.swap_out_pages` | pages since boot; multiply by `memory.page_size_bytes` |
| `memory.dimms[]` voltages and `temperature` | volts, degrees Celsius |
| `gpus[].temperature_gpu`, `gpus[].temperature_memory` | degrees Celsius |
| `gpus[].pcie_rx_mbps`, `gpus[].pcie_tx_mbps` | megabytes per second |
| `networks[].speed_mbps`, and the wireless bitrates | megabits per second |
| `sensors.psi.*.some_total`, `sensors.psi.*.full_total` | microseconds stalled since boot |
| `disks[].data_units_read`, `disks[].data_units_written` | NVMe data units of 512,000 bytes |
| `virtualization.containers[].cpu_pressure`, `memory_pressure`, `io_pressure` | percentage of the last 10 seconds in which work was delayed |
| `virtualization.vms[].cpu_pressure`, `io_pressure` | percentage of the last 10 seconds in which work was delayed |

### Lists are never null

No slice reaches the wire as `null`: a host with none of something sends `[]`.
`reasons` in a fleet index entry is instead left out when it is empty. A nil Go
slice would encode as `null`, and the dashboard calls `.map` and `.length` on
these lists.

`types.ReplaceNilSlices` does it. It walks a value by reflection and replaces
every nil slice it reaches through structs, pointers, slices and arrays, so a
new list field is covered without being listed anywhere. It runs once a value is
finished and before it is shared:

| Where | Covers |
|---|---|
| `collector.SystemCollector.Snapshot` | every snapshot, served or printed by the CLI |
| the monitor, before it publishes | anything a `Snapshotter` returns, with its alerts attached |
| `fleet`, as a peer's response is decoded and when it composes its own view | a peer that sends `null`; the fleet view |
| the server's `writeJSON` | every REST response built per request |

It writes only to nil slices, so a later pass over shared data only reads it.

It does not enter maps, interfaces or unexported embedded structs, so no
payload may hold one. `TestWirePayloads_HoldNothingTheWalkCannotEnter` fails if
one does, and `TestReplaceNilSlices_NoListInAnyPayloadEncodesAsNull` fails if a
list in any payload encodes as `null`.

### Absent, zero and unknown

A zero is a reading unless the type says otherwise. A value that was not
measured is marked in one of four ways, and a consumer must check the marker
before it uses the value:

- **A flag beside the value**, with `available`, `reported` or `observable` in
  its name. When the flag is false the values it covers mean unknown, not idle
  or empty.
- **An absent field.** The field is not in the JSON.
- **An empty string** where the type says that empty means unknown.
- **A zero** where the field's comment says that zero means unknown, such as a
  fleet node's `cpu_count` and `memory_total_bytes`.

| Flag | Covers |
|---|---|
| `cpus[].usage_available` | `usage_percent`. `types.MeanCPUUsage` leaves such a core out of the mean |
| `cpus[].cur_mhz_available` | `cur_mhz`, `cur_mhz_source` |
| `memory.swap_counters_available` | `swap_in_pages`, `swap_out_pages` |
| `networks[].rates_available` | `bytes_sent_rate`, `bytes_recv_rate` |
| `networks[].routes_available` | the gateway and default-route fields |
| `networks[].wireless.frequency_available`, `bitrate_available` | the frequency and channel; the bitrates |
| `sensors.psi.available` | true only when `cpu`, `memory` and `io` were all read; each has its own `available` |
| `drive_slots.available` | `slots`; when it is false, `reason` says why |
| `drive_slots.slots[].media_life_reported` | `media_life_left_percent` |
| `virtualization.runtime.available` | the runtime's images, volumes and container counts |
| `virtualization.capability.containers_observable`, `vms_observable` | `containers`; `vms` |
| a fleet node's `cpu_available`, `swap_rate_available`, `containers_observable`, `power_reported`, `net_reported` | its CPU usage; swap rates; container figures; `power_w`; network rates |
| a fleet node's `headroom.cpu_reported`, `memory_reported` | `cpu_cores_free_at_target`; `memory_bytes_free` |

| Absent field | Meaning |
|---|---|
| `git_commit`, `build_date`, `node_name` | the node did not state it |
| `memory.arc_bytes`, `arc_min_bytes`, `arc_reclaimable_bytes` | no ZFS, or its statistics could not be read or parsed |
| `memory.breakdown` | the node did not compute it |
| `disks[].raid` | no array was detected: the device is not one, or is a hardware volume whose controller could not be read |
| `networks[].wireless` | the interface is not wireless, or the kernel lists no radio statistics for it |

| Empty string | Meaning |
|---|---|
| `disks[].smart_status` | no claim; never show it as healthy |
| `virtualization.runtime_disk.path` | the runtime's disk was not measured |
| `disks[].raid.sync_action` | not reported; the sync progress, mismatch, failed and spare counts then mean nothing |

A peer on another version can omit any field it does not know. Read a missing
`Presence` as `unknown`.

## Snapshot

The top-level structure. One per collection.

| Field | Type | Holds |
|---|---|---|
| `timestamp` | `time.Time` | When the snapshot was taken |
| `host` | `HostInfo` | Hostname, distribution, kernel, uptime, board and BIOS |
| `cpu_summary` | `CPUSummary` | CPU topology and frequency range |
| `cpus` | `[]CPUInfo` | One entry per logical processor |
| `gpus` | `[]GPUInfo` | One entry per GPU |
| `npus` | `[]NPUInfo` | One entry per NPU |
| `memory` | `MemoryInfo` | RAM, swap and DIMMs |
| `disks` | `[]DiskInfo` | One entry per disk, with usage, I/O and SMART health |
| `drive_slots` | `DriveSlots` | The drive bays and what is in them |
| `networks` | `[]NetworkInfo` | One entry per interface |
| `load_avg` | `LoadAverage` | 1, 5 and 15 minute load averages |
| `processes` | `ProcessSummary` | Process counts and the top processes |
| `sensors` | `SensorData` | Temperatures, voltages, power, fans and pressure |
| `virtualization` | `VirtInfo` | Containers, images and virtual machines |
| `version` | `string` | The version of the node's build |
| `git_commit` | `string` | The commit it was built from |
| `build_date` | `string` | When it was built |
| `node_name` | `string` | The node's configured name |
| `alerts` | `[]Alert` | The alerts firing on this snapshot |

## The types by group

| Group | Types |
|---|---|
| Host and CPU | `HostInfo`, `CPUSummary`, `CPUInfo`, `LoadAverage` |
| Memory | `MemoryInfo`, `MemoryBreakdown`, `DIMMInfo` |
| Storage | `DiskInfo`, `PartitionInfo`, `SMARTAttr`, `RAIDInfo`, `RAIDMember`, `DiskMember`, `DriveSlots`, `DriveSlot` |
| Accelerators | `GPUInfo`, `GPUProcess`, `NPUInfo`, `NPUEngine`, `NPUClient` |
| Network | `NetworkInfo`, `AddressInfo`, `WirelessInfo` |
| Processes | `ProcessSummary`, `ProcessDetail` |
| Sensors | `SensorData`, `CoreTemp`, `CoreVoltage`, `PackagePower`, `ThrottleInfo`, `ThermalZone`, `FanInfo`, `PSIData`, `PSIResource` |
| Virtualization | `VirtInfo`, `StackDetection`, `StackEvidence`, `VirtCapability`, `RuntimeInfo`, `RuntimeDisk`, `ImageInfo`, `ContainerInfo`, `VMInfo` |
| Alerts | `Alert` |
| Fleet nodes | `PeerSnapshot`, `NodeSummary`, `FleetNode`, `NodeHeadroom`, `NodeAttention`, `PeerHistory` |
| Fleet view | `Fleet`, `FleetPage`, `FleetNodes`, `FleetIndexEntry`, `FleetSubtree` |
| Fleet totals | `FleetRollup`, `FleetExtreme`, `FleetSum`, `FleetTotal`, `FleetCapacity`, `FleetHeadroom`, `FleetNet`, `FleetHealth`, `FleetBuild` |
| Configuration | `ConfigView`, `ConfigEntry` |
| History | `HistoryCatalog`, `HistoryMetric`, `History`, `HistorySeries`, `HistoryPoint` |

The rules below are the ones a consumer gets wrong from the field names alone.

### MemoryInfo

- `available_bytes` is memory that can be had without swapping: the kernel's
  `MemAvailable` plus, on a ZFS host, the reclaimable ARC.
  `kernel_available_bytes` is `MemAvailable` as read.
- `used_bytes` is `total_bytes - available_bytes`.
- `breakdown` is total RAM as segments that count each byte once.
  `MemoryInfo.ComputeBreakdown` is the only formula for it.
- `swap_used_bytes` says how much swap holds pages, not whether the host is
  swapping. For that, take the difference of two readings of `swap_in_pages`
  and `swap_out_pages`.

[Prometheus metrics](../prometheus-metrics/user.md) lists the metrics these
become.

### DiskInfo

`smart_enabled` says a reading was obtained and `smart_healthy` says it was
good. `smart_status` says why there is no reading, and `smart_reason` puts it in
a sentence:

| `smart_status` | Meaning |
|---|---|
| `""` | Not classified: no claim |
| `not_applicable` | A virtual block device; there is no medium to ask |
| `behind_controller` | Served by a hardware RAID controller, and did not answer SMART directly |
| `unsupported` | The device answered that it implements no SMART |
| `unreadable` | The device should answer and did not; `smart_reason` says what stopped it |
| `ok`, `failing` | A reading |

`members` holds the physical drives behind a hardware RAID controller
(`DiskMember`). Each drive's bay is the pair `enclosure` and `slot`; there is no
field called `bay`. `online` is the controller's verdict on the drive, which is
separate from whether the drive answers a health command. Only `serial`
identifies the same drive across reboots.

`RAIDMember` is a different type: it names a block device that is a component of
an md array.

### PSIResource

`some_avg*` is the percentage of time in which at least one task was stalled,
and `full_avg*` the percentage in which every runnable task was. `available` is
false when the file could not be read or did not parse. The `full` line is
required for `memory` and `io` and optional for `cpu`; without it the `cpu`
`full_*` fields are zero and the resource is still available.

### VirtInfo

`container_runtime` and `hypervisor` are `StackDetection` values, and decide
whether the dashboard shows its Containers and Virtualization tabs. Only
`absent` hides a tab.
[Virtualization](../collector/architecture.md#virtualization) describes the
evidence and the rest of the fields.

## Errors

Every error is a named type that ends in `Error`, so a caller matches it with
`errors.As` and not by its text. Production code calls neither `errors.New` nor
`fmt.Errorf`; the `errname` and `forbidigo` linters in `make lint` enforce both.
Other packages declare their own types under the same rule
(`config.PeerNameError`, `fleet.InvalidQueryError`).

| Group | Types |
|---|---|
| Reading a source | `CollectorError`, `SysfsReadError`, `SysfsTopologyError`, `SMARTReadError`, `SMBIOSParseError`, `PSIParseError`, `RAPLReadError`, `ProcStatLineError`, `ProcStatusFieldError`, `CgroupReadError`, `CgroupParseError` |
| Monitor state | `MonitorNotRunningError`, `MonitorAlreadyRunningError`, `NoSnapshotYetError`, `DecoratorInstalledError`, `InvalidIntervalError` |
| Server | `ServerStartError`, `NoListenerError`, `ListenerCloseError`, `StreamUnsupportedError`, `TLSConfigError`, `SecurityHeaderError`, `ServerDrainingError`, `SnapshotStaleError` |
| Service watchdog | `NotifySocketError`, `NotifySendError`, `StaleCollectionError`, `SelfRequestError` |
| Index out of range | `CPUIndexNotFoundError`, `DIMMIndexNotFoundError`, `DiskIndexNotFoundError`, `NetworkIndexNotFoundError`, `GPUIndexNotFoundError`, `NPUIndexNotFoundError`, `ContainerIndexNotFoundError`, `VMIndexNotFoundError` |
| Command line and logging | `LogFileError`, `InvalidLogLevelError`, `InvalidLogFormatError`, `InvalidSortKeyError` |
| Desktop | `GUIUnavailableError`, `TrayIconEncodeError` |
