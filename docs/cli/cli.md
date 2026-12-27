# CLI — verbs and flags

> **Status: NORMATIVE** · Scope: `cmd/sysmon` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

The binary is `sysmon` (desktop build) or `sysmon-server` (portable build).
Both carry every verb.

All commands work without a server: they collect locally. `serve` is the only
verb that starts one.

## Verbs at a glance

| Verb | Purpose |
|---|---|
| *(none)* | The GUI or `overview`; see [automatic mode selection](#automatic-mode-selection) |
| [`overview`](#overview) | Whole-system summary |
| [`host`](#host) | Hostname, OS, platform, kernel, uptime, boot time |
| [`cpu`](#cpu) | Topology, per-core usage, temperatures, power |
| [`memory`](#memory) | RAM, swap, DIMM table |
| [`storage`](#storage) | Disks, SMART and NVMe health, partitions |
| [`network`](#network) | Interfaces, bridges, bonds, wifi |
| [`gpu`](#gpu) | NVIDIA, AMD and Intel GPUs |
| [`npu`](#npu) | Compute accelerators |
| [`containers`](#containers) (alias `container`) | Container accounting read from cgroups |
| [`vms`](#vms) (alias `vm`) | Guests seen from the hypervisor process |
| [`images`](#images) (alias `image`) | Container image inventory |
| [`doctor`](#doctor) | What this build can do on this machine, and fixes |
| [`serve`](#serve) | HTTP server and dashboard |
| [`healthcheck`](#healthcheck) | Probe a running server |
| [`version`](#version) | Version, commit, build date |
| [`completion`](#completion) | Shell completion script |
| `help [verb]` | Help for a verb; the same text as `<verb> --help` |

No other verb takes positional arguments, except `completion`, which takes the
shell.
No flag is required.

## Global flags

| Flag | Type | Default | Description |
|---|---|---|---|
| `--json` | bool | `false` | JSON instead of text; no effect on `serve`, `healthcheck` and `completion` |
| `--refresh` | float64 | `0` | Seconds between frames; `0` is one-shot. Applies to `overview`, `host`, `cpu`, `memory`, `storage`, `network`, `gpu`, `npu`, `containers` and `vms`; no effect on the others |
| `--no-tray` | bool | `false` | No tray icon (desktop build) |
| `--log-file` | string | *(stderr)* | Append logs to this path; parent directories are created |
| `--log-level` | string | `info` | `debug`, `info`, `warn`, `error` |
| `--log-format` | string | `text` | `text` or `json` |
| `-h`, `--help` | bool | `false` | Help for the verb |

```bash
sysmon --log-file /var/log/sysmon/run.log --log-level debug doctor
```

## Exit codes

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | Any error, an unknown verb or flag included. The message is on stderr as `Error: <message>` |

## How a run behaves

### Automatic mode selection

Run `sysmon` with no verb and it decides:

1. If a display server is present (`DISPLAY` or `WAYLAND_DISPLAY` is set) *and*
   the binary was built with the `desktop` tag, the GUI window opens.
2. Otherwise `overview` runs, and `--json` and `--refresh` apply to it.

The server build always takes the second path, because it has no GUI compiled
in. If a display server is present, it first says so on stderr, with the ways to
get a window or the dashboard.

### One-shot mode

Without `--refresh`, each command that accepts it takes two readings 500 ms
apart and prints the second, the way `top -n1` and `mpstat` do. CPU usage and
every other rate (network, disk, swap paging) is the difference of two readings,
so a single reading cannot show one. A core's CPU usage that the second reading
still could not measure, for example because its `/proc/stat` line was
malformed, prints as `-`, never as 0.

The second reading also waits for the BMC's drive-bay poll to finish, so a slow
BMC can delay the output, by at most two minutes.

### Refresh mode

`--refresh N` takes seconds, decimals allowed. The terminal clears between
frames, and the metrics are read again for each frame rather than served from
cache. Two slow queries run in the background at their own pace: the BMC's drive
bays, at most once a minute, and the container runtime's disk usage, at most
every five minutes. Ctrl+C stops it.

The sleep is the interval minus the time that collection and rendering took, so
`--refresh 1` means one frame per second. The first frame has no earlier reading
to measure rates against, so a core's CPU usage reads `-`, and disk I/O and
container CPU and I/O rates read 0, until the second.

```bash
sysmon --refresh 2 network
```

## System commands

### overview

A full system summary: host, load average, CPU, memory, storage, GPU, NPU,
network, processes, thermal, fans and PSI.

```bash
sysmon overview
sysmon --json overview          # JSON output
sysmon --refresh 1 overview     # refresh every second
```

### host

Hostname, OS, platform, kernel, uptime and boot time.

```bash
sysmon host
sysmon host --json
```

## Hardware commands

### cpu

Model, topology, frequency range, cache, microcode, and a usage bar per core
with its frequency and temperature alongside. Below that, tables of
temperatures, voltages and RAPL package power. The thermal throttle counters
are shown only when one of them is not zero.

Throttle counters are cumulative since boot. A non-zero value means the CPU has
throttled at some point, not that it is throttling now.

The temperature table lists each reading's package (`Pkg`, numbered from 0 as
the kernel does), core number and label. Every package numbers its cores from
0, so on a host with more than one package the label names the package too:

```
CPU Temperatures:
   Pkg  Core  Label              Temp      High      Crit
     0     0  P0 · Core 0       50.0°C         -         -
     1     0  P1 · Core 0       60.0°C         -         -
```

A single-package host keeps the driver's plain label, `Core 0`. The dashboard
names cores the same way.

| Flag | Type | Default | Description |
|---|---|---|---|
| `--index` | int | `-1` | CPU to display (0-based); `-1` shows all |

```bash
sysmon cpu
sysmon --refresh 0.5 cpu                      # twice a second
sysmon cpu --index 0 --json | jq '.cpus[0]'   # one CPU
```

### memory

RAM and swap, the buffer, cache, shared and slab breakdown, the amount paged in
and out since boot, and a table of the physical modules: slot, bank, size, type,
rated and configured speed, rank, voltage, temperature, manufacturer and part
number.

Per-DIMM temperature needs the `spd5118` or `jc42` driver bound to the SMBus.
Most systems do not bind it by default, and sysmon never does it for you; see
[Sensors](../collector/architecture.md#sensors). Without it the column shows
`-` rather than zero.

| Flag | Type | Default | Description |
|---|---|---|---|
| `--index` | int | `-1` | DIMM to display (0-based); `-1` shows all |

```bash
sysmon memory
sysmon memory --index 1
```

### storage

Every disk with its model, capacity, usage, live I/O with the peaks seen in this
run, and health: SMART status, temperature and power-on hours. An NVMe drive adds its wear level, remaining spare,
estimated life left, total data read and written, and media errors. Then the
partition layout.

Reading SMART takes two things: opening the device node, and permission to send
the drive a passthrough command. The `disk` group covers the first for nodes
such as `/dev/sda`. The second needs `CAP_SYS_ADMIN` for NVMe and MegaRAID
drives and `CAP_SYS_RAWIO` for directly attached SATA drives. Root has all of
it. Being able to `cat` the device therefore does not mean SMART will work.
Where it does not, the `SMART:` line is left out and [`doctor`](#doctor) gives
the reason. The counts on the `Media Errors:` line are a reading only for an
NVMe drive whose SMART data was read. A temperature can still appear, because
the kernel may report it separately.

| Flag | Type | Default | Description |
|---|---|---|---|
| `--index` | int | `-1` | Disk to display (0-based); `-1` shows all |

```bash
sysmon storage
sysmon storage --index 0
```

### network

Every interface: its kind, MAC, addresses, netmask, gateway, DNS, link speed,
duplex, driver, MTU, traffic counters, and error and drop counts. Bridges list
their ports, bonds list their mode and slaves, and wifi adapters carry link
quality, signal and noise, with the SSID, channel and bit rates when the driver
reports them.

The state starts with the administrative flag, `UP` or `DOWN`. When the kernel
gives a link state other than `up`, it follows after a slash. An enabled NIC
with no cable shows `[UP/down]`; an interface that reports no link state shows
`[UP/unknown]`.

| Flag | Type | Default | Description |
|---|---|---|---|
| `--index` | int | `-1` | Interface to display (0-based); `-1` shows all |

```bash
sysmon network
sysmon network --index 0
```

### gpu

Driver and VBIOS versions, compute mode, performance state, PCI topology,
utilisation bars for GPU, memory, encoder and decoder, memory, temperatures,
fan, power draw against its limit, clocks, PCIe throughput and ECC counters.

NVIDIA cards are read through NVML and report all of the above. AMD and Intel
cards are read from sysfs, which exposes considerably less.

| Flag | Type | Default | Description |
|---|---|---|---|
| `--index` | int | `-1` | GPU to display (0-based); `-1` shows all |

```bash
sysmon gpu
sysmon gpu --index 0
```

### npu

Compute accelerators in the kernel accel class (`/sys/class/accel`): name,
driver, vendor, PCI address, power state, clocks and governor, NUMA node and
local CPUs, and temperature and power where the driver registers an hwmon node.
Then two bars that measure different things:

- **Residency** is the share of the interval the device was powered up. It is
  not workload: an NPU something holds awake sits near 100% while idle.
- **Utilization** is compute engine busy time from the DRM usage stats in
  `fdinfo`, per engine and per client process. `intel_vpu` does not publish
  them, so on an Intel NPU it reads 0 however busy the hardware is.

A suspended NPU is not woken to read its driver counters. They are shown as
cached with their age, or as not sampled on a one-shot run against an idle
device. Clients owned by other users are listed only when run as root. See
[Compute accelerators](../collector/architecture.md#compute-accelerators-npus).

| Flag | Type | Default | Description |
|---|---|---|---|
| `--index` | int | `-1` | NPU to display (0-based); `-1` shows all |

```bash
sysmon npu
sysmon npu --index 0 --json
```

## Container and VM commands

### containers

Alias: `container`.

Containers running on the host, with CPU, memory, PID and I/O accounting per
container. The accounting is read from cgroups, so it works without access to
the Docker or containerd daemon.

`CPU` is a percentage of a single core, matching the `docker stats` convention:
a container saturating two cores reports 200%.

The table includes the CPU quota, throttling percentage, peak memory and
uptime. Below it, an **Attention** block lists any container that is throttled,
has been OOM-killed, peaked at its memory limit, is under stall pressure, or is
swapping.

The first line says whether the node has a container runtime at all, the same
answer that decides whether the dashboard shows its Containers tab (see
[runtime and hypervisor detection](#runtime-and-hypervisor-detection)):

```
Runtime:    present (containerd, docker)
```

`--json` adds it as `container_runtime`, beside `cgroup_version`, `runtimes`
and `containers`.

| Flag | Type | Default | Description |
|---|---|---|---|
| `--index` | int | `-1` | Container to display (0-based); `-1` shows all |

```bash
sysmon containers
sysmon containers --index 2 --json
```

### vms

Alias: `vm`.

Virtual machines running on the host, described from the hypervisor process:
guest name, UUID, vCPUs, CPU usage, configured and resident memory, uptime, and
the host NICs and disk images backing the guest. A guest in a systemd scope,
where libvirt puts its guests, adds disk I/O and the memory charged to that
cgroup. Metrics from inside the guest are not reported.

Memory is reported twice: the guest's configured RAM, and the hypervisor's
resident set on the host. The second is normally lower, because guest memory is
faulted in lazily.

The first line says whether the node has a VM stack at all, and `--json` adds
it as `hypervisor` beside `vms`:

```
Hypervisor: unknown — /proc is mounted hidepid=2, which hides other users' processes from sysmon
```

| Flag | Type | Default | Description |
|---|---|---|---|
| `--index` | int | `-1` | VM to display (0-based); `-1` shows all |

```bash
sysmon vms
sysmon vms --index 0 --json
```

### images

Alias: `image`.

Container images, their sizes, how much space can be reclaimed, and where the
runtime stores them on disk.

The inventory comes from the Docker or Podman API socket, so the account needs
access to that socket. The runtime walks every layer and volume to answer, which
takes several seconds on a host with a large image library. The query may take
60 seconds and the whole command 90. If the query fails or runs out of time, the
command exits with that error instead of listing images with zero sizes. If no
socket answers, it says so and exits `0`.

Other commands also ask the socket for the runtime's own details when they can
open it. Only `images` waits for the disk-usage query.

It prints the same `Runtime:` line as `containers`. `--json` is the runtime's
fields at the top level, with `container_runtime` added beside them.

| Flag | Type | Default | Description |
|---|---|---|---|
| `--sort` | string | `size` | `size`, `shared`, `tag`, `id`, `created` or `used`. Numeric keys order largest first. Any other key is an error |
| `--filter` | string | *(none)* | Show only images whose tag or 12-character short ID contains this text (case-insensitive) |
| `--unused` | bool | `false` | Show only images no container references |
| `--limit` | int | `0` | Show at most this many images; `0` shows all |

The number of images these flags hide is printed below the table, unless they
hide every image. The summary totals always cover every image. The inventory
itself lists at most 500 images.

```bash
sysmon images --unused --sort size --limit 10   # the 10 biggest reclaimable images
sysmon images --filter grafana                  # one repository
sysmon images --sort created                    # newest first
```

### Runtime and hypervisor detection

`containers`, `images` and `vms` report the detection the API serves as
`virtualization.container_runtime` and `virtualization.hypervisor`. In `--json`
the field has the API's shape: `state`, `evidence` and `reason`. In text it is
one line:

| State | Line |
|---|---|
| `present` | `present (stack, stack)`, each stack found once, in evidence order |
| `absent` | `absent`: every place the software could be was checked |
| `unknown` | `unknown — reason` |

A snapshot from a build without detection prints
`unknown — not reported by this build`; it is not a claim of absence. What
counts as evidence, and when absence is proved, is in
[Virtualization](../collector/architecture.md#virtualization).

## Diagnostic commands

### doctor

What this build can do on this machine, and how to fix what it cannot. Nothing
is installed or changed. It checks the build, the desktop GUI, SMART and disk
health, memory modules, container metrics, the image inventory and resource
limits.

Each check reports `ok`, `degraded` or `unavailable`, with a remedy where it
has one. The exit code is `0` whatever the checks report.

**What the SMART check counts.** It counts the devices that could answer:

- A device-mapper node, and a drive that reports it implements no SMART, are
  left out and counted separately as devices that cannot answer.
- A device behind a RAID controller is counted. Its status means only that it
  did not answer directly, and it may be a passthrough disk.
- The drives behind that controller are counted too, although they are not
  block devices and appear in no disk list. The detail line says how many there
  are: `readable on 10 of 12 device(s) that can report it (6 behind a RAID
  controller)`.

**How it picks the SMART remedy.** The remedy follows the reason the device
gave. A refused *open* is file permissions. The `disk` group fixes it for nodes
such as `/dev/sda`. An NVMe drive is opened at its controller node, such as
`/dev/nvme0`, which only root or a process with `CAP_DAC_OVERRIDE` can open. A
refused *passthrough* is a capability check that no group membership satisfies.
When devices fail for different reasons, the most common is shown and the rest
are counted.

A host where nothing can report SMART is `unavailable`, not `degraded`, and gets
no remedy, because there is nothing to fix.

```bash
sysmon doctor
sysmon doctor --json
```

### version

The build version, git commit and build date.

```bash
sysmon version
sysmon version --json
```

### completion

A shell completion script for `bash`, `zsh`, `fish` or `powershell`. Run
`sysmon completion <shell> --help` for the install steps of that shell.
`--no-descriptions` leaves the descriptions out of the completions.

```bash
sysmon completion bash > ~/.sysmon-completion.bash
source ~/.sysmon-completion.bash
```

## Server commands

### serve

Starts the HTTP server for the dashboard and the API, streaming snapshots as
server-sent events. Its flags, signals, exit status and more examples are in
[`sysmon serve`](../server/cli.md#sysmon-serve).

```bash
sysmon serve --addr :8080 --interval 1000
```

### healthcheck

Requests `/readyz` where `serve` listens and exits `0` only on a `200`. Its
flags, address resolution and exit status are in
[`sysmon healthcheck`](../server/cli.md#sysmon-healthcheck).

```bash
sysmon healthcheck --addr :8080 --timeout 3s
```
