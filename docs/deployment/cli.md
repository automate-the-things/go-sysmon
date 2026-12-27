# Remote deployment — command reference

> **Status: NORMATIVE** · Scope: `make deploy`, `make deploy-binary` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

The deployment feature adds no verbs to the `sysmon` binary. Its surface is two
Make targets. For the binary's own commands and flags see
[../cli/cli.md](../cli/cli.md).

## `make deploy`

Builds the server binary, installs it on a remote host as a supervised systemd
service, and checks that it stays up. The service account, its `disk` group and
its two capabilities, `CAP_SYS_ADMIN` and `CAP_DAC_OVERRIDE`, are described in
[Privileges](architecture.md#privileges).

```bash
make deploy HOST=host.example.com
```

Depends on `build-server`, so the frontend bundle and the binary are rebuilt
from the working tree first. Idempotent: run it as often as you like.

### Variables

| Variable | Default | Meaning |
|---|---|---|
| `HOST` | *(required)* | Target hostname or address, without a `user@` part; the account goes in `USER` |
| `USER` | `$USER` | SSH account on the target |
| `SYSMON_ADDR` | `:8081` | Listen address — **first deploy only**, see below |
| `CONF_DIR` | `/etc/go-sysmon` | Where `sysmon.env` is installed |
| `BIN_DIR` | `/usr/local/bin` | Where `sysmon-server` is installed |
| `SVC_USER` | `sysmon` | Service account, created if absent |
| `UNIT_NAME` | `go-sysmon.service` | Installed unit name |
| `SSH_OPTS` | `-o BatchMode=yes -o ConnectTimeout=10` | Passed to `ssh` and `scp` |
| `SUDO` | `sudo` | Set empty when the SSH account is already root |

### Exit codes

| Code | Meaning |
|---|---|
| 0 | Service installed, active and not restarting. A dashboard that does not answer the HTTP check prints a note and does not change the code |
| 1 | A named step failed; the message names the cause and the check to run |
| 2 | Bad invocation — `HOST` unset, or the binary is missing |

These are the script's codes. `make` itself exits 2 whenever the script fails
and prints the script's code in its error line.

### Examples

Deploy to a host, using a different SSH account:

```bash
make deploy HOST=metrics.example.com USER=deploy
```

Choose the port on the **first** deploy:

```bash
make deploy HOST=metrics.example.com SYSMON_ADDR=:9090
```

Bind one interface instead of all of them, on a network you do not control:

```bash
make deploy HOST=metrics.example.com SYSMON_ADDR=192.0.2.5:8081
```

`SYSMON_ADDR` is applied only when `sysmon.env` does not yet exist on the target.
Once it does, that file is authoritative and the deploy will not overwrite it —
it prints a note telling you to edit it there instead. To change the port on a
host that is already deployed:

```bash
ssh metrics.example.com "sudo sed -i 's/^SYSMON_ADDR=.*/SYSMON_ADDR=:9090/' /etc/go-sysmon/sysmon.env"
ssh metrics.example.com 'sudo systemctl restart go-sysmon.service'
```

Deploy as root, with no sudo on the target:

```bash
make deploy HOST=metrics.example.com USER=root SUDO=
```

Install somewhere other than the defaults:

```bash
make deploy HOST=metrics.example.com BIN_DIR=/opt/sysmon/bin CONF_DIR=/opt/sysmon/etc
```

The unit is rewritten on the target to match, so it starts the binary the deploy
actually wrote. `CONF_DIR` moves `sysmon.env` only: the service reads
`sysmon.yaml` from `/etc/go-sysmon` whatever `CONF_DIR` says.

### Running the script without Make

Everything arrives in the environment, so the script stands alone. It does not
build, and requires the binary, `bin/sysmon-server` by default, to exist:

```bash
make build-server
HOST=metrics.example.com SSH_USER=deploy bash scripts/deploy.sh
```

The script reads the account from `SSH_USER`; `make deploy` fills that in from
`USER`. Leave it unset to use the account `ssh` picks.

Two variables choose the files it ships:

| Variable | Default | Meaning |
|---|---|---|
| `BINARY` | `bin/sysmon-server` | Server binary to install |
| `UNIT_SRC` | `deploy/go-sysmon.service` | systemd unit file to install |

Give both relative to the repository root; an absolute path does not work.
Whatever the source name, the binary is installed as `sysmon-server` in
`BIN_DIR`, and the unit is installed as `UNIT_NAME`. `make deploy` rebuilds only
`bin/sysmon-server`, so build any other `BINARY` yourself first.

- A missing or non-executable `BINARY` stops the script with exit code `2`.
- A missing `UNIT_SRC` is found only when the files are copied, and the script
  then exits with code `1`.
- When `BIN_DIR`, `CONF_DIR` or `SVC_USER` is not the default, the script
  replaces the default paths and account in the unit. A unit of your own must
  use those defaults (`/usr/local/bin/sysmon-server`, `/etc/go-sysmon`,
  `User=sysmon`, `Group=sysmon`) for the replacement to work.

[Deployment engineering](engineering.md) lists every variable.

## `make deploy-binary`

Copies the server binary to a host and stops. Nothing supervises it and nothing
starts it at boot — this is for dropping a build somewhere to run by hand.

```bash
make deploy-binary HOST=metrics.example.com
make deploy-binary HOST=user@host DEST=/opt/bin
```

| Variable | Default | Meaning |
|---|---|---|
| `HOST` | *(required)* | Target, optionally `user@host` |
| `DEST` | `/usr/local/bin` | Install directory |
| `SSH_OPTS` | `-o BatchMode=yes -o ConnectTimeout=10` | Passed to `ssh`, not to `scp` |

The account needs `sudo` on the target. The target must be `x86_64`; its glibc
version is printed and not compared.

Then start it yourself:

```bash
ssh metrics.example.com '/usr/local/bin/sysmon-server serve --addr :8081'
```

That process runs in the foreground of the SSH session. Use `make deploy` for anything you
expect to still be running tomorrow.

## What the two targets install

| | `make deploy` | `make deploy-binary` |
|---|---|---|
| `sysmon-server` binary | yes | yes |
| Service account | yes | no |
| systemd unit, enabled at boot | yes | no |
| `/etc/go-sysmon/sysmon.env` | yes, once | no |
| Restart on failure | yes | no |
| Resource caps and sandboxing | yes | no |
| Desktop binary (`sysmon`) | **no** | **no** |
| Cinnamon applet, system tray | **no** | **no** |
| Container runtime | **no** | **no** |

Neither target installs the desktop build or the Cinnamon panel applet. The
desktop build needs a display and the GTK and WebKit libraries, the applet needs
a Cinnamon session, and neither has any meaning on a headless host. The applet is installed by `make install-extension-cinnamon` on the
workstation that runs the desktop.

## Managing the service afterwards

These are plain systemd; nothing in this project wraps them.

```bash
systemctl status go-sysmon.service
systemctl restart go-sysmon.service
systemctl stop go-sysmon.service
systemctl disable --now go-sysmon.service     # stop and leave it stopped at boot

journalctl -u go-sysmon.service -f            # follow the log
journalctl -u go-sysmon.service -g 'level=(WARN|ERROR)'    # just sysmon's warnings and errors
```

To see what the installed binary can read on that host, as the account you run
it from:

```bash
/usr/local/bin/sysmon-server doctor
```

To remove it completely, see [Removing it](user.md#removing-it).
