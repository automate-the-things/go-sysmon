# Fleet — implementation contract

> **Status: NORMATIVE** · Scope: `pkg/fleet`, `pkg/nodename`, `pkg/outbound` · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

How polling, naming, capacity and the tree work, and why, is in
[architecture](architecture.md). This page is the contract a change must keep.

## Exported surface

### The poller

| Symbol | Contract |
|---|---|
| `New`, `Poller` | Build a poller from a `ConfigFunc`, a `LocalFunc`, a function returning this node's name, and a logger |
| `ConfigFunc` | Returns the fleet configuration. It is called again for every cycle and request, so a reload needs no restart |
| `LocalFunc` | Returns this node's previous and current snapshots and its collection interval. A nil current snapshot means no reading yet; the previous one may be nil; a zero interval means unknown |
| `Poller.Run` | Polls until `done` is closed, then waits for its history workers. Blocks |
| `Poller.Enabled` | Whether any peers are configured |
| `Poller.SetClient` | Replaces the HTTP client. Call before `Run`; nil is ignored. The client's transport is cloned, so the caller's is not changed. A transport that is not an `*http.Transport` polls plain http peers only; see `NewTransport` |
| `Poller.SetPollInterval`, `Poller.PollInterval`, `MinPollInterval` | Override the interval for the life of the process, never below one second. Zero or less clears it. `PollInterval` returns the interval plus the time the last refresh took |
| `Poller.LastRefresh` | How long the last refresh took |
| `Poller.LocalName`, `Poller.InstanceID` | This node's name, and the random ID of this process |

### The view

| Symbol | Contract |
|---|---|
| `Poller.View` | The page a `Query` selects, with the roll-up of the whole fleet |
| `Poller.Rollup` | The roll-up alone; nil when there are no peers |
| `Poller.Nodes` | The named nodes, whole, for a parent aggregator |
| `Poller.Subtree`, `Poller.SubtreeSize` | What a parent polls from this node, and how many nodes it holds besides this one. `Subtree` returns false when there are no peers |
| `Query`, `ParseQuery`, `ParseNames` | Parsed request parameters. The zero `Query` is the whole fleet. `ParseNames` takes 1 to 1000 names |
| `QueryParamSearch`, `QueryParamOffset`, `QueryParamLimit`, `QueryParamAnchor`, `QueryParamName` | The parameter names |
| `CompareNodeNames` | The one name order: ASCII case folded, then the names as written |

### One node

| Symbol | Contract |
|---|---|
| `Poller.Resolve`, `Route`, `RouteKind` | Where a name is answered: `RouteLocal`, `RoutePeer`, `RouteSubtree` (with the child to ask), `RouteConflict` or `RouteUnknown` |
| `Poller.Has` | Whether requests for that name can be answered. False when no node, or more than one, carries it |
| `Poller.PeerSnapshot` | A node's whole snapshot, with its age and whether the node is reachable |
| `Poller.PeerConfig` | A node's settings, redacted again here before they are returned |
| `Poller.RelayHistory` | A subtree node's history, asked of the child that owns it |

### Between aggregators

| Symbol | Contract |
|---|---|
| `HeaderAncestry`, `HeaderBudget`, `HeaderRefusal`, `RefusalLoop`, `RefusalDepth` | The headers and refusal values, described in [the API reference](../server/api.md#between-aggregators) |
| `ParseAncestry`, `WithAncestry`, `Poller.CheckAncestry` | Read a request's chain of aggregators, carry it in a context, and refuse a loop or a chain that is too long |
| `ParseBudget` | The time the sender will wait. An invalid value is 0, which means none was given |
| `MaxTreeDepth` | Four levels below an aggregator |

### Summaries and history

| Symbol | Contract |
|---|---|
| `Summarize` | Reduces a snapshot to the fleet's figures. The current snapshot must not be nil. Without a previous one the swap rate is unavailable |
| `LocalSummary` | The same for this node, with its collection interval |
| `HistorySnapshot` | A copy without the process list and CPU flags. It shares its other fields with the original, which it does not change. Nil gives nil |
| `Poller.Observe`, `Reading` | Hand each peer reading to a function, at a cadence. A zero cadence turns recording off. Call before `Run` |
| `Poller.GateHistory`, `HistoryGate` | Ask a function whether a peer is recorded, before the fetch and again before delivery. A peer polled by whole snapshot is asked about once, after the fetch. It must return quickly. Without one every peer is recorded. Call before `Run` |
| `MaxHistoryFetches` | At most four history fetches at once |

### `pkg/nodename`

| Symbol | Contract |
|---|---|
| `Validate` | Returns an `InvalidError` for a name that breaks the rule |
| `Rule` | The rule in words, for error messages |
| `Quote` | Makes a refused name safe to print. It keeps the first 64 bytes, adds `...` if it cut any, replaces characters below U+0020, double quotes and backslashes with a dot, and puts the result in quotes |

The package imports nothing from this module. `pkg/config` can check a name
without linking `pkg/prom`.

### `pkg/outbound`

| Symbol | Contract |
|---|---|
| `NewClient` | A client with the redirect policy. A zero timeout leaves the deadline to each request's context |
| `NewTLSClient` | The same with a `TLS`. The zero `TLS` gives what `NewClient` gives |
| `TLS`, `TLS.Configured`, `TLS.Config` | The CA, client certificate and verification settings. There is none for the version, which is TLS 1.3 |
| `NewSelfClient` | A client for a command that dials its own listener. It does not verify the certificate |
| `NewTransport`, `Transport` | The `http.RoundTripper` under every client here. It copies the given `*http.Transport`, holds it to TLS 1.3, and types the failures below. No https request leaves before TLS 1.3 is certain: the connection a dialer of the caller's own (`DialTLSContext`, `DialTLS`) returns is handshaken and checked before use, a protocol registered on the transport or by `tune` is not carried over, a `TLSNextProto` entry is handed only a TLS 1.3 connection, and `Base` returns a copy. A `RoundTripper` that is not an `*http.Transport` still carries plain http, but refuses every https request unsent |
| `Check` | The redirect policy, for a caller that builds its own client |

`Check` refuses a redirect that leaves http and https, leaves https when the
first request used https, changes the host or port, or changes the request's
method. It also refuses the fifth redirect in a chain, so at most four are
followed. An upgrade from http to https is allowed when the host and port as
written in the URL do not change.

The method rule matters most for remote write. Go follows a 301, 302 or 303 to a
`POST` with a `GET` and no body, so the write would look successful and the
batch would be lost. 307 and 308 keep the method and body (RFC 9110,
section 15.4), so they are followed.

## Invariants

- **A failed poll never makes a node look healthy.** The last good summary stays
  with the time it was fetched, beside the error. Its age keeps growing.
- **Peers are polled at the same time**, each with its own timeout. The number
  of polls in flight is not capped.
- **State belongs to an address, not only to a name.** A peer whose URL changes
  loses its cached state. A reading from the old address is dropped.
- **A view is built from one refresh.** The peers' states and subtrees are
  published together, so a page and its roll-up cannot come from different
  cycles.
- **The flat path and the tree path agree.** A fleet with no child aggregators
  is served from a cache built at each refresh. When the peer list, the headroom
  target or this node's build has changed since, the view is built from the same
  refresh without the cache. A change to the cached, uncached or tree path needs
  the same change in the others.
- **The roll-up never averages.** It keeps a sum with the number of nodes that
  measured it, or the worst value with the name of its node. Only reachable
  nodes contribute figures, and a tie goes to the earlier name.
- **Unknown is not zero.** A power figure, rate or capacity that was not measured
  is marked unknown, and its node is left out of the sum.
- **A subtree that fails a check is not composed at all.** Over-long lists of
  reasons, builds and node names are shortened, not refused. The checks are in
  [Hierarchical aggregation](architecture.md#hierarchical-aggregation).
- **History never delays a poll.** Each peer has its own worker. A failed fetch
  costs one reading.
- **Null lists are not passed on.** An older peer's null list becomes an empty
  one before it is served.
- **Every answer from a peer is size limited.** The limits are 1 MiB for a
  summary, 8 MiB for a snapshot, settings, page or relayed answer, and 32 MiB
  for a subtree.
- **The name order is shared with the dashboard** and held to
  `pkg/fleet/testdata/order.json`.

## Error semantics

`pkg/server` turns these into HTTP answers.

| Error | When | Status |
|---|---|---|
| `InvalidQueryError`, `MalformedQueryError` | A parameter cannot be used, or the query string does not parse | 400 |
| `InvalidAncestryError` | The ancestry header does not parse | 400 |
| `UnknownPeerError`, `NoReadingError` | No such node; the node has no reading yet | 404 |
| `NameConflictError` | Two nodes carry the name | 409 |
| `PeerMovedError` | The peer's address changed, or the peer was removed, during the fetch | 503 |
| `FleetLoopError`, `TreeTooDeepError`, `FleetRefusedError` | The request has been here before, or passed through too many aggregators; a child refused it for one of those reasons | 508 |
| `RelayStatusError` | A child answered a relayed history request with an error | The child's, if 400, 404 or 409; otherwise 502 |
| `RelayTooLargeError`, `RelayNotJSONError` | A child's relayed history is over the limit; or it is not JSON, not a history, or for another node. The first arrives inside a `PeerRequestError` | 502 |
| `PeerRequestError` | The peer could not be reached or read | 502 |
| `PeerStatusError` | The peer answered with another status. A 404 on a newer endpoint says the peer is probably an older version | 502 |
| `PeerURLError`, `PeerSchemeError`, `PlaintextPeerError` | The URL cannot be used, is not http or https, or is http while `fleet.tls.require_tls` is set | 502 |

A relayed snapshot or settings request does not use `RelayStatusError`. A
child's 404 becomes `UnknownPeerError`, its 409 becomes `NameConflictError`, its
508 becomes `FleetRefusedError`, and any other status is a `PeerStatusError`.

An error met while polling is not returned to a caller. It appears as text on
the peer's card. `SubtreeInvalidError`, for a subtree that fails its checks,
appears the same way as the card's `subtree_error`.

- **`PeerRequestError` names no address**, because its text is served to browsers.
  Only recognised kinds of failure are described. Some carry the text of the
  operating system, the TLS alert or the JSON decoder. Any other failure points
  to this node's log. `Unwrap` returns the full cause.
- **`PeerSnapshot` can succeed for a node that is down.** If it holds an earlier
  snapshot it returns that one with a nil error, `Reachable` false, the reason
  and the age. A caller must check `Reachable`.
- **`PeerSnapshot` can also return a context error**, when the caller leaves
  before the answer is ready, or when the time it was given runs out while it
  waits for another request's fetch.

`pkg/outbound` returns a `RedirectError` for a refused redirect, and
`types.TLSConfigError` for a CA file that cannot be read or holds no
certificate, a certificate or key without the other, or a pair that does not
load. A request returns a `types.TLSVersionError` naming the peer when the peer
does not speak TLS 1.3, and a `types.TLSClientCertificateError` when the client
certificate is not one the peer asked for. Nothing is retried at a lower version
or without the certificate. A `GetClientCertificate` callback of the caller's
own keeps its choice and its errors, but when `Certificates` holds one, a
callback that chooses no certificate also ends in a
`types.TLSClientCertificateError`.

An https request that cannot be made certain to go over TLS 1.3 is refused
before it is sent, with a `types.TLSTransportError` naming the peer. That is a
`RoundTripper` that is not an `*http.Transport`, or a dialer of the caller's own
whose connection carries no TLS state. A dialer's connection at a lower version
is closed unused, and the request returns a `types.TLSVersionError`.

**Breaking for embedders (#181):** a transport that is not an `*http.Transport`,
given to `NewTransport` or installed with `Poller.SetClient`, used to carry
https and have only its answers checked. It now carries plain http only. Pass
an `*http.Transport` to reach https peers. The fleet card says
`this node's HTTP client cannot make TLS 1.3 certain, so nothing was sent`.

## Configuration

These packages read no file or flag. `cmd/sysmon` passes the `fleet.*` keys
through `ConfigFunc`, and builds the peer client from `fleet.tls` once at
startup. The keys and defaults are in
[Every key](../configuration/user.md#every-key); the TLS settings are explained
in [Peer transport](architecture.md#peer-transport-https-and-mtls).

`fleet.poll_interval_ms` is the wait between refreshes. The real cadence is that
wait plus the time a refresh takes, which `PollInterval` reports.

No file in the three packages carries a build tag, except three benchmark files
in `pkg/fleet` that are limited to `unix`, so every build has the fleet view.
Peer history is recorded only by a build with the `prometheus` tag, because only
that build calls `Observe` and `GateHistory`. See [Prometheus build
tags](../prometheus-metrics/engineering.md#build-tags).

## Test strategy

| Command | What it does |
|---|---|
| `make test-fleet`, `make test-nodename`, `make test-outbound` | Run a package's tests in every build shape that compiles it differently |
| `make coverage-fleet`, `make coverage-nodename`, `make coverage-outbound` | Enforce the 90% coverage floor |
| `make bench-fleet` | Measures the poll, the view and the tree |
| `make integration-test-fleet` | Runs the integration suite in the devcontainer and enforces the floor for this package ([Integration tests](../testing/engineering.md#integration-tests)) |

| Guard | What it holds |
|---|---|
| `TestMerge_ComposesExactlyWhatOnePassWouldCompute` | A roll-up merged from children equals one pass over every node |
| `TestView_TheFlatPathIsTheTreePathOnAFlatFleet` | The cached, uncached and tree paths agree |
| `TestView_OneGenerationAtATime` | A view never mixes two refreshes |
| `TestRecorder_AStalledHistoryEndpointNeverDelaysTheSummary` | History does not delay the poll |
| `TestHistorySnapshot_KeepsEverythingHistoryRecords` | The history payload loses no sample |
| `TestFetch_FailuresNameNoAddress` | A served error names no address |
| `TestTree_ALoopIsFoundByInstanceID`, `TestCheckAncestry` | Loops are found by identity |
| `TestTree_APeerThatIsThisAggregatorIsRefused` | An aggregator listed as its own peer has its subtree refused |
| `TestValidateSubtree` | A subtree that does not add up is refused |
| `TestCompareNodeNames_MatchesTheCommittedOrder` | The name order matches the committed file |

`test/integration/fleet` runs real processes, including a tree of three levels
and reloads that add, remove and move peers.

### Known limits

- **A machine reached by two paths is counted twice in the roll-up.** Both
  entries are listed and marked `name_conflict` when they share a name, but the
  totals still include both. Totals that count twice include nodes, power and
  capacity.
- **An aggregator listed as its own peer is counted twice.** Its subtree is
  refused, but the peer's own card still adds to the totals. `TestTree_APeerThatIsThisAggregatorIsRefused` checks the refusal, not the
  totals.

## Observability

- A failed poll is logged at debug, as `fleet: peer unreachable`, with the full
  cause. The operator normally sees it on the peer's card, not in the log.
- A failed history fetch is logged at debug, as `fleet: no history reading from
  peer`.
- The roll-up is served at [`GET /api/fleet/rollup`](../server/api.md#get-apifleetrollup).
  The poller exports no series of its own on `/metrics`.
