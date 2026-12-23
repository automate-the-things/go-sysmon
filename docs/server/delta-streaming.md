# Delta streaming

> **Status: NORMATIVE** · Scope: the delta frames on `GET /api/events` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

`GET /api/events?deltas=1` sends what changed instead of a whole snapshot.

A snapshot of a busy host is around 200–270 kB of JSON. About three quarters of
it is the process list, and most of the rest is hardware description that never
changes: CPU flags, DIMM part numbers, disk models, interface addresses. The diff is computed once per tick and the same bytes go to every client. It
runs only while someone is watching: the hub subscribes to the monitor on the
first delta client and stops when the last one disconnects.

## The protocol

Two protocols share the endpoint. Without the parameter the stream carries
`event: snapshot`, whose payload is the bare snapshot. With `?deltas=1` the client declares it can apply patches:

```
event: full
data: {"seq": 41, "snapshot": { ... }}

event: delta
data: {"seq": 42, "patch": { ... }}

event: delta
data: {"seq": 43}
```

The event names differ from `snapshot` deliberately. A client that negotiated
one protocol and is reading the other fails at once rather than parsing an
envelope as a snapshot and rendering a page of undefined values.

A `delta` frame with no `patch` means nothing measurable moved. The sequence
still advances, and the client must accept it — treating it as a gap would
reconnect every time an idle machine stayed idle.

## When a whole snapshot is sent

A patch applies to exactly one frame: the one before it. The server sends a
`full` frame to any client that is not exactly one behind:

- on connection, before anything else;
- after a frame that client missed, which the server knows because it tracks
  what it wrote to each connection;
- every 60 frames regardless, so a copy that has drifted for a reason nobody
  predicted is corrected.

The client checks too. A gap in the sequence, a patch that does not fit what it
holds, a patch arriving with no snapshot to apply it to, **or a frame that is
not a frame** all cause it to drop the stream and reopen — which begins with a
whole snapshot.

`JSON.parse(data) as FullFrame` checks nothing at runtime: `null`, a number,
`{}` or an envelope with no payload all pass it. So the client validates
the envelope strictly and checks that the payload is a measurement (it has a
timestamp and a host) before trusting any of it.

**A missed frame never leaves stale values rendering as current.** Applying a
patch across a gap produces a snapshot that never existed on the server and
looks plausible, so it is refused: the
applier throws rather than merging what it can, and the transport resyncs.

## The patch format

A patch is a tree mirroring the snapshot's shape, holding only what changed.
Absence means unchanged. Exactly one field of a node says how to apply it:

| | |
|---|---|
| `{"r": value}` | replace this node outright |
| `{"o": {...}}` | an object: apply each named sub-patch, leave the rest |
| `{"i": {...}}` | an array of equal length: apply by position |
| `{"a": {...}}` | an array whose elements have an identity: apply by it |

**Exactly one** is a rule both receivers enforce, not a description of what the
sender happens to emit. A node carrying two operations is refused rather than
having one of them applied: a receiver that dispatched on the first field it
recognised would apply that one, discard the other, and report a tree the
sender never described as current — and which one won would depend on the order
of the branches, so the two implementations could disagree while both reported
success. Every pair is in the refusal fixture.

A field present and holding `null` is **not** an operation, and does not count
towards the one: `{"r": 1, "o": null}` says one thing to do and is applied. The
rule refuses two things to do, not two keys. `"r"` is the exception, because
`"r": null` is a replacement *with* null — the distinction the Go type carries a
value `json.RawMessage` for.

`"r"` present and holding `null` is a real change. It must be distinguished from
`"r"` being absent, which is why the Go type carries a value `json.RawMessage`
rather than a pointer — `encoding/json` decodes `null` into a pointer field by
setting it to nil, which is also how "no replacement" is spelled, and the two
would be indistinguishable after a round trip.

A keyed array patch is:

```json
{"a": {"k": "pid",
       "ord": ["3", "9", "1"],
       "p": {"3": {"o": {"cpu_percent": {"r": 30}}}},
       "n": {"9": {"pid": 9, "name": "new-process"}}}}
```

**An element must be the element the patch says it is**, on both paths. A
survivor's own key field has to still render to the identity it was addressed
under after its sub-patch is applied — a sub-patch can rewrite the key itself,
and the differ represents an identity change as a removal plus a new element,
never as a survivor changing its key.

An element in `n` must **be** the element it is filed under: its own key field
has to render to the identity it is placed at, and that identity must not
already be in the array. `{"ord":["2"],"n":{"2":{"pid":999}}}` is refused.

`ord` is the authoritative membership when present: anything not named in it is
gone. It is sent only when the order changed — which, since adding or removing
an element changes it too, means it is present whenever membership did.

**`"ord": []` and no `ord` at all are different frames.** The first says the
array is now empty; the second says its membership did not change. They differ
by one pair of brackets and by the whole meaning of the frame, which is why
`KeyedPatch.Order` is a `*[]string` on the Go side: a slice with `omitempty`
would encode both the same way. Both fixtures cover it, and a property test
applies random keyed-array patches through the wire encoding, membership
included.

### Why identity rather than position

The process list is ordered by CPU usage and reorders on almost every tick.
Matched by position, a rotation makes every surviving process look changed.
`arrayKeys` in `pkg/delta/delta.go` names the identity field for each
array — `pid`, `name`, `index`, `id` — and everything else falls back to
position, then to wholesale replacement. Those fallbacks are always correct; the
table only decides how small the result is.

`k` travels in the patch rather than being looked up on both sides. A client
with its own copy of the table would apply the wrong key the moment the two
drifted, and would do it silently.

## What the client checks before rendering

A frame that parsed is not a measurement. `transport.ts` validates the payload
of every `full` frame **and the result of every delta**, against the container
fields the `Snapshot` type declares anywhere in its tree — the timestamp, the
sections the panels read, and every list, including nested ones such as
`memory.dimms`, `processes.process_list`, `sensors.psi.*` and the
virtualization lists.

Both doors, because a patch whose root operation is a replacement produces a new
snapshot without a `full` frame ever arriving: `{"seq":2,"patch":{"r":null}}` is
contiguous and well formed, and a cast rather than a check would have rendered
the `null`.

`gpus` and `alerts` are deliberately **not** required; the store reads both
through `?? []`. The server never sends `null` for any list (#151, see
[the types reference](../types/reference.md#lists-are-never-null)), and a patch
that empties a list describes it as `[]`: an empty keyed order, or a
replacement with `[]`. 
The shape is three dotted-path tables, derived from the `Snapshot` type.

| Table | Rule |
|---|---|
| objects | must be an object; the Go types are structs, never pointers |
| required arrays | `cpus`, `disks`, `networks` — must BE arrays; the store spreads and reduces them with no guard at all |
| arrays | must be arrays **when present**; null and absent pass |

**The check covers containers, not elements.** An accepted frame has the shape
the page walks: the sections are objects and the lists are lists. The type of a
value inside a list element is not checked. Generating the whole schema from
the Go types is tracked as #38.

`sensors.psi` is the one section allowed to be missing entirely — a kernel
without pressure-stall information does not report it and the page guards for
that — and it is not optional in halves: `psiRows` reads `some_avg10` off
whatever it is handed, so `cpu`, `memory` and `io` must all be there when
`psi` is.

A field the server adds is ignored rather than refused, so the tables move only
when something the UI already reads is renamed or removed — at which point the
client is broken either way and failing loudly is the better outcome.

**A connecting client is given the newest frame, and nothing older behind it.**
`subscribe()` starts queueing immediately, so the handler drains its queue
before it reads the cached frame. `fanOut` stores the cache before it queues,
so in that order nothing newer than the cached frame is discarded, and the
client never steps back to an older reading.

## When the monitor is gone

A stopped monitor still answers `Snapshot()` with the last thing it collected,
and still hands out subscriptions that nothing will write to. Both protocols
therefore check that the monitor is collecting before they serve a client. When
it is not, the stream ends, and the dashboard reconnects on its backoff showing
the last reading labelled disconnected.

A connecting delta client is served the cached frame only when all of these
hold; otherwise it waits for the next frame, which reaches it whole:

- the monitor is running;
- the frame belongs to the monitor's current run. Each run has a number
  (`Monitor.Generation()`), and a frame carries the number of the run that
  collected it, so a stop followed by a start cannot serve a reading from
  before the gap;
- the frame encodes the monitor's current reading (`Monitor.Snapshot()`). A
  rename publishes a restamped reading, and the cache may be one behind it.

The hub clears its cache before it closes its subscribers, and `Monitor.Start`
discards the previous run's snapshot. A frame whose run ended before it was
published is dropped: its sequence number has been used, so every client is
behind and the next frame reaches them as a whole snapshot.

A frame that was current when it was published can still reach a socket just
after the monitor stops, because the check and the write are separate
operations. The `bye` follows on the same connection.

## Both windows get the same stream

The browser and the desktop window run the same Svelte application and receive
the same protocol through the hub (#29).

`server.DeltaStream` is the hub without HTTP: `Run(ctx, emit)` delivers `full`
and `delta` frames to any caller, and the desktop binding emits them as
`sysmon:full` and `sysmon:delta`.

**Recovery differs because the transports differ.** A browser that cannot apply
a frame reopens the socket, and a new connection begins with a whole snapshot.
The desktop has no socket to reopen, so the frontend calls
`MonitorBinding.Resync()`, which restarts the stream; its first frame is a full.
Resync returns at once and hands off on its own goroutine: the new stream
starts only once the old one has exited and released the stream flag, however
long an in-flight emit takes, so the window is never left without a stream.

The sequencing itself is not duplicated. `clientStream` in `pkg/server` holds
one client's position and answers "what does this client get next" for both
transports, and `createFrameApplier` in `lib/transport.ts` holds the other half
for both of the frontend's. Two copies of those rules would be two places for
them to be wrong.

## Keeping the two implementations in step

`pkg/delta` and `cmd/sysmon/frontend/src/lib/delta.ts` apply the same format,
and nothing in either language connects them. A disagreement would not fail
anything: the server would go on sending correct patches and the dashboard would
go on rendering something subtly wrong, indefinitely.

Both are run against three committed fixtures, generated by the Go side and read
by `tests/delta.spec.ts`. A change to the format has to be made in both places,
or one of them fails.

| Fixture | What it holds |
|---|---|
| `pkg/delta/testdata/cases.json` | patches the differ emits, with the exact result |
| `pkg/delta/testdata/refusals.json` | patches that must be **refused** |
| `pkg/delta/testdata/accepted.json` | patches the differ never emits that a receiver must still handle, with the exact result |

```
go test ./pkg/delta -run TestFixture -update            # regenerate cases.json
go test ./pkg/delta -run TestRefusalFixture -update     # regenerate refusals.json
go test ./pkg/delta -run TestAcceptedFixture -update    # regenerate accepted.json
```

`cases.json` is generated from before/after pairs, so it can only hold what the
differ produces. The wire is not the differ: `accepted.json` is where a frame
some other sender could emit is pinned to one answer.

Every case in `refusals.json` is proved to fail in Go before it is written
out, so the fixture never asks the browser to reject something the server
accepts.

`pkg/delta` also has a property test: three thousand random trees, randomly
mutated, each of which must survive diff-encode-decode-apply unchanged.
