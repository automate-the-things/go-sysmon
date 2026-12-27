# go-sysmon roadmap

> **Status: REFERENCE** · Owner: Software Department · Last verified: 2026-12-23
> Changes are proposed by docs-only PR. Each line names its feature in [docs/SPEC.md](docs/SPEC.md).

## Mission

A standalone Linux system monitor: CPU, memory, disk and network, live over SSE.
One collector behind a CLI, a web GUI and a desktop app, embeddable as a library.
Runs as infrastructure and aggregates a fleet of hosts.

## Milestones

- [Dev complete](../../milestone/1) — target kind: development milestone, no release — projected date: set by the department plan. The current milestone.
- [Release candidate](../../milestone/2) — target kind: RC — projected date: set by the department plan. Latest release is v0.3.7-alpha.

## Complete

- **host-info** — host identity, load, process counts and the process list — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **sensor-metrics** — thermal zones, fans, voltages, power and pressure stall readings — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **raid-metrics** — software and MegaRAID arrays with their members, alerted on — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **library** — the server and collectors embedded in another Go application, cgo-free and FIPS — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **cpu-metrics** — every CPU with per-core usage, temperatures and flags — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **memory-metrics** — memory, swap and DIMM detail — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **memory-metrics** — total RAM as one bar with the ZFS ARC as its own segment, its reclaimable part counted as available — [v0.3.7-alpha](../../releases/tag/v0.3.7-alpha) — done
- **accelerator-metrics** — GPUs and NPUs — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **virtualization** — containers and VMs from the host side, images from the runtime socket — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **monitor** — one poll loop broadcasting to every subscriber — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **event-stream** — SSE with a shared interval and opt-in delta streaming — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **tls** — static and per-handshake TLS — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **configuration** — settings from a file, the environment and flags, the file reloadable — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **alerts** — threshold and state rules evaluated from the configuration — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **fleet** — peer polling, roll-up and aggregator trees — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **fleet** — each node's capacity and its headroom against a utilisation target — [v0.3.0-alpha](../../releases/tag/v0.3.0-alpha) — done
- **cli** — the host's readings from the terminal, text or JSON — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **gui** — desktop app and browser dashboard — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **desktop-extensions** — Cinnamon applet and system tray — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **wire-types** — one set of snapshot types, generated for the dashboard — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **container-image** — Docker and Kubernetes against the host — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **container-image** — the healthcheck probes the address the server listens on — [v0.3.7-alpha](../../releases/tag/v0.3.7-alpha) — done
- **release-pipeline** — changelog fragments and tag-driven releases — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **release-pipeline** — a green merge that bumps `VERSION` releases — [v0.3.5-alpha](../../releases/tag/v0.3.5-alpha) — done
- **disk-metrics** — disks report peak throughput since start — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **drive-slot** — drive-bay health read from the BMC, with a fault alert — [v0.3.3-alpha](../../releases/tag/v0.3.3-alpha) — done
- **network-metrics** — network rates display in bits per second — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **network-metrics** — network interfaces report NIC vendor and model — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **network-metrics** — wifi adapter detail shows in the GUI — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **http-api** — server exposes health endpoints — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **http-api** — forwarded headers honoured only from trusted proxies — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **prometheus-metrics** — readings and alerts on `/metrics`, remote write and history charts — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **prometheus-metrics** — NVMe devices report write counters — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **remote-deployment** — the watchdog notification never blocks — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **ci-pipeline** — govulncheck runs at a pinned version — [v0.2.0-alpha](../../releases/tag/v0.2.0-alpha) — done
- **ci-pipeline** — CI runs in a PR tier and a full tier — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **ci-pipeline** — CI runs without the host Docker socket — [#107](../../issues/107) — done
- **project-docs** — roadmap lists the RC milestone — [v0.3.0-rc.1](../../releases/tag/v0.3.0-rc.1) — done
- **project-docs** — the project carries docs/SPEC.md, an agreeing ROADMAP.md and a feature folder per feature — [#109](../../issues/109) — done
- **docs-match-main** — the SPEC, feature folders, README, API and SDK reference and operator guides describe what main does today — [#154](../../issues/154) — done

## Now

## Next

## Later

- **service-checks** — service checks as scoped in the issue — [#135](../../issues/135) — open
- **tls13-only** — every connection the monitor accepts or makes is TLS 1.3, with no setting that lowers it — [#181](../../issues/181) — open
- **release-signing** — one signed release statement over every asset and image; deferred, off the RC milestone — [#152](../../issues/152) — open
- **sbom** — signed CycloneDX SBOM per released artifact; licence check on every PR against an allowlist — [#149](../../issues/149) — open

## Future

## Dependencies

- Up: none; no in-house modules are pinned in go.mod.
- Down: the fleet hosts it monitors; planned deployment into go-trusted-platform.
