# Prometheus and history

> **Status: NORMATIVE** · Scope: `/metrics`, remote write, the history store, `pkg/metrics` and `pkg/prom` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

`GET /metrics` is in every build. Remote write and history need the
`prometheus` build tag, which `sysmon-server` is built with; see
[the build tag](#prometheus-is-a-build-tag-not-only-a-config-section).

## The `/metrics` endpoint

`GET /metrics` serves the latest snapshot in text exposition format. The host is
deliberately **not** a label: Prometheus attaches `instance` at scrape time, and
duplicating it would create two competing identities for the same machine.

The alerts are series too:

```
sysmon_alert{rule="raid_degraded",severity="critical",resource="md2",category="storage"} 1
sysmon_alerts_firing{severity="critical"} 1
```

A healthy array still exports `sysmon_raid_degraded 0`. A missing series and a
healthy one must not look the same to an alerting rule.

## Every series

Every series is a gauge unless its type says counter. `/metrics` and remote
write export the same host series, from `metrics.Write`.

| Series | Type | Labels | Meaning |
|---|---|---|---|
| `sysmon_up` | gauge | — | 1 when the exporter produced this scrape |
| `sysmon_uptime_seconds` | gauge | — | Host uptime |
| `sysmon_cpu_usage_percent` | gauge | — | Mean over the cores whose usage was measured; omitted, never zero, when none was |
| `sysmon_load1`, `sysmon_load5`, `sysmon_load15` | gauge | — | Load averages |
| `sysmon_cpu_temperature_celsius` | gauge | `package`, `core` | CPU core temperature |
| `sysmon_memory_total_bytes`, `sysmon_memory_used_bytes` | gauge | — | Physical memory, total and used |
| `sysmon_memory_used_percent` | gauge | — | Used share of physical memory |
| `sysmon_memory_kernel_available_bytes` | gauge | — | The kernel's `MemAvailable`, without the ARC; when non-zero |
| `sysmon_memory_arc_bytes` | gauge | — | Size of the ZFS ARC; only on a host with an ARC |
| `sysmon_memory_arc_min_bytes` | gauge | — | The ARC's floor, `c_min`; only on a host with an ARC |
| `sysmon_memory_arc_reclaimable_bytes` | gauge | — | `max(size - c_min, 0)`, the part counted as available; only on a host with an ARC |
| `sysmon_memory_applications_bytes` | gauge | — | Total less free, reclaimable slab, page cache and the ARC; includes `Shmem`; with a memory reading |
| `sysmon_memory_page_cache_bytes` | gauge | — | `Cached - SReclaimable - Shmem + Buffers`; with a memory reading |
| `sysmon_memory_slab_reclaimable_bytes` | gauge | — | `SReclaimable`; with a memory reading |
| `sysmon_memory_free_bytes` | gauge | — | `MemFree`; with a memory reading |
| `sysmon_memory_page_size_bytes` | gauge | — | The host's page size; omitted when unknown |
| `sysmon_swap_used_percent` | gauge | — | Used share of swap |
| `sysmon_swap_in_pages_total`, `sysmon_swap_out_pages_total` | counter | — | Pages swapped in and out since boot; omitted when `/proc/vmstat` could not be read |
| `sysmon_psi_some_avg10`, `sysmon_psi_full_avg10` | gauge | `resource` | Share of the last 10 s that some task, or every task, was stalled |
| `sysmon_power_watts` | gauge | `source` | Power draw of a CPU package (`cpu:<name>`), GPU (`gpu:<index>`) or NPU (`npu:<index>`) |
| `sysmon_gpu_utilization_percent`, `sysmon_gpu_memory_percent` | gauge | `gpu` | GPU utilisation, and video memory in use |
| `sysmon_gpu_temperature_celsius` | gauge | `gpu` | GPU temperature |
| `sysmon_npu_residency_percent` | gauge | `npu` | Share of the interval the accelerator was powered up; not compute utilisation |
| `sysmon_npu_utilization_percent` | gauge | `npu` | The busiest engine's share of the interval; 0 when the driver or permissions give no per-client figures |
| `sysmon_npu_clients` | gauge | `npu` | Processes holding the accelerator open |
| `sysmon_npu_temperature_celsius` | gauge | `npu` | Accelerator temperature, when the driver reports one |
| `sysmon_npu_frequency_mhz` | gauge | `npu` | Accelerator clock |
| `sysmon_npu_counters_stale` | gauge | `npu` | 1 when the driver's counters were not re-read, to leave a suspended accelerator asleep |
| `sysmon_npu_counters_age_seconds` | gauge | `npu` | Age of the carried-forward counters; 0 when read this cycle |
| `sysmon_disk_util_percent` | gauge | `device` | Share of wall-clock time the device was busy |
| `sysmon_disk_queue_length` | gauge | `device` | Average queue depth |
| `sysmon_disk_read_bytes_rate`, `sysmon_disk_write_bytes_rate` | gauge | `device` | Throughput in bytes per second |
| `sysmon_disk_total_bytes`, `sysmon_disk_used_percent` | gauge | `device` | Filesystem capacity and usage across the device's mounts; when it has any |
| `sysmon_disk_temperature_celsius` | gauge | `device` | Drive temperature, when reported |
| `sysmon_disk_smart_healthy` | gauge | `device`, `serial` | 1 when SMART reports no failing attribute; only when SMART is readable |
| `sysmon_disk_power_on_hours` | gauge | `device`, `serial` | Power-on hours; only when SMART is readable |
| `sysmon_disk_wear_percent`, `sysmon_disk_spare_percent` | gauge | `device`, `serial` | NVMe wear used and spare blocks remaining |
| `sysmon_disk_data_units_written_total`, `sysmon_disk_data_units_read_total` | counter | `device`, `serial` | NVMe data units over the drive's life; when non-zero |
| `sysmon_disk_written_bytes_total`, `sysmon_disk_read_bytes_total` | counter | `device`, `serial` | The same in bytes, data units × 512000 |
| `sysmon_disk_member_temperature_celsius` | gauge | `serial`, `volume` | Temperature of a drive behind a RAID controller |
| `sysmon_disk_member_smart_healthy` | gauge | `serial`, `volume` | 1 when a drive behind a RAID controller reports itself well |
| `sysmon_raid_degraded` | gauge | `array`, `level` | 1 when the array is degraded, 0 when it is not |
| `sysmon_raid_active_devices`, `sysmon_raid_total_devices` | gauge | `array` | Members in sync, and members configured |
| `sysmon_raid_sync_percent`, `sysmon_raid_mismatch_count` | gauge | `array` | Resync progress, and sectors that differed on the last check; when the array states a sync action |
| `sysmon_network_up` | gauge | `interface` | 1 when the interface is up |
| `sysmon_network_receive_bytes_rate`, `sysmon_network_transmit_bytes_rate` | gauge | `interface` | Throughput in bytes per second |
| `sysmon_network_errors_total_current`, `sysmon_network_drops_total_current` | gauge | `interface` | Cumulative errors and drops, in and out together |
| `sysmon_drive_slots_available` | gauge | — | 1 when the BMC answered for the drive bays |
| `sysmon_drive_slot_present`, `sysmon_drive_slot_fault` | gauge | `slot` | The bay holds a drive; the BMC reports a fault on it |
| `sysmon_drive_slot_failure_predicted`, `sysmon_drive_slot_rebuilding` | gauge | `slot` | The drive predicts its own failure; it is being rebuilt |
| `sysmon_drive_slot_health` | gauge | `slot` | 0 ok, 1 warning, 2 critical; omitted when the BMC gives no health |
| `sysmon_drive_slot_media_life_left_percent` | gauge | `slot` | Media life left, when reported |
| `sysmon_alert` | gauge | `rule`, `severity`, `resource`, `category` | 1 for each firing alert |
| `sysmon_alerts_firing` | gauge | `severity` | Alerts firing, for `critical` and `warning` |

The loopback interface is not exported. A node that pushes its metrics adds its
own delivery health to `/metrics`, all gauges without labels:

| Series | Meaning |
|---|---|
| `sysmon_remote_write_enabled` | 1 when the node is configured to push |
| `sysmon_remote_write_buffered_samples` | Samples in memory awaiting a push |
| `sysmon_remote_write_consecutive_failures` | Failed pushes since the last success |
| `sysmon_remote_write_last_success_timestamp_seconds` | When the last push succeeded; 0 if none has |
| `sysmon_remote_write_samples_written_total_current` | Samples accepted since start |
| `sysmon_remote_write_samples_dropped_total_current` | Samples discarded: refused, or aged out of a full buffer |

## Swap paging and memory

The swap paging totals are **counters**, declared `# TYPE ... counter`:

```
# TYPE sysmon_swap_out_pages_total counter
sysmon_swap_out_pages_total 5310
```

`sysmon_swap_in_pages_total` and `sysmon_swap_out_pages_total` are pages
swapped in and out since boot (`/proc/vmstat` `pswpin`/`pswpout`). Query them
with `rate()`: that is how much swapping is happening now, which
`sysmon_swap_used_percent` cannot say. The dashboard's history charts do
exactly that — the catalog entries `swap_in` and `swap_out` are declared
counters and drawn as bytes per second (see
[the history API](api.md#counters)). The type matters because `rate()` treats
a counter's drop as a reset — a reboot zeroes both — where over a gauge it
would read as a large decrease. Multiply by `sysmon_memory_page_size_bytes`,
the host's own page size (omitted when unknown), for bytes:

```
rate(sysmon_swap_out_pages_total[5m]) * sysmon_memory_page_size_bytes
```

The swap counters are **omitted** when `/proc/vmstat` could not be read,
rather than exported as zero. A counter stuck at zero reads as a host that has
never paged, and one that drops to zero reads as a reset; an absent series is
a gap somebody can see. A host that has genuinely never paged reads the file
and exports `0`.

`sysmon_memory_used_bytes` and `sysmon_memory_used_percent` count the ZFS ARC
above its floor as available on a ZFS host.

`sysmon_memory_applications_bytes`, `sysmon_memory_page_cache_bytes`,
`sysmon_memory_slab_reclaimable_bytes` and `sysmon_memory_free_bytes`, with
`sysmon_memory_arc_bytes` on a ZFS host, are total RAM in
five segments that sum to `sysmon_memory_total_bytes`: the bar the memory page
draws, from one formula (`types.MemoryInfo.ComputeBreakdown`). The history
catalog charts them stacked, in bytes, as `memory_applications`, `memory_arc`,
`memory_page_cache`, `memory_slab_reclaimable` and `memory_free`.

A host without ZFS exports no `sysmon_memory_arc_*` series at all, rather than
zeros that would read as an empty cache; an ARC at its floor exports
`sysmon_memory_arc_reclaimable_bytes 0`.

## Drive health by serial, and NVMe write volume

A drive's health series — `sysmon_disk_smart_healthy`,
`sysmon_disk_power_on_hours`, and for NVMe `sysmon_disk_wear_percent` and
`sysmon_disk_spare_percent` — carry the drive's `serial` beside `device`.
Device names are assigned at boot, and NVMe names can change between boots, so
`device` alone can join one
drive's history to another's. Select or group on `serial` to follow a drive.
`device` stays so existing queries keep working. A drive that reports no serial
has no `serial` label, never an empty one.

NVMe drives also export their lifetime read and write volume from the SMART log,
as **counters**. They are present only when the drive reported a non-zero
value, so a disk with no NVMe data units has none of these series:

| Metric | Meaning |
|---|---|
| `sysmon_disk_data_units_written_total` | Data units written, as the drive counts them |
| `sysmon_disk_data_units_read_total` | Data units read |
| `sysmon_disk_written_bytes_total` | Data units written × 512000 bytes |
| `sysmon_disk_read_bytes_total` | Data units read × 512000 bytes |

One NVMe data unit is 1000 × 512 = 512000 bytes, as the NVMe specification
defines it. That is a decimal thousand, not 1024.

The weekly question, how much did each drive write and how much did its wear
move, is:

```
sum by (instance, serial) (increase(sysmon_disk_written_bytes_total[7d]))
sum by (instance, serial) (delta(sysmon_disk_wear_percent[7d]))
```

Wear is a gauge, so its weekly change is `delta()`. `increase()` is for
counters, and it would read any dip in a gauge as a reset. The `sum by serial`
is what keeps the answer right across a reboot that renames the device: the
week then holds two series for one drive, one per device name, and the sum
joins them. Wear is reported in whole percent, so a week's `delta()` is often 0
and is interpolated when it isn't. Use it to compare drives over a week, not as
a precise figure.

The History view does not offer these. Its catalog charts a counter as a
`rate()` whose window follows the chart's step (see
[the history API](api.md#counters)), so it cannot hold a fixed seven-day
`increase()`. Run the queries above in Prometheus directly.

## Exposition format

The exposition is written directly rather than through the client library: every
value is a plain gauge or counter already held in finished form, so the library
would add a large dependency tree for no gain on hosts this is deployed to.

Label values come from the host (device, interface and mount names, sensor and
accelerator names), so they are escaped exactly as the format specifies:
backslash, double quote and line feed become `\\`, `\"` and `\n`, and every
other byte, including non-ASCII UTF-8, is written verbatim. `HELP` text escapes
only backslash and line feed.

## Remote write and history

`GET /metrics` answers "what is true now". To keep a past, add a `prometheus`
section. **Absent, it is off**, and the node depends on no Prometheus. A fleet
where one node records history and the rest are standalone is the expected
shape.

```yaml
prometheus:
  remote_write_url: http://prometheus.example.com:9090/api/v1/write   # this node pushes
  query_url: http://prometheus.example.com:9090                       # this node reads back
  sample_interval_ms: 15000
  flush_interval_ms: 30000
  batch_size: 1000
  timeout_ms: 10000
  external_labels:
    site: rack-3
```

The two halves are independent. `remote_write_url` makes the node push its own
metrics, so a Prometheus that cannot route to it still records its history;
`query_url` makes the node able to read ranges back, which is what puts the
range picker in its dashboard. Usually every node pushes and only the
aggregator reads.

A node pushes its own metrics, and an aggregator can write its peers' as well:
see [Two topologies](#two-topologies-and-which-to-choose).

Series are labelled `instance=<fleet.local_name>` and `job=go-sysmon`, so a node
relabelled in the fleet view is relabelled in its history too — and the peer
entry naming it on an aggregator must be renamed with it (see
[peer names](fleet.md#peer-names)). `external_labels`
adds what only a deployment knows. A name go-sysmon reserves (`instance`, `job`,
`array`, `category`, `core`, `device`, `gpu`, `interface`, `level`, `npu`,
`package`, `resource`, `rule`, `severity`, `slot`, `source`) is **rejected at
load**: Prometheus refuses a whole write request that holds a series carrying a
label twice.

Retargeting or renaming discards the buffer rather than carrying it over. A
backlog accumulated while endpoint A was unreachable belongs to A, and
delivering it to B would write one deployment's data into another's database
across whatever boundary the operator just moved the node over. Discarded
samples are counted in `sysmon_remote_write_samples_dropped_total_current`, so a
gap always has a number beside it.

Everything in the section is reloadable — `systemctl reload go-sysmon` turns
history on, retargets it, or switches it off without dropping a connected
browser. The sample interval is deliberately separate from `server.interval_ms`:
that one is the dashboard's stream rate, and a browser watching at 500ms must
not write two samples a second into a database.

### Every sample is a real measurement

**A reading is written once, stamped with the time it was collected, and never
again** (#173). Every `sample_interval_ms` the
exporter looks at the node's latest snapshot; if that snapshot has been written
already it writes nothing. So `sample_interval_ms` is a ceiling on the write
rate, not the write rate: a dashboard collecting every 60s under the default 15s
sampling writes one reading a minute, and one collecting every second writes the
latest one every 15s.

Re-writing a cached snapshot at every tick would draw a staircase of copies and
make a short-window `rate()` read zero, then a spike. The time between two stored samples is the time between two
collections, and any rate taken over them is the true one.

Timestamps strictly increase per series, because remote write requires it: a
receiver refuses an out-of-order or duplicate sample with a 4xx for the **whole
request**, so one such sample would cost every other series in its batch. The
exporter therefore keeps the newest timestamp written for each source — this
node, and each peer separately (below) — and:

| The latest reading is… | What happens |
|---|---|
| newer than the last one written | written, at its collection time |
| the same one (same collection time) | nothing — it is not a new measurement |
| not newer, but a different reading — the source's clock **stepped backwards** | dropped, its samples counted in `sysmon_remote_write_samples_dropped_total_current`, logged once per step |
| undated (a zero time) | dropped and counted, logged once — there is no truthful time to write it at |

A backwards clock step therefore leaves a gap exactly as long as the step, and
the series resumes by itself as soon as the clock passes the newest timestamp
written. Nothing is re-dated to fill the gap: the receiver already holds those
timestamps for the series and would refuse the readings anyway, and a re-dated
reading is one the history would then misreport. A large step (a clock that ran
hours ahead and was corrected) is a gap of that size; the fix is the host's
clock, and the dropped counter and the log line say which source it was.

**Gaps and the 5-minute lookback.** Prometheus answers each point of a range
query with the newest sample in the five minutes before it, and remote write
sends no staleness markers. Readings land less than one collection interval
plus one sample interval apart — at most 75s at the slowest dashboard rate (60s)
and the default sampling — well inside the lookback, so a chart at any step is
continuous: at a step finer than the collection interval it holds each reading
until the next, which is what was measured. Only a real absence longer than five
minutes — a stopped monitor, an unreachable peer, a clock step of that size —
leaves points missing, and it should. A stopped node shows as
stopped.

A cadence slower than the lookback would write history that is stale between
its own samples, so **while `remote_write_url` is set, a configuration is
refused** (`HistoryCadenceError`) — on reload, once this node has read the lookback
— if two stored samples could be further apart than the database's query
lookback, read from the database itself (see [the history API](api.md#counters) for what each
backend reports). A writer stores the newest reading each time it ticks, so
samples can be a tick **plus** a collection apart, and both are counted:

- `sample_interval_ms` plus the collection interval — the larger of
  `server.interval_ms` and 60s, the slowest the dashboard can switch to at
  runtime — plus `prometheus.timeout_ms`, since the exporter flushes in line
  and samples nothing while a write is outstanding;
- with peers to relay, the fleet poll — the larger of `fleet.poll_interval_ms`
  and the 60s the dashboard can override it to at runtime — plus
  four `fleet.timeout_ms` (the poller sleeps after each refresh, which waits
  for its slowest peer -- asked for its summary, then its snapshot -- so one
  peer's readings can be two such refreshes apart), plus
  `prometheus.timeout_ms` for the write. The peers' own
  collection intervals are not this node's to configure, and are checked per
  peer instead, below.

**Each relayed peer is checked against the interval it reports.** Its summary
carries `collection_interval_ms`, and two of its stored samples can be a relay
tick plus that interval apart. The tick is how a peer that serves a summary has
its history fetched, by its own worker: `sample_interval_ms` plus, for each round
of the queue it can wait in (history fetches run four at a time:
`ceil(peers / 4)` rounds), two timeouts — a history request and its fallback to
the whole snapshot — plus `prometheus.timeout_ms` once, for the write that
carries the reading to the database. A peer too old to serve a summary is read
by its snapshot, which reports no interval, so it is never judged by a tick: it
is "history unverified", below. The gate is asked before
the fetch and again before the reading is handed on, so an approval that went
stale during the fetch is not acted on. If that gap exceeds the database's lookback, the peer's
readings are **not written** — nor fetched: the check is made from the summary
before the history payload is asked for — and its fleet card says "history not
recorded", with the figures. A peer that reports no interval
(an older build; any peer read by snapshot), or a database whose lookback has
not been read yet, is written and marked "history unverified": nothing is
assumed in place of the missing figure. The check asks the database nothing; it
uses the last lookback the database gave, which the background check keeps and
which stands through a failed refresh until the database gives another — so a
refusal does not lapse, and the peer is not relayed again, merely because the
database is briefly unreachable.

A node that writes no history may run all three as slowly as it likes.

The database asked is the one `query_url` reads from, or — on a node that only
writes — the Prometheus whose `/api/v1/write` receiver `remote_write_url` names.
**Starting and reloading never wait on the database**: the load-time check asks it nothing, and uses only a lookback
already read. Until one has been — at startup, always; later, whenever the
database is down, publishes none, or the write path belongs to another
product's receiver — the configuration is accepted and the check is
**pending**, not skipped: a warning in the log and the unit's status
(`systemctl status`, from sdnotify `STATUS=`) say so and why. No lookback is
substituted for the one the database did not give.

A background check runs at once, then every 30 seconds until the lookback is
learned,
and after that every ten minutes (the lookback cache's lifetime, so a database
restarted with a different lookback is noticed) and on every reload. A violation
it finds is reported loudly, in three places:

- the unit's status reads `degraded: ` and the reason;
- the alert `history_cadence_unchartable` fires (Host tab, warning), naming the
  settings that add up to the cadence, the cadence and the lookback — so it
  reaches the dashboard, the event stream, the API and `/metrics` like any other
  alert;
- an error in the log.

All three clear when a reload, or a database lookback raised past the cadence,
fixes it. A database that stops answering after a violation was measured does
not clear it: nothing that decides the cadence has changed, so the node stays
degraded with the re-check pending. A reload is a new configuration, and its
check starts afresh.

For a counter's `rate()`, the window has to hold at least two samples at the
cadence the data really has, which no one setting describes; the history API
measures it from the stored samples — see
[Counters](api.md#counters).

The receiver needs `--web.enable-remote-write-receiver`.

Both clients refuse a redirect that leaves the configured host or steps https
down to plaintext, the same policy the fleet poller applies to peers
(`pkg/outbound`). A receiver that answers 302 could otherwise move a node's
metrics somewhere the operator never configured, with the write still reported
as succeeding. An upgrade to https on the same host is allowed, since that is an
ingress enforcing TLS.

They also refuse a redirect that **changes the request's method**, which is the
same-host case the two rules above do not cover. Go implements RFC 9110 §15.4:
a 301, 302 or 303 answering a `POST` is followed with a `GET` and no body. So a
proxy answering `/api/v1/write` with `302 -> /` turns a batch of samples into a
fetch of a landing page; the page returns 200, the write is reported as
successful and the batch is deleted. Same host, same scheme, no error recorded
anywhere — the only symptom is a gap in the graph. 307 and 308 preserve the
method and body and are still followed, so an ingress that moves the write path
keeps working.

A rejected write is retried or dropped according to its status, and the rule is
the protocol's rather than a judgement call. Remote-Write 1.0 says senders
"MUST retry write requests on HTTP 5xx responses" and "MUST NOT retry write
requests on HTTP 2xx and 4xx responses other than 429", and says receivers send
4xx only for a request that "will never be able to succeed and should not be
retried". So **429 and every 5xx keep the batch buffered; every other status
drops it** and counts it in `sysmon_remote_write_samples_dropped_total_current`.

408 is the one worth naming, because it reads like a timeout and is not treated
as one. A conforming receiver that wants a write retried sends 503; if it sends
408 it has said the request will never succeed, and holding the batch would
block newer ones behind it for nothing.

A node that is pushing also exports its own delivery health, and **that is worth
alerting on**: history that silently stops being recorded looks exactly like
history that has not happened yet.

```
sysmon_remote_write_enabled 1
sysmon_remote_write_buffered_samples 0
sysmon_remote_write_consecutive_failures 0
sysmon_remote_write_last_success_timestamp_seconds 1788300000
sysmon_remote_write_samples_written_total_current 41820
sysmon_remote_write_samples_dropped_total_current 0
```

A node that is not pushing exports none of these.

The remote-write protobuf is written by hand, which keeps the Prometheus server
module out of the build. The encoder is pinned against golden bytes produced by
the real `prompb` encoder (`pkg/prom/testdata/`).

## The aggregator persists the fleet

**The fleet's history is written by the aggregator, not by the nodes.** A node with `fleet.peers` and a `prometheus.remote_write_url`
writes each peer's reading as it arrives, under that peer's own `instance`
label. The reading is the peer's history payload (`GET /api/snapshot/history`,
its snapshot without the process list and per-CPU flags, which no series is
built from), fetched by a per-peer history worker at the sample interval
while remote write is on. The peers keep no `prometheus` section, no storage, and no dependency
on a time-series database, and one machine holds the fleet's past.

Three properties of that write path are deliberate:

- **The timestamp is the reading's, not the aggregator's clock.** A peer's
  history says when that peer measured, not when this node heard about it. The
  peer's clock is used even though it may disagree with the aggregator's: a
  constant skew shifts that peer's series in time but leaves every rate over it
  exact, whereas the aggregator's receive time would jitter each interval by up
  to a poll interval and falsify those rates (#173). Keep the
  fleet on NTP and the skew is milliseconds.
- **Each reading is written once, and nothing is resampled.** Every poll offers
  the peer's reading to the exporter, which writes it only if the peer has
  collected since the reading last written for that peer — a peer polled twice
  between its collections contributes one sample, not two (#173). Writing on the
  exporter's own interval instead would either repeat a reading that happened
  once or discard readings that did happen. The resolution of a fleet series is
  therefore the slower of `fleet.poll_interval_ms` and the peer's own collection
  interval.
- **Each peer is ordered against its own clock.** The newest timestamp written
  is kept per peer, so a peer whose clock runs behind the aggregator's is skew,
  not a backwards step, and is written normally. A peer whose own clock steps
  backwards is handled as above: a gap as long as the step, then it resumes.

**A peer that does not answer contributes nothing.** The poller keeps its last
good snapshot so the fleet card shows stale data rather than emptying, but that
retained reading is never written again: an outage appears in the history as a
gap, which is what an outage is. A synthetic value would be an absence rendered
as a reading, and a gap that needs explaining is better than a number that needs
distrusting.

The submission path cannot slow the dashboard down. Peer readings are queued for
the exporter and dropped, counted, if that queue is full — so an unreachable
Prometheus costs history, never freshness.

## Two topologies, and which to choose

Both are supported; they differ in **where the past
lives**, not in what the dashboard can do with it.

**Topology A: aggregator persistence.** One node runs the fleet poller and a
`prometheus` section; the others have **neither**. They are pure realtime: no
time-series dependency, no storage, nothing to administer. The aggregator writes
every peer's reading under that peer's own `instance` label, so the fleet's
whole past is queryable from one dashboard. This is the preferred shape.

**Topology B: node-local store.** A node points `prometheus.query_url` (and
usually `remote_write_url`) at a Prometheus on **its own host**. That node's
dashboard then has the date picker and the history search for its own past, and
its data survives the loss of the aggregator. It is chosen by configuration,
never a default.

B needs no new mechanism. The two halves of the section are independent, and a
node reading back what it has written is the same code path as a node reading
the aggregator's store. What it costs is a Prometheus per node to run, back up
and upgrade, which is why A is preferred.

The halves may point at **different** stores, and that is a real arrangement
rather than a mistake: a node recording locally while its dashboard reads the
fleet's aggregate is exactly what keeps that node's history when the aggregator
is gone.

**One configuration to avoid, and this process cannot detect it.** If a
topology-B node writes to the *same* Prometheus an aggregator writes its peers
into, that node's series are written twice -- once by the node at its sample
interval, once by the aggregator at the fleet poll interval -- under the same
`instance` label. Prometheus accepts both, and a chart shows whichever samples
landed. Neither writer can see the other, so this is a rule for whoever writes
the config: **a node that an aggregator writes does not also write itself into
that aggregator's store.**

## Prometheus is a build tag, not only a config section

When an endpoint is configured, it is used; otherwise the node is pure
realtime. The Prometheus code compiles only under a build tag.

`sysmon-server` is built with `-tags prometheus`; the **desktop and systray
builds are not**, so a realtime-only user carries no remote-write writer, no
protobuf encoder and no snappy. `make build-server` and `make release-build`
set the tag; `make build-desktop` does not.

**The endpoints exist in both builds and answer the same shape.** A binary
without the tag answers `/api/history/metrics` with `{"enabled":false}` and
HTTP 200 -- exactly what a node with no `query_url` returns -- and never a 404.
The dashboard hides its date picker on that envelope; on a 404 it would be
looking at a failure, and the picker's absence would stop being a decision and
become a symptom. "This node keeps no history" and "this build cannot" are the
same answer to the only question the dashboard asks.

Both shapes are built and tested: `make test` runs the suite twice, `make
build-both` compiles both, and CI does the same in the unit, build and FIPS
jobs. **A tag that is only ever compiled one way is not tested.**

Two guards keep the split honest, because splitting files does not enforce
anything -- one import in one untagged file puts `pkg/prom` back into the
desktop binary and everything still compiles:

- `TestPrometheusTagExcludesProm` walks the import graph **with build
  constraints applied** and fails if `cmd/sysmon`, `pkg/server` or `pkg/metrics`
  can reach `pkg/prom` without the tag.
- `TestPrometheusTagIncludesProm` requires `cmd/sysmon` to import `pkg/prom`
  **directly** when the tag is set; reachability alone is too weak, because
  `cmd/sysmon` reaches `pkg/prom` through `pkg/server` regardless.

## Searching the history

The search box beside the date range names what you want to see rather than
finding the panel it lives on.

Type a metric (`swap`, `disk read`) or a resource (`sda`, `eth0`, a core
number). Matches are listed best-first -- an exact resource, then a partial one,
then a metric name -- and choosing one charts it over the selected range,
above the tabs, beside the question that produced it. Up to six at once.

**What is searched is the catalog crossed with the resources this node actually
has.** `disk_util` is one catalogued metric and six answerable questions on a
machine with six drives, and `sda` is what an operator types. The resource list
comes from the **live snapshot**, not from a new endpoint and not from
Prometheus: the dashboard already knows every disk, interface, GPU and core, and
asking the time-series database what labels exist would be a second source for
the same list -- one that still offers a drive that was pulled yesterday.

Four states that are not charts are distinguished:

| state | what is shown |
|---|---|
| no range selected | "Pick a date range to chart these" |
| query matches nothing | "Nothing recorded matches that" |
| metric answered, this resource absent from the window | "Nothing recorded for this in the selected range" |
| the query failed | the reason the server gave |

**A node with no Prometheus has no search box at all** -- not a disabled one.
There is nothing to search, and a control that always answers "nothing" is worse
than no control.

## History: reading a range back

With `query_url` set, the dashboard gains a **date range control** in the header,
beside the polling interval: `Live`, six presets from 15 minutes to 30 days, and
an explicit start and end.

It is one control for the whole dashboard, and that shape is the point. Select a
range and the charts on the panel you are looking at redraw for that window,
together, so they stay comparable. Select `Live` and everything is
the stream again: there is no historical mode to leave, only a range that is or
is not set.

Two consequences are stated on screen rather than left to be inferred:

- A **full-width banner** says the charts are not live, and names the window.
  A chart that has silently stopped updating is the same lie as a frozen peer
  reading, and here it would be self-inflicted.
- The banner also says what is **still** live. Gauges, tables and counters show
  an instantaneous value and have no historical equivalent, so they keep
  streaming.

A chart with no counterpart in the catalog — per-core CPU usage and GPU link
throughput are collected but not exported as series — says so instead of
carrying on streaming beside charts showing last week.

Several charts share a metric: nine disks all draw `disk_read`. The request is
made once per metric per window, not once per chart, and each chart selects its
own device from the response.

The endpoint maps a **fixed catalog of keys** to PromQL and accepts no
expression from the caller. The node name is the one caller-supplied part of the
expression. It is validated against the node-name rule, and it must be this
node's name or one in its fleet.

```
GET /api/history/metrics
GET /api/history?metric=disk_used&node=node-a&start=<ms>&end=<ms>[&step=<ms>]
```

Both answer `{"enabled": false}` on a node with no `query_url`, rather than 404:
a standalone node is not a broken one, and the dashboard needs to tell those
apart to know whether to hide the picker or show a failure. A range that matched
nothing is `200` with no series — a node that was switched off for the window
genuinely has no data, and that is an answer rather than an error.

The server chooses the step when the caller does not, because it owns the
ceiling that makes one necessary: Prometheus returns at most 11000 points, and a
client picking its own would start failing on exactly the widest ranges. It is
reported back in the response, since a chart that does not know the step cannot
tell a gap in the data from the space between samples.

## Exported surface

`pkg/metrics`: `Write` emits every host series of a snapshot to a `Sink`.
`TextWriter` is the sink that renders the text format, and `SampleSink`
(`prometheus` tag) the one that feeds remote write. `Bool01` turns a boolean
into 0 or 1.

`pkg/prom`:

| Name | Role |
|---|---|
| `NewExporter`, `Exporter.Run`, `Exporter.Submit`, `Exporter.Stats` | Sample this node, queue peers' readings, push, and report delivery health. |
| `NewWriter`, `Writer.Write`, `NewBuilder` | Send one remote-write request, and assemble its series. |
| `NewQuerier`, `Querier.QueryRange`, `Querier.Lookback`, `Querier.RateGap` | Read a range back, and measure the lookback and the sample spacing. |
| `Catalog`, `Lookup`, `Metric.Expr` | The fixed catalog and its PromQL. |
| `ValidateRange`, `StepFor` | Check a range and choose its step. |

Failures are typed: `RemoteWriteError` (with `Retryable`), `RequestError`,
`QueryError`, `DecodeError`, `UnknownMetricError`, `UnknownNodeError`,
`InvalidRangeError`, `LookbackUnpublishedError` and others in
`pkg/prom/errors.go`.
