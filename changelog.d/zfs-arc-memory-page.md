### Added

- **The memory page draws total RAM as one bar, with the ZFS ARC as its own
  segment.** Applications, the ZFS ARC (only on a host with one), page cache
  and buffers, reclaimable slab, and free, each byte counted once, under
  `used_percent` as the headline; the reclaimable parts are drawn lighter,
  and the kernel's `MemAvailable` is shown beside them. A Memory Composition
  chart stacks the same segments in bytes, live and over a history range.
  The segments come from one formula, carried as `memory.breakdown`, exported
  as `sysmon_memory_applications_bytes`, `sysmon_memory_page_cache_bytes`,
  `sysmon_memory_slab_reclaimable_bytes` and `sysmon_memory_free_bytes`
  beside `sysmon_memory_arc_bytes`, and charted from the history keys
  `memory_applications`, `memory_arc`, `memory_page_cache`,
  `memory_slab_reclaimable` and `memory_free` in the new `bytes` unit (#105).
