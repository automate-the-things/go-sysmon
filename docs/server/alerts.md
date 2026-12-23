# Alerts

> **Status: NORMATIVE** · Scope: alert rules, their thresholds and `pkg/alert` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Rules are evaluated **on the server**, and the result travels in the snapshot as
`alerts[]`. That is what keeps the dashboard, `GET /api/snapshot` and
`GET /metrics` from ever disagreeing about whether a host is healthy, and it
puts the first-seen timestamp next to the state that already spans snapshots.

Every rule carries the tab it belongs to, so the bell can jump straight to the
panel that explains it.

**Drives behind a hardware RAID controller raise the same storage rules as block
devices.** A failing member raises `smart_unhealthy` and a hot one raises
`disk_temp`, on the same thresholds — deliberately the same rule names, so
notification already configured on those rules catches a drive in a PERC
without being changed. What differs is the message, which names the **bay, the
model and the serial**, because a drive behind a controller has no device path
to print.

`raid_member_offline` is the one rule with no block-device equivalent: a drive
the controller has taken out of service. It exists because `raid_degraded`
cannot say *which* drive, and because a volume reported optimal with an offline
member is a contradiction that would otherwise pass in silence.

`smart_unreadable` is the other member-only rule, and its gate is the whole
design: it fires for a drive that **has answered a health command in this run
and has stopped**, and never for one that has not answered yet.

A drive that has never answered is a **capability fact** — some drives do not do
SMART behind some controllers — and warning about it would put a permanent
alert on every such host, which teaches people to ignore the category and is
worse than saying nothing. A drive that *stops* is an **event**. It is a warning
rather than a critical because an absent reading is not a failing drive.

"In this run" is literal: the state lives in the evaluator and **resets when the
process restarts**, so a drive already silent before a restart is treated as one
that never answered. That is the only claim a process can honestly make about
what it observed; persisting it would mean alerting on something nobody in this
process saw.

Member alerts are de-duplicated by **physical position**, not by serial. The
serial is read from the drive every cycle and goes missing on exactly the drive
an alert is about; keying on it would clear and re-fire a long-running alert
each time that read failed.

**That same string is what a threshold override must be written against.** A
member's resource is `<volume>/<enclosure>:<slot>` — `sdb/64:7` — so an
override for one drive is written for that, not for the volume:

```yaml
alerts:
  overrides:
    - resource: sdb/64:7      # this drive
      temp_warn_c: 60
```

An override on the volume (`sdb`) governs the volume's own alerts and **not**
its members. They are different resources, and a user who wrote one did not
write the other. This matters here more than elsewhere: drives behind a
controller run warmer than block devices in the same chassis, so a per-member
override is usually the first thing reached for.

## Rules

| Tab | Rule | Threshold key | Default | Severity |
|---|---|---|---|---|
| storage | `raid_degraded` | — (always on) | — | critical |
| storage | `raid_not_active` (an array not serving I/O) | — (always on) | — | critical |
| storage | `smart_unhealthy` | — (always on) | — | critical |
| storage | `raid_member_offline` | — (always on) | — | critical |
| storage | `smart_unreadable` | — (always on) | — | warning |
| storage | `drive_slot_fault` ([drive slots](../collector/drive-slots.md)) | — (always on) | — | critical (fault) / warning (predicted, degraded) |
| storage | `raid_resync` / `raid_mismatch` | — | — | info / warning |
| storage | `nvme_spare_low` | `nvme_spare_pct` | 10 | critical |
| storage | `nvme_wear_high` | `nvme_wear_pct` | 80 | warning |
| storage | `disk_full` | `disk_full_pct` / `disk_full_crit_pct` | 90 / 95 | warning / critical |
| storage | `disk_util` | `disk_util_pct` | 90 | warning |
| storage | `disk_queue` | `disk_queue_len` | 8 | warning |
| storage | `disk_temp` | `temp_warn_c` / `temp_crit_c` | 70 / 85 | warning / critical |
| storage | `psi_full` (io) | `psi_full_avg10` | 10 | warning |
| cpu | `cpu_high` | `cpu_pct` | 90 | warning |
| cpu | `cpu_temp` | `temp_warn_c` / `temp_crit_c` | 70 / 85 | warning / critical |
| cpu | `cpu_throttle` | — | — | warning |
| cpu | `load_high` | `load_per_core` | 2.0 | warning |
| cpu | `psi_full` (cpu) | `psi_full_avg10` | 10 | warning |
| memory | `memory_high` | `memory_pct` | 90 | warning |
| memory | `swap_high` | `swap_out_pages_per_sec` | 200 | warning |
| memory | `psi_full` (memory) | `psi_full_avg10` | 10 | warning |
| network | `iface_down` | — | — | warning |
| network | `iface_errors` | `iface_err_rate` | 1 per s | warning |
| network | `iface_util` | `net_util_pct` | 80 | warning |
| gpu | `gpu_temp` | `gpu_temp_warn_c` / `gpu_temp_crit_c` | 85 / 95 | warning / critical |
| gpu | `gpu_memory_high` | `gpu_memory_pct` | 90 | warning |
| gpu | `gpu_power_high` | `gpu_power_pct` | 95 | warning |
| containers | `container_memory_high` | `container_mem_pct` | 90 | warning |
| containers | `container_cpu_high` | `container_cpu_pct` | 90 | warning |
| virt | `container_runtime_unreachable` | — | — | warning |
| host | `history_cadence_unchartable` | — (the database's query lookback) | — | warning |

Setting a threshold to **0 disables its rule**. A degraded array and a failing
SMART attribute are always evaluated.

### Paging rate

`swap_high` is a **paging rate**, not an occupancy. Swap that is merely resident
costs nothing: pages parked there by a burst that ended hours ago stay counted
until something reclaims them, so occupancy never says whether the host is paging
now.

The rule needs two consecutive intervals over the threshold before it fires,
because launching something large pages hard for one interval and then stops. It
stays silent when `/proc/vmstat` could not be read (`swap_counters_available` is
false), on the first evaluation of a run, and when the counter goes backwards
across a reboot — in each case there is no rate to report, and reporting zero
would be indistinguishable from a quiet host.

`cpu_high` compares the mean over the cores whose usage was measured, and says
how many threads that was. With no core measured — the monitor's first
collection, or an unreadable `/proc/stat` — the rule does not evaluate: an
unknown is neither over the threshold nor under it.

`alerts.swap_pct` is not a key. A file that sets it **does not start**: the
error (`RetiredConfigKeyError`) names `alerts.swap_out_pages_per_sec`, which is
a rate in pages per second and not an occupancy percentage.

### Rules with extra conditions

These rules are narrower than their names suggest, because a noisy bell trains
people to ignore it:

- **`iface_down`** fires only when the interface has an address configured.
  Hosts routinely carry unused NICs that are legitimately down.
- **`cpu_throttle`** fires on the throttle counter *rising*, not on a machine
  that throttled at some point in its past.
- **`psi_full`** uses *full* pressure (everything stalled), not *some*.
- **`iface_util`** is skipped where the link speed is unknown (virtual and
  bridged interfaces report 0); a percentage of an unknown capacity is noise.
- **`container_memory_high`** needs the container to have a memory limit.
  Without one the percentage is a share of the whole host and says nothing
  about the container approaching a wall.
- **`memory_high`** reads `memory.used_percent`, which on a ZFS host counts
  the ARC above its floor (`c_min`) as available: ZFS gives that back under
  pressure, so a host whose only "used" memory is reclaimable ARC is not short
  of memory and does not fire. The floor itself stays counted as used. The
  kernel's own figure is `memory.kernel_available_bytes` (see
  [MemoryInfo](../types/reference.md#memoryinfo)).
- **GPU utilisation is deliberately not a rule.** A GPU at 100% is the card
  doing its job. Only the edges of its envelope — temperature, exhausted video
  memory, the power limit — are reported.

## Per-resource overrides

```yaml
alerts:
  overrides:
    - resource: md0        # a volume expected to run nearly full
      disk_full_pct: 96
```

Only the keys present are overridden. Thresholds are evaluated on each node
against **its own** configuration, so an exception belongs on the node that owns
the resource, not on the aggregator.

An override accepts `disk_full_pct`, `disk_full_crit_pct`, `disk_util_pct`,
`disk_queue_len`, `temp_warn_c` and `temp_crit_c`.

## Exported surface

`pkg/alert`:

| Name | Role |
|---|---|
| `New`, `Evaluator` | The evaluator. It holds the state that spans snapshots. |
| `Evaluator.Evaluate` | Takes the thresholds, a snapshot and the time, and returns the firing alerts. |
| `Evaluator.Raise`, `Evaluator.Clear` | Raise and clear an alert decided outside a snapshot, such as `history_cadence_unchartable`. |
| `RAIDNotOperational` | Whether an array state means it serves no I/O. The rule and the fleet roll-up share it. |
| `Rule*` constants, `CategoryHost` | The rule names in the table above, and the Host tab's category. |
