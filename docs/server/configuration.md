# Configuration

> **Status: NORMATIVE** · Scope: `pkg/config`, the `sysmon.yaml` file and its reload · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Where settings come from, what a reload applies, and what the settings view
shows. The features they control have pages of their own: [alerts](alerts.md),
[fleet](fleet.md) and [Prometheus and history](prometheus.md).

## Settings and precedence

Precedence, lowest to highest: **built-in defaults → config file → environment
→ command-line flags**. A missing config file is not an error; defaults plus
environment are a valid configuration.

| Layer | Where |
|---|---|
| Defaults | `pkg/config.Defaults()` |
| File | `/etc/go-sysmon/sysmon.yaml` (`--config` to move it) |
| Environment | `SYSMON_` + the key, `.` → `_`, e.g. `SYSMON_ALERTS_DISK_FULL_PCT` |
| Flag | `--addr`, `--interval`, `--tls-cert`, `--tls-key`, `--trusted-proxies` |

Every scalar key takes the file and the environment layer. The five flags above
are the only keys with a flag. The listen address takes all three: `:8081` in
the config file, `SYSMON_SERVER_ADDR=:8081`, or `--addr :8081`, in that rising
order. A flag counts only when it is given; one left at its default does not
displace the file.

**`SYSMON_ADDR` in `sysmon.env` is not the environment layer.** It is a systemd
variable that the unit interpolates into `--addr`, so it arrives as a *flag* and
outranks a `server.addr` set in the config file. The environment layer is spelt
`SYSMON_SERVER_ADDR`: the prefix, then the config key with `.` replaced by `_`.

`deploy/sysmon.yaml.example` documents every key. `GET /api/config` returns the
effective value of each setting **and which layer supplied it**, which is what
the dashboard's Settings tab renders.

**An unrecognised key is an error.** The file is decoded
strictly: a key that maps to no setting fails the load and names itself. So
`peer:` for `peers:`, or `disk_full_pcnt:`, stops the start instead of leaving
the fleet empty or the default threshold in force. Removing a setting therefore
breaks a file that still carries it.

### Every key

A key's environment variable is `SYSMON_` plus the key in capitals with `.` as
`_`. *Reload* says whether a reload applies it; the others need a restart.

| Key | Default | Reload | Meaning |
|---|---|---|---|
| `server.addr` | `:8080` | no | Listen address. |
| `server.interval_ms` | `1000` | yes | Collection interval, at least 500. |
| `server.tls_cert`, `server.tls_key` | — | no | PEM certificate and key; together they enable HTTPS. |
| `server.trusted_proxies` | — | no | CIDR prefixes of the proxies in front of the node. |
| `server.watch` | `false` | no | Reload when the file changes on disk. |
| `alerts.*` | [per rule](alerts.md#rules) | yes | Alert thresholds. |
| `alerts.overrides` | — | yes | [Per-resource thresholds](alerts.md#per-resource-overrides). File only. |
| `fleet.local_name` | the hostname | yes | This node's name in the fleet and in its history. |
| `fleet.peers` | — | yes | The [peers](fleet.md) to poll, each with `name` and `url`. File only. |
| `fleet.poll_interval_ms` | `10000` | yes | Wait between peer refreshes. |
| `fleet.timeout_ms` | `3000` | yes | Timeout for one peer request. |
| `fleet.headroom_target` | `0.8` | yes | [Headroom](fleet.md#capacity-and-headroom) target, in (0, 1]. |
| `fleet.tls.ca_file` | — | no | PEM bundle that verifies `https` peers. |
| `fleet.tls.cert_file`, `fleet.tls.key_file` | — | no | Client certificate and key; both or neither. |
| `fleet.tls.insecure_skip_verify` | `false` | no | Accept any peer certificate. |
| `fleet.tls.require_tls` | `false` | yes | Refuse `http` peers. |
| `prometheus.remote_write_url` | — | yes | Where this node pushes [history](prometheus.md#remote-write-and-history). |
| `prometheus.query_url` | — | yes | Where this node reads history back. |
| `prometheus.sample_interval_ms` | `15000` | yes | Time between samples. |
| `prometheus.flush_interval_ms` | `30000` | yes | Longest wait before a push. |
| `prometheus.batch_size` | `1000` | yes | Buffered samples that force a push early. |
| `prometheus.timeout_ms` | `10000` | yes | Timeout for one write or query. |
| `prometheus.external_labels` | — | yes | Extra labels on every pushed series. File only. |
| `bmc.*` | [below](#bmc) | no | The drive-slot collector. |

### The settings view is read-only

There is no write path from the dashboard to the configuration. The service is
designed to sit behind an authenticating proxy. Settings change on disk and are
reloaded.

## Reload without restarting

Restarting to add a peer or retune a threshold would reset the Prometheus
counters, drop every connected browser and empty the 60-second history buffers.
Instead the configuration lives behind an atomic pointer that a reload swaps;
long-lived components read the current pointer each cycle rather than capturing
it at construction.

| Path | How | Notes |
|---|---|---|
| **SIGHUP** | `systemctl reload go-sysmon` | Primary. `ExecReload` is in the unit. Adds no HTTP surface. |
| **File watch** | `server.watch: true` | Watches the directories the config path resolves through (Linux inotify), so an editor that replaces the file, or a Kubernetes ConfigMap update, still triggers it. A file written in place reloads only once its writer closes it; see below. |

Those are the only two paths: no HTTP path changes the configuration. The one
endpoint that changes anything at runtime is `POST /api/interval`, described
[below](#the-rate-control-drives-the-poller-feeding-the-view): it retunes a
transient refresh rate, writes no file, and is discarded by the next reload.

**Reloadable:** alert thresholds, fleet peers, fleet poll intervals,
`fleet.headroom_target`, `fleet.tls.require_tls`, the `prometheus` section and
`server.interval_ms`. The collection interval is pushed into the running
monitor, so a reload changes the cadence and not only the reported value.

**Changed on the running service:** the refresh-rate selector in the dashboard
calls `POST /api/interval`, which retunes the monitor directly without touching
the file. While that override is in effect `GET /api/config` reports the rate
actually running, with source `runtime` rather than the configured source, so
the settings view and `GET /api/interval` never disagree about the live
service. **A reload discards the override** and puts the configured interval
back — reloading means "make the file true", and a rate picked in a browser is
not something the file knows about.

## The rate control drives the poller feeding the view

The dashboard's interval control aims at whichever poller produces what is on
screen:

| what is on screen | poller | request |
|---|---|---|
| this node's own data | the local monitor | `{"interval_ms":N}` (or `"scope":"local"`) |
| the fleet, or a selected peer | the aggregator's peer refresh | `{"interval_ms":N,"scope":"fleet"}` |

**A peer refresh is floored at one second** (`fleet.MinPollInterval`). Every
peer is fetched over HTTP on every cycle, on their CPU as well as this node's,
so a sub-second fleet cadence costs both sides for little new information. **The response reports what
is in force, not what was asked for**, and the header states the effective rate
beside the control — a dropdown reading 500ms over data collected once a second
is the same class of untruth as a stale reading shown as live.

`GET /api/interval` reports both cadences: `interval_ms` for this node's monitor
and `fleet_interval_ms` for the peer refresh, the latter absent on a node with
no fleet.

**`fleet_interval_ms` is the interval plus the time the last refresh took, so it
is not the same number as `fleet.poll_interval_ms`.** The poll loop refreshes
every peer and *then* sleeps for the interval, so the cadence peers are actually
polled at is interval + work: 3000 ms configured with a 200 ms refresh reports
3200. It reports the **last** cycle rather than an average, so a cycle stretched
by a peer timeout shows.

The loop is "work, then sleep" rather than a ticker.

**The control never reaches into a peer's own poller.** Changing another
machine's collection rate is out of scope; the aggregator changes only how often
it asks.

**The desktop build adjusts the same way**, keeping the readings the monitor has
accumulated.

**Boot-only:** `server.addr`, `server.tls_cert`, `server.tls_key`,
`server.trusted_proxies` and `server.watch`. These are consumed once, when the
process starts and the socket binds. The peer-transport keys under
`fleet.tls` (all but `require_tls`) and every `bmc` key are boot-only for the
same reason: the poller's HTTP client and the drive-slot collector are built at
startup. A reload reports each changed one in `deferred` **and keeps the boot
value as the effective one**, so `GET /api/config` can never report a setting
that is not actually in force — a value the file asks for but the running
service never adopted would be worse than no answer at all.

A reload that fails to parse — or whose file cannot be read at all — leaves the
running configuration untouched: a half-saved file must not take the daemon's
settings down with it. A reload that parses but is rejected by a runtime
component is different: it is already live for everything that accepted it, so
it is reported as a partial application, not as a failed reload.

One caveat follows from that. Settings are published before they are pushed
into the running components, so if a component rejects one, `GET /api/config`
reports the new value while that component keeps its previous one. The error in
the reload response — or the `reload applied, but some settings were rejected`
log line — is the signal that this happened, and it is the one case where the
settings view can be ahead of the running service. No setting behaves this way
today; the reloadable ones cannot be rejected.

### What the file watcher reloads, and when

A half-saved file does not always fail to parse. A tool that rewrites the file
in place truncates it and then writes it, and a file cut off at a line boundary
is valid YAML: loading it would publish the lines already written and defaults
for the rest. An empty file is valid too, and it means every default, which
silently drops alert thresholds and fleet peers. So the watcher decides from the
kernel's events, not from whether the file parses:

| Event on the config file | Watcher does |
|---|---|
| Written or truncated (`IN_MODIFY`) | Holds: nothing is reloaded while a writer has the file open. |
| Writer closes it (`IN_CLOSE_WRITE`) | Reloads, once. |
| Renamed over or created (`IN_MOVED_TO`, `IN_CREATE`) | Reloads, once. A created file that is then written is held until closed, like any write. |
| Removed or renamed away | Reloads: with no file the service runs on defaults, as it would have started. |
| A symlink on the path is replaced or removed | Reloads the file the path now leads to, and moves the watches with it. |
| The config file's own directory is deleted, moved or unmounted | Logs a warning and stops watching. `systemctl reload` still works. |

**Symlinks are followed link by link.** When the config path is, or passes
through, a symlink, the watcher resolves it one component at a time and watches
the directory holding each link as well as the directory holding the file it
ends at. That covers:

- **A Kubernetes ConfigMap volume.** `sysmon.yaml -> ..data/sysmon.yaml`, and
  the kubelet updates it by renaming a new `..data` link over the old one,
  pointing at a new timestamped directory it has already written in full. The
  swap reloads the new file; removing the old directory afterwards changes
  nothing. See [the container guide](container.md#configuration-from-a-configmap).
- **A link to a file kept elsewhere**, such as `/etc/go-sysmon/sysmon.yaml ->
  /srv/config/sysmon.yaml`. Edits to the target are followed in its own
  directory, under the same close-write rule as any other file.
- **A switched release directory**, such as `/opt/sysmon/current ->
  releases/v2`, swapped by renaming a new link over `current`.

If a directory the path resolves through disappears without being replaced, the
file is gone and the service runs on defaults until it comes back, as with a
removed file. If the config path's own directory disappears, watching stops, as
in the table.

Events arriving within 250ms of each other are coalesced into one reload.
Changes to other files in the directory, including an editor's swap file, are
ignored.

**An empty file is refused on a watcher reload** (whitespace only counts as
empty): the watcher logs `config: reload failed, keeping previous settings`
carrying a `ConfigEmptyError`, and keeps the running configuration. That covers
a tool that truncates, closes and writes later, and the reload happens when the
contents arrive. **Starting on an empty file, or `systemctl reload` of one, still
runs on defaults**: there the operator asked for the file as it stands, while a
file the watcher sees empty is far more likely a rewrite caught in the middle.

**A writer that keeps the file open is held, and warned about.** The kernel
reports a write as finished only when the writer closes the file, so a file
still open for writing is never reloaded, however complete it looks. If it goes
30 seconds with no change while still open, the watcher logs `config: file is
still open for writing and has not changed; reload waits until it is closed` at
warning level, with the path. `systemctl reload` applies the file at once, and
closing it reloads it as usual.

**A close is taken at its word.** A writer that closes the file partway through
and reopens it more than 250ms later has its partial file reloaded, then the
finished one when it closes again: when the close arrives, nothing yet shows
that another write will follow. The reopen cannot be used to tell either. The
kernel reports a reader's open exactly as it reports a writer's, so treating an
open as the end of a write would let anyone reading the file mid-write (`cat`,
a backup, the service's own reload) publish it half written. Write the file in
one pass, or write a temp file beside it and rename it over (what editors and
config-management tools do), and every reload sees a whole file.

**A missing config file is fine; an unreadable one is fatal.** Running with no
file at all is a supported deployment and starts on defaults. But a path that
cannot be examined — a parent that is not a directory, a directory the process
may not traverse — means the settings exist and cannot be seen, so startup
fails with an error instead of quietly booting on defaults. Silently discarding
an operator's TLS, listener, fleet and alert configuration while looking like a
healthy start is the worse outcome by far.

### What the settings view withholds

`GET /api/config` reports **whether** each of these is set up, as
`(configured)` or `(not set)`, and never what it is:

| Withheld | Why |
|---|---|
| `server.tls_cert`, `server.tls_key` | The location of a private key. |
| `server.trusted_proxies` | The addresses of the proxies in front of the node. |
| `prometheus.remote_write_url`, `prometheus.query_url` | The address of the fleet's time-series database. |
| `config_file` | An absolute path is a map of the host's filesystem layout. |
| `fleet.peers.<name>` | Another machine's scheme, host and port. |
| `bmc.redfish_url`, `bmc.username`, `bmc.password_file`, `bmc.ca_file` | The BMC's address, its account, and where its password and CA are kept. |

Peers keep their **names**. The name is how the dashboard, the fleet proxy and
the history queries address a node, and the browser reaches a peer through
`/api/fleet/{name}/...` on this node (#16). Every peer is keyed by the name the
operator gave it; a peer with no `name:` is a startup error (see
[peer names](fleet.md#peer-names)).

**A peer's settings, relayed through `GET /api/fleet/{name}/config`, withhold
its bind address as well** (#120): `server.addr` becomes `(configured)`. The
aggregator applies the same withheld list to what it relays, whatever the peer
applied, and re-keys a peer entry that carries a URL as `fleet.peers.(unnamed N)`.
The list lives in one place (`withheld` in `pkg/config/keys.go`).

`GET /api/fleet` carries no peer URL either (#120). See
[`GET /api/fleet`](api.md#get-apifleet).

## BMC

The `bmc` section configures the [drive-slot collector](../collector/drive-slots.md).
With the section absent, only the in-band IPMI fallback is tried.

| Key | Default | Meaning |
|---|---|---|
| `bmc.redfish_url` | — | The BMC's `https` Redfish endpoint. It must not contain credentials. |
| `bmc.username` | — | The Redfish account, required with `redfish_url`. |
| `bmc.password_file` | — | The password file, required with `redfish_url`. It is read on every poll and refused if other users can read it. |
| `bmc.ca_file` | — | A PEM bundle that pins the BMC's CA. |
| `bmc.insecure_skip_verify` | `false` | Turns certificate verification off. Explicit only. |
| `bmc.timeout_ms` | `10000` | The timeout for one Redfish request. |

All six keys are boot-only.

### Exported surface

`pkg/config`:

| Name | Role |
|---|---|
| `Config`, `Server`, `Alerts`, `Override`, `Fleet`, `FleetTLS`, `Peer`, `Prometheus`, `BMC` | The decoded settings. |
| `Defaults` | The built-in defaults. |
| `NewLoader`, `Loader.SetFlag`, `Loader.Load` | Merge the layers and report which one supplied each key. |
| `NewManager`, `Manager.Current`, `Manager.Reload`, `Manager.Watch`, `Manager.View` | Hold the live configuration, swap it, watch the file, and build the settings view. |
| `Manager.OnValidate`, `Manager.OnReload` | Register a `Validator`, which can refuse a configuration before it is published, and an `Applier`, which pushes it into a component after. |
| `ParseTrustedProxies`, `RedactPeerView`, `CheckHistoryCadence`, `ReservedLabelNames` | Proxy parsing, peer-settings redaction, the history cadence check, and the names an external label may not use. |

A file that cannot be used is reported as a typed error (`pkg/config/errors.go`),
such as `ConfigParseError`, `ConfigUnreadableError`, `ConfigEmptyError`,
`RetiredConfigKeyError`, `IntervalBelowFloorError` and `TrustedProxyError`.
