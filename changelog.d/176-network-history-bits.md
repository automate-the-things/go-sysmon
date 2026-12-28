### Fixed

- **Network history charts in bits per second.** With a date range applied, the
  traffic charts on the Network tab, on the Overview and in the history search
  showed bytes per second beside live rates in bits per second. Their axis,
  tooltip and accessible name now use bits per second (bps, Kbps, Mbps, Gbps,
  Tbps). Disk and swap charts stay in bytes per second, and the history API is
  unchanged (#176).
