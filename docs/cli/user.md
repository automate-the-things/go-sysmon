# CLI — using it

> **Status: NORMATIVE** · Scope: `sysmon` command line · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

## Before you start

Build or install the binary ([Deployment](../server/user.md#deployment)).
No server or config file is needed: every command except `healthcheck` reads the
machine it runs on. Only [`images`](cli.md#images) needs a container runtime, and
access to its API socket. Some readings need privilege. SMART is the main one: root can read it,
and [`storage`](cli.md#storage) lists what another account needs.

## First run

```bash
sysmon version      # confirm which build you have
sysmon doctor       # what this build can do here, and how to fix what it can't
sysmon overview     # one-shot summary
```

Run `sysmon` with no arguments on a desktop with the desktop build and the
window opens; anywhere else you get `overview`.

## Common tasks

| I want to… | Run |
|---|---|
| Watch a subsystem live | `sysmon --refresh 1 cpu` (decimals allowed; Ctrl+C stops) |
| Look at one disk, NIC, GPU or core | `sysmon storage --index 0` |
| Pipe to a script | `sysmon --json memory \| jq .` |
| See what the containers are doing | `sysmon containers` |
| Find reclaimable image space | `sysmon images --unused --sort size` |
| See guests on a hypervisor | `sysmon vms` |
| Keep a log | `sysmon --log-file ~/sysmon.log --log-level debug cpu` |
| Run the dashboard | `sysmon serve --addr :8080` ([server/user.md](../server/user.md)) |

Every verb, its flags and what it prints are in [cli.md](cli.md). The flags of
`serve` and `healthcheck` are in [server/cli.md](../server/cli.md).

## Troubleshooting

- **A value shows `-`.** The meaning depends on where it appears. For a core's
  CPU usage, the second reading could not measure it; that is not zero. With
  `--refresh`, the first frame always shows `-` for the host's CPU usage. For a
  DIMM temperature, no sensor reading is available. In `containers`, `-` under
  `LIMIT` means that no CPU limit was found, and under `THROTTLED` that no
  throttling was recorded.
- **`storage` shows no `SMART:` line for a disk.** SMART was refused, the read
  failed, or the device has none to report. `sysmon doctor` shows the most
  common reason, and for a refusal whether it is file permissions or a missing
  capability.
- **`containers` or `vms` is empty.** The first line says whether the node has
  a runtime or hypervisor at all, or why that is unknown.
- **`images` is slow.** It walks every layer through the runtime's API; several
  seconds on a large library is normal. It stops with an error if the query takes
  more than 60 seconds.
- **`images` says no container runtime API is reachable.** No Docker or Podman
  socket answered. `sysmon doctor` checks the same sockets.
- **`Error: …` and exit 1.** The message is the reason; add `--log-level debug`
  for detail on stderr.
- **`sysmon` fails to start with a missing shared library.** You are running the
  desktop build on a host without GTK/WebKit; use `sysmon-server`.
- **Output cut by `| head`.** The closed pipe can end the command early with a
  non-zero status; that is expected.
