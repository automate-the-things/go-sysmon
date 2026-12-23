# Remote deployment architecture

> **Status: NORMATIVE** · Scope: `make deploy`, the systemd unit and the service account · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

## The problem

Running sysmon as a service needs more than the binary: a port, a unit file,
an account, enablement at boot. This feature is one command that leaves a remote host running
the dashboard, supervised, surviving reboot, and reproducible on the next host.

## The shape chosen

`make deploy` builds the server binary **on the build host**, copies it to the
target over the SSH connection it already has, creates a dedicated service
account, installs an environment file and a systemd unit, and starts the
service.

```
  build host                                    target host
  ----------                                    -----------
  make build-server ──┐
                      │  scp
                      └────────────────▶ /usr/local/bin/sysmon-server
  deploy/sysmon.env.example ── scp ────▶ /etc/go-sysmon/sysmon.env  (created once)
  deploy/go-sysmon.service  ── scp ────▶ /etc/systemd/system/go-sysmon.service
                                              │
                                              ▼
                                    systemctl enable --now
                                              │
                                              ▼
                              one process, one TCP listener
```

The target needs systemd, SSH key access and sudo. It does **not** need a
container runtime, a Go toolchain, Node, a registry account, or network access
to anything except the machine deploying to it.

### Why the binary runs directly under systemd, and not in a container

sysmon ships a `Dockerfile` and a `docker-compose.yml`, and running it in a
container is a supported way to use the program
([Containers](../server/user.md#containers)). It is not what this feature
does, and the reason is the kind of host this deploys to.

A container gives isolation you then have to spend back. A monitor that can
only see its own namespace is not a monitor, so the container has to run with
`pid: host`, `network_mode: host` and bind mounts of `/proc`, `/sys` and the
host's root — at which point the isolation is gone and what remains is a
runtime to install, keep patched and debug. On a machine whose entire job is
running one or two monitoring daemons, that is a dependency bought for nothing.

Running the binary directly also makes the sandbox *stronger*, not weaker. The
systemd directives in the unit (see [Privileges](#privileges)) hold the service
to two capabilities, make the whole filesystem read-only and restrict the
syscall set. The host-networked, host-PID container gives those controls up.

Rejected alternatives, and why:

| Alternative | Rejected because |
|---|---|
| Container under systemd | Adds a runtime to a host that needs no other containers, and the isolation has to be disabled for the program to work at all. |
| Distribution package (`.deb`) | Needs build and signing infrastructure this project does not have, and a repository to serve it from. Worth revisiting if sysmon is ever installed on many hosts. |
| Configuration-management module | Same reach as this script for one host, and a dependency the target would have to carry. |
| Pull-based (target fetches a release) | Makes the target depend on a registry or release host being reachable and authenticated at install time. The SSH connection is already required and already authenticated. |

### Why the environment file is never overwritten

`make deploy` creates `/etc/go-sysmon/sysmon.env` once and then treats it as the
operator's. A deploy that resets a hand-tuned interval or bind address is a
deploy that gets run once and then avoided. Nothing in the file is a build
output, so unlike a container image tag there is no field the deploy needs to
reclaim.

### Why the glibc check exists

The binary is dynamically linked, because CGO is required — the NVIDIA NVML
dependency does not build without it. A build host with a newer glibc than the
target therefore produces something that will not start there, and the symptom
is a dynamic-linker error at exec time that systemd reports as a failed unit
with no obvious cause.

The check compares the highest `GLIBC_x.y` symbol version the binary actually
references (read with `objdump -T`) against the target's runtime version, rather
than comparing the two hosts' glibc versions. A binary usually references
symbols older than the glibc it was built against, so comparing the hosts would
reject combinations that work.

## Component boundaries

| Piece | Path | Owns |
|---|---|---|
| Entry point | `Makefile` (`deploy`) | Variable defaults, passing them to the script |
| Orchestration | `scripts/deploy.sh` | Preflight, copy, install, verification |
| Supervision and sandbox | `deploy/go-sysmon.service` | Boot ordering, restart policy, privileges, resource caps |
| Settings | `deploy/sysmon.env.example` | Defaults seeded into the target's env file |

Nothing here touches `pkg/` or `cmd/`. The deployment feature deploys the server
build exactly as it is; it does not change what sysmon does or how it collects,
and a change in collection behaviour is never a change to this feature.

## Data flow, and what is persisted

**Nothing is persisted.** sysmon reads the host live and keeps no history —
there is no database, no volume, no state directory, and nothing to back up or
migrate. Stopping the service loses no data because there is none. The unit
deliberately declares no `StateDirectory`, no `CacheDirectory` and no
`ReadWritePaths`; if one of those appears, something has started keeping state
and that is a design change, not a deployment detail.

The installation footprint is three paths:

| Path | Written by | Survives redeploy |
|---|---|---|
| `/usr/local/bin/sysmon-server` | every deploy | replaced each time |
| `/etc/systemd/system/go-sysmon.service` | every deploy | replaced when it changes |
| `/etc/go-sysmon/sysmon.env` | first deploy only | yes, never overwritten |

`sysmon.env` is the one piece of local state the deployment creates. It is
configuration, not data: deleting it and redeploying restores the shipped
defaults and loses nothing but the operator's own edits.

The service also reads `/etc/go-sysmon/sysmon.yaml`, which holds the alert,
fleet, Prometheus and BMC settings
([configuration](../configuration/user.md)). The deploy neither creates nor
changes it, and the service runs on its defaults without it.

## Liveness: the watchdog

`Type=exec` reports a unit active while the binary exists. It says nothing about
whether a request can be answered.

The unit is `Type=notify` with `WatchdogSec=60`. The service pings at half that,
and **only when both of these held in the same interval**:

1. **A real HTTP request to its own listener succeeded.** `GET /api/version`
   over the address the listener actually bound — not the configured string,
   which is frequently not dialable (`:8081` has no host; a specific bind
   address is not loopback). The response body is read, not just the status: a
   response whose headers arrived before a stall and whose body never followed
   is a served request only if nobody looks.
2. **The monitor collected within three polling intervals.** Three rather than
   one, because a single missed tick is ordinary on a loaded host and
   restarting for it would make the watchdog a source of outages. The interval
   is re-read on every check, since it is settable at runtime.

Each covers what the other cannot. A check that does not cross the listener
cannot see a stalled accept; equally, a server
answering promptly with readings from before its poll loop stalled looks
perfect to the probe.

**No bare ticker.** A goroutine that pings on a `time.Ticker` allocates
nothing, so it keeps pinging through a garbage-collection stall that has parked
every other goroutine in the process. The tests assert the **absence** of
pings, because a test that only checks pings arriving passes against a bare
ticker.

The notification variables are cleared from the environment after use, so
nothing this process starts can satisfy a watchdog it has stopped satisfying.

Each notification write is bounded by one second (`sdnotify.SendTimeout`).
`sd_notify` is fire-and-forget, and a manager that has stopped draining its
socket would otherwise block the write — and the watchdog loop with it —
forever. A send that misses the bound returns `*types.NotifySendError`
wrapping `os.ErrDeadlineExceeded`.

To check it on a host, run the binary under a transient unit with
`WatchdogSec=10` and send it `SIGSTOP`: systemd logs
`Watchdog timeout (limit 10s)!` and kills it. With `Restart=always` that is a
restart.

## Privileges

**The service runs as a dedicated unprivileged system account with two
capabilities**, and each is there for a device node:

| Unit line | Why |
|---|---|
| `PrivateDevices=no` | Shows the host's `/dev` to the service. `/dev/nvmeN`, `/dev/sdX` and `/dev/ipmi0` are hidden otherwise, and no grant reaches them. |
| `SupplementaryGroups=disk` | Opens the `root:disk 0660` block nodes, such as `/dev/sdX`. |
| `AmbientCapabilities=CAP_SYS_ADMIN CAP_DAC_OVERRIDE` | `CAP_SYS_ADMIN` lets the service make the NVMe admin passthrough ioctl (SMART on `/dev/nvmeN`) and the MegaRAID passthrough (drives behind a PERC). `CAP_DAC_OVERRIDE` lets it open those `root:root 0600` nodes, and `/dev/ipmi0` for the [drive-slot](../collector/architecture.md#drive-slots) IPMI fallback. |
| `CapabilityBoundingSet=CAP_SYS_ADMIN CAP_DAC_OVERRIDE` | Has to list the ambient set. An empty bounding set drops it. |

Every other metric surface reads the same as root and unprivileged: CPU
package temperatures, PSI pressure stalls, per-interface counters with driver
and bond detail, cgroup v2 container metrics, load averages, disk utilisation,
and the full process list with command lines. Without the grants, every disk
reads `smart_status` "unreadable".

**The cost.** `CAP_DAC_OVERRIDE` bypasses every file permission check, so
`/etc/shadow` is readable to the process. `ProtectSystem=strict` and
`ProtectHome=yes` still keep the filesystem read-only and `/home` hidden, and
the service never serves a file it reads. `CAP_SYS_ADMIN` is broad. The
syscall filter, `RestrictNamespaces=`, the `ProtectKernel*=` lines and
`NoNewPrivileges=` stay in place to fence it.

**`CAP_SYS_RAWIO` is withheld.** The kernel requires it for the ATA passthrough
(`HDIO_DRIVE_CMD`, then SG_IO) that reads SMART from `/dev/sdX`. Without it, a
directly attached SATA or SAS disk has the `smart_status` `unreadable`, and its
`smart_reason` starts "refused by the kernel". Reading with the capability is
not confirmed on RAID-backed boot disks, such as Dell BOSS M.2 virtual disks.
NVMe drives and drives behind a MegaRAID controller do not need it.

**SMBIOS DIMM detail** (module manufacturer, part number, serial, speed, form
factor). The collector reads `/sys/firmware/dmi/tables/DMI`, which is `0400
root:root`, only when the process may. It never escalates: there is no `sudo`
and no setuid helper. Under the shipped unit, `CAP_DAC_OVERRIDE` covers this
read as well. Without that capability, the read fails and the module details
come from ghw where it has them. Some firmware fills the fields with placeholder
text such as `Manufacturer00` and `SerNum00`, which no grant improves.
`sysmon-server doctor` reports whether the account running it can read the
table, and how to grant access.

### The `/proc` hardening trap

Two directives in the unit are set to their *permissive* values on purpose, and
both are load-bearing:

- `ProtectProc=default` — `invisible` hides every process the service account
  does not own, so the process list and process count silently go to zero and
  the dashboard renders an apparently idle machine.
- `ProcSubset=all` — `pid` hides `/proc/meminfo`, `/proc/stat`, `/proc/net/dev`
  and `/proc/pressure`, so memory, CPU, network and PSI collection all stop
  returning data.

Neither failure produces an error. A future pass that "hardens" these because a
linter suggested it breaks the program in a way no test on the deploy path would
catch.

`RestrictAddressFamilies` must likewise keep `AF_NETLINK`: Go's
`net.Interfaces()` enumerates interfaces over a netlink socket, and dropping the
family empties the network panel rather than failing loudly.

## Network exposure

### Inbound

**One TCP listener serves everything**: the dashboard, the API, the metrics and
the health probes. The service opens no other port and no Unix socket of its
own.

| Port | Transport | Default | Set by |
|---|---|---|---|
| 8081 | HTTP, or HTTPS with a certificate configured | `:8081`, every interface | `SYSMON_ADDR` in `sysmon.env` |

The binary's own default is `:8080`. The deployed default is `:8081`, because
8080 is the port other services on a shared host are most likely to want.

These are all the routes the listener answers. None asks for a credential. The
[server API reference](../server/api.md) has the full request and response
shapes.

| Route | Accepts | Returns |
|---|---|---|
| `GET /` | nothing | The dashboard and its static files |
| `GET /api/snapshot` | nothing | This host's latest snapshot |
| `GET /api/snapshot/history` | nothing | The latest snapshot without the process list and the per-CPU flags |
| `GET /api/summary` | nothing | The node summary that a fleet aggregator polls |
| `GET /api/events` | `deltas=1` for changes only | A server-sent event stream of snapshots |
| `GET /api/interval` | nothing | The poll interval and the fleet poll interval |
| `POST /api/interval` | JSON up to 1 KiB: `interval_ms` (500, 1000, 5000, 10000, 15000, 30000 or 60000) and `scope` (`local`, the default, or `fleet`) | The intervals now in force |
| `GET /api/config` | nothing | The effective settings and the source of each. File paths, URLs and the BMC user name read `(configured)` or `(not set)` |
| `GET /api/fleet` | `q`, `offset`, `limit`, `anchor` | One page of the polled nodes, and the roll-up |
| `GET /api/fleet/rollup` | nothing | The fleet roll-up alone |
| `GET /api/fleet/subtree` | nothing | The node index and roll-up for a parent aggregator |
| `GET /api/fleet/nodes` | `name`, repeated, 1 to 1000 times | The named nodes |
| `GET /api/fleet/{name}/snapshot` | a node name | That node's full snapshot, fetched from it on demand |
| `GET /api/fleet/{name}/config` | a node name | That node's settings view, fetched from it on demand |
| `GET /api/history/metrics` | nothing | The metrics that can be charted, and whether history is enabled |
| `GET /api/history` | `metric`, `node`, `start`, `end`, `step` | One metric over at most 90 days, read from the configured Prometheus |
| `GET /api/version` | nothing | Version, commit and build date |
| `GET /metrics` | nothing | The latest snapshot in Prometheus text format |
| `GET /healthz` | nothing | 200 while the process answers |
| `GET /readyz` | nothing | 200 when readings are fresh, 503 with the reason when not |

`POST /api/interval` is the only route that changes anything. The change lasts
until the service restarts or reloads its configuration.

### Outbound

With no `sysmon.yaml` and no matching `SYSMON_*` variable, the service connects
to nothing off the host. These settings make it dial out:

| Setting | Connects to |
|---|---|
| `fleet.peers` | Each peer's sysmon server ([fleet](../fleet/architecture.md)) |
| `prometheus.remote_write_url` | The remote-write receiver ([Prometheus](../prometheus-metrics/user.md)) |
| `prometheus.query_url` | The Prometheus server that history is read from |
| `bmc.redfish_url` | The host's management controller, over HTTPS ([drive slots](../collector/architecture.md#drive-slots)) |

On the host itself it connects to the Docker or Podman Unix socket, when there
is one, to systemd's notification socket, and to its own listener for the
[watchdog](#liveness-the-watchdog) check.

## Trust boundaries

**Who can read the dashboard is decided by the bind address, or by a proxy in
front.** Every route answers any client that can reach the port. The responses
carry the hostname, the full process list including command lines, disk serial
numbers and network configuration. On any network the operator does not control,
one of these is required, not advisory:

1. **Bind one interface.** `SYSMON_ADDR=192.0.2.5:8081` takes the listener off
   every other interface.
2. **Put an authenticating proxy in front.** Bind loopback with
   `SYSMON_ADDR=127.0.0.1:8081`, so that only the proxy reaches it.

TLS encrypts the transport and does not identify the client, so it replaces
neither. See [access control](../server/architecture.md#a-word-on-access-control).

**The deployment mechanism runs `sudo` on the target over SSH.** It therefore
requires an account already trusted with root there, and grants no privilege
that account did not already have. It creates one account (`sysmon`) which has
no shell, no home directory and no sudo rights.

## What this feature deliberately does not do

- **It does not deploy the desktop build.** `bin/sysmon` links GTK, WebKit and
  libsoup and cannot start without a display; only `sysmon-server` is installed.
- **It does not install the Cinnamon applet or the system tray.** Those are
  workstation integrations, installed by `make install-extension-cinnamon` on
  the machine that has the desktop on it. They have no meaning on a headless
  host and the deploy will not put them there.
- **It does not install a container runtime, and does not run in one.** Where a
  runtime is present, the service reads container and image totals from it.
- **It does not migrate anything.** There is no prior state to carry forward, on
  the first deploy or the hundredth.
- **It does not remove or reconfigure anything already on the host.** It adds
  one account, one binary, one config directory and one unit.
- **It does not open firewall ports, configure TLS or install a reverse proxy.**
  Terminating TLS is supported by the server itself
  ([Serving over HTTPS](user.md#serving-over-https)) but is not automated here.
- **It does not deploy to more than one host per invocation.** A loop over hosts
  is the caller's business; the script's contract is one target.
