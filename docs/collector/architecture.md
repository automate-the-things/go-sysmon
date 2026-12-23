# Collector architecture

> **Status: NORMATIVE** · Scope: `pkg/collector` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

`pkg/collector` reads system metrics from the kernel — procfs, sysfs, hwmon and
a few ioctls — and assembles them into one `types.Snapshot`. There is no agent
and no helper daemon. Three sources are not the kernel: the NVIDIA driver
library, the container runtime's socket and the server's management controller.

To set up access to a source, see the [user guide](user.md). For the exported
surface, errors and tests, see [engineering](engineering.md).

## Data flow

```
+----------------+     +-------------------+     +-----------+
|  Linux kernel  |     |  SystemCollector  |     |  Monitor  |
|  procfs/sysfs  +---->+  (sub-collectors) +---->+  (poll)   |
|  hwmon / ioctl |     |                   |     |           |
+----------------+     +-------------------+     +-----+-----+
                                                       |
                                           +-----------+-----------+
                                           |           |           |
                                        Server       GUI          CLI
                                         (SSE)     (Wails)     (one-shot)
```

## Sub-collectors

Each one owns a subsystem and implements a single method:

```go
type Collector interface {
    Collect() error
}
```

| Sub-collector      | Source          | What it reads                                     |
|--------------------|-----------------|---------------------------------------------------|
| `HostCollector`    | gopsutil, DMI   | Hostname, OS, kernel, board, BIOS, uptime         |
| `CPUCollector`     | gopsutil, sysfs | Per-core usage, model, topology, flags, frequency |
| `GPUCollector`     | NVML, sysfs     | NVIDIA, Intel and AMD utilisation, memory, thermals |
| `NPUCollector`     | sysfs, fdinfo   | Accelerators in the kernel accel class: residency, engine time, clocks |
| `MemoryCollector`  | gopsutil, SMBIOS, ZFS kstat | RAM and swap usage, buffers, cache, ZFS ARC, per-DIMM hardware |
| `DiskCollector`    | gopsutil, SMART | Partitions, I/O counters, SMART and NVMe health   |
| `NetworkCollector` | gopsutil, sysfs | Interface detail, traffic counters, rates         |
| `ProcessCollector` | gopsutil        | Per-process CPU, memory and I/O                   |
| `LoadCollector`    | gopsutil        | 1, 5 and 15-minute load averages                  |
| `SensorCollector`  | sysfs, hwmon    | Core temperatures, voltages, fans, RAPL, PSI, zones |
| `VirtCollector`    | cgroups, procfs | Containers and virtual machines                   |
| `RuntimeCollector` | Docker API      | Image inventory, when the runtime's socket can be opened (see [Virtualization](#virtualization)) |
| `RuntimeDiskCollector` | statfs      | Free space on the runtime's data root (see [below](#free-space-on-the-data-root)) |
| `DriveSlotCollector` | Redfish, IPMI | Drive bays, as the management controller sees them (see [Drive slots](#drive-slots)) |

## Available memory on a ZFS host

The kernel's `MemAvailable` estimate counts the page cache as available,
because the kernel can drop it. The ZFS ARC is a cache too, and gives memory
back under pressure the same way, but it is ZFS's own allocation, not page
cache: the kernel counts it as used, so on a ZFS host `MemAvailable`, and
every "used" figure drawn from it, reads a busy cache as a host out of memory.

`MemoryCollector` corrects for that. After gopsutil has read `/proc/meminfo`
(`available_bytes` = `MemAvailable`, `used_bytes` = total − available), it
reads `/proc/spl/kstat/zfs/arcstats` (`readARCStats`, `pkg/collector/memory.go`)
and takes two counters from it: `size`, the ARC's footprint, and `c_min`, its
floor. Then (`applyARC`):

```
arc_reclaimable_bytes = max(size - c_min, 0)
available_bytes       = MemAvailable + arc_reclaimable_bytes   (capped at total)
used_bytes            = total_bytes - available_bytes
used_percent          = used_bytes / total_bytes * 100
```

The floor is conservative on purpose: ZFS does not shrink the ARC below
`c_min`, so that part stays used even though it is cache. Nothing is counted
twice. The ARC is in neither `Cached` nor `MemAvailable`, so its reclaimable
part is added exactly once. The kernel's figure is kept as
`kernel_available_bytes`. `slab_reclaimable_bytes` (`SReclaimable`, which
gopsutil folds into `cached_bytes`) and `shared_bytes` (`Shmem`, inside
`cached_bytes` but not droppable) are reported on their own, so the droppable
page cache is `cached_bytes - slab_reclaimable_bytes - shared_bytes +
buffers_bytes` with no byte in it twice. A test in
`pkg/collector/memory_arc_test.go` pins that identity against a fixture
meminfo.

Every reading also carries `breakdown`: total RAM as the five segments the
memory page draws as one bar, from one function,
`types.MemoryInfo.ComputeBreakdown` (`pkg/types/types.go`):

```
free_bytes             = MemFree
slab_reclaimable_bytes = SReclaimable
page_cache_bytes       = Cached - SReclaimable - Shmem + Buffers
arc_bytes              = the ARC's size            (absent without an ARC)
applications_bytes     = total - the four above    (Shmem lands here)
```

The counters are read at slightly different moments, so a segment can come
out negative or the parts can exceed the whole. Each segment is clamped at
zero and capped at what is left of total, in the order above, so the five
always sum to `total_bytes`. The exporter's segment gauges and the history
catalog's `memory_*` keys come from the same function, so the bar, the chart
and a PromQL query agree.

A host without the file (no ZFS module loaded) is unchanged and carries no
ARC fields. A file that does not parse is treated the same, with one debug
log line for the life of the process; it never fails the collect. The
`memory_high` alert and the fleet's memory headroom both read the corrected
figures, so neither treats a ZFS host's cache as pressure.

## Which devices are disks, and which absences are which

`DiskCollector` reports a device only when the kernel has put a medium behind
it — `/sys/block/<dev>/size` is non-zero. Any host with the `nbd` module loaded
gets sixteen empty stubs at boot. The test is the medium, not a list of names
or "has it ever done I/O": a disconnected `nbd0` can still carry lifetime I/O
counters.

An unreadable `/sys` reads as *unknown*, not as *empty*, so a host without sysfs
mounted keeps its disk list instead of losing it.

The rule is "devices with media", which is deliberately broader than "unused nbd
stubs": an empty card reader, a drive with no disc, and a device inside a
hotplug or rescan window are also omitted, the last of them for one cycle until
the kernel publishes a size.

SMART is then classified rather than merely attempted, because "no reading"
covers four unrelated situations (see
[`smart_status`](../types/engineering.md#diskinfo)):

- **No medium to ask.** Only a device with hardware under it has a `device` link
  in sysfs, which makes this structural rather than a list of name prefixes.
  Device-mapper nodes stay in the disk list: `/` often lives on one, and
  dropping it would take the root filesystem's usage with it.
- **Refused.** Reported first, not because it is the most specific answer but
  because it is a fault in how the service was deployed and it is fixable. The
  three shapes of refusal have different remedies and are reported separately:
  the device node could not be **opened** (file permissions — group
  membership); the node opened and the kernel rejected the **passthrough** (a
  capability check, which no group membership satisfies); or the node is
  **absent from a private `/dev`** (the remedy is how the process is run).
  Which capability a passthrough needs depends on the transport; see
  [Privileges by transport](#privileges-by-transport). The probe below is
  skipped after a refusal, since it would be refused identically.
- **Behind a RAID controller** — meaning *served by one and did not answer
  SMART directly*, which is what the evidence supports. The SCSI host driver is
  knowable from `/sys/class/scsi_host/<host>/proc_name`; whether **this** device
  is a volume or a passthrough disk is not, so the reason says "if it is a
  volume" rather than asserting it. This is consulted only for failures that
  are *not* refusals and where **nothing came back at all**. A checksum
  failure, an all-zero sector, a short transfer or a sector that decoded to no
  attributes all mean the command got through and bytes were returned, so the
  controller was not what stood in the way; blaming it would send the reader
  looking for member drives instead of at the device in front of them. Note the
  claim is deliberately no stronger than that — an all-zero payload is what a
  bridge returns when it answers *without asking the drive*, so "bytes came
  back" is knowable and "the drive replied" is not. A JBOD disk that was merely refused would likewise be labelled
  as having member drives it does not have, hiding the fixable fault behind the
  claim. The ordering costs nothing: a PERC volume on a host that *does* hold `CAP_SYS_RAWIO` fails with `unsupported scsi opcode`,
  a check condition rather than `EPERM`, so this is still reached wherever it is
  the whole truth. When a refusal happens on a RAID controller the controller is
  still named in the reason, because on a volume no capability will produce a
  reading and the operator should know that before granting one.
- **The device says it has none.** Asked with ATA IDENTIFY DEVICE over SG_IO,
  never over `HDIO_DRIVE_CMD`. A response whose command-set words are marked
  invalid yields an error, not a `false` — "the drive did not say" must not
  become "the drive said no".

All of the classification reads world-readable sysfs, which matters most in
exactly the case where the reason is that the service is unprivileged.

### Privileges by transport

A SMART read needs two things: to open the device node, and to have the kernel
accept the command. Each transport asks for something different.

| Drive | Node | To open it | To send the command |
|---|---|---|---|
| SATA or ATA, directly attached | `/dev/sdX`, read-only | read permission, usually the `disk` group | `CAP_SYS_RAWIO` |
| NVMe | the controller node `/dev/nvmeN`, read-only | root, or `CAP_DAC_OVERRIDE` | `CAP_SYS_ADMIN` |
| Member of a MegaRAID volume | `/dev/megaraid_sas_ioctl_node`, read-write | root, or `CAP_DAC_OVERRIDE` | `CAP_SYS_ADMIN` |

The shipped unit, `deploy/go-sysmon.service`, grants `CAP_SYS_ADMIN` and
`CAP_DAC_OVERRIDE` and omits `CAP_SYS_RAWIO`. It therefore reads NVMe drives and
RAID members, and reports a directly attached SATA drive as refused.

A directly attached ATA drive is asked with `HDIO_DRIVE_CMD` first, then with
SG_IO ATA PASS-THROUGH(16).

## Drives behind a hardware RAID controller

A hardware RAID volume hides its members. The kernel publishes the volume as one
SCSI disk, and the drives that make it up have no device
node, no name in `/sys/block`, no partitions, no filesystem and no I/O counters:
every field `DiskInfo` is built around. They are reachable only by asking the
controller to carry a command to them.

**The implementation is the 64-bit Linux ABI and is built only for it.** A
32-bit target has an 8-byte `struct iovec`, a differently sized packet, and a
different ioctl number, so `linux && (amd64 || arm64)` guards the passthrough
and a stub reports no members elsewhere. A packet laid out for the wrong ABI is
not a subtle error: the controller acts on whatever it finds at each offset.

`DiskCollector` does that through the MFI passthrough: one ioctl on
`/dev/megaraid_sas_ioctl_node` carrying a frame that names a drive by its device
ID and holds an ordinary SCSI CDB. Whatever the CDB says reaches the drive, so
the SAS members answer SCSI LOG SENSE and the SATA members answer the same ATA
PASS-THROUGH(16) command used for directly attached disks, tunnelled one layer
deeper.

**This needs `CAP_SYS_ADMIN` and `CAP_DAC_OVERRIDE`, and does not need
`CAP_SYS_RAWIO`**; either capability alone fails. It never touches the SG_IO or
HDIO paths that `CAP_SYS_RAWIO` governs, so reading these drives costs no
change to how the service is deployed.

Note also that `/dev/bus/0` **does not exist**. It is `smartctl`'s synthetic
name for the management node, which is why `smartctl -d megaraid,0 /dev/sda`
fails in a way that reads as "this hardware cannot report".

### What is reported, and where

| surface | what it carries |
|---|---|
| `DiskInfo.Members` | one entry per drive: serial, model, vendor, enclosure and slot, temperature, whether the **controller** considers it in service, and its own SMART status |
| `DiskInfo.RAID` | the volume as an array — level, state, degraded, and the member counts — in the same shape an md array uses, so `pkg/alert`, `pkg/metrics` and the fleet roll-up need no second notion of what a RAID array is. **Sync state is left empty: see below** |
| `DiskInfo.SMARTStatus` | stays `behind_controller`: the volume genuinely has no SMART of its own. The reason names how many members were read |
| `sysmon_disk_member_*` | **labelled by serial**, not by device ID or slot — see below |
| the fleet roll-up | members count toward `smart_capable` and `smart_unhealthy` |
| `pkg/alert` | a failing member raises **`smart_unhealthy`**, the same rule a failing block device raises, and a hot one raises `disk_temp` on the same thresholds |

`RAIDInfo.Members` is deliberately left empty for a hardware volume. That field
names a *block device* because an md array's components are devices this host
addresses directly; a drive behind a PERC is not one, and widening the field to
fit would leave one name covering two different things.

### Alerting, and why members share the block device's rule names

Reading these drives is only worth doing if a failure is *told* to somebody. A
dashboard the operator has to be already looking at is not that, so member
health is wired into the same alert path as block-device SMART.

**They raise the same rule names deliberately.** A separate `smart_member_*`
rule would mean anyone who has already configured notification on
`smart_unhealthy` hears nothing when a drive in a PERC fails. What differs is the message,
which names the **bay and the serial**, because there is no device path to
print and the operator needs to know which drive to pull.

The alert's de-duplication key is the **physical position**, not the serial —
which is the opposite of the metric label, deliberately. A serial is read from
the drive with a separate command every cycle, and that command fails on exactly
the drive an alert is about: one on its way out. Keying on it would have the ID
flip between the serial and the position as the command succeeded and failed, so
an alert that had been firing for an hour would clear and re-fire as a new fault
on a different drive. The position comes from the controller's configuration, in
the same reply that produced the member list, so it cannot vanish while the
member exists.

A metric has the opposite requirement — it is a long-lived history where a
re-bay must not silently continue one drive's series under another drive's
readings, and a missing serial produces a gap rather than a renamed series — so
it keeps the serial. **Different failure modes, different answers**; the message
names both either way.

A member the controller has taken **out of service** raises `raid_member_offline`
(critical), named. `raid_degraded` does not cover it: the array state and the
member state are separate fields, so a volume reported optimal with an offline
drive is a contradiction that would otherwise pass in silence — and even when
the array does report degraded, that alert cannot say *which* drive, which is
the actionable half.

A member that has never answered raises no SMART alert. `SMARTEnabled` gates the
check exactly as it does for a block device: a drive that told us nothing is not
a drive reporting failure, and a critical alert on it would present an absence
as an answer. A member that answered earlier in the run and has stopped raises
`smart_unreadable`, a warning, until it answers again.

### Sync state is not reported, and says so

**One sentinel covers four fields**, and the list matters as much as the rule:
an empty `SyncAction` means `SyncProgressPercent`, `MismatchCount`,
`FailedDevices` and `SpareDevices` are all unread. They are md counters, and a
hardware volume publishes none of them. A second flag meaning almost the same
thing is how two flags drift apart, so there is one.

`FailedDevices` in particular is **not** derived from the controller's per-drive
states, though "total minus online" is easy to write. It would be wrong: a drive
rebuilding is not a failed drive, a hot spare is not a member, and the MFI state
constants beyond `ONLINE` are not verified against hardware. A count
assembled from unverified constants is a confident number, and a confident zero
on a redundant array is the reassuring half of a claim nobody made.

Nothing here asks the controller about rebuild, consistency-check or
background-init progress, so `SyncAction` is empty and `SyncProgressPercent` is
zero — **not `"idle"` and `100`**, which is what a healthy md array reports and
therefore what "nothing wrong" looks like in this struct. Those values would
publish, draw and export a volume in the middle of a rebuild as a *completed*
one.

A rebuilding array may be one drive from data loss, so claiming that the rebuild
has finished is the worst available answer.

The consumers handle the absence rather than papering over it: `pkg/alert`
raises `raid_resync` only for a non-empty, non-idle action, so **the rule is
honestly silent rather than silently satisfied** — an alert whose input is
hardcoded to the all-clear reads as coverage and provides none. `DiskPanel`
already treats `""` exactly as `idle`. `pkg/metrics` omits
`sysmon_raid_sync_percent` entirely, because a percentage nobody measured cannot
be told from a measured one: `0` reads as a stalled rebuild and `100` as a
finished one, on an array that might be neither.

**A rebuild is still not invisible.** A member that is not `MR_PD_STATE_ONLINE` reports `Online: false`
and raises a critical `raid_member_offline` naming the bay. That states what can
be proved — this drive is not in service — instead of guessing at a percentage.

**The same applies to `MismatchCount`, one field over**: a source that does not report background
operations does not report their results either, so zero there is *no check was
read*, not *the last check was clean*. Those are opposite claims about a
redundant array and only one of them is reassuring. `sysmon_raid_mismatch_count`
and the panel's "Mismatch" cell are gated on the same signal.

That signal — an empty `SyncAction` — is documented on `RAIDInfo` itself rather
than left as a convention between three call sites.

Decoding real progress needs more controller commands (DCMDs) and a controller
in that state to verify against. It is not approximated.

### Online is not the same question as healthy

`DiskMember.Online` is the controller's verdict — the drive is in service as
part of its array — and it is what `RAIDInfo.ActiveDevices` counts. It is
deliberately **not** "the drive answered a health command", which is wrong in
both directions: a drive the controller has failed can go on answering SMART
perfectly, and a working drive can refuse a command it does not implement. Using
readability would report a degraded array as whole and a whole one as degraded.

Only `MR_PD_STATE_ONLINE` (0x18) counts as in service, because that is the only
physical-drive state verified on hardware with optimal arrays. An unrecognised state is reported as *not* in service,
which errs toward saying an array has fewer working drives than it has: the
direction that raises attention rather than suppressing it.

### Identity is read every cycle, not cached

Caching a drive's identity by device ID is the obvious optimisation and the
wrong one. **A device ID names a slot on the controller, not the drive in it.**
A replaced drive would keep reporting under the serial of the drive it replaced
until the process restarted — and since that serial is the Prometheus series
identity, the history would look continuous across a hardware change. That is
exactly the failure the serial label exists to prevent, reintroduced one layer
up. Two extra commands per drive on the slow collection tier is not worth it.

### Why the metric label is the serial

A drive behind a controller has no device name, and the names of the things
around it are not stable: a reboot can rename RAID volumes and swap NVMe
names. **A series keyed
on position silently becomes a different series across such a reboot, which is
worse than a missing one: the history looks continuous and is not.** The serial
is the only identifier that survives, so `sysmon_disk_member_smart_healthy` and
`sysmon_disk_member_temperature_celsius` carry `serial` — with `volume` as a
second label so a query can group an array's members without a join. A drive
that will not give a serial is not exported at all, because two unlabelled
drives would collide into one series.

## NVIDIA GPUs and the `nvml` build tag

NVML has no pure-Go implementation — go-nvml's generated bindings are cgo — so
an unconditional import would make `CGO_ENABLED=0 go build` fail for **every**
consumer of `pkg/collector`, whether or not it wants GPU metrics. That would
rule out a static, cross-compiled or FIPS binary.

So the NVML path sits behind the `nvml` build tag:

| Build | NVIDIA GPUs report |
|---|---|
| `-tags nvml` (what we ship: `SERVER_TAGS`, `DESKTOP_TAGS`) | everything — memory, utilisation, clocks, temperature, power, ECC, PCIe throughput |
| default, no tag | identity (model name from `pci.ids`, PCI bus ID, bound driver), PCIe link generation and width, and any hwmon readings the driver registers — `nouveau` does, the proprietary driver does not |

**The default is not a stub.** An NVIDIA card still has an identity and a link in
sysfs, and the same `pci.ids` lookup the accelerator collector uses names the
model, so the card appears rather than vanishing. The fields only NVML can fill
stay at their zero values, which is already how this collector says "unavailable"
for AMD and Intel.

`make check-cgo-clean` is the gate, run by `make lint` and named explicitly in CI.
It builds **the whole module**, not just `pkg/collector`, because the property a
consumer depends on is transitive: one unguarded cgo import anywhere in the import
graph takes it away, and the failure would appear in their build rather than ours.
It runs `go vet` too, since that compiles the test binary — which is how an `nvml`
import in a `_test.go` file would otherwise slip through.

## Compute accelerators (NPUs)

`NPUCollector` reports the compute accelerators the kernel exposes in its accel
class, `/sys/class/accel/accelN`. Every in-tree NPU driver registers there —
`intel_vpu`, `amdxdna`, `qaic`, `habanalabs`, `rocket` — so enumeration,
identity, power state, thermals, clocks and per-client usage need no code for a
particular device. There is no per-vendor discovery code and
no vendor library.

Model names come from the hwdata PCI identifier database
(`/usr/share/misc/pci.ids`, then `/usr/share/hwdata/pci.ids`), which is how
`8086:ad1d` reads as "Arrow Lake NPU". That package is optional, so a built-in
vendor table, then the firmware label, then the driver name stand in when it is
absent — a recognisable device rather than a blank row.

The one thing a driver cannot be relied on for is the handful of attributes it
invents for itself, and those live behind `npuDriverReaders`, a map keyed on the
bound driver name. It has one entry, `intel_vpu`. An accelerator missing from it
is not a failure: everything above still comes from interfaces every accel
driver shares. Only the driver's own extra attributes are absent.

### Three numbers that look like utilisation, and only one is

This is the part to read before writing an alert rule or believing a chart.

**`residency_percent` is power-on residency, not utilisation.** It is the share
of the sampling interval the device spent powered up, computed from the
runtime-PM counters (`power/runtime_active_time` and `runtime_suspended_time`)
that every driver gets for free. Those counters are also the denominator, not
wall clock, so a late collection cycle cannot inflate the figure. It answers
"was the accelerator awake", and an NPU something keeps awake while doing
nothing sits near 100%.

**`util_percent` and `engines[].busy_percent` are genuine compute
utilisation**, derived from per-client engine time in the DRM usage-stats
`fdinfo` interface — `util_percent` is the busiest engine's share of the
interval. So is `clients[].busy_percent`: every one of those figures is a
**delta between samples**, because the `fdinfo` values are cumulative for the life
of a file descriptor. Dividing a lifetime total by one interval does not merely
overstate the first window — it pins any client that has ever done real work at
100% on every sample afterwards, idle or not. `busy_ns` beside it is the raw
cumulative counter, shown as a counter. A client seen for the first time reports
0%, since its rate over a window this process did not observe is not knowable.
The engine figures do not make that exception: a new client's accumulated time
enters its engine's total, so `util_percent` and `engines[].busy_percent` can
read high for the one sample in which a client that has already done work
appears.

This is standardised across drivers, so it needs no vendor code either, but it has two honest zeroes: a driver that does not implement
usage-stats publishes nothing, and an unprivileged monitor cannot `readlink`
another user's file descriptors, so clients belonging to other users are
invisible rather than wrong. A 0 here on a busy device means "not measurable
from this process", and the device's residency and state are unaffected.

**On Intel, that zero is permanent, and it is the driver's doing.** `intel_vpu`
does not implement usage-stats at all: a live client's `fdinfo` carries `pos`,
`flags`, `mnt_id` and `ino`, and no `drm-` key. So on an
Intel NPU the utilisation figure is structurally zero however hard the hardware
is working, and what the collector can still tell you is **which** processes hold
the accelerator open, from the device-node link rather than from any counter.
That much needs privilege: run unprivileged and another user's client is
invisible. Residency remains the figure to watch on Intel, and `amdxdna`
is the driver expected to make utilisation real, since it does implement the
interface.

**`busy_time_us` is a raw cumulative driver counter and stays raw.** It
advances with D0 residency even with no client holding the device: it tracks
`runtime_active_time`, not job execution. Dividing it
by the sampling interval yields a utilisation figure pinned near 100% whenever
anything keeps the NPU awake — including this monitor's own polling. So no
percentage is derived from it anywhere, and `pkg/metrics` does not export it at
all — not even as a counter, because a correctly typed counter would still
invite exactly that `rate()`. The snapshot and the API still carry it for anyone
debugging a specific driver.

### Why counters go stale on purpose, and why this is a slow-tier collector

Reading a driver's own sysfs attributes **resumes a runtime-suspended
accelerator**. On `intel_vpu` a 10 ms autosuspend delay is no defence against a
500 ms poll: a monitor that reads those files every cycle is the reason the NPU
never powers down, and the idle power it costs is charged to the machine for as
long as the monitor runs.

So a sleeping device is left asleep. Its last known counters are carried forward
with `counters_stale` set and `counters_age_sec` saying how old they are — a
stale figure that says it is stale is worth more than a fresh zero, and worth
more than waking the hardware to avoid one. An accelerator that has been asleep
for every cycle so far has nothing to carry forward, and reports
`counters_stale` with an age of zero: never sampled, rather than sampled and
current. A one-shot `sysmon npu` on an idle machine is usually this case, and
says "not sampled" rather than quoting a cached figure it does not have. Residency, power state, thermals,
devfreq clocks and `fdinfo` usage are all unaffected: none of those reads touch
the device.

The same argument puts this collector on the slow tier, every 30th tick,
alongside the SMART ioctls. Both are cheap in CPU and expensive in what they do
to the hardware they read.

### What is exported

Prometheus series, all labelled `npu="<index>"` except the power draw, which
joins the shared `sysmon_power_watts` under `source="npu:<index>"`:

| Series | Means |
|---|---|
| `sysmon_npu_residency_percent` | Share of the interval powered up. **Not** utilisation. |
| `sysmon_npu_utilization_percent` | Busiest engine's compute time, from `fdinfo`. |
| `sysmon_npu_clients` | Processes holding the accelerator open. |
| `sysmon_npu_temperature_celsius` | From the driver's hwmon node, when it registers one. |
| `sysmon_npu_frequency_mhz` | Current clock, from the driver table or devfreq. |
| `sysmon_npu_counters_stale` | 1 when the driver counters were left unread because the device was suspended. |
| `sysmon_npu_counters_age_seconds` | How old the carried-forward counters are. |

The history catalog (`pkg/prom/catalog.go`) publishes `npu_residency`,
`npu_util`, `npu_temperature`, `npu_clients` and `npu_power` as separate charts.
Residency and utilisation are deliberately two charts rather than one titled
"NPU": on an idle-but-awake accelerator they disagree by about a hundred points,
and a single chart would leave the reader to guess which number it was drawing.

The Cinnamon applet's NPU section (`extensions/shared/sections.js`) makes the
same split, labelling the rows "Powered up" and "Utilisation", and says in the
device block when the driver counters are stale and by how much.

## Frequency tiering

Metrics do not change at the same rate, and some are far more expensive to read
than others. A SMART ioctl can take tens of milliseconds and wakes a sleeping
disk; CPU usage is a cheap read from `/proc/stat`. Running both at 500ms would
mean spinning up drives twice a second to watch a number that moves once an
hour.

So the collector counts ticks and only runs the expensive collectors on some of
them:

| Tier   | Runs            | Collectors                          |
|--------|-----------------|-------------------------------------|
| Fast   | Every tick      | Host, CPU, memory, network, load, virtualization detection, drive slots |
| Medium | Every 5th tick  | GPU, process, sensors, virt, free space on the runtime's data root |
| Slow   | Every 30th tick | Disk (the SMART ioctls), runtime, NPU |

The drive-slot collector is called every tick but polls at most once a minute,
in the background. The first snapshot runs every collector.

A skipped collector still contributes its last cached value, so the snapshot
shape never changes and a consumer never has to handle a missing field.

One consequence worth knowing: at a 1 s interval, the second disk sample is
taken about 30 s after the first, and disk rates are zero until then.

Tiering is on for streaming (GUI and server) and off for one-shot CLI commands,
where you asked for a reading and should get a fresh one.

### What a tick actually costs

Tiering means there is no such thing as "the cost of a tick": one tick in five
costs several times what the other four do. A service can sit well under a CPU
allowance on average while every expensive tick is a burst the allowance cannot
absorb: the median 250 ms sample is zero, and a medium tick can use more
than one core for seconds, because collectors overlap.

Per-collector figures come from `make bench-collector`, which reads the real
host and reports the process count beside every result. **They are comparable
only within one host**. On a 24-core host with 1070 processes:

| Tier | Collector | Per call | Allocated |
|---|---|---|---|
| Fast | host, cpu, network, load | under 1 ms each | small |
| Fast | memory | 8.6 ms | 226 KB |
| Medium | **process** | **70.8 ms** | **39 MB** |
| Medium | gpu | 62.3 ms | 173 KB |
| Medium | virt | 26.4 ms | 12.7 MB |
| Medium | sensor | 3.9 ms | 1.3 MB |
| Slow | disk (SMART) | 113.9 ms | 1.8 MB |
| Slow | runtime | 3.6 ms | 52 KB |

Weighted by how often each tier runs, the process walk is the largest single
consumer of CPU on a busy host, and by a wide margin the largest consumer of
*memory*: 39 MB of allocation every medium tick, which is most of the garbage
the service produces. `ProcessCollector` and `VirtCollector` each walk the whole
process table separately, and identity fields that cannot change for the life of
a PID are re-read on every walk.

`pkg/collector/gopsutil.go` makes gopsutil cache the boot time, which both walks
need for every process. The cost is that a container's or VM's uptime can be off
by the size of a clock step that lands after the first collection. No test can
observe the setting; `make bench-collector` is the guard.

### Host identity is read once, not every tick

`host.Info()` **counts every entry in `/proc`** to fill a `Procs` field nothing
here reads, so it is not called every tick. Board, BIOS, kernel version, kernel
architecture and boot time cannot change while the running kernel is up, so they
are read once in the constructor and carried forward.

Three fields are still read every tick, and the boundary is the point:

| field | why it stays live |
|---|---|
| `Hostname` | `hostnamectl` can change it while the service runs |
| `Uptime` | it is the field's entire purpose |
| `Platform`, `PlatformVersion` | `/etc/os-release` is rewritten by a distribution upgrade |

Caching the distribution strings would be defensible — the running system is
still the old one — but that changes **how fresh a field is**, which is a
decision about what the dashboard promises rather than a saving to be taken
quietly.

gopsutil reads `/etc/lsb-release` when it exists and otherwise **forks
`/usr/bin/lsb_release`**, a Python script on Debian, which costs tens of
milliseconds per tick on a host without that file.

`platformInformation` in `host.go` short-circuits exactly the case where
gopsutil would fork **and** its answer is fully determined by files that can be
read: no `/etc/lsb-release`, an `lsb_release` binary present, `ID=debian` in
os-release, and no `raspi-config`. Everything else calls gopsutil unchanged.
The reported values are identical: the point release from
`/etc/debian_version`, which is what gopsutil returns and is *not* what
os-release's `VERSION_ID` says.

**Split on the property, not on the path.** The same sysfs tree holds fixed
identity and live state side by side: DIMM *topology* cannot change, a DIMM
*temperature* changes constantly, and both live under the same directory.
"It is under `/sys`" is not a reason to cache anything.

### The DIMM inventory is read once; its temperatures are not

`MemoryCollector` reads the module list — slot, size, speed, manufacturer, part
number — from the SMBIOS type-17 table, which firmware generates at boot and
never rewrites. It is read in the constructor.

The table, `/sys/firmware/dmi/tables/DMI`, is `0400 root:root`. go-sysmon
reads it only when the process may read it, and never escalates to get at it:
no `sudo`, no setuid helper. When it cannot read the table, the module list
comes from ghw where ghw has the data, and otherwise the modules are
unknown. `sysmon doctor` reports which of the three holds (readable, absent,
refused). The user guide says
[how to grant access](user.md#show-the-memory-modules).

Temperatures come from hwmon and are read every tick, applied onto a **copy** of
the inventory. The copy is the correctness of the whole arrangement: writing
into the cached slice would leave the previous tick's value on a module whose
sensor has stopped answering, so **a temperature that is no longer being
measured would go on being displayed**, indistinguishable from one that is.
There is a test that removes the sensor between two collections and asserts the
reading goes to zero while the module stays; it fails if the copy is removed.

**What is deliberately still re-scanned every tick:** which hwmon devices *are*
DIMM sensors. That discovery is about a third of the collector and looks like
the same kind of invariant — a `name` file under sysfs, read to decide what to
read next. It is not one. Sensors appear *after* startup: an operator can load
`jc42` or `spd5118`, or instantiate an spd5118 device, at any time. go-sysmon
itself never does; see [DIMM temperatures](#dimm-temperatures). Caching the discovery would
mean a sensor appearing later is never noticed until a restart — the dashboard
quietly ceasing to answer a question it promises to answer, and undetectably,
because nobody notices a sensor that never shows up.

**And not a rescan-when-empty fallback either.** That covers the case where *no*
sensors were found and misses the case where *one more* appeared, which is the
actual scenario — it would pass every test and make the gap look considered.

## Sensor merging

hwmon reports temperatures against `(package, core)` identifiers; `/proc/stat`
reports usage against logical CPU index. They are different namespaces. After
all sub-collectors run, `mergeSensorIntoCPUs` matches them up and fills in
`CPUInfo.TemperatureCelsius` and `CPUInfo.VoltageV`.

This is fiddlier than it sounds. `coretemp` numbers its hwmon inputs sparsely —
`temp1`, `temp2`, `temp6`, `temp10` on a 24-thread part — so scanning
sequentially and stopping at the first gap would miss most cores. The collector
globs the directory instead.

## Sensors

`SensorCollector` reads hardware sensors out of sysfs and hwmon, on the medium
tier.

Sensor data is the least uniform thing this project touches. What a machine
exposes depends on its chipset, its kernel modules and its firmware, and there
is no way to know in advance which of these paths will exist. Everything below
is best-effort: a missing source produces an empty list, not an error.

| Reading | Source | Notes |
|---|---|---|
| Core temperatures | `/sys/class/hwmon/*/temp*_input` | From `coretemp` (the "Core N" inputs) and `k10temp` (the "Tccd N" inputs; `Tctl` and `Tdie` are skipped). Carries package, core, current value, and the high and critical thresholds when the driver publishes them |
| Core voltages | hwmon voltage inputs | Looks for Vcore and VID labels, and merges the first match into the CPU entries |
| Package power | RAPL zones `intel-rapl:*` named `package-*` | Draw in watts, maximum limit, energy in joules. Watts are 0 on the first reading |
| Thermal throttling | `/sys/devices/system/cpu/cpu*/thermal_throttle/` | Per core and per package. Counters since boot, not rates |
| Thermal zones | `/sys/class/thermal/thermal_zone*/` | Name, type, current temperature and policy. Covers what `coretemp` does not, such as the chipset or a laptop's ambient sensor |
| Fan speeds | hwmon fan inputs | RPM, min and max, and the monitor chip's name. An input that cannot be read is skipped |

### Pressure stall information

From `/proc/pressure/{cpu,memory,io}`. PSI answers a question plain utilisation
cannot: how much time did tasks spend *waiting* for a resource. A machine at
60% CPU with high CPU pressure is contended; the same 60% with no pressure is
comfortable.

Each file gives 10 s, 60 s and 300 s averages for "some" and "full" stalls, plus
a total stall time in microseconds. The CPU file may have no "full" line. A file
that is missing or malformed marks that resource as unavailable.

### GPU sensors

GPU thermals and power come from `GPUCollector`, not this one, because they
arrive through a different interface per vendor:

- NVIDIA through NVML, the vendor C library
- Intel and AMD through sysfs under `/sys/class/drm/card*/`

NVML reports the two GPU temperatures through different APIs:

- **Die temperature** comes from `GetTemperature(TEMPERATURE_GPU)`, deprecated
  in NVML 13.0 in favour of `GetTemperatureV`. The versioned call exists only in
  13.0 and later drivers, and go-nvml resolves symbols at runtime, so the
  collector tries the versioned one first and falls back to the deprecated one.
- **Memory temperature** is not a temperature sensor as far as NVML is
  concerned. `nvmlTemperatureSensors_t` defines only die sensors,
  `TEMPERATURE_GPU` and `TEMPERATURE_GPU_MAX` (the hottest point on the die);
  its last member `TEMPERATURE_COUNT` is the enum's bound, and asking for it
  returns `ERROR_INVALID_ARGUMENT`. The reading comes from the field-value API
  instead, as `FI_DEV_MEMORY_TEMP`.

`GetFieldValues` reports two independent statuses — one for the batch and one
per field — and returns success for the batch even when the field in it is
unsupported. Both are checked, because the field's value union is otherwise
uninitialised and decodes to a plausible-looking temperature. Most consumer
cards do not implement the field, so an absent memory temperature is normal.

### DIMM temperatures

Per-module temperatures need the `spd5118` (DDR5) or `jc42` (DDR3/DDR4) driver
bound to the module's sensor on the SMBus. On most systems it is not bound by
default.

**go-sysmon only reads the sensors the kernel already exposes.** It never
loads a kernel module, never writes to an SMBus adapter and never instantiates a
device. Monitoring must not change the state of the hardware it watches, and
binding a driver to a bus is the administrator's decision. When no sensor is
exposed, that is logged once and the field stays empty.

To turn the readings on, see
[Show DIMM temperatures](user.md#show-dimm-temperatures) in the user guide.

## Disk and network

This section covers the debugging-oriented fields on `DiskInfo` and
`NetworkInfo`.

### Disk rates

`read_bytes_rate` and `write_bytes_rate` are **bytes per second**, computed
from the counter delta divided by elapsed wall-clock time. They are not
per-polling-interval deltas: the interval is user-selectable, and a raw delta
would silently change meaning with it.

A device seen for the first time reports `0` — there is no previous sample to
subtract, and reporting its lifetime total as one interval's rate would show a
phantom spike at startup. Disks are on the slow tier, so at a 1 s interval the
first real rate appears after about 30 s.

A counter that goes backwards (device re-enumerated) yields `0` rather than an
enormous bogus rate.

### Queue depth and utilisation

| Field | Meaning |
|---|---|
| `queue_length` | Instantaneous in-flight requests, from `/sys/block/<dev>/inflight` (reads + writes) |
| `avg_queue_length` | Average queue over the sample window, from the `weighted_io` delta. Equivalent to `iostat` **avgqu-sz** |
| `util_percent` | Share of wall-clock time the device spent servicing I/O, from the `io_time` delta. Equivalent to `iostat` **%util**. Clamped to 100, because a multi-queue device can report more busy time than elapsed time |

A high `avg_queue_length` with a low `util_percent` points at a device
servicing requests slowly rather than one that is saturated.

### Peaks

Peaks are tracked per device for the lifetime of the process:
`peak_read_bytes_rate`, `peak_write_bytes_rate`, `peak_queue_length`,
`peak_util_percent` and `peak_used_percent`.

They exist because a point-in-time sample lands *between* bursts. A disk that
briefly saturated an hour ago looks idle in the current reading; the peak is
what tells you it happened.

### Interface kind

`kind` classifies each interface from sysfs, and is more specific than the
`is_virtual` flag. The first match in this order wins:

| Kind | Detected by |
|---|---|
| `loopback` | interface named `lo` |
| `bridge` | `bridge/` directory |
| `bond` | `bonding/` directory |
| `wifi` | `wireless/` directory or `phy80211` |
| `tun` | `tun_flags` |
| `veth` | `veth` name prefix |
| `vlan` | a dot in the name |
| `ethernet` | has a `device/` directory |
| `virtual` | none of the above |

### Operational state

`is_up` is the administrative `IFF_UP` flag; `oper_state` is what the link is
actually doing. A NIC with no cable attached is `is_up: true` with
`oper_state: "down"`, which the CLI renders as `[UP/down]`. Treating `is_up`
alone as "working" is a common source of confusion.

### Topology

| Field | Populated when |
|---|---|
| `bridge_ports` | the interface is a bridge — lists its member ports |
| `bond_mode`, `bond_slaves` | the interface is a bond master |
| `bond_master` | the interface is enslaved to a bridge or bond |

This is what connects a `veth` device to the bridge carrying its traffic, and
therefore to the container behind it.

### Resolver

`dns_servers` and `dns_search` come from systemd-resolved's per-link state
(`/run/systemd/resolve/netif/<ifindex>`) when it lists servers. Otherwise the
system-wide configuration is reported, since that is what the interface's
traffic resolves through.

`/run/systemd/resolve/resolv.conf` is preferred over `/etc/resolv.conf`,
because the latter usually points at the `127.0.0.53` stub rather than the real
upstream servers. A bare `.` search domain in the system-wide file (systemd's
way of writing the root domain) is filtered out.

### Wireless

For `wifi` interfaces, `wireless` carries link quality, signal level and noise
in dBm from `/proc/net/wireless`. It is `null` when the interface has no entry,
which is the case for a radio that is down.

`ssid` and `bssid` name the network the interface is associated with. They
come from nl80211 over generic netlink, since `/proc/net/wireless` does not
carry them, and both queries are unprivileged:

- `NL80211_CMD_GET_INTERFACE` gives the SSID.
- A `NL80211_CMD_GET_SCAN` dump gives the BSSID: it is the entry whose status
  is associated, or joined for an ad-hoc network.

The client is in `pkg/collector/network_nl80211.go` and uses only
`golang.org/x/sys/unix`. Both fields are omitted when the interface is not
associated or nl80211 is unavailable; a failed query is logged at debug level
and does not affect the other wireless fields. An SSID is arbitrary bytes, so
one that is not printable UTF-8 is reported as hex (`0x…`), which keeps
control characters out of the CLI.

The link's radio parameters come from the same client:

- `frequency_mhz` is the `NL80211_BSS_FREQUENCY` of the associated scan entry,
  and `channel` the 802.11 channel it maps to (2.4, 4.9/5, 6 and 60 GHz bands,
  as the kernel maps them; 0 outside them).
- `tx_bitrate_mbps` and `rx_bitrate_mbps` come from a
  `NL80211_CMD_GET_STATION` query on the BSSID: the station entry for the
  access point holds the current rates, in units of 100 kbit/s.

`frequency_available` and `bitrate_available` say whether each was learned. A
failed station query costs only the rates.

### Addressing and routes

`addresses` keeps the CIDR strings; `address_details` gives each as
`address`, `prefix_length`, `netmask` (dotted, IPv4 only) and `family`.

Routing comes from `/proc/net/route` and `/proc/net/ipv6_route`, read once per
collection, not from netlink: the proc tables carry the destination, next hop,
flags, metric and interface of every route, which is all the answer needs.
Routes that are down (`RTF_UP` clear) or reject routes (`RTF_REJECT`) are
ignored, and malformed lines are skipped.

| Field | Meaning |
|---|---|
| `gateway_ipv4`, `gateway_ipv6` | next hop of the interface's lowest-metric default route, else of its lowest-metric gatewayed route; empty when it has none |
| `default_route_ipv4`, `default_route_ipv6` | the interface carries the system's lowest-metric default route of that family |
| `routes_available` | `/proc/net/route` was read; when false the fields above are unknown |

The system default gateway of a family is therefore the gateway of the
interface whose `default_route_*` flag is set. A default route with no next hop
(a point-to-point link) sets the flag with an empty gateway, which the CLI
shows as `on-link`. A missing `/proc/net/ipv6_route` (IPv6 disabled) means no
IPv6 routes, not unavailable routes.

### Hardware identity

A physical NIC reports which device it is:

| Field | Source |
|---|---|
| `bus` | `pci` or `usb` |
| `vendor_id`, `device_id` | PCI `vendor`/`device`, or USB `idVendor`/`idProduct` |
| `subsystem_vendor_id`, `subsystem_device_id` | PCI `subsystem_vendor`/`subsystem_device` (the board, not the chip) |
| `vendor`, `model`, `subsystem_vendor` | names for those identifiers |

Identifiers are lower-case hex without `0x`. The collector follows
`/sys/class/net/<if>/device` up its ancestry to the first PCI function or USB
device, so a USB adapter is identified as itself rather than as the host
controller it is plugged into, and a virtio NIC as its virtio PCI function.

Names come from the hwdata databases, `pci.ids` (`/usr/share/misc`,
`/usr/share/hwdata`) and `usb.ids` (`/usr/share/hwdata`, `/usr/share/misc`,
`/var/lib/usbutils`), each parsed once. With no database installed the
identifiers are still reported; a USB NIC then falls back to its own
`manufacturer` and `product` strings, and a PCI NIC has no names. A
malformed or truncated database keeps the entries it could read.

A virtual interface (bridge, bond, veth, tun, dummy, loopback) has no device
and reports all of these empty, as does a platform NIC on neither bus.

## Virtualization

`VirtCollector` reports the containers and virtual machines running on the host.

Both are observed **from the host side only**, using files the kernel already
exposes. This collector opens no container runtime socket, contacts no guest
agent, and needs no elevated privileges. Image inventory is a separate
collector; see
[Container images and runtime storage](#container-images-and-runtime-storage).

### Why host-side only

A container's resource usage is accounted for by the kernel in its cgroup, so
reading `/sys/fs/cgroup` gives exact CPU, memory, PID and I/O figures without
asking Docker or containerd for them. The container list therefore depends on
no runtime, and on none of the permissions a runtime socket carries.

The same reasoning applies to VMs: the hypervisor process holds the guest
configuration on its command line and its resource usage in procfs. Metrics
from *inside* a guest would require a guest agent, which is a different trust
boundary and is deliberately out of scope.

### Container discovery

The whole cgroup tree is walked, looking for directories whose name encodes a
container ID; the walk does not descend into a container's own scope. It is
not depth-bounded: rootless runtimes nest under `user@UID.service/app.slice`,
and a desktop's own scopes are already six levels deep, so any bound either
misses containers or leaves the scan unable to vouch for having seen them all.
Every mainstream runtime uses this convention:

| cgroup directory name | Runtime |
|---|---|
| `docker-<id>.scope` | docker |
| `libpod-<id>.scope` | podman |
| `crio-<id>.scope` | crio |
| `cri-containerd-<id>.scope`, `containerd-<id>` | containerd |
| `lxc-<id>`, `lxc.payload.<id>` | lxc |
| `<id>` directly under `docker/` (the cgroupfs driver) | docker |

A name only counts as a container when the remainder is at least 12 hex
characters, so ordinary units such as `docker.service` are not misread as
containers.

A container's processes are read from its scope **and every cgroup beneath
it**: a container running systemd delegates its scope and keeps no process in
it directly. A scope with no process anywhere in its subtree has exited and is
skipped rather than reported with zeroed metrics.

### Container metrics

| Field | Source |
|---|---|
| `cpu_usage_usec`, `cpu_percent` | `cpu.stat` → `usage_usec`, delta over elapsed time |
| `memory_bytes` | `memory.current` |
| `memory_limit_bytes`, `memory_percent` | `memory.max`; `max` means unlimited and reports 0 |
| `pids` | `pids.current` |
| `read_bytes`, `write_bytes` | `io.stat`, summed across devices |
| `read_bytes_rate`, `write_bytes_rate` | delta over elapsed time |
| `process_count` | processes listed in `cgroup.procs`, across the scope and every cgroup beneath it |

`cpu_percent` is a percentage of a **single core**, so a container using two
cores fully reports `200` — the same convention as `docker stats`.

Rates are per second, not per polling interval. A container seen for the first
time reports `0` rather than its lifetime totals, because there is no baseline
to subtract yet.

### Container diagnostics

These are the fields that explain *why* a container is slow, rather than just
how much it is using.

| Field | Source | What it tells you |
|---|---|---|
| `cpu_limit_cores` | `cpu.max` | The quota in whole cores; 0 is unlimited |
| `nr_throttled` / `nr_periods` / `throttled_percent` | `cpu.stat` | How often the kernel ran the container out of quota and stopped it. **A container can average well below its limit and still be throttled in bursts** — this is the usual explanation for latency that CPU usage does not account for |
| `throttled_usec` | `cpu.stat` | Total time spent stopped |
| `cpu_set` | `cpuset.cpus.effective` | CPU affinity; a narrow mask caps throughput regardless of quota |
| `memory_peak_bytes` | `memory.peak` | High-water mark. This, not current usage, is what a memory limit must accommodate |
| `anon_bytes` / `file_bytes` | `memory.stat` | Process memory vs reclaimable page cache. Near the limit on cache is usually fine; on anonymous memory it is an OOM candidate |
| `swap_bytes` | `memory.swap.current` | Swapping is a latency problem long before it is a capacity one |
| `major_faults` | `memory.stat` `pgmajfault` | Faults served from disk. A climbing value means thrashing |
| `oom_kills` / `oom_events` | `memory.events` | Processes killed by the OOM killer. Non-zero explains an otherwise mysterious restart |
| `pids_peak` / `pids_max` | `pids.peak`, `pids.max` | A leak that current usage hides, and how close it is to the fork limit |
| `cpu_pressure` / `memory_pressure` / `io_pressure` | PSI `*.pressure` | Share of the last 10 s in which work was **stalled** waiting on that resource. Non-zero CPU pressure with low CPU usage means the container is waiting for runtime it cannot get |
| `read_iops` / `write_iops` | `io.stat` | Operation counts, which expose small-random-I/O workloads that byte rates make look idle |
| `uptime_seconds` | main process start time | Short uptime on a long-lived service means it restarted |

### Container naming

`name` is the **main process name**, read from `/proc/<pid>/comm`. The
human-friendly name given to `docker run` lives in the runtime daemon's
database and cannot be read without connecting to its socket. In practice the
process name is usually the useful one (`grafana`, `prometheus`).

### Virtual machines

VMs are found by scanning for hypervisor processes:

| Process name prefix | Hypervisor |
|---|---|
| `qemu-system`, `qemu-kvm` | qemu/kvm |
| `cloud-hyper` | cloud-hypervisor |
| `firecracker` (exact) | firecracker |
| `VBoxHeadless`, `VirtualBoxVM` | virtualbox |
| `vmware-vmx` | vmware |

`VBoxHeadless` runs a guest without a window and `VirtualBoxVM` runs one with
it. The `VirtualBox` manager window runs no guest and is not matched. Firecracker
is matched by its whole name, because `firecracker-containerd` manages microVMs
without being one.

Guest configuration is parsed from the command line:

| Field | Source |
|---|---|
| `name` | `-name guest=NAME`, or Firecracker's `--id NAME`, falling back to the process name |
| `uuid` | `-uuid` |
| `vcpus` | `-smp N` or `-smp cpus=N` |
| `memory_bytes` | `-m`, accepting `4096`, `4G` and `size=65536000k` |
| `accelerator` | `-accel`, or `accel=` inside `-machine` |
| `mac_addresses` | MACs in `-device` netdev arguments |
| `disk_images` | the `filename` of every `-blockdev` argument, in qemu's JSON or `key=value` form, whatever the image's format: qcow2, raw, `.img`, or a host block device |
| `rss_bytes` | the hypervisor process itself |
| `cpu_percent` | CPU-time delta over the sampling window, as a percentage of one core. **Not** the process's lifetime average, which for a guest running for days understates current usage severalfold |

`memory_bytes` is the guest's **configured** RAM while `rss_bytes` is what the
hypervisor actually occupies on the host. The host figure is normally lower
because guest memory is faulted in lazily.

These fields describe the running guest:

| Field | Source | What it tells you |
|---|---|---|
| `vcpu_threads` | `/proc/<pid>/task/*/comm` matching `CPU N/KVM` | vCPU threads the hypervisor actually created. A mismatch with `vcpus` means the guest is still starting or the topology changed at runtime |
| `thread_count` | thread directory count | Every thread including I/O and emulation workers |
| `uptime_seconds` | process start time | How long the guest has been running |
| `net_rx_rate` / `net_tx_rate` | joined from the tap interfaces | The guest's real network throughput, measured from the host. **Reported from the guest's perspective**: traffic the host receives on the tap is traffic the guest sent |
| `disk_image_bytes` | `stat` of each image file; for a host block device, its capacity from `/sys/dev/block/<major>:<minor>/size` | On-disk size of the images plus the capacity of whole devices; a disk this user cannot stat adds 0 |

A guest that runs in its own `.scope` cgroup, as libvirt guests do, also has
figures read from that cgroup:

| Field | What it tells you |
|---|---|
| `disk_read_bytes`, `disk_write_bytes`, `disk_read_rate`, `disk_write_rate`, `disk_read_iops`, `disk_write_iops` | The guest's disk I/O |
| `memory_current_bytes`, `memory_peak_bytes` | Memory charged to the guest, now and at its highest |
| `cpu_pressure`, `io_pressure` | Share of time the guest was stalled |

A hypervisor started outside a scope has none of these.

The GUI compares total vCPUs against host threads and highlights the count
when the guests are oversubscribed.

### Linking a guest to host networking

`tap_interfaces` maps each guest NIC to the host tap device carrying its
traffic. A tap's own MAC differs from the guest NIC MAC only in the first
octet's locally-administered bit, so the last five octets are compared. This is
what lets you connect a `vnet0` traffic spike in the Network tab to the guest
producing it.

### Is there a runtime or a hypervisor at all?

Most hosts run no containers and no VMs, and a tab that always opens onto
"nothing running" is noise. So the snapshot says whether the node has a
container runtime (`container_runtime`) and a VM stack (`hypervisor`), and the
dashboard hides a tab only when the answer is `absent`.

Each is a tri-state with the evidence behind it:

```json
"container_runtime": {
  "state": "present",
  "evidence": [
    { "stack": "docker", "kind": "binary", "path": "/usr/bin/docker" },
    { "stack": "docker", "kind": "socket", "path": "/run/docker.sock" },
    { "stack": "docker", "kind": "running", "path": "" }
  ],
  "reason": ""
}
```

| State | Meaning |
|---|---|
| `present` | at least one piece of evidence was found |
| `absent` | every place the software could be was checked and none of it was there, **and** running workloads could be observed |
| `unknown` | the question could not be settled; `reason` says why |

`absent` is a proof, not a default. A node that could not look is not a node
that looked and found nothing, and only the second may hide a tab. A peer whose
build sends neither field is read by the dashboard as `unknown`.

### Runtime and hypervisor evidence

Nothing is executed and no socket is opened: existence is the whole question.

**Running workloads** (`kind: running`) are the containers and VMs described
above. They are evidence whenever the workloads are scanned, so a container
that starts shows the Containers tab in the same snapshot that lists it. A
hypervisor process counts even when its command line could not be read and it
produced no VM entry: it was seen, and seeing it is the proof. A running qemu
guest is reported under `qemu`, the same stack name its binaries are, so the
panel shows one qemu row.

**Binaries** (`kind: binary`) are looked for in `/usr/local/sbin`,
`/usr/local/bin`, `/usr/sbin`, `/usr/bin`, `/usr/libexec`, `/sbin`, `/bin`,
`/snap/bin` and NixOS's `/run/current-system/sw/bin`. Each directory is listed
once; a directory that is a symlink to one already listed (`/bin` on
merged-/usr) is skipped, so each executable is reported once, under its `/usr`
path. A symlink counts only if it resolves to a file: a dangling snap alias, or
a directory of that name, is not a runtime.

| Stack | Binaries | Other evidence |
|---|---|---|
| docker | `docker`, `dockerd` | socket `/run/docker.sock` |
| containerd | `containerd` | socket `/run/containerd/containerd.sock` |
| nerdctl | `nerdctl` | |
| podman | `podman` | socket `/run/podman/podman.sock` |
| crio | `crio` | socket `/run/crio/crio.sock` |
| lxc, lxd, incus | `lxc-start`, `lxd`, `incus` | |
| qemu | `qemu-system-*`, `qemu-kvm` | |
| libvirt | `libvirtd`, `virtqemud` | sockets `/run/libvirt/libvirt-sock`, `/run/libvirt/virtqemud-sock` |
| virtualbox | `VBoxManage` | module `vboxdrv` (`/sys/module/vboxdrv`) |
| xen | `xl` | `control_d` in `/proc/xen/capabilities` |
| cloud-hypervisor | `cloud-hypervisor` | |
| firecracker | `firecracker` | |
| vmware | `vmware` | module `vmmon` |

Daemonless podman usually has no socket, which is why binaries count at all.
Only `/run` is probed for sockets: `/var/run` is a symlink to it on every
current distribution, and probing both would report one socket twice.

**What does not count.** `/dev/kvm`, and the `kvm` modules behind it, are
present on nearly every x86 machine whether or not anyone runs VMs there. A Xen
**guest** has `/proc/xen` too; only a control domain (dom0), whose capabilities
say `control_d`, hosts VMs.

### When the answer is unknown

- **A probe failed** for any reason other than the file not existing — a
  permission error, a symlink loop. It proves nothing either way. Evidence
  found elsewhere still makes the state `present`.
- **sysmon is running in a container.** A container's filesystem is not the
  host's: finding no binaries proves nothing, and finding one proves only that
  the image ships it, so binaries are not looked for at all. A container is
  recognised in two ways:
  - from the files container engines place inside it: `/.dockerenv`,
    `/run/.containerenv`, `/run/systemd/container`,
    `/run/host/container-manager`, and the Kubernetes service account mount
    `/var/run/secrets/kubernetes.io`;
  - from `/proc/self/cgroup`, because a containerd or CRI-O pod with no service
    account token leaves none of those files. On a host every process sits in a
    named cgroup. In a container it is at the root of a private cgroup namespace
    (`0::/`, or on pure cgroup v1 every hierarchy at `/`, which a systemd host
    never shows because its `name=systemd` membership is named), or under a
    container scope, a cgroupfs-driver `/docker/<id>`, or a `kubepods` slice.

  A host without systemd that keeps processes in the root cgroup is read as a
  container too, and the cost is a tab left showing. Evidence the container
  *can* see still counts: a mounted docker socket is the host's, `/sys/module`
  and `/proc/xen` describe the host's kernel, and with `pid: host` the host's
  VMs are visible.
- **sysmon is in a private PID namespace** (`unshare --pid`, systemd's
  `PrivatePIDs=`, a container without `pid: host`). The process list then
  holds only the namespace's own processes, so VMs are not observable. This is
  read from `/proc/self/ns/pid`, whose inode is `4026531836` only in the
  initial namespace (the kernel's fixed `PROC_PID_INIT_INO`). `NSpid` in
  `/proc/self/status` cannot answer it: it is relative to the namespace that
  mounted `/proc`, and inside a container that mounted its own it reads as one
  PID. A link that cannot be read counts the same as a nested namespace.
- **`/proc` hides other users' processes.** Mounted with `hidepid` (any value
  but `0`/`off`), `/proc` still lists, but a guest running as `libvirt-qemu` is
  simply not in it. VMs are then not observable, and the capability notes say
  why, unless sysmon is in the mount's `gid=` group or holds `CAP_SYS_PTRACE` in
  the initial user namespace. A capability held inside `unshare -U` or a
  rootless sandbox does not reach the host's processes. The namespace is
  identified by the inode of `/proc/self/ns/user` (`PROC_USER_INIT_INO`), not by
  its UID map, which a child namespace can make look like the identity. When the
  `/proc` mount options, the capability mask or the namespace links cannot be
  read, hidden processes cannot be ruled out, which has the same consequence.
  A missing `/proc/self/mountinfo`, or one that lists no procfs on `/proc`,
  counts as unreadable mount options.
- **A listed process could not be identified**, for any reason other than it
  having exited: it may have been a hypervisor, so VMs are not observable. The
  same holds for a hypervisor process whose command line cannot be read: its
  stack counts as running, but the VM list is missing a guest.
- **A container check failed.** If a marker file or `/proc/self/cgroup` cannot
  be read, whether the filesystem is the host's is unsettled, and binaries are
  not looked for, exactly as inside a container. A missing `/proc/self/cgroup`,
  or one with no parseable membership line, counts too, since every procfs has
  one.
- **The workloads cannot be observed.** For containers: no cgroup v2 tree, or
  one the scan could not fully read — a directory it could not list, or a
  container scope whose `cgroup.procs` it could not read.
  `containers_observable` is then false and a note names the failure. For VMs:
  an unreadable process list.

### What the runtime check costs

A scan lists the nine binary directories and stats about a dozen other paths:
roughly a millisecond, most of it listing `/usr/bin`. Collection can run every
500 ms, so the scan is reused for **30 seconds**. That bounds how long a newly
installed but idle runtime goes unnoticed, which is shorter than it takes to
install one and then look at the dashboard.

The decision is refreshed on every snapshot, not only when the virtualization
collector runs. That collector is in the medium tier, every fifth snapshot,
which at a 60-second interval would stretch the 30-second recheck to five
minutes. Refreshing costs a clock read unless the scan is due. Whether `/proc`
shows every process (private PID namespace, hidepid) is not part of that cached
scan: it describes a process list, so it is read with each VM scan and stays
paired with the list it vouches for.

Running workloads are as fresh as the container and VM lists themselves: both
come from the same medium-tier scan, and the refresh re-judges that scan
rather than repeating it. So a container appears in the tab's data and makes
the tab present in the same snapshot; there is no moment when the dashboard
holds a running workload behind a hidden tab. Rescanning workloads on every
snapshot would make the whole collector fast-tier — tens of milliseconds of
process walking per tick on a host with a thousand processes — to learn earlier
about a workload the panel could not show yet anyway.

### Virtualization in the API and the GUI

The snapshot carries a `virtualization` object:

```json
{
  "virtualization": {
    "cgroup_version": "v2",
    "runtimes": ["docker"],
    "containers": [ ... ],
    "vms": [ ... ],
    "container_runtime": { "state": "present", "evidence": [ ... ], "reason": "" },
    "hypervisor": { "state": "absent", "evidence": [], "reason": "" }
  }
}
```

There are two tabs, mirroring the CLI's `containers` and `vms` subcommands. Each
exists unless the node proved it has no runtime or VM stack (see above), and
each lists the evidence it was shown for:

- **Containers** — rollup (count, total CPU and memory, PIDs, throttled count,
  OOM kills), a table with limit/throttling/peak/uptime columns, and a detail
  drawer per container showing throttling, memory breakdown, OOM history, PID
  limits and PSI.
- **Virtualization** — rollup (VM count, total CPU, vCPUs against host threads,
  configured and resident RAM) and a detail card per VM.

### Container images and runtime storage

Image inventory is the one thing that **cannot** be read from the kernel. Layer
sizes and image metadata live in the runtime's own database, and its storage
directory is root-owned. So `RuntimeCollector` is the only collector that talks
to a container daemon.

**There is no switch for it.** Whenever the process can open a runtime socket,
the collector uses it, in the server, the desktop app and the one-shot commands
alike. Access to the socket is the grant, and it is effectively root-equivalent
on the host, so give it only when you want the image inventory. A host where no
socket can be opened reports the runtime as not available, which is not an
error.

The sockets are tried in this order: `/var/run/docker.sock`,
`/run/docker.sock`, `/run/podman/podman.sock`.

| Field | Why an operator wants it |
|---|---|
| `root_dir` | Where images, layers and volumes actually live. Frequently relocated away from the default, so it is the first thing to check when a filesystem fills up |
| `storage_driver`, `backing_filesystem` | overlay2 on extfs, and so on |
| `layers_bytes` | Deduplicated size of all image layers |
| `reclaimable_bytes`, `unused_images`, `dangling_images` | What an image prune would return |
| `volumes_*` | Volume count and size, and how much belongs to volumes nothing references |
| `build_cache_*` | Build cache size, which can dwarf the images themselves |
| `images[]` | Per-image tag, size, shared size and how many containers use it, largest first, up to 500 |

Per-image sizes **include layers shared with other images**, so they do not sum
to the total; the reclaimable estimate is capped at the deduplicated size on
disk for the same reason.

### Free space on the data root

`runtime_disk` is `{path, total_bytes, free_bytes}`: the filesystem a container
runtime writes its images and layers to, which is what fills up under CI jobs.
It does **not** need the runtime's API, and is measured on every node.

The path measured is the first of these that exists:

1. `root_dir`, when the runtime's API answered;
2. `/var/lib/docker`;
3. `/var/lib/containers/storage` (Podman and every containers/storage engine);
4. `/`, so a node with no runtime at all still reports its free disk.

It is a `statfs` of that path, not a lookup in the disk list. A data root is
often a bind mount, and the disk list shows the filesystem behind it only under
its own mount point. `statfs` needs only traversal of the parent directories, so
it works for a `sysmon` user outside the docker group, whose runtime API is
unreachable. `free_bytes` is what an unprivileged writer may use (`f_bavail`,
`df`'s "Avail").

A path that does not exist is passed over. Any other failure (permission, I/O)
leaves `path` empty rather than measuring the next candidate, which would be
another filesystem under the data root's name. **An empty `path` is unknown**,
and so is a snapshot without the field: the zero sizes beside it are never a
full disk. It is collected in the medium tier, after the runtime collector, so a
relocated `root_dir` is measured from the first collection.

In a container, the host's `/var/lib/docker` is not visible unless it is
mounted, so the candidates fall through to the container's own `/`. That is
reported as `/`, so the gap is visible.

### Why the disk-usage query is asynchronous

The runtime's disk usage query walks every layer, volume and cache entry. On a
host with a large image library it can take most of a minute. A snapshot must
never block on that, so the query runs on a background goroutine at most once
every five minutes, with a 60 s timeout, and each snapshot serves the last
completed result. Engine details (`/info`) are cheap and are collected inline.

`sysmon images` waits for the first result, so a one-shot command prints sizes
rather than zeros. The wait's contract is in
[engineering](engineering.md#waiting-for-the-runtimes-disk-usage).

### What virtualization cannot show

- **In-guest metrics.** A guest's own CPU and memory usage, filesystem
  utilisation and processes are not visible from the host.
- **Disk I/O of a VM outside a `.scope` cgroup.** Its activity still shows up in
  the host's per-device figures on the Storage tab.
- **Container names** given to the runtime; `name` is the process name.
- **Containers on a cgroup v1 host.** The version is detected and reported in
  `cgroup_version`, but the metrics are read from v2 files, so the list is empty.
- **Kubernetes pods as groups.** Containers in pods are found through their
  containerd or CRI-O scopes; pod-level grouping is not reconstructed.

## Drive slots

The drive-slot collector reads each drive bay's health from the server's
management controller (BMC): presence, health, the fault LED, a predicted
failure, a rebuild in progress and, where the BMC reports it, the media life
left. It exists because a bay can be faulted while every block device the kernel
sees reads healthy: the drive sits behind a RAID controller, and the BMC is the
one component that sees the bay.

It polls once a minute at any snapshot interval, and a whole poll is bounded
at two minutes. A one-shot CLI command waits for its poll to finish before it
takes the reading it prints. The result is the snapshot's `drive_slots` field,
the **Drive bays** card on the Storage tab, the `drive_slot_fault` alert and the
`sysmon_drive_slot_*` series.

### Where the bays are read from

1. **Redfish**, when `bmc.redfish_url` is set. The collector walks
   `/redfish/v1/Systems/*/Storage/*` for their `Drives`. When that finds none,
   or the service does not implement `/redfish/v1/Systems` and answers it 404,
   it walks `/redfish/v1/Chassis/*`, using the chassis `Links.Drives` and its
   `Drives` collection. Any other error on Systems ends the poll. It then reads
   each drive. Each collection is read across all its pages: the walk follows
   `Members@odata.nextLink`, and a link back to a page it has already read ends
   the walk with an error.
2. **In-band IPMI**, through `/dev/ipmi0`, when Redfish is not configured or
   fails. A reading taken over IPMI after a Redfish failure still carries the
   Redfish error in `reason`, so a broken configuration is not hidden behind a
   working fallback. This source is available on linux/amd64 and linux/arm64
   only.

With neither source the collector is unavailable. `reason` then says
`no BMC configured (bmc.redfish_url) and no IPMI device at /dev/ipmi0`. That
is a fact about the host, not a failure.

### Configuration

Only `sysmon serve` applies the `bmc.*` keys. The desktop app and the one-shot
CLI commands read the bays over IPMI alone. For a worked setup, see
[Show drive bays](user.md#show-drive-bays).

| Key | Meaning |
|---|---|
| `bmc.redfish_url` | The BMC's Redfish endpoint. It must be `https`. The URL must not contain credentials, and a URL that does is rejected without being quoted. Only the scheme and host are used: every request goes under `/redfish/v1`. Empty means Redfish is off. |
| `bmc.username` | The Redfish account. Required with `redfish_url`. A read-only BMC role is enough. |
| `bmc.password_file` | The file that holds the password. Required with `redfish_url`. |
| `bmc.ca_file` | A PEM bundle of the CAs allowed to have signed the BMC's certificate, instead of the system roots. |
| `bmc.insecure_skip_verify` | Turns certificate verification off. Default `false`. |
| `bmc.timeout_ms` | The timeout for one Redfish request. Default 10000. A value of zero or less is replaced by the default. |

Every key is **boot-only**: a change takes effect on restart. The settings view
withholds `redfish_url`, `username`, `password_file` and `ca_file`, reporting
only whether each is set.

The password is read from `password_file` on every poll and is never held in the
configuration. It never appears in a log line, an error, a metric label or the
snapshot. TLS verification is on by default, with TLS 1.2 as the minimum.

### What goes on the wire

**Redfish: GET only.** Each request carries `Authorization: Basic`, `Accept:
application/json` and `OData-Version: 4.0`. The collector has no write path to
the BMC. It also refuses:

- a link that leaves the configured host, or points outside `/redfish/v1`;
- a response larger than 4 MiB;
- more than 512 requests in one walk.

**IPMI: three read commands, and nothing else.** Each request goes through one
function that refuses any command not on this list before it reaches the device:

| NetFn | Command | Name |
|---|---|---|
| `0x0A` Storage | `0x22` | Reserve SDR Repository |
| `0x0A` Storage | `0x23` | Get SDR |
| `0x04` Sensor | `0x2D` | Get Sensor Reading |

The collector walks the SDR repository for sensors the BMC owns of sensor type
`0x0D`, Drive Slot. It reads each one's state, and stops after 1024 records.
A sensor whose reading is unavailable, or whose scanning the BMC has disabled,
is reported with no health and raises no alert: its state bits may be stale.
Its `state` says which (`reading unavailable` or `sensor scanning disabled`).

### Drive slot fields

`drive_slots` carries `available`, `source` (`redfish` or `ipmi`), `reason` and
`slots`. Each slot has these fields:

| Field | Meaning |
|---|---|
| `id` | The bay's stable identity. For Redfish it is the drive's canonical `@odata.id` path, such as `/redfish/v1/Systems/1/Storage/SAS/Drives/0`, or the link it was read from when the BMC omits `@odata.id`. It is not the Drive `Id`, which is unique only within its collection, so two controllers can each have a drive `0`. For IPMI it is the sensor's name. It is the UI row key, the metric label and the alert resource. |
| `slot` | The label printed on the chassis: Redfish `PhysicalLocation.PartLocation.ServiceLabel`, then the drive's `Name`, then its `Id`, then the last segment of `id`. |
| `present` | A drive is in the bay. In Redfish this is any `Status.State` other than `Absent`. |
| `health` | `ok`, `warning`, `critical`, or empty when unknown. An empty bay and an unreadable sensor have no health. |
| `state` | The source's own words. For Redfish this is `Status.State`. For IPMI it is the asserted offsets, comma-separated (`Drive Presence, Drive Fault`). |
| `fault` | The fault LED. In Redfish this is Health `Critical`. In IPMI it is the Drive Fault or In Failed Array offset. |
| `failure_predicted` | The drive predicts its own failure, and its health is at least `warning`. |
| `rebuilding` | A rebuild or remap is in progress. |
| `media_life_left_percent`, `media_life_reported` | Redfish `PredictedMediaLifeLeftPercent`. The percentage means something only when `media_life_reported` is true. IPMI has no such reading. |
| `manufacturer`, `model`, `serial_number`, `media_type`, `protocol`, `capacity_bytes` | Redfish inventory. IPMI leaves them empty. |

### Drive slot alert and metrics

`drive_slot_fault` (Storage tab, always on) fires for each bay that has a fault
or `critical` health (severity critical), and for each bay that predicts its
failure or has `warning` health (severity warning). Its resource is the bay's
`id`. See [alerts](../alerts/user.md).

The metrics are `sysmon_drive_slots_available`, plus these series labelled by
`slot` (the `id`):

- `sysmon_drive_slot_present`
- `sysmon_drive_slot_fault`
- `sysmon_drive_slot_failure_predicted`
- `sysmon_drive_slot_rebuilding`
- `sysmon_drive_slot_health` (0 ok, 1 warning, 2 critical): only when the health is known.
- `sysmon_drive_slot_media_life_left_percent`: only when the BMC reports it.

`reason` is never exported.

## Thread safety

Each sub-collector stores its latest result behind an `atomic.Pointer`, and the
tick counter is an `atomic.Uint64`, so no lock guards a result. The NVML build
has one mutex, `nvmlMu`, which serialises calls into the driver library. A reader always gets a complete, internally consistent result —
just possibly one tick old, which is the correct trade for a monitor.
