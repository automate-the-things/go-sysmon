# Prometheus metrics — implementation contract

> **Status: NORMATIVE** · Scope: `pkg/metrics`, `pkg/prom`, `pkg/server/metrics*.go` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

The series, the settings and what an operator sees are in
[Prometheus and history](user.md). This page is the contract a change must keep.

## Exported surface

### `pkg/metrics`

| Symbol | Contract |
|---|---|
| `Write` | Emits every host series of a non-nil snapshot to a `Sink`. The scrape and remote write both use it, so they carry the same host series |
| `Sink` | `Gauge` and `Counter`, each taking a name, help text, a value and alternating label names and values |
| `TextWriter` | Renders the text format. The zero value is ready; `String` returns the text. `HELP` and `TYPE` are written once per name, at its first sample. A label name with no value is ignored |
| `SampleSink` | `prometheus` tag only. Adds each sample to a `prom.Builder` at `TimeMs`. It drops help text and pushes a counter as a plain sample. A non-empty `Instance` labels every series with that name in place of the node's own |
| `Bool01` | 1 for true, 0 for false |

### `pkg/prom`: writing

| Symbol | Contract |
|---|---|
| `Label`, `Sample`, `Series` | The remote-write data. A `Series` given to a `Writer` must have sorted, unique label names |
| `NewWriter`, `Writer.Write`, `Writer.URL` | Send one remote-write request. A `Writer` keeps no state between requests and is safe for concurrent use. An empty batch sends nothing |
| `NewBuilder`, `Builder.Add`, `Builder.Len`, `Builder.Drain`, `Builder.TakeCollisions` | Group samples into series, in first-seen order. `Len` counts samples. Not safe for concurrent use |
| `NewExporter`, `Exporter.Run` | Sample, buffer and push until `done` is closed. `Run` blocks |
| `Exporter.Submit` | Queues a `Measurement` from another source and never blocks. False means it was not queued |
| `Exporter.Stats` | Delivery health as a `Stats`, safe to read at any time |
| `Options` | The receiver, intervals, batch size, timeout and common labels. The exporter reads them again every second |
| `Measurement`, `Collect` | One dated reading and the function that writes it; the function that returns this node's latest |

### `pkg/prom`: reading

| Symbol | Contract |
|---|---|
| `NewQuerier`, `QuerierOption`, `WithLogger`, `WithLookbackCache` | A reader and its options. It takes its `QueryOptions` from a function, so a reload applies to the next query |
| `Querier.Enabled`, `Querier.URL`, `Querier.Timeout` | The current settings |
| `Querier.Pinned` | A `Querier` fixed to the current settings, so one request cannot span two databases |
| `Querier.QueryRange` | Runs a range query and returns `RangeSeries` of `Point`. No match is an empty result, not an error. A point that is NaN, infinite or malformed is left out |
| `Querier.Lookback`, `Querier.LookbackAt`, `Querier.CachedLookbackAt` | The database's lookback, as the database states it. Grafana Mimir does not state it and is read as five minutes. `CachedLookbackAt` makes no request |
| `Querier.SampleGap`, `Querier.RateGap` | The longest spacing between stored samples, measured from the database. A stretch where the database returns no value is an outage and is not counted. The result can be one resolution step too long. `RateGap` also reaches back before the range, over the first rate window |
| `Catalog`, `Lookup`, `Metric` | The fixed list of metrics that can be charted. `Catalog` returns a copy in display order |
| `Metric.Selector`, `Metric.Expr`, `Metric.Lookback` | The PromQL for one node, and how far before the range it reads. `Metric.Lookback` is 0 for a gauge |
| `RateWindow` | The `rate()` window: the larger of the step plus the gap, and twice the gap |
| `ValidateRange`, `StepFor` | Refuse a range of more than 11000 points; choose a step that gives about 600, never below one second |

## Invariants

- **One function describes the host.** A series is added in `Write`, never in a
  handler. The only other series on `/metrics` are the exporter's own
  `sysmon_remote_write_*` gauges, which `pkg/server` writes while the exporter
  is pushing.
- **Output order is fixed.** Two renders of one snapshot are identical. Do not
  range over a map in `Write`.
- **A label set must identify one thing.** Core temperatures carry `package` and
  `core`, because core numbers restart on every package. A drive behind a RAID
  controller is labelled by serial, and one with no serial is not exported.
- **The text exposition is written directly**, not through the Prometheus client
  library, which would add a large dependency tree for values already held in
  finished form. Label values come from the host, so they are escaped: a
  backslash as `\\`, a double quote as `\"` and a line feed as `\n`. `HELP` text
  escapes only the backslash and the line feed. Every other byte, including
  non-ASCII UTF-8, is written as it is.
- **The remote-write protobuf is written by hand**, which keeps the Prometheus
  server module out of the build. The encoder is held to golden bytes made by
  the `prompb` encoder, in `pkg/prom/testdata/`.
- **A series has at most one sample per timestamp.** `Builder.Add` drops a
  sample that is not newer than the series' last one and records a collision.
- **Label precedence is fixed.** A metric's own label wins over a common label
  of the same name. A metric's own label is left off when its value is empty. A
  common label is not checked for an empty value.
- **A reading is written once, at the time it was collected.** The exporter
  keeps the newest time written for each source. What happens to a repeated,
  older or undated reading is in
  [Every sample is a real measurement](user.md#every-sample-is-a-real-measurement).
- **One goroutine owns the batch.** Other goroutines reach it only through
  `Submit`. The queue holds 256 readings. When it is full the new reading is
  dropped, so a slow receiver cannot slow the fleet poller.
- **The backlog is bounded** at ten times the batch size, or one batch if that
  is larger. The oldest batches are dropped first.
- **No caller sends PromQL.** Expressions come from the catalog. The node name is
  checked against `nodename.Rule` and then escaped.
- **The lookback is assumed for Grafana Mimir only.** Mimir does not state it and
  is read as its documented default, five minutes. Any other database that does
  not state it gives `LookbackUnpublishedError`. A stated zero is read as five
  minutes, because that is what the query engine uses. See
  [the history API](../server/api.md#counters).
- **Redirects are restricted.** The writer and the querier use `pkg/outbound`,
  whose rules are in [the fleet contract](../fleet/engineering.md#pkgoutbound).

### One tick of the exporter

`Run` wakes every second and reads its options. It then takes the queued
readings, samples this node if a sample is due, and flushes if a flush is due.
The first tick does both at once. A full batch flushes early, and that is
checked after this node's own sample, not after each queued one.

A flush sends the oldest batch first, with a timeout for each request. It stops
at the first failure that can be retried. The flush runs on the same goroutine,
so nothing is sampled while a request is outstanding.

A changed URL or label set discards the buffer. A changed timeout does not.
`Run` does not flush when it stops, so samples still buffered are lost.

## Error semantics

`metrics.Write` returns no error. A value that was not measured is either left
out or exported as zero, as the table below says. The errors of `pkg/prom` are
listed here. They are defined in `pkg/prom/errors.go`, except
`InvalidInstanceError`, which is in `pkg/prom/catalog.go`.

| Error | When |
|---|---|
| `RemoteWriteError` | The receiver answered with a status outside 2xx. Holds up to 512 bytes of the body. `Retryable` is true for 429 and for 500 and above |
| `RequestError` | The request got no response: for example a refused connection, a timeout, a bad URL or a refused redirect. Unwraps to the cause |
| `QueryError` | The database refused the query, or sent a success body with a failure status |
| `DecodeError` | The answer could not be decoded. Unwraps to the cause, which is an `UnexpectedResultTypeError` when the result is not a matrix |
| `NoQueryEndpointError` | No query URL is set |
| `InvalidRangeError` | The range or step cannot be used |
| `UnknownMetricError`, `InvalidInstanceError` | The metric key is not in the catalog; the node name breaks the name rule |
| `UnknownNodeError` | The node asked about is not this one or one in its fleet |
| `LookbackUnpublishedError` | The database does not state its lookback |

The exporter returns no errors: it logs and counts them. A batch refused with a
status that cannot be retried is dropped. Any other failure keeps the batch for
the next flush.

`GET /metrics` answers 503 when there is no snapshot yet.

### Readings that were not measured

| Left out | Exported as zero |
|---|---|
| CPU usage, when no core was measured | Pressure stall figures, for a resource that was not read |
| Kernel available memory and page size, when zero; memory segments, when total memory is zero | Total and used memory |
| ZFS ARC series, without an ARC | Power draw of a CPU package, GPU or NPU |
| Swap counters, when they could not be read | GPU utilisation, memory and temperature |
| Disk temperature and SMART series, when not reported; filesystem size and use, when the size is zero | NPU utilisation, temperature and clock |
| NVMe data units, when zero | |
| RAID sync progress and mismatches, when the array states no sync action | |
| Drive-slot health and media life, when the BMC gives none | |

A zero in the right-hand column can therefore mean "not measured". The column
lists the common cases, not every one. The loopback interface is never exported.

## Configuration

Neither package reads the configuration file. `cmd/sysmon/serve_prom.go` turns
the `prometheus.*` keys into `Options` and `QueryOptions`, and adds the
`instance` and `job` labels. The keys and defaults are in
[Every key](../configuration/user.md#every-key).

`Options` has fallbacks for a program that embeds the package. A zero interval
or timeout becomes 15 s for sampling, 30 s for flushing and 10 s for a request.
A batch size of zero turns early flushing off, and the backlog bound is then
10000 samples.

A reload whose readings would be too far apart to chart is refused with
`config.HistoryCadenceError`, but only once the database's lookback has been
read. Before that, and always at startup, the configuration is accepted. A
background check then raises an alert if the readings are too far apart. See
[the check on this node](user.md#the-check-on-this-node).

### Build tags

| Tag | Effect |
|---|---|
| `prometheus` | Compiles `SampleSink`, the exporter and history wiring in `cmd/sysmon`, and the history handlers in `pkg/server` |

| Shipped build | `/metrics` | Remote write and history |
|---|---|---|
| `sysmon-server` | yes | yes |
| Desktop, with or without the tray | yes | no |
| Container image | yes | no |

The files of `pkg/prom` carry no tag. The tag is on the files that import it, so
one import in one untagged file would put the package back into the desktop
binary and still compile. Two tests walk the import graph with build tags
applied:

- `TestPrometheusTagExcludesProm` fails if `cmd/sysmon`, `pkg/server` or
  `pkg/metrics` can reach `pkg/prom` without the tag.
- `TestPrometheusTagIncludesProm` fails if, with the tag, `cmd/sysmon` does not
  import `pkg/prom` directly or `pkg/server` does not reach it. The import must
  be direct because `cmd/sysmon` reaches the package through `pkg/server`
  whether or not the exporter is wired up.

Without the tag, `server.MetricsExporter` and `server.HistoryQuerier` are `any`,
and the history endpoints answer with `enabled` false. There are two exceptions
in every build. History for a node of a child aggregator is relayed from the
child, and a name that two nodes carry gives 409. The full list of builds is in
[Build shapes](../testing/architecture.md#build-shapes).

## Test strategy

| Command | What it does |
|---|---|
| `make test-metrics`, `make test-prom` | Run a package's tests in every build shape that compiles it differently |
| `make coverage-metrics`, `make coverage-prom` | Enforce the 90% coverage floor |
| `make integration-test-metrics`, `make integration-test-prom` | Run the integration suite in the devcontainer and enforce the floor for that package ([Integration tests](../testing/engineering.md#integration-tests)) |
| `make test` | Runs every package's tests in every build shape |
| `make build-both` | Compiles the untagged and the server shape |

| Guard | What it holds |
|---|---|
| `TestWrite_EverySeriesIsUnique` | No series appears twice in one render |
| `TestSampleSink_DescribesTheSameMetricsAsTheText` | The scrape and remote write agree |
| `TestCatalogMatchesWhatIsExported`, `TestCatalogCountersMatchTheExportedType` | Each catalog entry names an exported series, with its type |
| `TestReservedLabelsCoverWhatIsExported` | The configuration reserves every label `Write` uses |
| `TestEncodeWriteRequest_MatchesPrompbGolden` | The encoder matches `prompb` byte for byte |
| `TestMetric_Expr_RejectsInjection` | A node name cannot change a query |

`test/integration/prom` runs the server build against an in-process receiver and
database.

### Known limits

- **`TextWriter` does not check for a repeated series.** If a snapshot lists one
  drive serial twice in a RAID volume, `/metrics` carries that series twice.
  Remote write keeps the first sample, drops the second and logs it.
- **Some lifetime totals are gauges**: `sysmon_disk_power_on_hours`, and every
  series ending in `_total_current`.
- **An NPU's `BusyTimeUs` is not exported.** It follows power-on time, not work,
  so its rate would read near 100% whenever the device is awake.

## Observability

- `Stats` is exported on `/metrics` while the node is pushing; see
  [Watch the delivery](user.md#watch-the-delivery). The consecutive failure
  count returns to 0 only on a successful push.
- Warnings, prefixed `prom:`, are logged for a failed or refused push, a
  discarded buffer, a backlog over its bound, a source whose clock stepped back
  or that sends no time, and a repeated series. The clock warning is logged once
  per step, and the repeated series once per series.
- A full queue is logged at debug only. The dropped-samples total counts it as
  one, however many samples the reading held.
