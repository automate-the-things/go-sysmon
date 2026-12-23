# CLI — verbs and flags

> **Status: NORMATIVE** · Scope: `cmd/sysmon` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

The binary is `sysmon` (desktop build) or `sysmon-server` (portable build);
both carry every subcommand. Each verb's behaviour, output and examples are in
[reference.md](reference.md); this page is the index of what exists.

All commands work without a server: they collect locally. `serve` is the only
verb that starts one.

## Global flags

| Flag | Type | Default | Description |
|---|---|---|---|
| `--json` | bool | `false` | JSON instead of text; no effect on `serve`, `healthcheck` and `completion` |
| `--refresh` | float64 | `0` | Seconds between frames; `0` is one-shot. Applies to `overview`, `host`, `cpu`, `memory`, `storage`, `network`, `gpu`, `npu`, `containers` and `vms`; no effect on the others |
| `--no-tray` | bool | `false` | No tray icon (desktop build) |
| `--log-file` | string | *(stderr)* | Append logs to this path; parent directories are created |
| `--log-level` | string | `info` | `debug`, `info`, `warn`, `error` |
| `--log-format` | string | `text` | `text` or `json` |

## Verbs

| Verb | Purpose | Own flags |
|---|---|---|
| *(none)* | GUI if a display is present and the build has it, else `overview` | |
| `overview` | Whole-system summary | |
| `host` | Hostname, OS, platform, kernel, uptime, boot time | |
| `cpu` | Topology, per-core usage, temperatures, power | `--index` |
| `memory` | RAM, swap, DIMM table | `--index` (DIMM) |
| `storage` | Disks, SMART/NVMe health, partitions | `--index` |
| `network` | Interfaces, bridges, bonds, wifi | `--index` |
| `gpu` | NVIDIA, AMD and Intel GPUs | `--index` |
| `npu` | Compute accelerators: identity, residency, utilisation, per-client use | `--index` |
| `containers` (alias `container`) | Cgroup-derived container accounting | `--index` |
| `vms` (alias `vm`) | Guests seen from the hypervisor process | `--index` |
| `images` (alias `image`) | Container image inventory (queries the runtime API) | `--sort`, `--filter`, `--unused`, `--limit` |
| `doctor` | What this build can do on this machine, and fixes | |
| `serve` | HTTP server and dashboard | [server/cli.md](../server/cli.md#sysmon-serve) |
| `healthcheck` | Probe `/readyz` where `serve` listens; exit 0 only on a 200 | [server/cli.md](../server/cli.md#sysmon-healthcheck) |
| `version` | Version, commit, build date | |
| `completion` | Shell completion script: `bash`, `zsh`, `fish` or `powershell` | see `--help` |

No verb takes positional arguments except `completion`, which takes the shell.
`--index` is an `int`, default `-1` (show all), 0-based. No flag is required.

## Exit codes

`0` on success, `1` on any error, an unknown verb or flag included (printed as `Error: <message>` on stderr).

## Examples

```bash
sysmon cpu --index 0 --json | jq '.cpus[0]'
sysmon --refresh 2 network
sysmon images --unused --sort size --limit 10
sysmon --log-file /var/log/sysmon/run.log --log-level debug doctor
```
