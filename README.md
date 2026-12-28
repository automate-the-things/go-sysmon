# go-sysmon

[![CI](https://github.com/jeremyhahn/go-sysmon/actions/workflows/ci.yml/badge.svg)](https://github.com/jeremyhahn/go-sysmon/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/jeremyhahn/go-sysmon.svg)](https://pkg.go.dev/github.com/jeremyhahn/go-sysmon)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

Real-time Linux system monitor for workstations, servers and fleets of them,
with a desktop GUI, web dashboard, CLI, system tray, and Cinnamon panel applet —
from a single Go codebase. Host metrics are read from the kernel: `/proc`, `/sys`,
cgroups and ioctls. NVIDIA detail comes from NVML. There is no agent and no database, the configuration file is
optional, and the web dashboard is embedded in the binary, so deploying it is
copying one file.

---

## Features

Every feature, its requirements and its status are in [docs/SPEC.md](docs/SPEC.md).

### Metrics

| Area | What it reports |
|---|---|
| **CPU** | Per-core usage and frequency, per-core temperature, model, vendor, topology (sockets/cores/threads), cache, microcode, and the full CPU flag list |
| **Memory** | Used/free/available/cached/buffered/slab, swap, and per-DIMM manufacturer, part number, serial, type, speed, voltage and temperature from SMBIOS |
| **Storage** | Per-disk model, serial, size, partitions and usage; SMART and NVMe health (wear level, spare, media errors, power-on hours); temperature; **read/write rates, queue depth, average queue length, %util, and peaks since start**; md and MegaRAID (PERC) arrays, with SMART for each drive behind the controller |
| **Drive bays** | Per-bay presence, health, fault, predicted failure, rebuild and media life left, read from the BMC over Redfish (`bmc.redfish_url`) or in-band IPMI (`/dev/ipmi0`) as the fallback. Read-only |
| **Network** | Per-interface addresses, MTU, speed, duplex, driver, traffic counters and rates; **interface classification** (ethernet/wifi/bridge/bond/vlan/tun/veth/loopback); operational state distinct from the admin flag; **DNS servers and search domains**; bridge ports; bond mode, slaves and master; wireless signal, quality and noise |
| **GPU** | NVIDIA via NVML (utilisation, memory, temperature, power, clocks, PCIe throughput, ECC), AMD and Intel via sysfs |
| **NPU** | Every device in the kernel accel class (`intel_vpu`, `amdxdna`, `qaic`, `habanalabs`, `rocket`): identity and PCIe link, power state and powered-up residency, compute utilisation per engine and per client process (where the driver publishes DRM usage stats), clocks, temperature and power. A suspended NPU is left asleep and its driver counters are marked stale |
| **Processes** | Per-process CPU, memory, I/O rates, priority and state, with counts by state including idle kernel threads |
| **Sensors** | Core temperatures, voltages, RAPL package power, thermal zones, throttle counters, fan speeds and PSI pressure |
| **Containers** | Per-container CPU, memory, PIDs and I/O from cgroup v2 — plus **CPU throttling, OOM kills, memory peak, swap, major faults, PID limits and PSI stall pressure**. No runtime socket required |
| **Virtual machines** | Guest name, UUID, vCPUs, configured and resident memory, accelerator, disk images, host NICs, per-guest disk I/O and network throughput — all from the host side, no guest agent |
| **Images** | Container image inventory, layer sizes, reclaimable space, volumes and build cache (needs access to the runtime's socket, see [Privileges](#privileges)) |

### Interfaces

- **Web dashboard** — server-sent event streaming with a selectable refresh rate (500ms to 60s), embedded in the binary
- **Desktop GUI** — Wails v2 native window
- **CLI** — formatted terminal output, `--json` on every reporting command, `--refresh` for continuous updates on the metric commands
- **System tray** — live CPU/RAM/swap/GPU/load in the notification area
- **Cinnamon applet** — Cairo-rendered per-core bars and gauges in the panel, and a popup section per subsystem, NPUs included
- **REST + streaming API** — `GET /api/snapshot` and `GET /api/events` for your own clients, with optional TLS 1.3; every endpoint is in [docs/server/api.md](docs/server/api.md)
- **Prometheus** — `GET /metrics` exports the readings and the alert state

### Server

- **Alerts** — threshold and state rules from the configuration, evaluated on the server; the dashboard, `GET /api/snapshot` and `/metrics` report the same set of firing rules
- **Fleet** — a node with peers polls their summaries and rolls them up; aggregators nest into a tree, and the fleet view is paged server-side
- **History** — with a `prometheus` config section, each node remote-writes its own series and the dashboard charts ranges back from Prometheus (the released `sysmon-server` binary or `make build-server`; the desktop build and the container image are real-time only)
- **Configuration** — an optional YAML file, environment variables and flags, reloadable without a restart ([Configuration](#configuration))

See [configuration](docs/configuration/user.md), [alerts](docs/alerts/user.md),
[fleet](docs/fleet/architecture.md) and [Prometheus and history](docs/prometheus-metrics/user.md).

---

## Install

Download a binary from [Releases](https://github.com/jeremyhahn/go-sysmon/releases).
Every release has Linux builds for `amd64` and `arm64`, each with a `.sha256` file:

```bash
tag=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/jeremyhahn/go-sysmon/releases/latest)
tag=${tag##*/}
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
esac
bin="sysmon-server-${tag#v}-linux-${arch}"
curl -LO "https://github.com/jeremyhahn/go-sysmon/releases/download/${tag}/${bin}"
curl -LO "https://github.com/jeremyhahn/go-sysmon/releases/download/${tag}/${bin}.sha256"
sha256sum -c "${bin}.sha256"
sudo install -m 0755 "${bin}" /usr/local/bin/sysmon-server
```

Or as a container, **on a Linux host**. The image is multi-arch (`linux/amd64` and
`linux/arm64`), so Docker pulls the build that matches the host:

```bash
docker run -d --name sysmon \
  --pid=host --network=host \
  -v /sys:/sys:ro -v /sys/fs/cgroup:/sys/fs/cgroup:ro \
  -v /etc/os-release:/etc/os-release:ro \
  -e SYSMON_SERVER_ADDR=:8080 \
  ghcr.io/jeremyhahn/go-sysmon:latest
```

The host flags are not optional. Without them the container reports *itself* --
one process, its own veth pair -- rather than the host. Add `--privileged` for
SMART disk health; capabilities alone are not enough. There is a
[docker-compose.yml](docker-compose.yml) with every setting explained, and
[docs/server/user.md](docs/server/user.md#containers) covers the trade-offs.

Two things that catch people out:

- **The host must be Linux.** On Docker Desktop for macOS or Windows the
  container measures the Linux VM it runs in, not your laptop. It starts, and
  the numbers are real -- they are just the VM's. Run the native binary on a
  Linux machine and point a browser at it instead.
- **`--network=host` means `SYSMON_SERVER_ADDR` picks the real host port**, so
  there is no `-p` mapping and nothing warns you if the port is taken -- the container just
  exits. Detached, that looks like nothing happened. `docker logs sysmon` has
  the reason; `-e SYSMON_SERVER_ADDR=:9090` moves it, and the image's
  healthcheck follows.

---

## Quick start

With the binary from [Install](#install), start the web dashboard:

```bash
sysmon-server serve --addr :8080
```

Then open `http://localhost:8080/`. The container above already serves the same
address. For a one-shot summary in the terminal instead:

```bash
sysmon-server overview
```

---

## Two binaries, one codebase

`make build` produces two binaries from the same source. They share every
subcommand and differ in their build tags and runtime dependencies.

| | `bin/sysmon` | `bin/sysmon-server` |
|---|---|---|
| Build tags | `desktop,production,webkit2_41,nvml,systray` | `prometheus,nvml` |
| Shared libraries | GTK, WebKit, libsoup and what they pull in | libc, ld.so and the vdso only |
| Native GUI window | yes | no |
| CLI and `serve` | yes | yes |
| Runs on a headless host | **no** | yes |

The desktop build adds the window and the tray. Of the two, only
`sysmon-server` has Prometheus remote write and date-range history; the
container image is built without them. The desktop build cannot start without a
desktop stack: the dynamic linker resolves those libraries before `main()` runs,
so a missing one is a loader error the program cannot catch and report.

Deploy `sysmon-server` to servers; use `sysmon` on a workstation.

---

## Building from source

### Requirements

- **Go** — the version pinned by the `go` directive in `go.mod` (downloaded automatically)
- **Node.js**, the LTS release in `.node-version` — builds the embedded web frontend
- **CGO** and a C compiler — for both binaries. Their `nvml` build tag brings in NVIDIA `go-nvml`, which does not compile with `CGO_ENABLED=0`; the packages build without cgo when the tag is absent
- **Docker** — only for the container targets: `make integration-test`, `make test-extensions-desktop` and `make scan-image`

### Wails desktop dependencies

The desktop build embeds a [Wails v2](https://wails.io) application, which links
GTK 3 and WebKit2GTK. These are **build-time and run-time** requirements for
`bin/sysmon` only — `bin/sysmon-server` needs none of them.

```bash
make deps          # installs them for your distribution
```

Or by hand:

| Distribution | Packages |
|---|---|
| Debian / Ubuntu / Mint | `pkg-config build-essential libgtk-3-dev libwebkit2gtk-4.1-dev libsoup-3.0-dev` |
| Fedora / RHEL | `pkgconf-pkg-config gcc gtk3-devel webkit2gtk4.1-devel libsoup3-devel` |
| Arch | `pkgconf base-devel gtk3 webkit2gtk-4.1 libsoup3` |

At **run time** the desktop binary needs the non-`-dev` equivalents
(`libgtk-3-0`, `libwebkit2gtk-4.1-0`, `libsoup-3.0-0`, `libglib2.0-0`).
`sysmon-server doctor` names anything missing along with the command that
installs it; `sysmon` itself cannot start without them.

The `webkit2_41` build tag selects WebKit2GTK 4.1. Disable the tray with
`make build WITH_SYSTRAY=0`.

### Build

```bash
make build           # frontend + both binaries
make build-server    # portable binary only (no GTK/WebKit needed)
make build-desktop   # desktop binary only
```

---

## Commands

```bash
# Web dashboard
sysmon-server serve --addr :8080
sysmon-server serve --addr 192.0.2.5:8080 --interval 500

# Desktop GUI: the desktop build, with a display
sysmon

# CLI: the same verbs in sysmon and sysmon-server.
# --json works on each verb from overview to version; --refresh on overview to vms.
sysmon overview         # one-shot summary; also sysmon-server with no verb
sysmon host             # hostname, OS, kernel, uptime, boot time
sysmon cpu              # topology, per-core usage, temperatures, flags
sysmon memory           # usage, swap, per-DIMM detail
sysmon storage          # disks, SMART, queue depth, peaks
sysmon network          # interfaces, DNS, bridges, bonds, wifi
sysmon gpu              # NVIDIA, AMD and Intel
sysmon npu --index 0    # accelerators: residency, utilisation, clients
sysmon containers       # containers with throttling and OOM history
sysmon vms              # virtual machines
sysmon images           # image inventory and reclaimable space
sysmon doctor           # what works here, and how to fix what does not
sysmon version          # version, commit, build date

# Exit 0 only when the local server is ready
sysmon-server healthcheck --addr :8080
```

Full reference: **[docs/cli/cli.md](docs/cli/cli.md)**.

---

## Configuration

Nothing needs to be set. `serve` reads an optional YAML file
(`/etc/go-sysmon/sysmon.yaml`), `SYSMON_*` environment variables and flags, in
rising precedence. `SIGHUP` (`systemctl reload`) or `server.watch: true` reloads
the file without a restart. Every key is in
[docs/configuration/user.md](docs/configuration/user.md). The main inputs:

| Variable | Purpose | Default | Required |
|---|---|---|---|
| `SYSMON_<KEY>` | Overrides one configuration key of `serve`: `server.addr` is `SYSMON_SERVER_ADDR` ([keys](docs/configuration/user.md)) | the file, then the built-in default | no |
| `SYSMON_ADDR`, `SYSMON_INTERVAL`, `SYSMON_LOG_LEVEL` | Settings of the systemd service, in `/etc/go-sysmon/sysmon.env` ([example](deploy/sysmon.env.example)) | the unit's defaults | no |
| `WITH_SYSTRAY` | `make` input: `0` builds the desktop binary without the tray | `1` | no |
| `HOST` | `make deploy` input: the target host | none, the target stops | for `make deploy` |
| `USER` | `make deploy` input: the SSH account on the target | your login name | no |

The other `make deploy` inputs are in
[docs/deployment/cli.md](docs/deployment/cli.md).

### Logging

Diagnostics go to stderr by default so `--json` output on stdout stays
parseable. A plain `> file` redirect therefore captures nothing — use the flag:

```bash
sysmon-server serve --log-file /var/log/sysmon/server.log --log-format json
```

`--log-file`, `--log-level` and `--log-format` are global to every subcommand.

---

## Privileges

sysmon runs unprivileged and degrades gracefully. `sysmon doctor` checks disk
health, memory modules, cgroups and the runtime socket, and gives a fix where
there is one. What each feature needs:

| Feature | Requirement |
|---|---|
| SMART health and temperature of directly attached SATA drives | root, or the `disk` group and `CAP_SYS_RAWIO`, which the [shipped unit leaves out](docs/deployment/architecture.md#privileges) |
| NVMe health, and drives behind a MegaRAID controller | root, or `CAP_SYS_ADMIN` and `CAP_DAC_OVERRIDE` |
| DIMM detail from SMBIOS | root, or `CAP_DAC_OVERRIDE` |
| Drive-bay health | a BMC Redfish account (`bmc.redfish_url`), or read access to `/dev/ipmi0` |
| CPU package power (RAPL) | root, or `CAP_DAC_OVERRIDE`: the kernel makes the energy counter readable by root only |
| I/O rates of processes owned by other users | root (their `/proc/<pid>/io` is not readable otherwise) |
| NPU clients owned by other users | root (their `/proc/<pid>/fd` links are not readable otherwise) |
| Container image inventory | read access to the runtime's API socket: the `docker` group for Docker; Podman's socket is tried too |
| Container metrics | cgroup v2 (no privileges) |
| VM metrics | none, unless `/proc` is mounted `hidepid` |

---

## Deploying

```bash
make deploy HOST=host.example.com USER=deploy
```

`USER` is the SSH account and defaults to your own; `HOST` takes no `user@` part.

Checks the target's architecture (x86_64), glibc and port, installs the binary to
`/usr/local/bin`, and runs it as a hardened systemd service under its own
account. The service listens on `:8081` unless you pass `SYSMON_ADDR`. See
**[docs/deployment/user.md](docs/deployment/user.md)**.

`make deploy-binary HOST=user@host` copies the binary alone, with nothing to
supervise it ([docs/server/user.md](docs/server/user.md#deployment)).

> **Security**: the dashboard has **no authentication**. It exposes hostnames,
> the full process list, disk serial numbers and network configuration. The
> event stream is subject to the browser's same-origin policy, which stops a
> random web page reading it — that is not a substitute for access control.
> Bind it to a private interface or put an authenticating reverse proxy in
> front of it before exposing it anywhere untrusted.

---

## Documentation

| Document | Contents |
|---|---|
| [docs/](docs/) | Documentation index |
| [docs/SPEC.md](docs/SPEC.md) | Every feature, its requirements and its status |
| [ROADMAP.md](ROADMAP.md) | Milestones, completed work and what comes next |
| [docs/cli/cli.md](docs/cli/cli.md) | Every command and flag |
| [docs/cli/architecture.md](docs/cli/architecture.md) | How the CLI renders |
| [docs/collector/architecture.md](docs/collector/architecture.md) | Data flow from sysfs to screen, RAID members, NPUs |
| [Sensors](docs/collector/architecture.md#sensors) | Temperature, power and PSI sources |
| [Drive slots](docs/collector/architecture.md#drive-slots) | Drive-bay health from the BMC (Redfish, IPMI) |
| [Disk and network](docs/collector/architecture.md#disk-and-network) | Queue depth, peaks, interface classification, DNS |
| [Virtualization](docs/collector/architecture.md#virtualization) | Containers, VMs and image inventory |
| [docs/monitor/architecture.md](docs/monitor/architecture.md) | Snapshot aggregation and broadcasting |
| [docs/server/api.md](docs/server/api.md) | REST and event-stream API |
| [docs/configuration/user.md](docs/configuration/user.md) | Configuration file, environment, reload |
| [docs/alerts/user.md](docs/alerts/user.md) | Threshold and state rules and per-resource overrides |
| [docs/fleet/architecture.md](docs/fleet/architecture.md) | Peers, aggregation and transport security |
| [docs/prometheus-metrics/user.md](docs/prometheus-metrics/user.md) | `/metrics`, remote write and history |
| [Embedding](docs/server/engineering.md#embedding) | Embedding the server in a Go program |
| [Delta streaming](docs/server/architecture.md#delta-streaming) | Sending only what changed between snapshots |
| [Deployment](docs/server/user.md#deployment) | Build prerequisites, the bare binary, reverse proxies |
| [docs/deployment/user.md](docs/deployment/user.md) | `make deploy` to a remote host as a systemd service |
| [docs/release-pipeline/user.md](docs/release-pipeline/user.md) | Cutting a release |
| [Containers](docs/server/user.md#containers) | Docker and Kubernetes, and the privileges each metric needs |
| [docs/gui/architecture.md](docs/gui/architecture.md) | Frontend structure and table conventions |
| [docs/types/](docs/types/) | Shared data structures and error types |
| [docs/extensions/](docs/extensions/) | Cinnamon applet and system tray |
| [docs/testing/](docs/testing/) | Coverage, integration tests, build shapes, CI tiers, toolchain |

---

## Development

```bash
make ci              # the pipeline's lint, scan, test and build targets
make ci-fast         # same, minus the container and browser suites

make test            # unit tests with the race detector
make integration-test  # the integration suite in a container, with a coverage floor per package
make test-e2e        # Playwright browser tests
make tools           # install the pinned analysis tools (golangci-lint, actionlint, gosec, govulncheck)
make lint            # gofmt, go vet and golangci-lint in every build shape, actionlint, and the repository's check-* gates
make check-latest    # online: fail when any pin (Go, tools, Node.js, base images, actions) is behind its latest release
make vulncheck       # govulncheck: dependencies and the standard library
make audit           # npm audit for the frontend; make ci runs it as audit-report, which never fails the run
make coverage-collector   # one package's coverage; every package has coverage-<pkg>
```

`make ci` runs the same Makefile targets as the GitHub workflow. The workflow
also checks that commits are signed and builds and scans the container image. A
pull request and the merge queue run the PR tier only. A push to `main`, a manual
run, or a pull request that carries the `ci:full` label runs the rest
([CI tiers](docs/testing/architecture.md#ci-tiers)).

Analysis tool versions are pinned once, at the top of the `Makefile`
(`GOLANGCI_LINT_VERSION` and friends). `make lint`, `make vulncheck` and
`make gosec` refuse a binary built at any other version, and CI installs through
the same `make tools` targets, so local and CI runs use identical tools. To move
a tool to a new release, bump its pin. Every pin is the latest stable release:
`make check-latest` fails when one is not, and a daily workflow files an issue
for it. See [Toolchain](docs/testing/architecture.md#toolchain).

### Project layout

```
cmd/sysmon/          CLI, GUI entry point, embedded frontend
  frontend/          Svelte 5 + Tailwind web dashboard
cmd/tsgen/           Regenerates the dashboard's TypeScript wire types
cmd/checkpins/       Fails when a version reference disagrees with its pin
cmd/checklatest/     Fails when a pin is behind its latest stable release
cmd/buildtags/       Fails when a build tag is set by no shipped build shape
cmd/tlscheck/        Fails when a TLS connection could be made below TLS 1.3
pkg/collector/       Metric collection from /proc, /sys, cgroups and ioctls
pkg/monitor/         Snapshot aggregation and subscriber broadcast
pkg/delta/           Sparse patches between consecutive snapshots
pkg/alert/           Threshold rules evaluated against a snapshot
pkg/config/          Layered settings, reloadable without a restart
pkg/fleet/           Peer polling, roll-up and the aggregator tree
pkg/nodename/        What a fleet node's name may be
pkg/metrics/         What a snapshot is as Prometheus metrics, scraped or pushed
pkg/prom/            Remote write and range queries: the optional history path
pkg/server/          HTTP server, event streaming and TLS
pkg/outbound/        HTTP clients for peers, remote write and queries
pkg/memlimit/        Go memory limit from the cgroup ceiling
pkg/sdnotify/        systemd notification protocol
pkg/watchdog/        systemd watchdog liveness from evidence
pkg/cli/             Terminal rendering
pkg/types/           Shared data structures and typed errors
internal/tlsconf/    The TLS 1.3 configuration of every listener and client
internal/            Build, test and CI tooling: pins, tsgen, buildtags, tlscheck, github, await, deadpeer
test/integration/    End-to-end tests, run in build/docker/devcontainer
test/desktop/        The Cinnamon applet tested in a real Cinnamon session
extensions/          Cinnamon applet
deploy/              systemd unit and example configuration
```

---

## License

Copyright 2026 Jeremy Hahn. Licensed under the [Apache License, Version 2.0](LICENSE).
