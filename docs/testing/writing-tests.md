# Where testing effort pays

> **Status: NORMATIVE** · Scope: writing tests in this repository · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Six rules for where tests catch real defects, each with an example.

## 1. Aim at the boundary where untrusted input enters

**Before writing the happy path, list every value that arrives from outside the
process and test what happens when each one is hostile.** A length or a status
from a device, a file or a peer is a claim, not a fact. Check it against what is
possible before it sizes memory, slices a buffer or decides that something
succeeded.

In the MegaRAID transport these values are the outside input:

| Value from outside | What the test must cover |
|---|---|
| the HDIO sector count (`args[3]`) | the buffer the kernel writes into is large enough for the count sent (#20) |
| the controller's declared configuration length | a short or absurd length is refused, not used to slice |
| the SCSI status byte | `CHECK CONDITION` is a failed command, not a reading |
| a log page's parameter lengths | each is bounds-checked before it is followed |

Testing the decoders harder does not reach any of these.

## 2. Assert what the user sees, not what the component computes

A card can show a correct value under a heading that says the opposite. Test the
text the user reads:

```ts
await expect(healthyCard).not.toContainText('unhealthy');
```

Pair it with the inverse, that an unhealthy host still says so, or deleting
the word passes.

## 3. A fixture can fail in six ways

Only one of them announces itself.

- **Too regular.** Generated names `f0`, `f1`, `f2` never put an array at a
  keyed path, so the keyed branch never runs.
- **Symmetric.** When two hypotheses give the same answer on the fixture, the
  test passes against a right and a wrong implementation alike. A RAID fixture
  needs a drive that is online but silent and one that is offline but answers.
- **Asserting the opposite of what it claims.** `{Level: "raid1"}` with no
  `State` is non-operational by the code's rule, so it is not a healthy fixture.
- **Encoding the behaviour under test.** A fixture copied from the
  implementation's output fails when the output is corrected. This is the only
  one that announces itself.
- **Unreachable by construction.** When one of two branches can never decide
  with the fixture's values, the test covers half the change.
- **Testing the harness's configuration.** `httptest.NewServer(s)` builds its
  own `http.Server`, without the timeouts the production constructor sets. Test
  server configuration through the configured `http.Server` on a real listener.

The strongest fixture is one captured from a real device: `pkg/collector/testdata/`
holds captured controller, IPMI, Redfish and `/proc` data. A fixture written
from a belief about the hardware encodes the belief.

### Named traps

Add to this list instead of restating the rules.

- **`pgrep -f <pattern>` matches the shell running it**, because the shell's
  command line holds the pattern. Match the executable, not the arguments.
- **A missing JSON key reads as missing data.** A dictionary lookup of a name
  the payload does not use returns nothing. The drive bay is `enclosure` and
  `slot`, and the temperature is `temperature_celsius`. Decode into a typed
  structure that fails on an unknown field.
- **A wait that burns a core.** `read -t 15 x < /dev/zero` waits the right time
  and uses a whole CPU, which disturbs any CPU, load or quota measurement.
- **A pattern for a format that changed.** Go stack dumps print
  `goroutine N gp=0x.. m=nil [state]`, so a search for `goroutine N [` finds
  nothing. Zero matches can mean a wrong pattern.
- **One value for two states.** `git log --format=%G?` prints `N` both for an
  unsigned commit and for a signed one that cannot be verified without
  `gpg.ssh.allowedSignersFile`. Whether a signature exists and whether it
  verifies are different questions.
- **A clean head over a dirty history.** An intermediate commit can carry
  conflict markers that a later commit removes, and a bisect lands on it.
- **Rebuilding a combined view from a raw list.** When an API offers a computed
  status, use it; the raw list's order is not a verdict.
- **A fixed port.** Two copies of a suite on one runner collide, and Playwright
  waits out its `webServer` timeout instead of failing. Bind `:0` and read the
  port back where the harness can: the Go integration suite parses the address
  the server logs, and unit tests read `Server.Listen` or the address
  `listenHook` receives (#229). Probing for a free port and binding it later is
  a race. Where the port must be known in advance, derive it from the CI job's
  identity (`cmd/sysmon/frontend/e2e-port.ts`), in a band below
  `ip_local_port_range` (32768 by default).
- **A dead peer on a freed port.** Another test binary can bind a port freed by
  closing a listener (#222). Use `internal/deadpeer`. `deadpeer.URL(t)` (or
  `Addr`) returns a loopback address held by a TCP socket that is bound and
  never listening: `connect(2)` to it is refused at once, and `bind(2)` to it
  fails with `EADDRINUSE`, because the holder sets neither `SO_REUSEADDR` nor
  `SO_REUSEPORT`. `deadpeer.Server(t, h)` is an `httptest.Server` whose port is
  shared, through `SO_REUSEPORT`, with a socket that holds it, so closing the
  server leaves the port refusing connections. Both release the port when the
  test ends.
- **A threshold written in terms of the thing it tests.** `accepted ==
  submitQueue` holds whatever the queue depth is. Write the bound independently
  of the constant, so raising the constant fails the test.
- **A test that passes alone and fails in company.** A package-level seam
  collects what other tests in the package produce. Put the seam on the object
  the test creates, and run the whole package before trusting a green result.
- **A browser spec served by the host it runs on.** A live server tests the
  host's devices, not the code (#163). Panel specs are served from
  `mockSnapshotFeed` (`tests/fixtures/mock-sse.ts`), and tabs are opened
  through `tests/fixtures/tabs.ts`. Specs that read the wire itself (`api`,
  `transport`) stay live and assert shape, never contents.
  `tests/tab-alerts.spec.ts` covers every tab with an alert firing. When a
  browser test says an element is missing, check `page.on('pageerror')` before
  the locator.
- **History mocks off the query grid.** `tests/fixtures/history.ts` answers
  `/api/history` with a point at every step of the range, with optional gaps.
  Points further apart than the step draw as dots, not a line (#179);
  `expectLine` in the same file reads the canvas and fails on that.

## 4. Mutate the change, including the one you are sure about

Break the behaviour, confirm a test fails, restore it. A test that passes
against the broken version is worse than none. A surviving mutation can also
show that a fix changes nothing: `errors.Is(&os.PathError{Err: syscall.EPERM},
os.ErrPermission)` is already true.

- **A surviving mutation usually means a missing fixture case**, not a missing
  assertion.
- **A green suite does not exercise a hardware path.** The MegaRAID ioctl
  cannot run in CI; it is checked by a live run on a machine with the
  controller, and the docs say so. Only the live run shows that it still
  accepts what it must.

## 5. A name is not a thing

Ask of each name in a change what it resolves to where it is used, and whether
that is what the code beside it means.

- A Makefile that checks `golangci-lint` on `PATH` and then runs
  `$(GOBIN_DIR)/golangci-lint` checks one file and runs another.
- A version pin that avoids a bug in a dependency must name a dependency
  `go.sum` contains.
- `runs-on: ubuntu-latest` can name a self-hosted image on one forge and the
  hosted image on another.
- An alert filed under `sdb/64:7` must read its thresholds under the same key.

## 6. Test code is held to the same checks as the code it tests

A test that drops an error can pass over the failure it exists to catch, and a
spec nobody type-checks can assert against a field that does not exist
(#196). `make lint` enforces:

- **errcheck over all code.** `.golangci.yml` does not use the
  `std-error-handling` preset and sets `check-blank`, so `_ = f.Close()` is
  reported like `f.Close()`. There are no exclusion rules (#207). The only
  excluded functions are the `fmt.Fprint` family, whose errors `pkg/cli`'s
  `errWriter` records.
- **Every test file is linted.** golangci-lint runs in every shape in
  [build shapes](build-shapes.md), since a file behind a tag is invisible to a
  run without it.
- **Every error is a named type.** `errname` fails a type that implements
  `error` without the `Error` suffix (`PeerNameError`, never `ErrPeerName`).
  `forbidigo` fails `errors.New` and `fmt.Errorf` in production code, so a
  caller matches every failure with `errors.As` (#194). Test files may build a
  throwaway cause with `errors.New`.
- **`//nolint` cannot silence the guards.** `make check-nolint` rejects a
  directive naming `errcheck`, `errname`, `forbidigo` or `all`, or naming no
  linter.
- **Every frontend source file is type-checked.** `npm run check`
  (svelte-check, run by `make build-frontend`) covers `src/` and the scripts in
  `public/` through `tsconfig.json`, which checks JavaScript as well as
  TypeScript. `make check-ts` covers the rest: `npm run check:tests` over
  `tests/tsconfig.json` (every spec and fixture), and `npm run check:node` over
  `tsconfig.node.json`, which takes every `.ts` and `.js` file at the frontend
  root. Only those two see Node's types; `tsconfig.json` sets `"types": []`, so
  `process` does not type-check in browser code.

Cleanup that can fail reports through `t.Cleanup`:

```go
t.Cleanup(func() {
	if err := resp.Body.Close(); err != nil {
		t.Errorf("close response body: %v", err)
	}
})
```

A fake server's handler checks its own writes and reads with `t.Errorf`, so a
handler that fails to answer does not fail the test for a hidden reason.
