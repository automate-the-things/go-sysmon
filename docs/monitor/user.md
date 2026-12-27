# Monitor — using it

> **Status: NORMATIVE** · Scope: polling behaviour as seen by users · Last verified: 2026-12-27
> Conflicts with this document are defects. Fix them here first.

You do not run the monitor directly; it is the poller inside `sysmon serve` and
the desktop app. What it means for you:

- **One poll serves everyone.** Five browser tabs cost one collection per
  interval, not five.
- **The refresh rate is shared.** Changing the interval in the dashboard changes
  it for every connected viewer, and takes effect on the next frame. While a
  peer node is selected, the dropdown sets how often peers are refreshed
  instead, and this machine's rate stays as it is.
- **Choosing a rate.** The dashboard dropdown offers 500 ms, 1 s, 5 s,
  10 s, 15 s, 30 s and 60 s. The starting rate of `sysmon serve` is
  `--interval` (default 1000 ms) or `server.interval_ms` in the config file; the
  flag wins when both are given. Both take any value from 500 ms up. Reloading
  the config sets the configured rate again, replacing one chosen in the
  dashboard. The desktop app always starts at 1 s.
- **A slow client misses frames, not the server.** If a viewer falls behind it
  skips to the newest reading.

## Troubleshooting

- **The dashboard looks stale.** The page shows the last reading the monitor
  collected. A long interval (60 s) or a stuck collector means an old number;
  check the interval first.
- **A threshold change does not show immediately.** Reloading the config puts a
  new node name on the current reading at once, but alerts are worked out again
  only on the next poll.
