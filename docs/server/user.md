# Server — using it

> **Status: NORMATIVE** · Scope: building, running and operating `sysmon serve`, on a host or in a container · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

## Prerequisites

- The server binary, `sysmon-server` (or `sysmon`). Build it with the steps
  under [Deployment](#deployment), install it as a supervised service with the
  [deployment guide](../deployment/user.md), or run it in a
  [container](#containers).
- A bind address on an interface you trust. There is **no authentication**:
  anything that can reach the port can read hostnames, the process list, disk
  serial numbers and network configuration. Bind to loopback, or put an
  authenticating proxy in front.

## First run

```bash
sysmon-server serve --addr 127.0.0.1:8080
```

Open `http://127.0.0.1:8080`. For a quick check from a shell:

```bash
curl -s http://127.0.0.1:8080/api/version
curl -s http://127.0.0.1:8080/api/snapshot | jq .host
```

## Common tasks

- **Change the refresh rate.** The dropdown in the dashboard, or
  `curl -X POST -d '{"interval_ms":5000}' http://host:8080/api/interval`. Both
  accept `500`, `1000`, `5000`, `10000`, `15000`, `30000` and `60000`. The rate
  is shared by everyone viewing the node.
- **Serve HTTPS.** Add `--tls-cert` and `--tls-key`, and use `https://`; see
  [Terminating TLS](#terminating-tls-in-sysmon-instead).
- **Use a config file.** Put settings in `/etc/go-sysmon/sysmon.yaml` (or pass
  `--config`). Reload it with `kill -HUP <pid>`, or with `systemctl reload
  go-sysmon` for the unit `make deploy` installs; set `server.watch: true` to
  reload when the file changes. The dashboard's
  settings view shows what is in force; the journal lists settings that await a
  restart. See [Configuration](../configuration/user.md).
- **Set alert thresholds.** The `alerts:` section of the config file; see
  [Alerts](../alerts/user.md).
- **Watch many machines.** List them under `fleet.peers`; the dashboard shows a
  fleet view. See [Fleet](../fleet/architecture.md).
- **Scrape or keep history.** Every build serves `/metrics`. Pushing to a
  history store and charting from it need a build with Prometheus support; see
  [Prometheus and history](../prometheus-metrics/user.md).
- **Write your own client.** See the [API reference](api.md).
- **Stop it.** `Ctrl+C` or `SIGTERM`; connected browsers are told the stream is
  closing.

## Containers

```bash
docker compose up -d      # then open http://localhost:8080/
```

A monitor in a container has a problem most containerised services do not:
containers exist to hide the host, and this program's job is to see it. The
settings below give it back that view.

### The host has to be Linux

The *host kernel* has to be the one you want to measure. Everything sysmon reads
is a Linux interface: `/proc`, `/sys`, hwmon, cgroups, SMART ioctls, DMI.

On Docker Desktop for macOS or Windows, containers run inside a Linux virtual
machine. `--pid=host` joins that VM's process table, `-v /sys:/sys` mounts that
VM's sysfs, and `--network=host` refers to that VM's interfaces. The container
starts and the dashboard fills with the VM's numbers, not your laptop's, and
nothing looks wrong.

There is no workaround, because the data does not exist on the host to read.
Run sysmon on a Linux machine and point a browser at it. WSL2 has the same
limit: you get the WSL VM's kernel, which is real and worth monitoring, but it
is not Windows.

### docker run, without compose

The compose file is the supported path. The equivalent command is:

```bash
docker run -d --name sysmon \
  --pid=host \
  --network=host \
  -v /sys:/sys:ro \
  -v /sys/fs/cgroup:/sys/fs/cgroup:ro \
  -v /etc/os-release:/etc/os-release:ro \
  -e SYSMON_SERVER_ADDR=:8080 \
  ghcr.io/jeremyhahn/go-sysmon:latest
```

`SYSMON_SERVER_ADDR=:8080` is already the image's default; it is spelled out
here because it is the setting to change. The image's command is plain `serve`,
which reads the address from that variable, as does the
[healthcheck](#healthcheck).

Add `-v /var/run/docker.sock:/var/run/docker.sock:ro` for image inventory, and
`--privileged` for [SMART](#smart-needs-privileged). There is no flag for the
socket: mounting it is the decision, and sysmon uses it when it can open it.

If your shell is zsh with `CORRECT_ALL` enabled it will offer to "fix" the bind
mounts (`/sys:/sys:ro` → `/sys/sys:ro`). Answer `n`, or prefix the command with
`nocorrect`.

### Ports

With `--network=host` (`network_mode: host` in compose) the container binds the
host's network directly. The listen address alone decides the port, and a `-p`
or `ports:` mapping would do nothing. If something already holds the port the
container exits immediately:

```
Error: server start: listen tcp :8080: bind: address already in use
```

With `-d` you will not see that. **When a detached container does not come up,
`docker logs sysmon` has the answer**: every startup failure is written there
before the process exits. Pick another port with `-e SYSMON_SERVER_ADDR=:9090`,
or under `environment:` in compose.

### What each setting buys

Without host access the container reports the container:

| | Plain `docker run` | With host access |
|---|---|---|
| Processes | this container's only | every process on the host |
| Hostname | the container ID | the host's name |
| Interfaces | the container's veth | every interface, with bridges and bonds |
| Containers | none | every container on the host |
| Core temperatures | none | every hwmon sensor |

The CPU list looks right either way, which makes this easy to miss:
`/proc/cpuinfo` is not namespaced, so the container shows every core beside a
process list of one.

| Setting | Without it |
|---|---|
| `pid: host` | Process list is just this container. No VM is discoverable, because guests are identified from the hypervisor's `/proc/<pid>/cmdline` |
| `network_mode: host` | You see the container's veth pair instead of real NICs, bridges, bonds and wifi |
| `-v /sys:/sys:ro` | No CPU topology or frequencies, no hwmon temperatures, no fans, no thermal zones, no RAPL power, no disk queue stats |
| `-v /sys/fs/cgroup:/sys/fs/cgroup:ro` | No container metrics. **This is a separate mount from `/sys`** — mounting `/sys` alone is not enough, which is the easiest thing here to get wrong |
| `-v /etc/os-release:/etc/os-release:ro` | Distribution shows as Debian (the image), not the host |
| `-v /var/run/docker.sock:/var/run/docker.sock:ro` | No image inventory. Container CPU, memory and I/O still work: those come from cgroups |

Run `docker compose exec sysmon sysmon-server doctor` to check SMART, memory
module details, cgroups, the runtime socket and the memory limit under the
current settings. It
does not check `pid: host`, `network_mode: host` or temperatures.

The Containers and Virtualization tabs never disappear here for want of a
runtime or hypervisor. The dashboard hides them only on proof that none is
installed, and the host's binaries and sockets are not in the container's
filesystem, so finding none of them proves nothing. What the container can
see still counts: the mounted docker socket, sysmon's own container in the
cgroup tree, and, with `pid: host`, the host's VMs. See
[virtualization](../collector/architecture.md#virtualization).

### SMART needs privileged

| Configuration | SMART |
|---|---|
| `--cap-add SYS_RAWIO --device=/dev/nvme0n1` | none |
| `--cap-add SYS_ADMIN --cap-add SYS_RAWIO --device=...` | none |
| `--privileged` | every disk |

Passing the block device plus the obvious capabilities is not enough. For an
NVMe disk, sysmon asks the controller node (`/dev/nvme0`), not the block device
(`/dev/nvme0n1`), and a plain container has neither. `--privileged` exposes
every device node and grants every capability, so it is the supported way to
read SMART from a container.

Whether that trade is right depends on the machine. Privileged is close to root
on the host. Where you already trust what runs there, it is reasonable. On a
shared host it is not, and losing disk health is the better outcome. The
compose file ships **unprivileged** and documents the one-line change.

### Container or service

With `pid: host`, `network_mode: host` and `/sys` mounted, the isolation is
mostly gone: you are getting packaging, not sandboxing. The packaging is still
worth having. It pins a version cleanly, drops into a Kubernetes DaemonSet, and
upgrades by changing a tag.

If you want isolation rather than convenience, run the binary under systemd
with the hardened unit that the [deployment guide](../deployment/user.md)
installs.

### Healthcheck

The image's `HEALTHCHECK`, and the compose file's, run
`sysmon-server healthcheck`. It requests `/readyz` — readiness, not liveness: it
fails while the collector is stalled or the server is draining, not only when
the process is gone ([API reference](api.md#get-readyz)) — and exits 0
only on a `200`. Anything else exits non-zero with an error that gives the
reason, and the URL when there is one. Each probe gives up after 3 seconds
(`--timeout`).

It finds the address exactly as `serve` does: `--addr` (and `--tls-cert`,
`--tls-key`, `--config`) on its own command line, then the `SYSMON_SERVER_*`
environment, then the config file, then the default `:8080`. A wildcard or
empty host (`:8080`, `0.0.0.0:…`, `[::]:…`) is probed on loopback
(`127.0.0.1` or `::1`). With `server.tls_cert` and `server.tls_key` set it
probes over https without verifying the certificate: the question is whether
this host's server answers, not who it is.

To move the address, change it where both commands read it:

- the environment: `-e SYSMON_SERVER_ADDR=:9090`, or `environment:` in compose;
- the config file: `server.addr` in a mounted `/etc/go-sysmon/sysmon.yaml`;
- or, if you must pass `--addr` to `serve`, pass the same `--addr` to the probe
  by overriding the healthcheck:
  `--health-cmd '/usr/local/bin/sysmon-server healthcheck --addr :9090'`
  (`test:` in compose).

**An `--addr` given only to `serve` is not seen by the probe.** The healthcheck
is a separate process and does not read `serve`'s command line; it probes the
address from the environment or the file, finds nothing there, and the container
reports `unhealthy` while serving normally. `serve` says so at start: when the
address it listens on is not the one the probe would find without flags, it logs
one warning naming both. `docker logs sysmon` shows it:

```
level=WARN msg="healthcheck: sysmon-server healthcheck will not find this listener; set SYSMON_SERVER_ADDR or server.addr in the config file instead of passing --addr to serve" listening=127.0.0.1:8081 probed=:8080
```

The same warning appears on a host that runs `serve --addr` outside a
container; there it is harmless unless something runs the probe.

### The image

- `ghcr.io/jeremyhahn/go-sysmon:<version>` for every release. Pin one in
  production.
- `:latest`, which until 1.0 follows every release, `-alpha` included. From
  1.0 on it follows only stable `vX.Y.Z` releases.
- linux/amd64 and linux/arm64.
- Debian-based. The binary links glibc, because NVIDIA GPU support needs CGO,
  so a musl base such as Alpine would need a separate toolchain.
- Built without the `prometheus` tag. It serves `/metrics`, and does not push to
  Prometheus or chart history; see
  [which builds keep history](../prometheus-metrics/user.md#which-builds-keep-history).

Only the server build is containerised. The desktop build links GTK and WebKit
for a native window, which is meaningless without a display and would add
many shared libraries.

To build the image yourself:

```bash
docker build -t go-sysmon:dev --build-arg VERSION=dev .
```

The Dockerfile builds the frontend and the binary from source in separate
stages, so it needs no prebuilt artifacts.

The final stage, `runtime`, upgrades Debian's packages, so an image holds the
security fixes published up to the moment it was built. Docker reuses that
layer from its cache on a rebuild; to take newer fixes, rebuild the one stage:

```bash
docker build --no-cache-filter runtime -t go-sysmon:dev --build-arg VERSION=dev .
```

CI, the release build and `make scan-image` all do this.

### Kubernetes

The same requirements apply, as a DaemonSet:

```yaml
spec:
  hostPID: true
  hostNetwork: true
  containers:
    - name: sysmon
      image: ghcr.io/jeremyhahn/go-sysmon:latest
      args: ["serve"]
      env:
        - { name: SYSMON_SERVER_ADDR, value: ":8080" }
      securityContext:
        privileged: true     # only if you want SMART; see above
      volumeMounts:
        - { name: sys,    mountPath: /sys,          readOnly: true }
        - { name: cgroup, mountPath: /sys/fs/cgroup, readOnly: true }
  volumes:
    - { name: sys,    hostPath: { path: /sys } }
    - { name: cgroup, hostPath: { path: /sys/fs/cgroup } }
```

### Configuration from a ConfigMap

Mount a ConfigMap over the config directory and the service reloads it when the
ConfigMap changes, with no restart. `/etc/go-sysmon/sysmon.yaml` is the default
path, so no `--config` flag is needed; `server.watch` turns the file watcher on.

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: go-sysmon
data:
  sysmon.yaml: |
    server:
      watch: true
    alerts:
      cpu_pct: 90
---
# In the DaemonSet above:
      volumeMounts:
        - { name: config, mountPath: /etc/go-sysmon, readOnly: true }
  volumes:
    - { name: config, configMap: { name: go-sysmon } }
```

The kubelet does not rewrite `sysmon.yaml` in place. It writes the new contents
into a fresh timestamped directory and swaps the `..data` symlink onto it, so
the file the service names is a symlink that never changes. The watcher follows
every symlink on the config path and reloads when any of them is swapped; see
[what the file watcher reloads](../configuration/user.md#what-the-file-watcher-reloads-and-when).

- **Do not mount the file with `subPath`.** A `subPath` mount is a bind mount of
  the file as it was when the pod started, and the kubelet never updates it. Mount
  the whole ConfigMap as a directory, as above.
- **Updates are not instant.** The kubelet applies a changed ConfigMap on its
  next sync of the pod, typically within a minute. The service reloads as soon
  as the swap lands.

Settings consumed at startup (`server.addr`, the TLS files,
`server.trusted_proxies`, `server.watch` itself, and everything under
`fleet.tls` and `bmc`) still need the pod restarted; a reload reports them as
deferred.

## Deployment

The server binary embeds the dashboard, so deploying it is copying one file. No
assets, no config, no database and no runtime are needed on the target.

### Which binary

`make build` produces two binaries from the same source, with the same
subcommands and the same dashboard. They differ in their build tags, and so in
what they link and which features they carry.

| | `bin/sysmon` | `bin/sysmon-server` |
|---|---|---|
| Build tags | `desktop,production,webkit2_41,nvml,systray` | `prometheus,nvml` |
| Shared libraries | GTK, WebKit, libsoup and their dependencies | libc and the dynamic loader |
| Native GUI window | yes | no |
| CLI and `serve` | yes | yes |
| Pushes and charts history | no | yes |
| Runs without the GUI libraries | **no** | yes |

The dynamic linker resolves the GUI libraries before the program starts, so a
missing one is a loader error:

```
bin/sysmon: error while loading shared libraries:
        libglib-2.0.so.0: cannot open shared object file
```

Workstations get `sysmon`. Servers get `sysmon-server`. Run `sysmon doctor`
anywhere to see what that build can do on that machine.

### Building

You need:

- **Go**, at least the version `go.mod`'s `go` directive names. Go downloads it for
  you.
- **Node.js**, the LTS release in `.node-version`, which builds the embedded
  dashboard.
- **CGO and a C compiler**. NVIDIA GPU support does not compile without them.
- **Linux with glibc.**

| Target | What it does |
|---|---|
| `make build` | Frontend, then both binaries |
| `make build-server` | The portable binary only; no GTK or WebKit needed |
| `make build-desktop` | The desktop binary only |
| `make release-build` | Stripped, trimmed server binary into `dist/` |
| `make release-build-desktop` | The same for the desktop binary |

The desktop binary also links GTK 3 and WebKit2GTK, at build time *and* at run
time. `make deps` picks the right packages for your distribution. By hand:

```bash
# Debian, Ubuntu, Mint
sudo apt install pkg-config build-essential libgtk-3-dev \
    libwebkit2gtk-4.1-dev libsoup-3.0-dev

# Fedora, RHEL
sudo dnf install pkgconf-pkg-config gcc gtk3-devel \
    webkit2gtk4.1-devel libsoup3-devel

# Arch
sudo pacman -S pkgconf base-devel gtk3 webkit2gtk-4.1 libsoup3
```

At run time the desktop binary needs the non-`-dev` equivalents:
`libgtk-3-0`, `libwebkit2gtk-4.1-0`, `libsoup-3.0-0`, `libglib2.0-0`.
`sysmon doctor` names whatever is missing and prints the install command.

`WITH_SYSTRAY=0` drops the tray from the desktop build. Without the tray,
closing the window quits. The development targets are in the
[server contract](engineering.md#make-targets).

### Running it

```bash
bin/sysmon-server serve --addr :8080                  # every interface
bin/sysmon-server serve --addr 192.0.2.10:8080        # one interface
bin/sysmon-server serve --addr :8080 --interval 500   # faster polling
```

The desktop binary serves the identical dashboard, on a host that has the GUI
libraries. The flags are in [the CLI page](cli.md), and the other commands in
[the CLI reference](../cli/cli.md).

### Installing on another host

For a supervised service that starts at boot, use `make deploy HOST=<host>`. It
installs the binary, a dedicated service account and a hardened systemd unit;
see the [deployment guide](../deployment/user.md).

To drop a build somewhere and run it by hand, use `make deploy-binary
HOST=<host>`. It builds the binary, refuses a target that is not x86-64, prints
the target's glibc version without comparing it, copies the binary and runs its
`version` command there. Nothing supervises the result and nothing starts it at boot. Its
variables are in [the deployment CLI page](../deployment/cli.md#make-deploy-binary).
Without Make:

```bash
make build-server
scp bin/sysmon-server metrics.example.com:/tmp/
ssh metrics.example.com 'sudo install -m 0755 /tmp/sysmon-server /usr/local/bin/'
ssh metrics.example.com '/usr/local/bin/sysmon-server serve --addr :8080'
```

The target needs:

| Requirement | Why |
|---|---|
| Linux, matching architecture | The binary is compiled for one. A released binary needs no more than the architecture's baseline CPU ([below](#which-cpus-a-binary-starts-on)) |
| glibc at least as new as the newest glibc version the binary references | The binary is dynamically linked. The build host's own glibc can be newer |
| A free TCP port | The dashboard listens on it |

To find the minimum glibc a binary requires:

```bash
objdump -T bin/sysmon-server | grep -o 'GLIBC_[0-9.]*' | sort -uV | tail -1
```

If the target's glibc is older, build on the target, or build in a container
based on the target's distribution.

### Which CPUs a binary starts on

The released binaries start on every CPU of their architecture: any x86-64
CPU for `linux-amd64`, any ARMv8-A CPU for `linux-arm64`. Go builds for its
default `GOAMD64=v1`, and its runtime uses newer instructions where it detects
them, so a newer CPU loses nothing.

The Go setting is not the whole answer, because the build uses CGO. The C
toolchain that does the link supplies the startup code, and a toolchain that
targets a newer CPU level records that level in the binary's ELF notes. glibc
then refuses the binary on an older CPU before the program starts:

```text
CPU ISA level is lower than required
```

The release builds its binaries inside the `Dockerfile`'s builder image, so the
binaries and the container image come from one toolchain. `make lint` fails if
the two images ever differ (`make check-release-builder`). After the build,
`make check-cpu-baseline` fails the release if a binary's notes demand more than
the baseline.

To check any binary, such as one you built on your own host:

```bash
make check-cpu-baseline BINARIES=bin/sysmon-server
```

A binary built with `make build` takes its CPU level from the host's C
toolchain. If the check fails, build in the builder image the `Dockerfile`
names. The check reads the notes the toolchain wrote and does not disassemble
anything. arm64 has no such note, so for an arm64 binary it can only confirm
that none is present.

### Writing your own systemd unit

`make deploy` installs a more thorough version of this unit, with a dedicated
service account, resource caps and sandboxing. If you would rather write one by
hand:

```ini
# /etc/systemd/system/sysmon.service
[Unit]
Description=go-sysmon web dashboard
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/sysmon-server serve --addr :8080 --interval 1000
Restart=on-failure
RestartSec=5s

# The dashboard exposes host inventory and process listings and has no
# authentication, so run it unprivileged and confine what it can reach.
User=nobody
Group=nogroup
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now sysmon
systemctl status sysmon
```

Running as `nobody` costs you SMART data, DIMM detail and the drive-slot IPMI
fallback, which need device access. To get them back, add the lines the
`make deploy` unit carries:

```ini
PrivateDevices=no
SupplementaryGroups=disk
AmbientCapabilities=CAP_SYS_ADMIN CAP_DAC_OVERRIDE
CapabilityBoundingSet=CAP_SYS_ADMIN CAP_DAC_OVERRIDE
```

[Privileges](../deployment/architecture.md#privileges) says what each line
opens, and why directly attached SATA and SAS drives still read `unreadable`.
You can also accept the reduced detail. `sysmon doctor`, run as the service's
user, says whether SMART and DIMM details are readable; it does not check the
IPMI fallback or RAPL. RAPL energy readings need read access to
`/sys/class/powercap/`.

### Logging

Diagnostics go to stderr, not stdout. That is what keeps `sysmon cpu --json |
jq` parseable, and it means a plain redirect captures nothing:

```bash
sysmon-server serve > /tmp/sysmon.log                        # empty file
sysmon-server serve --log-file /var/log/sysmon/server.log    # what you wanted
```

`--log-file` appends, so a restart keeps the earlier log. It, `--log-level` and
`--log-format` are [global flags](../cli/cli.md#global-flags). Under
systemd, leave `--log-file` off and let the journal take stderr
(`journalctl -u sysmon -f` for the unit above, `journalctl -u go-sysmon -f` for
the one `make deploy` installs).

A condition that cannot change while the process runs, such as an unreadable
SMBIOS table or a SMART ioctl refused for lack of privileges, is reported once
per run (once per device, where it is per-device), with a `note` field saying
so.

### Behind a reverse proxy

No upgrade headers are needed — the stream is an ordinary HTTP response. What
it does need is for the proxy to stop buffering it and to allow a long-lived
read, or the dashboard freezes on its first frame.

```nginx
server {
    listen 443 ssl;
    server_name sysmon.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
    }

    location /api/events {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        # Buffering is the whole problem: nginx would otherwise hold events
        # until its buffer filled, which for a stream means indefinitely.
        proxy_buffering off;
        proxy_cache off;

        # A stream that is working as intended never finishes.
        proxy_read_timeout 86400;
    }
}
```

The server already sends `X-Accel-Buffering: no`, which nginx honours on its
own; the explicit `proxy_buffering off` documents the requirement for proxies
that do not read that header.

### Trusted proxies

Behind a proxy, every request reaches go-sysmon from the proxy's address, over
plain HTTP when the proxy terminates TLS. So by default the logs name the proxy
as the client, and `Strict-Transport-Security` is never sent; the proxy has to
send it. Name the proxy and go-sysmon reads what the proxy says about the
client instead:

```yaml
server:
  trusted_proxies:
    - 127.0.0.1/32
    - 198.51.100.0/24
```

or `--trusted-proxies 127.0.0.1/32,198.51.100.0/24` (repeatable), or
`SYSMON_SERVER_TRUSTED_PROXIES=127.0.0.1/32,198.51.100.0/24`.

| Property | Behaviour |
|---|---|
| Default | empty: no peer's forwarding headers are read |
| Entries | CIDR prefixes, IPv4 or IPv6. A lone address is refused; write `/32` or `/128` for one host. An invalid entry stops startup with an error |
| Applied | at startup only; a reload that changes it is logged as needing a restart |
| Settings view | `(configured)` or `(not set)`; the prefixes themselves are withheld |

For a request whose **immediate peer** is in the list, go-sysmon reads
`Forwarded` (RFC 7239) when present and well-formed, and otherwise
`X-Forwarded-For` and `X-Forwarded-Proto`. A chain of hops is walked from the
right, past every trusted address, to the first address that is not trusted:
that is the client. Everything to its left was written by the client itself
and may be invented. `proto` is read from the same `Forwarded` element; of
`X-Forwarded-Proto`, the right-most entry counts. When the client used HTTPS,
HSTS is sent. A request that reached go-sysmon itself over TLS gets HSTS
whatever the headers say.

What the proxy reports is used for **two things only**: whether HSTS is sent,
and the client address in logs. It authenticates nothing, redirects nothing,
and builds no URLs.

The threat this guards against is a spoofed header. Anyone can send
`X-Forwarded-For: 192.0.2.1` or `Forwarded: proto=https`; believing it from
any peer would let a client pick the address it is logged under. So:

- Forwarding headers from a peer **not** in the list are ignored entirely.
- List only the proxies themselves, as narrowly as you can. A broad prefix
  such as `0.0.0.0/0` trusts every client's headers, which is the spoofing
  this setting exists to prevent.
- Make the proxy overwrite or append to these headers, never pass a client's
  through unexamined (nginx: `proxy_set_header X-Forwarded-For
  $proxy_add_x_forwarded_for;` and `proxy_set_header X-Forwarded-Proto
  $scheme;`).

A malformed header, or one over 4 KiB, is ignored, never answered with an
error: the request is served as if the header were absent, and a malformed
`Forwarded` falls back to the `X-Forwarded-*` headers.

### Under a sub-path

The dashboard can be mounted anywhere under another site, for example at
`https://platform.example.com/sysmon/`. Every URL the page uses, for its
scripts, stylesheet, event stream and API calls, is relative to the page, so
under `/sysmon/` it asks for `/sysmon/assets/index.js` and
`/sysmon/api/events`. Nothing needs configuring in sysmon. The proxy only has
to strip the prefix, so sysmon sees the paths it serves at its own root:

```nginx
location = /sysmon {
    return 301 /sysmon/;
}

location /sysmon/ {
    # The trailing slash on both sides strips the prefix:
    # /sysmon/api/events reaches sysmon as /api/events.
    proxy_pass http://127.0.0.1:8080/;
    proxy_http_version 1.1;
    proxy_buffering off;
    proxy_cache off;
    proxy_read_timeout 86400;
}
```

The redirect from `/sysmon` to `/sysmon/` matters. Relative URLs resolve
against the page's directory, and without the slash that directory is `/`, so
the page would ask for `/api/events`, outside the prefix.

The security headers need no change under a prefix. The Content-Security-Policy
allows `'self'`, which is the origin, whatever the path.

### Terminating TLS in sysmon instead

A proxy is not required for HTTPS. The server can hold the certificate itself:

```bash
sysmon serve --addr :8443 \
    --tls-cert /etc/ssl/sysmon.crt \
    --tls-key /etc/ssl/sysmon.key
```

Both flags must be given together. An unreadable or mismatched key pair fails at
startup with a `tls config:` error rather than at the first request.

**Only TLS 1.3 is served.** A browser, script or aggregator that speaks TLS 1.2
at most is refused with a `protocol version` alert, and no setting accepts it.
Upgrade that client, or put a proxy that still accepts TLS 1.2 in front.

### Before you expose it

The dashboard has no authentication. It publishes hostnames, the full process
list, disk serial numbers and network configuration.

The event stream is subject to the browser's same-origin policy, so a random
web page cannot read it cross-origin. That is not authentication: anything that
can route to the port and is not a browser reads everything.

Bind it to a private interface (`--addr 192.0.2.10:8080`, or
`SYSMON_SERVER_ADDR=192.0.2.10:8080` for a container) or put an authenticating
proxy in front of it. Binding to `:8080` listens on everything.

Every response carries a strict Content-Security-Policy, `nosniff` and the
other browser [security headers](api.md#security-headers). They protect a
browser viewing the dashboard and do not restrict who can read it.

## Troubleshooting

- **`Error: … address already in use`.** Another process holds the port; pick
  another `--addr`.
- **`Error: tls config: …`.** The certificate and key must be given
  together, be readable and match.
- **A client reports `protocol version` or `unsupported protocol`.** It does not
  speak TLS 1.3, the only version served
  ([Terminating TLS](#terminating-tls-in-sysmon-instead)).
- **The dashboard loads but data is old.** Check the interval; a 60 s interval
  updates once a minute.
- **Fleet peers show unreachable.** Check the peer URL, firewall and, for HTTPS
  peers, the `fleet.tls` settings; a bad CA file stops startup rather than
  appearing as unreachable peers. An HTTPS peer must speak TLS 1.3.
- **A setting did not change after reload.** The journal lists settings that
  need a restart (for example the listen address).
- **Browser behind a proxy sees no live updates.** The proxy is buffering the
  stream; disable response buffering for `/api/events`
  ([Behind a reverse proxy](#behind-a-reverse-proxy)).
- **Blank SMART values.** The process may lack permission; run `sysmon
  doctor` as the same user ([CLI guide](../cli/user.md)).
- **A container shows one process and no temperatures.** It cannot see the host;
  see [What each setting buys](#what-each-setting-buys).
- **A container is `unhealthy` but serves normally.** The probe asks a different
  address; see [Healthcheck](#healthcheck).
