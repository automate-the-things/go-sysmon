# Deploying sysmon to a server

> **Status: NORMATIVE** · Scope: installing and operating a deployed instance · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

One command puts the sysmon dashboard on a Linux server as a supervised service
that starts at boot and restarts if it dies.

```bash
make deploy HOST=metrics.example.com
```

## Before you start

**On the target you need:**

- systemd, and an `x86_64` CPU
- SSH access with a key (not a password — the deploy runs unattended)
- `sudo` for that account without a password prompt, or SSH in as root and pass
  `SUDO=`

That is the whole list. No container runtime, no Go, no Node, no package
repository, and no outbound network access.

**On the machine you deploy from you need** the build prerequisites in
[Deployment](../server/user.md#deployment) — Go, Node and the C
toolchain — because the deploy builds the binary before it ships it. You also
need `objdump` (package `binutils`), which the glibc check below uses.

**One more thing, and it is the one that bites:** the binary is dynamically
linked against glibc, so a binary that references a *newer* glibc version than
the target has will not start there. The deploy checks this for you and refuses
before writing anything, naming both versions. If it refuses, build on an older
host or in a container based on the target's distribution.

## First deploy

```bash
make deploy HOST=metrics.example.com
```

Expect roughly this, ending in a summary:

```
==> checking metrics.example.com
==> checking glibc compatibility
    binary needs glibc 2.34, target has 2.36
==> checking that port 8081 is available
    port 8081 is free
==> copying files to metrics.example.com
==> ensuring the sysmon service account exists
    sysmon created (system account, no home, no shell)
==> installing the binary to metrics.example.com:/usr/local/bin/sysmon-server
==> installing configuration to metrics.example.com:/etc/go-sysmon
    sysmon.env  created from the shipped defaults
==> installing go-sysmon.service
    unit installed, systemd reloaded
    enabled at boot
==> starting the service
==> verifying
    unit is active
    stayed up (no restarts)
    dashboard answered HTTP 200
```

Then open `http://metrics.example.com:8081/`.

The last section, "what this host can see", runs `sysmon-server doctor` on the
target and lists what cannot be read there. It runs as your SSH account, which
has fewer privileges than the service, so a SMART or memory-module line can say
"unreadable" while the dashboard shows the data. Go by the dashboard for those
two.

## Before you expose it

**Anyone who can reach the port can read the dashboard.** It shows the hostname,
every running process with its full command line, disk serial numbers, mounted
filesystems and the network layout. Command lines regularly contain things that
were never meant to be read by strangers.

The shipped default listens on **every interface**. On any network you do not
control, change that. On the target:

```bash
sudo nano /etc/go-sysmon/sysmon.env      # set SYSMON_ADDR=192.0.2.5:8081
sudo systemctl restart go-sysmon.service
```

Or bind loopback only and put an authenticating reverse proxy in front:

```
SYSMON_ADDR=127.0.0.1:8081
```

TLS encrypts the traffic but does not decide who may read it, so it replaces
neither of these.

## Serving over HTTPS

The server can hold the certificate itself. Put both files where the `sysmon`
account can read them, outside `/home`, and name them in
`/etc/go-sysmon/sysmon.yaml` on the target:

```yaml
server:
  tls_cert: /etc/go-sysmon/tls/sysmon.crt
  tls_key: /etc/go-sysmon/tls/sysmon.key
```

```bash
sudo systemctl restart go-sysmon.service
```

Set both or neither. The files are read at startup, so a renewed certificate
needs a restart. The deploy's own dashboard check uses plain HTTP, so on later
deploys it prints a note that the dashboard did not answer.

To terminate TLS in a proxy instead, see
[the server's deployment guide](../server/user.md#deployment).

## Choosing the port

The deployed default is **8081**. The binary's own default is 8080, which is the
port other services are most likely to want, so the deploy moves out of its way.

Check what is already listening before you pick:

```bash
ssh metrics.example.com 'ss -ltnp'
```

Two services on one port is a straight bind failure at boot, and the one that
loses is whichever starts second. The deploy checks the port before it writes
anything and refuses if something else holds it.

Set the port on the **first** deploy:

```bash
make deploy HOST=metrics.example.com SYSMON_ADDR=:9090
```

After that, `sysmon.env` on the target is authoritative and the deploy will not
overwrite it. Change it there and restart.

## Changing settings

Two files on the target hold the settings, and redeploys touch neither once it
exists:

| File | Holds | Created by |
|---|---|---|
| `/etc/go-sysmon/sysmon.env` | Listen address, poll interval, log level | The first deploy |
| `/etc/go-sysmon/sysmon.yaml` | TLS files, [alerts](../alerts/user.md), [fleet](../fleet/architecture.md), [Prometheus](../prometheus-metrics/user.md) and [BMC](../collector/architecture.md#drive-slots) | You, starting from `deploy/sysmon.yaml.example` |

### sysmon.env

| Setting | Default | What it does |
|---|---|---|
| `SYSMON_ADDR` | `:8081` | Listen address. Empty host means every interface. |
| `SYSMON_INTERVAL` | `2000` | Poll interval in milliseconds. |
| `SYSMON_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |

```bash
sudo nano /etc/go-sysmon/sysmon.env
sudo systemctl restart go-sysmon.service
```

**On the interval:** CPU cost is roughly linear in the poll rate, and memory is
not affected by it. A dashboard gains little from sub-second resolution, so 2000
suits a shared host. Drop it to 1000 on a machine with cores to spare.

### sysmon.yaml

```bash
sudo systemctl reload go-sysmon.service
```

A reload applies alert, Prometheus and most fleet changes without a restart.
These need a restart: the server's TLS files, `server.trusted_proxies`,
`server.watch`, the BMC settings, and every `fleet.tls` setting except
`require_tls`. The service passes the listen address
and the interval from `sysmon.env` as flags, and flags win, so `server.addr` and
`server.interval_ms` in `sysmon.yaml` have no effect here. Every key is in the
[configuration reference](../configuration/user.md).

## Updating

Run the same command again. It is safe to repeat as often as you like.

```bash
make deploy HOST=metrics.example.com
```

Your `sysmon.env` and `sysmon.yaml` survive. The binary is replaced and the
service restarted; if the unit itself has not changed, systemd is not even
reloaded. There is no data to migrate, because sysmon stores none.

## Day-to-day

```bash
systemctl status go-sysmon.service            # is it up, and what is it using
journalctl -u go-sysmon.service -f            # follow the log
journalctl -u go-sysmon.service -g 'level=(WARN|ERROR)'    # just sysmon's warnings and errors
sudo systemctl restart go-sysmon.service      # after editing sysmon.env
/usr/local/bin/sysmon-server doctor           # what your account can see
```

A healthy service logs a handful of lines at startup and then nothing. If the
journal is filling up, that is a bug worth reporting, not something to configure
around.

`systemctl status` includes the memory and CPU the service is using.

## What is not installed

- **The desktop app.** `bin/sysmon` needs GTK, WebKit and a display. Only the
  headless `sysmon-server` is deployed.
- **The Cinnamon panel applet.** Install it with
  `make install-extension-cinnamon` on the machine that has the desktop.
- **The system tray icon.** It is part of the desktop app.
- **Any container runtime.** The service runs directly under systemd.
- **A firewall rule, TLS certificate or reverse proxy.** Yours to arrange.

Nothing already on the host is removed or reconfigured. The deploy adds one
account, one binary, one config directory and one unit, and touches nothing else.

## Troubleshooting

**`cannot ssh to <host>`** — the host did not resolve or answer, or it refused your
key. The deploy uses `BatchMode=yes`, so it is never a missed password prompt.
Check with `ssh -v <user>@<host> true`. A server offering only keyboard-interactive has public-key
auth turned off.

**`<host> has glibc X but the binary needs Y`** — the binary references a newer
glibc version than the target has. Build somewhere older, or in a container
matching the target's release.

**`PORT CONFLICT: something other than go-sysmon.service is listening`** — the
message includes the process holding it. Pick another port with
`SYSMON_ADDR=:<port>` or stop the other service.

**`go-sysmon.service is crash-looping`** — the service started and then exited
repeatedly. `Restart=always` means `systemctl status` will usually show it as
"active" anyway, which is why the deploy checks the restart counter instead. The
journal printed just above the error says why; the usual causes are a malformed
`SYSMON_ADDR` and a port that was taken between the check and the start.

**The dashboard is empty, or shows an idle machine that is not idle** — almost
always a hardening directive that hides data instead of erroring. Compare the
service against the same binary run by hand:

```bash
curl -s http://127.0.0.1:8081/api/snapshot | head -c 400
sudo -u sysmon /usr/local/bin/sysmon-server overview
```

If the second shows data the first does not, the sandbox is the difference — see
[architecture.md](architecture.md), "The `/proc` hardening trap".

**A disk's SMART status is `unreadable`** — the service already runs with the
`disk` group and the access NVMe and MegaRAID drives need. Ask it for its
reason, which names the cause:

```bash
curl -s http://127.0.0.1:8081/api/snapshot | grep -o '"smart_reason": *"[^"][^"]*"' | sort | uniq -c
```

- "refused by the kernel": usually a SATA or SAS disk. The kernel accepts the
  health command for those only with `CAP_SYS_RAWIO`, which the shipped unit
  leaves out. This is expected; see [Privileges](architecture.md#privileges).
- "could not be opened" or "absent from this process's /dev": the installed unit
  differs from the shipped one. Run the deploy again.

`sudo /usr/local/bin/sysmon-server doctor` shows whether root can read SMART on
that host. When it says that no device reports SMART, there is nothing to
grant.

**`doctor` marks `image inventory` with ✗** — expected on a host with no
container runtime, and when your account may not open the runtime's socket. The
service itself can open it. Nothing is wrong.

**DIMM manufacturer and part numbers are blank** — the service can read the module
table, so the firmware most likely left the fields empty or filled them with
placeholder text. A virtual machine often has no table at all. Compare with
`sudo dmidecode -t memory`: if that is blank too, there is nothing to fix.

## Removing it

```bash
sudo systemctl disable --now go-sysmon.service
sudo rm /etc/systemd/system/go-sysmon.service /usr/local/bin/sysmon-server
sudo rm -rf /etc/go-sysmon
sudo systemctl daemon-reload
sudo userdel sysmon
```

There is no database, no log directory and no state to clean up.
