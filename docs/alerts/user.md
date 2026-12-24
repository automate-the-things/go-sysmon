# Alerts

> **Status: NORMATIVE** · Scope: alert rules, their thresholds and overrides · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Each node checks its own readings against a set of rules and lists the alerts
that fire. The dashboard's bell shows them, and each one opens the tab that
explains it. The rules work with no setup.

Alerts are evaluated **on the server** and travel in the snapshot as `alerts[]`,
so the dashboard, `GET /api/snapshot` and `GET /metrics` always agree about
whether a host is healthy.

## Change a threshold

1. Find the rule's key in [Rules](#rules).
2. Set it under `alerts` in `/etc/go-sysmon/sysmon.yaml`:

   ```yaml
   alerts:
     disk_full_pct: 85
     disk_full_crit_pct: 95
   ```

3. Apply it without a restart:

   ```bash
   sudo systemctl reload go-sysmon
   ```

Setting a threshold to **0 turns it off**. A rule with a warning and a critical
threshold stops only when both are 0. A degraded array and a failing SMART
attribute are always evaluated. Other ways to set a key are in
[Configuration](../configuration/user.md#settings-and-precedence).

## Per-resource overrides

```yaml
alerts:
  overrides:
    - resource: md0        # a volume expected to run nearly full
      disk_full_pct: 98
      disk_full_crit_pct: 99   # without this, critical still fires at 95
```

Only the keys present are overridden, and only by a value above 0: a 0 here is
ignored, so an override cannot turn a rule off for one resource. Thresholds are
evaluated on each node against **its own** configuration, so an exception
belongs on the node that owns the resource, not on the aggregator.

An override accepts `disk_full_pct`, `disk_full_crit_pct`, `disk_util_pct`,
`disk_queue_len`, `temp_warn_c` and `temp_crit_c`.

**A drive behind a hardware RAID controller has its own resource name**,
`<volume>/<enclosure>:<slot>`:

```yaml
alerts:
  overrides:
    - resource: sdb/64:7      # this drive
      temp_warn_c: 60
```

An override on the volume (`sdb`) governs the volume's own alerts and **not**
its members. Drives behind a controller run warmer than block devices in the
same chassis, so a per-member override is often the first one needed.

## Rules

| Tab | Rule | Threshold key | Default | Severity |
|---|---|---|---|---|
| storage | `raid_degraded` | — (always on) | — | critical |
| storage | `raid_not_active` (an array not serving I/O) | — (always on) | — | critical |
| storage | `smart_unhealthy` | — (always on) | — | critical |
| storage | `raid_member_offline` | — (always on) | — | critical |
| storage | `smart_unreadable` | — (always on) | — | warning |
| storage | `drive_slot_fault` ([drive slots](../collector/architecture.md#drive-slots)) | — (always on) | — | critical (fault) / warning (predicted, degraded) |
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

Every key is under `alerts`, for example `alerts.disk_full_pct`.

### Drives behind a RAID controller

They raise the same storage rules as block devices: a failing member raises
`smart_unhealthy` and a hot one raises `disk_temp`, on the same thresholds, so
notification already set up on those rules covers them. The message names the
**bay, the model and the serial**, because such a drive has no device path.

Two rules exist only for these drives:

- **`raid_member_offline`** is a drive the controller has taken out of service.
  `raid_degraded` cannot say *which* drive, and a volume can be reported optimal
  with a member offline.
- **`smart_unreadable`** fires for a drive that **has answered a health command
  since the service started and has stopped**. It never fires for a drive that
  has not answered yet: some drives do not report SMART behind some controllers,
  and a permanent warning about that would teach people to ignore the bell. It
  is a warning, because an absent reading is not a failing drive. A restart
  resets it, so a drive already silent before the restart counts as one that
  never answered.

An alert follows the drive's **physical position**, not its serial. The serial
goes missing on exactly the drive an alert is about, and an alert keyed on it
would clear and fire again each time that read failed.

### Paging rate

`swap_high` is a **paging rate**, not an occupancy. Swap that is merely resident
costs nothing: pages parked there by a burst that ended hours ago stay counted
until something reclaims them, so occupancy never says whether the host is paging
now.

The rule needs two consecutive intervals over the threshold before it fires,
because launching something large pages hard for one interval and then stops. It
stays silent when `/proc/vmstat` could not be read (`swap_counters_available` is
false), on the first evaluation of a run, and when the counter goes backwards
across a reboot. In each case there is no rate to report, and reporting zero
would look the same as a quiet host.

`alerts.swap_pct` is not a key. A file that sets it **does not start**: the
error names `alerts.swap_out_pages_per_sec`, which is a rate in pages per second
and not an occupancy percentage.

### Rules with extra conditions

These rules are narrower than their names suggest, because a noisy bell trains
people to ignore it:

- **`cpu_high`** compares the mean over the cores whose usage was measured, and
  says how many threads that was. With no core measured (the first collection,
  or an unreadable `/proc/stat`) the rule does not evaluate.
- **`iface_down`** fires only when the interface has an address configured.
  Hosts routinely carry unused NICs that are legitimately down.
- **`cpu_throttle`** fires on the throttle counter *rising*, not on a machine
  that throttled at some point in its past.
- **`psi_full`** uses *full* pressure (everything stalled), not *some*.
- **`iface_errors`** counts errors and drops together, in both directions.
- **`iface_util`** is skipped where the link speed is unknown (virtual and
  bridged interfaces report 0); a percentage of an unknown capacity is noise.
- **`container_memory_high`** needs the container to have a memory limit.
  Without one the percentage is a share of the whole host and says nothing
  about the container approaching a wall.
- **`container_cpu_high`** compares the container's share of the whole host's
  CPU threads, not of one core.
- **`memory_high`** reads `memory.used_percent`, which on a ZFS host counts
  the ARC above its floor (`c_min`) as available: ZFS gives that back under
  pressure, so a host whose only "used" memory is reclaimable ARC is not short
  of memory and does not fire. The floor itself stays counted as used. The
  kernel's own figure is `memory.kernel_available_bytes` (see
  [MemoryInfo](../types/engineering.md#memoryinfo)).
- **GPU utilisation is deliberately not a rule.** A GPU at 100% is the card
  doing its job. Only the edges of its envelope are reported: temperature,
  exhausted video memory and the power limit.
