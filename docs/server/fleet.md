# Fleet

> **Status: NORMATIVE** · Scope: fleet aggregation, `pkg/fleet`, `pkg/nodename` and `pkg/outbound` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Peers turn a node into an aggregator: the dashboard opens on a view of itself
plus its peers, and any node can be drilled into. **A node with no peers behaves
exactly as a standalone node** — the fleet endpoint reports `enabled: false` and
no fleet tab appears.

Aggregation is server-side. A browser fanning out to each node would need CORS
on every peer and would break the single-origin model that lets the whole
dashboard sit behind one authenticating proxy. Here the browser talks only to
the node it loaded from; that node polls the peers and caches their summaries.

Put the aggregator on a host that does nothing else. A fleet dashboard is what
you open when something is wrong, so it must not be served by a machine that
could itself be the thing that is wrong: an overloaded or swapping workload host
would take the view of the whole fleet down with it, exactly when it is needed.

**The aggregator polls summaries, not snapshots** (#76). Every node serves
`GET /api/summary`: its own figures for the fleet view, about a kilobyte,
computed from its two latest collections. The aggregator fetches that from each
peer every cycle; the fleet view reads neither process lists nor per-CPU
`flags`, which are most of a snapshot's bytes.

**History still gets full readings, from workers of its own.** While the
aggregator records history (`prometheus.remote_write_url` is set), each peer
has a history worker that fetches `GET /api/snapshot/history` once per
`prometheus.sample_interval_ms` (floored at a second). That is the snapshot
without its process list and per-CPU flags, which `metrics.Write` never reads.
The workers run apart from the summary poll. A history endpoint that stalls or
fails costs that peer's reading and never delays a summary or a card: the
poll does not wait for them, and the test for it (`pkg/fleet/recorder_test.go`)
stalls a history handler indefinitely under a minute-long timeout while the
poll keeps going. At most four history payloads are fetched at once, over the
poller's one HTTP client. A worker is cancelled, and its in-flight request with
it, when its peer is removed or repointed, when recording is turned off by
reload, and when the poller stops. The workers are restarted when the sample
interval changes, so none waits out a timer set for the old one. They are
reconciled with the configuration before and after every poll, and a worker
re-checks its peer's URL before fetching and before recording. A reading that
arrives after a reload has moved the name to another address is dropped.
A history path answered with 404, or with a non-JSON page from a proxy, falls
back to the whole snapshot, so the history stays complete. Fetching at the sample
interval cannot double-write, because the exporter writes a peer's reading
only when the peer has collected since the last one it wrote (#173). A peer
too old to serve a summary gets no history fetch: its poll already fetches the
whole snapshot, and that snapshot is what gets recorded. A test fills every snapshot field by reflection and runs
`metrics.Write` on the whole snapshot and on the history payload. Both runs must
emit the same samples. So if `metrics.Write` starts reading a removed field, the
test fails and names the samples that would be lost (`pkg/fleet/history_test.go`).

**Drilling into a node fetches its whole snapshot on demand**, through
`GET /api/fleet/{name}/snapshot`. Only someone looking at that node pays for it.
Concurrent drill-ins of one peer share a fetch. An attempt made within the
fleet's poll interval is answered again, whether it succeeded or failed, so a dead peer does
not build a queue of requests that each wait out its timeout. A peer whose URL
changes on reload loses its cached snapshot.

**Older peers keep working, and they are marked.** A peer that answers 404 on
`/api/summary` predates it. So does one that answers it with a body that is
not JSON: an older build embedded as a library without dashboard assets
answers unknown paths from its plain-text status page. The aggregator fetches its whole snapshot, summarises it itself and records it as history, all in one fetch.
The node's `source` is then `snapshot` instead of `summary`, and its card shows
a neutral *polled by full snapshot* badge. A fleet in the middle of a rollout
works throughout, and you can see which peers still cost the aggregator a whole
snapshot. For those peers the aggregator computes the swap paging rate across
two of its own polls. If a poll returns the same snapshot as the last one, the
last measured rate is kept. A counter that goes backwards, as it does when the peer
reboots, makes that interval unknown.

`make bench-fleet` measures the poll.

Each peer endpoint keeps its read buffer between cycles (`pkg/fleet/body.go`).
Peers answer chunked with no Content-Length, so a fresh reader grows by
doubling on every poll.

## Peer names

`fleet.local_name` sets how a node names itself in the view; it defaults to the
hostname. It is held to the same name rule as a peer name, for the same
reason: it is the `instance` label this node's history is written under, and the
name an aggregator's peer entry for this node must carry. **An unusable
`fleet.local_name` is a startup error** naming the value and the rule, and a
reload carrying one is refused with the running configuration kept. **When it is
unset and the hostname itself breaks the rule, that is a startup error too**,
naming the hostname and telling you to set `fleet.local_name` — the fallback is
not silently repaired, because a repaired name would be one no peer entry
matches. The configured value is checked while parsing; the hostname fallback is
checked with the other machine-dependent rules below.

**A peer's name is its fleet-wide identity** (#37). It is the name
that node calls itself — its own `fleet.local_name`, or its hostname — and so it
is also the Prometheus `instance` label that peer's history is written and
queried under. Two names for one node agree right up until someone edits one of
them, and the disagreement shows up as an empty chart indistinguishable from a
quiet period, so there is no separate alias: **name each peer exactly what it
calls itself.**

- **Every peer must have a `name:`; an unnamed peer is a startup error**
  (#120). The name is published on the fleet endpoints as the
  peer's card title, route and history label, so the peer's address never is.
  The error names the peer by its position, `fleet peer 3 in fleet.peers has no
  name`, and quotes nothing from the entry. On a reload the file is refused and
  the running configuration kept.
- **The name is checked at load, and a name that cannot be an `instance` label
  is a startup error**. It must start with a letter
  or digit and contain only letters, digits, `.`, `_`, `:` and `-`, at most 253
  characters (`pkg/nodename`). The error names the peer and the rule; on a
  reload the file is refused and the running configuration kept.
- The history query escapes the label value as well, underneath the check
  rather than instead of it.

What the load cannot check is **correspondence**: that the name configured here
is the one the peer actually writes under. That value lives on the peer, so a
peer aliased `database` pointing at a node that calls itself `db-01` still
loads. It is checked at **poll** time instead (#162): every node states the name
it writes its history under as `node_name` in its snapshot — the same value its
exporter uses for the `instance` label — and the aggregator compares it with the
name it holds, reporting `name_match` in `GET /api/fleet`. The Fleet
card shows a mismatch as a warning naming both names.

**A peer entry must carry a URL.** `- name: db-prod` with the `url:` line
missing or misindented is rejected at load, not skipped. Skipping it was the one
unusable-peer case that failed open: the service started cleanly, `db-prod` was
absent, and every remaining card looked healthy -- the operator asked for a
fleet of N and silently got N-1. A missing `url:` is also the likeliest of these
mistakes to be an ordinary typo.

**A peer URL must be absolute `http`/`https` with a host** — `http://host:8081`.
`localhost:8081` (no scheme), `/relative/path`, `ftp://host` and
`http:///missing-host` are all rejected at load. Every one of them parses, and
none can be fetched: accepting them would publish a peer the poller can never
reach while the service reports a clean start.

**This node's own name must be usable, and a peer may not share it.** `fleet.local_name`, or the hostname
when it is unset, identifies the local node, and the fleet endpoints resolve
that name before consulting the peer cache — so a peer named after this node
would render as a second same-named card and answer with the LOCAL machine's
snapshot and configuration, leaving the real host unpolled behind a card that
looks like it. Rejected when the service starts, and again on every reload
before the new configuration is published, so a file edited into a collision is
refused with the running configuration left in place.

Unlike the other fleet rules, this one is **not** checked while parsing. The
local name falls back to the hostname, so folding it into the parse would make
the same file valid on one machine and invalid on another — a config file has to
mean the same thing wherever it is read. The check therefore takes the name as
an input (`(*Config).ValidateLocalName`) and the serve command registers
it as a validator; the name is read from the configuration being validated, not
from the running one, because `fleet.local_name` is itself reloadable.

**A poll will not follow a redirect off the configured peer.** The poller
reports whatever it decodes as that peer's authoritative health, so where the
response came from is a trust decision. The default HTTP client follows
redirects anywhere, which would let an `https://` peer be walked down to
plaintext or pointed at another host entirely -- and the dashboard would still
label the answer with the configured peer's name, showing a healthy node while
the real one is failing. A redirect that downgrades `https` to `http`, changes
host or port, or leaves http/https altogether is refused and the poll fails;
same-host redirects that keep the request's method are followed, up to five
hops.

To authenticate the peer itself, poll it over `https`; see
[Peer transport](#peer-transport-https-and-mtls).

**Peer URLs must not carry credentials.** `https://user:token@peer` is rejected
at load, as is a bare `user@peer` — authenticated peers are not supported, and
a peer's URL is written to this node's log when a poll of it fails. Rejecting
rather than redacting means the secret is
never stored, never rendered and never logged; the error names the peer and its
host but never the URL. A URL that cannot be parsed at all is also a load
error, rather than a connection failure repeated on every poll.

**Peer names must be unique.** A peer's name is its identity throughout the
fleet subsystem — it keys the poller's result cache, titles the card in the
view, and selects the node for `GET /api/fleet/{name}/...`. Two peers sharing a
name would render as one card showing whichever host answered last alongside
the other's configuration, so a duplicate is rejected at load rather than
silently de-duplicated: dropping one would leave a real host unmonitored while
the dashboard looked complete. Two ports on one host are two processes and
need two names.

## Endpoints

- `GET /api/fleet` — one summary per node and the **fleet roll-up** over them.

  **Paged server-side** (#15). `?q=&offset=&limit=` select a page: the nodes
  whose name or hostname contains `q` (A–Z case-folded), in name order, from
  `offset`, at most `limit`. `page` carries `{q, offset, limit, matched,
  total}`, and `self` the serving node. The roll-up is computed over every
  node whatever page is asked for; `GET /api/fleet/rollup` serves it alone.
  The parameters, their bounds and their errors are in
  [api.md](api.md#get-apifleet).

  Each node's figures are its `NodeSummary`: status, alert counts and the
  firing warning and critical alerts, CPU, memory, load per core, swap
  occupancy **and paging rate**, worst filesystem, RAID, SMART, temperature,
  power, throughput, uptime, **absolute capacity** (cores, load, memory, free
  disk under the container runtime, containers; see
  [Capacity and headroom](#capacity-and-headroom)) and **the build each node
  is running**. `source`
  says how the aggregator read the node: `local`, `summary`, or `snapshot`
  for a peer too old to serve a summary.

  **Swap is reported as paging, not only occupancy** (#134). `swap_percent`
  cannot tell a node thrashing now from one that swapped out idle pages last
  week. `swap_in_rate` and `swap_out_rate` are bytes per second over the node's
  own last collection interval, taken from two consecutive readings.
  `swap_rate_available` is false whenever that could not be measured: the
  counters were unreadable (`swap_counters_available` false), there is no
  previous reading yet, the counters went backwards, or the host's boot
  time changed between the two readings (a reboot). A false there means
  unknown, never zero paging.

  `collection_interval_ms` is the interval the node's monitor actually
  collects at, reported by the node itself. It lets an aggregator judge
  whether a peer collects often enough to chart. `0` is unknown: a peer too
  old to report it, or one read by its whole snapshot. It is never assumed.

  `power_reported` says the node has a power sensor. Without a sensor,
  `power_w` is 0 and means nothing. `power_w` is CPU packages plus GPUs and
  NPUs. A sensor reading zero, like a CPU package before its second energy
  sample, is not yet a reading.

  `net_rx_rate` and `net_tx_rate` are summed over the node's physical
  network devices, where its traffic meets the wire. Summing every interface
  would count bonded, bridged, tunnelled and guest traffic more than once.
  `net_reported` is false for a node with no physical device (a container in
  its own network namespace): sysfs identifies no non-overlapping set there,
  so it reports no throughput rather than an inflated one. It is also false
  while any device's rate is unmeasured (`rates_available`: first
  collection, new interface, reset counters), and for a peer too old to send
  that field. For the older peer the field's absence is unknown, not
  agreement, and the network total's denominator shows the gap for as long
  as the rollout lasts.

  `max_temp_c` is the hottest reading from every component that reports one:
  CPU cores, drives (controller members included), GPUs (core and memory)
  and NPUs. `max_temp_source` names the kind: `cpu`, `drive`, `gpu` or `npu`.
  A sensor that reports nothing contributes nothing.

  **The roll-up** (`rollup`, #46) follows the rule ratified on that issue:
  *show the worst and name the node, or show a sum with its denominator —
  never a mean.*

  - `nodes`, `healthy`, `warning`, `critical`, `unreachable` count every node,
    each in exactly one state. Unreachable is its own term. It is never added
    to the healthy count or hidden in a fraction.
  - `longest_absence_seconds` is the age of the oldest reading among the
    unreachable nodes. It tells a node restarting from one that has been gone
    since Tuesday. `never_answered` counts unreachable nodes that have never
    sent a reading.
  - `attention` names the worst five nodes that are not healthy: critical
    first, then unreachable, then warning, by name within each. Each entry
    gives the node's alert messages, or the poll error for an unreachable
    node. On a page, and from `/api/fleet/rollup`, the list is bounded on the
    server (#15): the roll-up is sent on every poll and must not grow with
    the fleet. A request with no parameters names every node. `critical + unreachable +
    warning` is how many there are in all, which the dashboard shows as
    `and N more`.
  - `cpu`, `memory`, `disk`, `load_per_core`, `temperature` and `swap_out`
    are `{node, value}`: the worst value and the node that holds it.
    `temperature` also carries `kind`, the component it came from. A zero
    that means "nothing to read" (no filesystem, no thermometer) is never the
    worst. `swap_unknown` counts nodes whose paging could not be measured,
    and `cpu_unknown` nodes whose CPU usage could not be (`cpu_available`
    false in their summary: a first collection, or an unreadable
    `/proc/stat`); neither kind is a candidate for the worst.
  - `power` is `{value, nodes, of}`: watts summed over the `nodes` that have
    a sensor, of the `of` reachable nodes. It is omitted when no node has a
    sensor. `network` is `{rx_rate, tx_rate, nodes, of}`: throughput summed
    over the nodes that measure it (`net_reported`), of the reachable ones.
  - `capacity` is the fleet's absolute capacity (#239), each figure a total
    `{value, nodes, of}` over the reachable nodes that measured it:
    `cpu_count`, `memory_total_bytes`, `memory_available_bytes`,
    `disk_free_bytes`, `containers_running`, and `headroom` with the summed
    per-node headroom. Each is omitted when no node measured it, and
    `capacity` itself when none measured anything. See
    [Capacity and headroom](#capacity-and-headroom).
  - `smart` and `raid` are `{unhealthy, devices, nodes, of}`. They count
    **devices**, not nodes, and the drives behind a hardware RAID controller
    count too (#45/#51). Each is omitted when no node has any, because
    "0 of 0 unhealthy" would read as a clean bill of health for hardware that
    does not exist.
  - `builds` groups the reachable nodes by commit, the largest group first.
    It is identity, not health. Each group is `{commit, count, nodes}`:
    `count` is its size and `nodes` names its first five by name (all of
    them with no parameters). At most five groups are sent otherwise;
    `build_groups` is how many there are.
  - **Only reachable nodes contribute a figure.** `reporting` says how many
    there are. An unreachable node's last known values would record an
    observation nobody made.

  The build is three fields: `version`, `git_commit` and `build_date`, carried
  up from that node's snapshot. `version` is the release string, so every build
  between two releases carries the same one; `git_commit` is the field that
  distinguishes builds.

  `build_match` states the comparison rather than leaving it to the reader:
  `same`, `different` or `unknown`, against the commit of the node **serving
  the view**. The aggregator is the only party that knows its own build, so it
  makes the comparison once.

  **`build_match` is not a health signal, by design.** It does not touch
  `status`, `warning_count` or `critical_count`, and it must not: during a
  rollout every node disagrees with the aggregator until it restarts, and a
  fleet that went amber for the length of every deploy would teach operators to
  ignore the colour. A node on another build is a fact to display. The
  dashboard shows it as a neutral badge beside the health badges, not among
  them.

  **`unknown` never collapses into `same`.** A node that sends no commit, a
  local build (which sends the literal `unknown`) and a node that has not
  answered are all `unknown`. `git_commit` and `build_date` are omitted when the
  node did not state them; `build_match` is always present.

  `name_match` does the same for **names** (#162): `same`, `different` or
  `unknown`, comparing `name` — the name this aggregator holds for the node
  and queries its history by — with `node_name`, the name the node says it
  writes its history under (its `fleet.local_name`, or its hostname). A peer
  states it in its `GET /api/summary`; one too old to serve a summary is
  summarised from its whole snapshot, which carries the same `node_name`, so
  the comparison is made either way. `different` means the peer is configured
  under a name it does not answer to, so one node has two history identities:
  in topology A the aggregator writes the peer under the alias while the node,
  and any dashboard reading by the node's own name, uses the other, and a
  chart queried by either misses what was written under the other. The
  dashboard shows it as a warning on the card naming both. It is
  a configuration fact, not a health signal, and does not touch `status` or the
  counts.

  `unknown` again never collapses into `same`: it is reported for a node whose
  build predates `node_name` and sends none, and for a node that did not answer
  its latest poll — whether the alias matches is a question about the node as
  it is now, so a stale reading does not answer it. The dashboard shows a
  reachable `unknown` quietly, as "name unverified". `node_name` is omitted
  when the node did not state a name, and may still carry the last one heard
  from a node that has since stopped answering; `name_match` is always present.
  The aggregator's own card is compared with the name it resolves at the time
  of the request, not the one in its latest snapshot: the two are the same
  function, and the snapshot is restamped just after a reload of
  `fleet.local_name` goes live, so a view built in that instant would
  otherwise flag this node against itself.

  The two health figures carry a **denominator**: `raid_arrays` beside
  `raid_unhealthy`, and `smart_capable` beside `smart_unhealthy`. Without it, "no
  arrays" and "every array is healthy" would read the same. The card omits a
  cell whose denominator is zero, and still shows a fault when the denominator
  is missing.

  `raid_unhealthy` counts arrays that are degraded **or not serving I/O at
  all** (`inactive`, `suspended`, `broken` or unreadable), which raise the
  critical `raid_not_active` alert. The predicate is `alert.RAIDNotOperational`,
  shared with the rule. `raid_degraded` means degraded only.
- `GET /api/fleet/{name}/snapshot` — that node's full snapshot, fetched from
  the node on demand, wrapped with the freshness of that fetch:
  `{snapshot, reachable, error, age_seconds}`.

  The wrapper is the point. When a fetch fails, the last snapshot fetched is
  still served, so a blip does not blank the page. A bare snapshot would look
  the same whether it was collected a second ago or before the host
  disappeared. `reachable` describes the **latest** fetch and can be false
  while `snapshot` is still present. That is the stale case. A client must
  mark it rather than fold it into a live series: re-applying the same
  reading every cycle draws a flat line that reads as "measured and steady"
  when nothing was measured. The dashboard shows a `stale · Nm old` badge
  beside the node name and stops recording history until the peer answers
  again.

  `404` means the name is not in the fleet, or this node has not collected
  yet. `502` means the peer could not be read and has never been read, or did
  not answer within the response's write budget. `503` means a reload moved
  the name to another address while its snapshot was in flight; that answer
  belonged to the old address and is discarded, and asking again reaches the
  new one.

Peers are polled concurrently, each with its own timeout, so one dead node
cannot delay the refresh. A peer that stops answering keeps its last good
summary alongside the error, so a brief blip reads as stale data rather than an
empty card, and an unreachable node is never rendered as a healthy one.

## Capacity and headroom

`/api/fleet` carries enough for a scheduler to place work from one query
(#239): a scheduler needs absolute capacity, not only percentages.

Each node's summary carries `cpu_count`, `load_1`, `load_5`, `load_15`,
`memory_total_bytes`, `memory_available_bytes`, `disk_free_bytes`,
`disk_total_bytes`, `disk_free_path`, `containers_observable`,
`containers_running`, `container_cpu_cores` and `container_memory_bytes`. The
fields and their unknown forms are listed under
[`GET /api/summary`](api.md#get-apisummary). In short: a zero `cpu_count` or
`memory_total_bytes`, an empty `disk_free_path` and a false
`containers_observable` are unknown, and a peer on an older build sends none of
these, so all of its figures read as unknown rather than as an empty machine.
A peer too old to serve a summary is summarised here from its snapshot and gets
the fields that snapshot can supply.

The free disk is the container runtime's data root, measured by the node itself
with `statfs`. It works when the runtime's API is unreachable and when the root
is a bind mount the disk list cannot name; see
[runtime storage](../collector/virtualization.md#free-space-on-the-data-root).
The container figures come from the cgroup tree, so they separate CI-runner load
from the rest of the node's without the docker group.

**Headroom** is how much more work a node can take before it reaches the
aggregator's utilisation target:

```yaml
fleet:
  headroom_target: 0.8   # (0, 1]; default 0.8
```

- `cpu_cores_free_at_target` = max(0, `cpu_count` × target −
  `cpu_count` × `cpu_percent` / 100). It is computed only when `cpu_count` is
  known and `cpu_available` is true; `cpu_reported` says whether it was.
- `memory_bytes_free` = max(0, `memory_available_bytes` − (1 − target) ×
  `memory_total_bytes`). It is computed only when `memory_total_bytes` is
  known; `memory_reported` says whether it was. Available memory is what can be
  had without swapping, so a node with memory headroom can take the work
  without paging. On a ZFS host that includes the ARC above its floor, by
  intent: ZFS hands it back when the work arrives, so it is headroom, and a
  ZFS node is not reported full because its cache is.

Both are clamped at zero. A node past its target has no room, not negative room
that would cancel another node's room in a fleet sum.

Headroom is a field of the fleet entry, not of the summary, because the target
is the aggregator's configuration and a node cannot know which aggregator is
asking. Every node in the view gets it, `self` and child-subtree nodes included.
A subtree node is restated at this aggregator's target, whatever its child
computed. It is absent for an unreachable node, because a stale reading is not
capacity to place work on. It is also absent when neither half could be
computed. When only one half could be, the object is present and that half's
`*_reported` flag is false. That keeps the half that is known, and the object's
absence still means there is nothing to read.

A target outside (0, 1] is a load error naming the key
(`HeadroomTargetError`). It is not repaired to the default, because the file
would then state a target the view does not use. An unset key is the default.
The key is reloadable and takes effect on the next view.

The roll-up's `capacity` sums each figure over the reachable nodes that
measured it, with `nodes` of `of` coverage, and never averages them: a fleet's
mean free memory says nothing about whether any one node can take a job.
`capacity.headroom` sums the per-node headroom at its `target`, which is always
the serving aggregator's own `fleet.headroom_target`. In a tree whose
aggregators are configured with different targets, a child's headroom sums at
another target are left out rather than added, and the coverage counts show the
gap. That holds even before the aggregator has headroom of its own (just after
startup): it never adopts a child's target.

## Hierarchical aggregation

Polling and recording cost grows with the number of peers, so aggregators form
a tree (#190): **a peer can itself be an aggregator**, and each
aggregator polls and records only its own direct peers (topology A at every
level). Nothing is configured to make this happen. A node whose summary
reports `aggregates` greater than 0 is a child aggregator, and its parent also
polls its `GET /api/fleet/subtree` each cycle.

- **Names are unique across the whole tree** (#37): a node's name is its
  Prometheus `instance` label, so it is never qualified by path. If two nodes
  carry the same name, both are listed with `name_conflict`, neither can be
  drilled into, configured or charted (`409`), and the roll-up counts them in
  `name_conflicts`. This applies to the aggregator's own name too: a node
  elsewhere in the tree called the same is a conflict, not a loop.
- **Loops are found by identity, not by name.** Each aggregator process has a
  random 128-bit instance ID, created at start and never configured.
  `/api/summary` carries it as `instance_id`, and every request one aggregator
  makes of another carries `X-Sysmon-Fleet-Ancestry`: the IDs of the
  aggregators the request has passed through. A poll carries the chain the
  aggregator learned from its own parent's latest poll; a relayed drill-in,
  settings request, history range or page fill carries the chain of the
  request it relays, and a poll carries the poller's own ID. An aggregator
  refuses with `508` (`X-Sysmon-Fleet-Refusal: loop`) a request carrying its
  own ID, and (`depth`) one that has passed through more than `MaxTreeDepth`
  (4) aggregators, so no relay can go round a loop.
- **Loops among polls are found from the subtrees.** Every subtree lists, in
  `aggregators`, the instance IDs of every aggregator at or below it,
  including children it refused. A parent that finds its own ID there refuses
  the subtree. Every edge of a loop is cut, and because refused children stay
  in the list, the evidence survives the cut: the same edges are cut on every
  cycle until the loop is removed. A child's IDs carried past failed reads
  expire after three poll intervals. A child listing more than 1024 is
  refused outright, and none of its IDs are passed further up.
- **What a child's report can do (by design).** A child's subtree is composed
  or refused whole. A child whose list contains this aggregator's ID, whose
  tree is too deep, whose data does not validate, or that refuses this
  aggregator's poll takes its entire subtree out of this view. Nothing below
  it is shown or counted, only the child itself with the reason. So one
  misconfigured or misbehaving aggregator can hide everything beneath it from
  every ancestor. That is deliberate: a subtree that cannot be trusted is not
  composed in part, and the cause is stated on the child's card and counted
  in `subtree_errors`. It cannot reach sideways: a sibling subtree, or this
  aggregator's own peers, are unaffected.
- A parent whose peer reports the parent's own instance ID, or whose child's
  subtree is deeper than 4 levels, does not compose that subtree. It says why
  in the child's `subtree_error`, counts it in `subtree_errors`, and keeps it
  refused even if a later read fails.
- **The view is served from polled state.** Search, order, counts, offsets and
  routing come from each child's index: name, hostname, status, age, reasons
  and build for each node. Only the summaries of the nodes on a page are
  fetched from their children on request (`GET /api/fleet/nodes`), and they
  are reused for the poll interval. Page fetches are
  bounded:
  - a cached summary is keyed by the child and the child's address;
  - concurrent requests for one batch share a single fetch;
  - at most 8 fetches are in flight;
  - at most 250 subtree summaries are fetched per view.

  A request with no parameters fetches nothing from the children. Its subtree
  nodes, like any beyond the per-view bound or any a child could not give in
  time, carry `source: "index"`: their status and age are known, and their
  figures are absent, not zero. A card's status, reachability and age are
  always the index's, which is what the roll-up is counted from.
- **Deadlines are passed down the tree.** A request carries
  `X-Sysmon-Fleet-Budget-Ms`: the time its sender will still wait, less a
  margin for each hop. A slow grandchild therefore fails only its own nodes,
  and a node whose peer has become slow is answered with its last reading,
  marked stale, rather than timing out at the root. The header is honoured
  only on a request carrying a valid ancestry chain, i.e. from another
  aggregator; from a browser it is ignored.
- **Work done for requests is shared and bounded.** Page fills, relayed
  drill-ins, settings and history ranges run as shared work:
  - identical work runs once, and every asker waits for it;
  - the work runs detached from whoever started it, so one asker leaving, or
    arriving with a short budget, cannot fail the others. It runs to the
    latest deadline any asker has, never past `fleet.timeout_ms`;
  - an identical relay is reused for one second;
  - at most 8 run at once. Views, parents' page fills and relays each have
    their own bound, so none can starve another.
- **The roll-up composes exactly.** Counts, sums and denominators add, and
  extremes keep the worse value with its node named. A node whose CPU usage
  was not measured is counted in `cpu_unknown` at every level, never read as
  0%. On a tie the earlier name
  wins, as a single pass over the whole fleet would pick it. The top five
  attention entries (each carrying `via`) and every build group merge without
  loss. An unbounded roll-up is the same composition with its lists taken
  whole from the index. A test checks that composed roll-ups equal the
  one-pass roll-up. Each view is built from one published refresh, so a child
  whose poll has just failed is never shown beside its last subtree merged as
  healthy.
- **A child that stops answering takes its subtree with it.** Every node of its
  last known subtree is unreachable, never healthy, with its age carried
  forward. The child's attention entry carries `subtree`, the number of nodes
  now unknown, and its card carries `subtree_error`.
- **Drill-in, settings and history route to the owner.** Requests for a subtree
  node go to the child that owns it, which may pass them to its own child in
  turn. History is relayed whether or not the parent keeps any history of its
  own.
- **Nothing a child sends is passed through.** Every relayed answer is decoded
  as the type asked for and served as JSON this node writes. A history answer
  must be `application/json` and the range of the node asked about; anything
  else is refused with `502`, as is an answer larger than 8 MiB. A child's
  error comes back as its status, if that status is one of 400, 404 or 409
  (otherwise `502`), and never with the child's body or headers.
- **A child's data is validated.** A subtree must meet all of these:
  - exactly one node at depth 0 (the child itself), and every depth between
    0 and 4;
  - usable names, and statuses that are node states;
  - bounded host names, reasons and builds;
  - roll-up counts that are counts, and sums that are finite and
    non-negative;
  - states that partition its nodes, as its index lists them;
  - denominators equal to its reachable nodes;
  - build groups that count no more than those nodes.

  Its lists are clamped to their bounds, and the subtree response to 32 MiB.
  An invalid or oversized subtree is a read failure: the last good one stays,
  marked stale.
- **Mixed versions.** A child whose build does not report
  `aggregates`, so it appears as the single node it says it is.
- **Security.** Every endpoint is a `GET`. No level publishes an address, and
  relayed settings are redacted again at each hop (#120).

**A fleet with no child aggregators is served by a path of its own.** Each
refresh builds the peers' nodes and roll-up once, and a request adds only this
node's live reading, ages the readings by the time since the refresh, and copies
out the page. A test holds this path to the tree path's answer.
`BenchmarkTree_*` measures the tree.

## Peer transport: HTTPS and mTLS

The aggregator treats a peer's answer as authoritative: it is what the fleet
dashboard shows and what is recorded into history. HTTPS authenticates the peer
that answered; plain HTTP does not.

**The URL scheme decides the transport. There is no negotiation and no
downgrade.** A peer with an `http://` URL is polled in the clear; a peer with an
`https://` URL is polled over TLS with its certificate verified.

```yaml
fleet:
  peers:
    - name: node-a
      url: https://198.51.100.91:8081     # verified TLS
    - name: node-b
      url: http://198.51.100.10:8081      # plaintext
  tls:
    ca_file: /etc/go-sysmon/fleet-ca.pem   # verify peers against this authority
    cert_file: /etc/go-sysmon/node.pem     # this node's client certificate
    key_file: /etc/go-sysmon/node-key.pem  # ...and its key (mTLS, client half)
    insecure_skip_verify: false            # never true in a deployment
    require_tls: false                     # true forbids http peers entirely
```

| Setting | Default | Effect |
|---|---|---|
| `ca_file` | unset | Verify peer certificates against this PEM bundle instead of the system roots. An internal CA needs this; a publicly signed certificate does not. |
| `cert_file` / `key_file` | unset | The certificate this node presents when a peer asks for one. Both together or neither. |
| `insecure_skip_verify` | `false` | Accept any certificate a peer offers. Encrypted and unauthenticated. Logged as a warning at startup. |
| `require_tls` | `false` | Refuse to poll `http://` peers at all. |

The zero value of `config.Fleet` permits `http://` peers, as the defaults do, so
a fleet built by a program embedding go-sysmon behaves the same.

With `require_tls: true` an `http://` peer is an error reported against that
peer by name. It is read per peer per cycle, so **a reload can switch it on**.

`ca_file`, `cert_file`, `key_file` and `insecure_skip_verify` are **boot-only**,
like `server.tls_cert` and `server.tls_key`. They are resolved once into the
poller's HTTP client, so a CA file that cannot be read stops the process at
startup naming the file, rather than surfacing three seconds later as every
peer being unreachable — which looks identical to a switch being down. A reload
that changes them is reported as deferred and the running values are kept.

### When one side has TLS and the other does not

Nothing negotiates, so every mismatch is a clean failure attributed to the peer
that caused it, and the rest of the fleet is unaffected:

| Peer's configured URL | What that peer serves | Result |
|---|---|---|
| `http://` | HTTP | Works. |
| `https://` | HTTPS, certificate signed by `ca_file` | Works, and the peer is authenticated. |
| `https://` | HTTP | Handshake fails. Peer marked unreachable; last good snapshot kept and badged stale. |
| `http://` | HTTPS | Request fails. Same unreachable path. |
| `https://` | HTTPS, certificate from an untrusted CA | Verification fails, peer unreachable. |
| `https://`, peer requires a client certificate | this node has none configured | The **peer** refuses the handshake. Unreachable. |
| `http://` with `require_tls: true` | anything | Refused before connecting, with an error naming the peer and both ways out. |

A failing peer never takes the fleet view down. It is one unreachable card
among the rest — the same handling a peer that has simply stopped answering
already gets.

### The client certificate

`cert_file` and `key_file` let this node prove who it is **to a peer that asks**,
such as one behind a proxy that requires client certificates. The dashboard and
the peer API share one listener, which does not request a client certificate.

## Exported surface

`pkg/fleet`:

| Name | Role |
|---|---|
| `New`, `Poller`, `Poller.Run` | Poll the peers until told to stop. `ConfigFunc` and `LocalFunc` supply the configuration and this node's own readings. |
| `Poller.View`, `Poller.Rollup`, `Poller.Nodes`, `Poller.Subtree` | Build the answers of the fleet endpoints. |
| `Poller.PeerSnapshot`, `Poller.PeerConfig`, `Poller.RelayHistory`, `Poller.Resolve` | Drill in, and route a request to the child that owns a node. |
| `Poller.Observe`, `Poller.GateHistory` | Hand each history reading to a `Reading` function, and let a `HistoryGate` refuse a peer. |
| `Poller.SetClient`, `Poller.SetPollInterval` | Replace the HTTP client and override the poll interval, not below `MinPollInterval`. |
| `ParseQuery`, `ParseNames`, `ParseAncestry`, `ParseBudget` | Parse the request parameters and tree headers. |
| `Summarize`, `LocalSummary`, `HistorySnapshot` | Reduce a snapshot to a summary or a history payload. |

Failures are typed: `UnknownPeerError`, `NoReadingError`, `PeerMovedError`,
`PeerStatusError`, `PeerRequestError`, `PlaintextPeerError`,
`NameConflictError`, `FleetLoopError`, `TreeTooDeepError`, `SubtreeInvalidError`,
`RelayStatusError` and others in the same package.

`pkg/nodename`: `Validate` checks a node name and returns an `InvalidError`;
`Rule` is the rule in words and `Quote` prints a refused name safely.

`pkg/outbound`: `NewClient` and `NewTLSClient` build the HTTP clients that refuse
a redirect off the configured endpoint, through `Check`, with a `RedirectError`.
`TLS` holds the certificate settings.
