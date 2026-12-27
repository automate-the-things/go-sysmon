# CLI architecture

> **Status: NORMATIVE** · Scope: `cmd/sysmon`, `pkg/cli` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Two packages, split along a deliberate line:

- `cmd/sysmon/` — Cobra commands, flags, mode selection, and the wiring of `serve`,
  the GUI and the tray
- `pkg/cli/` — rendering, and nothing else

`pkg/cli` never collects. Every render function takes an `io.Writer` and a
`*types.Snapshot` and returns an error, which means the whole output layer is
testable against a fixture snapshot without touching hardware.

| Function            | Renders                                             |
|---------------------|-----------------------------------------------------|
| `RenderOverview`    | The host summarised, without containers and VMs     |
| `RenderHost`        | Hostname, OS, kernel, uptime, boot time             |
| `RenderCPU`         | Topology, per-core usage, temperatures, voltages, package power, throttle counters |
| `RenderMemory`      | RAM and swap, plus the DIMM table                   |
| `RenderStorage`     | Per-disk detail with SMART and NVMe health          |
| `RenderNetwork`     | Per-interface detail with traffic                   |
| `RenderGPU`         | Per-GPU detail with utilisation bars                |
| `RenderNPU`         | Per-NPU detail: residency, utilisation, clients     |
| `RenderContainers`  | Containers, plus the attention block                |
| `RenderVMs`         | Guests, their CPU, memory, disks and host NICs      |
| `RenderImages`      | Image inventory and reclaimable space               |

## Error propagation

Rendering writes a lot of lines, and checking every `Fprintf` would bury the
layout in error handling. The package uses the `errWriter` pattern from
Effective Go instead: a wrapper that records the first failure and turns
subsequent writes into no-ops. The renderer checks once, at the end.

Without that check, `sysmon storage > file` on a full disk would exit 0 with
part of its output missing.

## Formatting helpers

In `pkg/cli/format.go`:

- `FormatBytes` — B, KB, MB, GB, TB
- `formatDuration` — seconds to `Xd Xh Xm`
- `FormatPercent` — a float to `X.X%`
- `formatBar` — an ASCII bar out of block characters
- `formatHours` — hours to years and days, for power-on time
- `formatDataUnits` — NVMe data units, which are 512,000 bytes each, to something readable
- `formatTable` — column-aligned output with widths measured from the content
- `formatStackDetection` — whether the host has a container runtime or a VM stack

## JSON mode

`--json` skips the renderer and encodes the command's data to stdout: the whole
snapshot for `overview`, the matching part for the other hardware commands.
Both modes of a command collect in the same way, so the JSON and the text
cannot disagree about what was collected.

Logs go to stderr precisely so this works: `sysmon cpu --json | jq` stays clean
no matter how much the collector has to say.

## Refresh mode

`runWithRefresh` wraps the render function of every hardware command except
`images`, which always runs once and ignores the flag. With `--refresh` set it:

1. Builds one `SystemCollector` with tiering disabled, so every frame is fresh
   except the drive bays and the runtime's disk usage, which the collector
   refreshes in the background at their own pace
2. Collects a snapshot
3. Clears the terminal with `\033[H\033[2J`
4. Renders
5. Sleeps for the interval *minus* what collection and rendering took, so the
   frame rate is the rate you asked for rather than that plus the work
6. Exits on `SIGINT`
