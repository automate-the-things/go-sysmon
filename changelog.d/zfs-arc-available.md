### Fixed

- **A ZFS host's ARC above its floor counts as available memory.** The
  kernel counts the ZFS ARC as used, so a ZFS host with a busy cache read as
  nearly out of memory, and `memory_high` fired on it. On a host with
  `/proc/spl/kstat/zfs/arcstats`, `available_bytes`, `used_bytes` and
  `used_percent` now count `max(size - c_min, 0)` of the ARC as available;
  the floor stays used. The kernel's own `MemAvailable` is reported unchanged
  as `kernel_available_bytes` and `sysmon_memory_kernel_available_bytes`, and
  the ARC as `arc_bytes`, `arc_min_bytes` and `arc_reclaimable_bytes`
  (`sysmon_memory_arc_bytes`, `sysmon_memory_arc_min_bytes`,
  `sysmon_memory_arc_reclaimable_bytes`), which are absent on a host without
  ZFS. `slab_reclaimable_bytes` reports `SReclaimable` on its own. Fleet
  memory headroom counts the reclaimable ARC too (#105).
