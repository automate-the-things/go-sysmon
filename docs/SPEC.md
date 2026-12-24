# go-sysmon specification

> **Status: NORMATIVE** · Scope: go-sysmon · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

## Purpose

go-sysmon is a standalone Linux system monitor: CPU, memory, disk and network, live over server-sent events.
One collector feeds a CLI, a web dashboard and a desktop app, and the server embeds as a library in a TLS-enabled application.
It runs as infrastructure on the fleet hosts and aggregates a fleet of them.
It has no in-house module dependencies. Deployment into go-trusted-platform is planned but not designed.

## Boundaries

- Owns Linux system monitoring of the host it runs on: CPU, memory, disks, network, accelerators, sensors, containers and VMs.
- Owns the fleet view built by polling its own peers, and the Prometheus export of its readings.
- Reads containers and VMs from the host side only; never talks to a container runtime or hypervisor socket.
- Never runs on, or monitors, anything but Linux.
- Never adds a stack dependency, and never builds toward the go-trusted-platform integration before that design is recorded.
- Streams one way over server-sent events; never uses WebSockets without a real duplex requirement.

## Features

| Feature | Status | Requirements | Detail |
|---|---|---|---|
| host-info | shipped | Show the host's identity, OS, kernel, board, BIOS and uptime. Show the load average, the process counts and the process list. | docs/collector/ |
| cpu-metrics | shipped | Show every CPU with per-core usage, temperature and frequency. Show the manufacturer, model, speed, cache size and flags. | docs/collector/ |
| memory-metrics | shipped | Show used, cached, buffered, free and swap memory, with swap paging. Draw total RAM as one bar: applications, the ZFS ARC where the host has one, page cache and buffers, reclaimable slab, and free. Count the ARC above its floor as available in the used percent and its alert. Keep the kernel's MemAvailable as its own reading. Show the module manufacturer and speed where the host exposes them. | docs/collector/ |
| disk-metrics | shipped | Show every disk with its model, specs, usage, rates, queue depth and SMART health. Show peak throughput since start. Tell a missing device from an unreadable one. | docs/collector/ |
| raid-metrics | shipped | Show software and MegaRAID arrays with their state and member drives. Read each member's SMART health through the controller. Alert on a degraded array or an offline member. | docs/collector/ |
| drive-slot | shipped | Read per-bay drive health from the BMC over Redfish, with IPMI as the fallback, read-only. Read IPMI on linux/amd64 and linux/arm64 only. Show it in the dashboard and on `/metrics`. Alert on a fault or a predicted failure. | docs/collector/ |
| network-metrics | shipped | Show every interface with its addresses, netmask, DNS, state and rates in bits per second. Classify bridges, bonds, VLANs and wifi adapters, and show the wifi link detail. Show the NIC manufacturer and model. | docs/collector/ |
| accelerator-metrics | shipped | Show GPUs and NPUs with usage, memory and temperature. NVIDIA detail needs the `nvml` build tag. | docs/collector/ |
| sensor-metrics | shipped | Show thermal zones, fan speeds, voltages and power where the host exposes them. Show the kernel's pressure stall readings. | docs/collector/ |
| virtualization | shipped | List containers and VMs from the host side, without a runtime socket. List images from the runtime's API socket, read-only, where the monitor may open it. Hide the containers tab or the VMs tab when the host is proved to have no container runtime or no hypervisor. | docs/collector/ |
| monitor | shipped | Poll the collector on one loop and broadcast each snapshot to every subscriber. Change the interval at run time. | docs/monitor/ |
| event-stream | shipped | Stream snapshots over `GET /api/events`, whole by default and as deltas with `?deltas=1`. Set the shared interval through `POST /api/interval` to one of the offered values from 500ms to 60s. Never render a stale number. | docs/server/ |
| tls | shipped | Serve TLS from a certificate and key path. When embedded, serve it from a per-handshake `GetConfigForClient` hook instead if one is set. | docs/server/ |
| http-api | shipped | Serve snapshots, summaries and history over JSON with security headers that keep browsers same-origin. Expose liveness and readiness probes. Believe forwarding headers only from trusted proxies. | docs/server/ |
| configuration | shipped | Read settings from a file, the environment and flags. Reload the file without a restart, and name the settings that need one. Show each effective value and its source on `GET /api/config`, with paths and addresses withheld. | docs/configuration/ |
| alerts | shipped | Evaluate threshold and state rules from the configuration. Show what fired in the dashboard and on `/metrics`. | docs/alerts/ |
| fleet | shipped | Poll peer summaries and roll the fleet up, composing aggregators into a tree. Poll peers over TLS or mutual TLS. Report each node's headroom against a configurable utilisation target. Page the fleet view server-side and never publish peer addresses on unauthenticated endpoints. | docs/fleet/ |
| prometheus-metrics | shipped | Export the readings and alert evaluation on `/metrics`, counters as counters, with NVMe write and read volume. Push samples by remote write and chart history back from Prometheus when configured. Both need the `prometheus` build tag, which the server binary has and the container image does not. A configured label may not reuse a label name the exporter itself writes (#153). | docs/prometheus-metrics/ |
| cli | shipped | Show the host, CPU, memory, storage, network, accelerators, containers, VMs and images from the terminal, one-shot or refreshing, as text or JSON. Run the server, the doctor check, the healthcheck and the desktop app. Set the log file, level and format by flag. | docs/cli/ |
| gui | shipped | Show the same host pages in the Wails desktop app and the browser dashboard, with charts, tables and tabs. Show the fleet view, the history range and the settings in the browser dashboard. | docs/gui/ |
| desktop-extensions | shipped | Show live readings in a Cinnamon panel applet. Show them in the system tray. | docs/extensions/ |
| wire-types | shipped | Define one set of snapshot types for every client, with the dashboard's types generated from the Go structs. Never send a list as null. | docs/types/ |
| library | shipped | Embed the server and the collectors in another Go application. Build without cgo, and in FIPS mode. | docs/server/ |
| container-image | shipped | Run in Docker or Kubernetes against the host's procfs and sysfs. Carry a healthcheck. | docs/server/ |
| remote-deployment | shipped | Install on a remote host with `make deploy` as a systemd service under its own account, with a watchdog. The watchdog notification never blocks. Set the Go memory limit from the cgroup's ceiling. Copy the bare server binary with `make deploy-binary`; both targets install on x86_64 hosts only. | docs/deployment/ |
| ci-pipeline | shipped | Vet, lint, test and scan every shipped build-tag set, with tools at pinned versions. Split CI into a PR tier and a full tier. Run CI without the host Docker socket. Check daily for newer tool releases, and run CodeQL. | docs/testing/ |
| release-pipeline | shipped | Assemble the changelog from fragments. Release when a merge to `main` that bumps `VERSION` goes green: CI tags the commit `v$VERSION` and publishes. A `v*` tag pushed by hand still releases. | docs/release-pipeline/ |
| release-signing | planned | Sign the release artifacts. Tracked in [#152](../../../issues/152). | none |
| sbom | planned | Publish a signed CycloneDX JSON SBOM with every release, for each binary and the container image. Check dependency licences on every pull request against an allowlist. Tracked in [#149](../../../issues/149). | none |
| service-checks | planned | Run read-only checks a node's own configuration names: a systemd unit, a Pacemaker group, a DRBD resource and the Corosync quorum. Judge a unit only on the node that holds its Pacemaker group. Put each result in the node's snapshot, and alert on a bad one. Tracked in [#135](../../../issues/135). | none |
| project-docs | shipped | Carry this SPEC.md, an agreeing ROADMAP.md and a feature folder per feature. Tracked in [#109](../../../issues/109). | docs/README.md |
| docs-match-main | shipped | Keep the SPEC statuses, every `docs/<feature>/` folder, the README, the API and SDK reference and the operator guides describing what main does today. Tracked in [#154](../../../issues/154). | docs/README.md |

## Interfaces

- CLI: `sysmon` and its subcommands; see [cli/cli.md](cli/cli.md).
- HTTP API and event stream: see [server/api.md](server/api.md).
- Go library: the server and collector packages, embedded with static or dynamic TLS; see [server/engineering.md](server/engineering.md#embedding).
- Wire types: see [types/engineering.md](types/engineering.md).
- Prometheus: `/metrics`; see [prometheus-metrics/user.md](prometheus-metrics/user.md).
- Desktop: the Wails app and the extensions; see [gui/user.md](gui/user.md) and [extensions/user.md](extensions/user.md).

## Release criteria

- Every issue on the Release candidate milestone ([ROADMAP.md](../ROADMAP.md)) is closed by a merged PR, except the tag mechanics.
- CI on `main` is green.
- The owner has approved this SPEC.md and ROADMAP.md, and they agree.
- The release candidate is cut by the documented release steps: `VERSION` set and changelog assembled in a PR, merged to `main`, and tagged by `auto-release.yml` once CI is green.
- Release signing is not a criterion; it is deferred.
