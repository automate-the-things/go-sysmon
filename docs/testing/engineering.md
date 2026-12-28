# Testing engineering

> **Status: NORMATIVE** · Scope: writing tests, coverage, and the integration, browser and desktop suites · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

How to write a test here, the coverage every package is held to, and how the
integration, browser and desktop suites run. Which builds the gates cover and when CI
runs them is in [architecture](architecture.md).

- [Writing tests](#writing-tests)
- [Coverage](#coverage)
- [Integration tests](#integration-tests)
- [Browser tests](#browser-tests)
- [Desktop tests](#desktop-tests)

## Writing tests

Six rules for where tests catch real defects, each with an example.

### 1. Aim at the boundary where untrusted input enters

**Before writing the happy path, list every value that arrives from outside the
process and test what happens when each one is hostile.** A length or a status
from a device, a file or a peer is a claim, not a fact. Check it against what is
possible before it sizes memory, slices a buffer or decides that something
succeeded.

In the MegaRAID transport these values are the outside input:

| Value from outside | What the test must cover |
|---|---|
| the HDIO sector count (`args[3]`) | the buffer the kernel writes into is large enough for the count sent |
| the controller's declared configuration length | a short or absurd length is refused, not used to slice |
| the SCSI status byte | `CHECK CONDITION` is a failed command, not a reading |
| a log page's parameter lengths | each is bounds-checked before it is followed |

Testing the decoders harder does not reach any of these.

### 2. Assert what the user sees, not what the component computes

A card can show a correct value under a heading that says the opposite. Test the
text the user reads:

```ts
await expect(healthyCard).not.toContainText('unhealthy');
```

Pair it with the inverse, that an unhealthy host still says so, or deleting
the word passes.

### 3. A fixture can fail in six ways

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

#### Named traps

Add to this list instead of restating the rules.

- **`pgrep -f <pattern>` matches the shell running it**, because the shell's
  command line holds the pattern. Match the executable, not the arguments.
- **A missing JSON key reads as missing data.** A dictionary lookup of a name
  the payload does not use returns nothing. The drive bay is `enclosure` and
  `slot`, and the temperature is `temperature_celsius`. Decode into a typed
  structure that fails on an unknown field.
- **A wait that burns a core.** `read -t 15 x < /dev/zero` waits the right time
  and uses a whole CPU, which disturbs any CPU, load or quota measurement.
- **A pattern for a format that differs.** Go stack dumps print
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
  `listenHook` receives. Probing for a free port and binding it later is a
  race. Where the port must be known in advance, derive it from the CI job's
  identity: `cmd/sysmon/frontend/e2e-port.ts` picks one in 20000-29999, below
  `ip_local_port_range` (32768 by default). Outside CI it is 18080, and
  `SYSMON_E2E_PORT` overrides either.
- **A dead peer on a freed port.** Another test binary can bind a port freed by
  closing a listener. Use `internal/deadpeer`. `deadpeer.URL(t)` (or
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
  host's devices, not the code. Panel specs are served from
  `mockSnapshotFeed` (`tests/fixtures/mock-sse.ts`), and tabs are opened
  through `tests/fixtures/tabs.ts`. Specs that read the wire itself (`api`,
  `transport`) or the dashboard behind a path prefix (`subpath`), and the
  tests of the page shell and the theme in `app` and `theme`, stay live and
  never assert the host's readings. `tests/tab-alerts.spec.ts` covers every tab
  with an alert firing. When a browser test says an element is missing, check
  `page.on('pageerror')` before the locator.
- **History mocks off the query grid.** `tests/fixtures/history.ts` answers
  `/api/history` with a point at every step of the range, with optional gaps.
  Points further apart than the step draw as dots, not a line; `expectLine` in
  the same file reads the canvas and fails on that.

### 4. Mutate the change, including the one you are sure about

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

### 5. A name is not a thing

Ask of each name in a change what it resolves to where it is used, and whether
that is what the code beside it means.

- A Makefile that checks `golangci-lint` on `PATH` and then runs
  `$(GOBIN_DIR)/golangci-lint` checks one file and runs another.
- A version pin that avoids a bug in a dependency must name a dependency
  `go.sum` contains.
- `runs-on: ubuntu-latest` can name a self-hosted image on one forge and the
  hosted image on another.
- An alert filed under `sdb/64:7` must read its thresholds under the same key.

### 6. Test code is held to the same checks as the code it tests

A test that drops an error can pass over the failure it exists to catch, and a
spec nobody type-checks can assert against a field that does not exist.
`make lint` enforces:

- **errcheck over all code.** `.golangci.yml` does not use the
  `std-error-handling` preset and sets `check-blank`, so `_ = f.Close()` is
  reported like `f.Close()`. No exclusion rule exempts a file from it. The file
  excludes only the `fmt.Fprint` family, whose errors `pkg/cli`'s `errWriter`
  records; errcheck itself also skips `fmt.Print` and writes to a
  `strings.Builder`.
- **Every test file is linted.** golangci-lint runs in every shape in
  [build shapes](architecture.md#build-shapes), since a file behind a tag is
  invisible to a run without it.
- **Every error is a named type.** `errname` fails a type that implements
  `error` without the `Error` suffix (`PeerNameError`, never `ErrPeerName`).
  `forbidigo` fails `errors.New` and `fmt.Errorf` in production code, so a
  caller matches every failure with `errors.As`. Test files are exempt from
  `forbidigo` and may build a throwaway cause with either.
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

## Coverage

Every package is held to a 90% statement-coverage floor, for its unit tests
and for the integration suite. This section says how coverage is measured,
which make targets measure it, and which files the integration floor leaves
out.

### How it is measured

`scripts/pkgtest.sh` does the measuring for every target below.

- **Unit coverage** runs the package's own tests once per distinct build
  among the test shapes ([build shapes](architecture.md#build-shapes)). A file
  behind a build tag is compiled, and so measured, only in the shapes that set
  the tag. Each run writes Go's binary coverage data (`-test.gocoverdir`), and
  the runs are merged. A block covered in any shape counts as covered. Shapes
  that compile the package from the same files are one build, and run once.
- **Integration coverage** runs the integration suite in the devcontainer
  ([integration tests](#integration-tests)).
  - The test binary is built with `-cover -coverpkg=<module>/...`.
  - When `SYSMON_COVERDIR` is set, `TestMain` builds every `sysmon` binary
    the suite starts with the same flags.
  - Every process writes into one coverage directory, and the report merges
    them. A server under test is stopped with SIGTERM, not killed, so it
    exits normally and writes its data.
- **What counts:** the package's own statements. Test files are never
  instrumented. Mock files are excluded: a file whose name contains `mock`, or
  any file under a `mock` or `mocks` directory. A package compiled into no
  measured binary reports 0%.

### Make targets

The targets are generated from `go list`, one set per package. A new package
gets its targets with no Makefile edit, and `make check-package-targets`
(part of `make lint`) fails if one is ever missing. The same check fails if two
package directories map to one target name.

| Target | What it does |
|---|---|
| `make test-<pkg>` | Runs the package's unit tests under `-race`, once per distinct build |
| `make coverage-<pkg>` | Measures the package's unit coverage and fails below 90% |
| `make integration-test-<pkg>` | Runs the integration suite in the devcontainer and fails if the package's integration coverage is below 90% |
| `make bench-<pkg>` | Runs the package's benchmarks; exists for packages that have benchmarks |
| `make coverage` | `coverage-<pkg>` for every package |
| `make coverage-report` | Prints every package's unit coverage and applies no floor. It fails only when a package's tests fail |
| `make vuln` | The same as `make vulncheck`: known vulnerabilities, in every shipped build shape |
| `make help` | Lists the targets written in the Makefile, each with a short description |

`<pkg>` is the package directory with a leading `pkg/` or `internal/` dropped
and each remaining slash replaced by a dash. For example, `pkg/collector` is
`collector`, `internal/tsgen` is `tsgen`, `pkg/types/typestest` is
`types-typestest`, and `cmd/sysmon` is `cmd-sysmon`.

CI holds the integration floor in its Integration Tests job. It does not run
`make coverage`, so run that yourself before opening a pull request: the
`coverage` artifact is a plain `go test` profile of `pkg/` and `cmd/`, and no
floor is applied to it.

### Integration exceptions

`build/coverage-exceptions` is the one list of what the integration floor
leaves out, and `scripts/pkgtest.sh integration` reads it. Each entry gives a
path, a category, a reason and the owner's approval.
`make check-coverage-exceptions`, part of `make lint`, rejects an entry that
is malformed, unapproved, of an unknown category, or names a path that does not
exist.

- **Hardware:** the MegaRAID files and SATA SMART, which need devices the
  devcontainer does not have, and the SMART absence classifier, which needs
  each class of device it explains.
- **Host-hardware:** GPU, NPU and NVMe SMART. What these reach depends on the
  runner's hardware, so they are excepted to keep the gate's answer the same
  on every runner.
- **Host:** md software RAID. A test array would be a kernel-global device,
  which would modify the host.
- **GUI:** `cmd/sysmon/bindings.go`, reached only from a desktop session.
- **Test helpers:** `internal/await`, `internal/deadpeer` and
  `pkg/types/typestest` ship in no binary and are exempt as packages.
- **Below the floor:** `pkg/collector` and `pkg/alert` (hardware and host state
  a container host does not have), `pkg/cli` (it renders the host's own GPUs
  and NPUs, so what it reaches depends on the runner's hardware), and
  `pkg/delta`, `pkg/server`, `pkg/memlimit`, `pkg/types` and `cmd/sysmon`
  (defensive branches: refusals of malformed input, write failures on dropped
  connections, kernel output that does not occur). Code is not reorganised to
  raise the number. Each is measured and reported on every run, with the figure
  it reached recorded in the file, and never fails the gate.

`make integration-test` fails when any other package is below 90%.

The exceptions apply to integration coverage only. Unit coverage has none:
every excepted file is still covered by its unit tests and fixtures, which
`make coverage` holds to 90%.

## Integration tests

The integration suites run the real binaries end to end, the way an operator
would. Their code lives under `test/integration/`, behind the `integration`
build tag, one package per area:

| Package | What it runs |
|---|---|
| `test/integration/harness` | Shared: builds every binary once per suite, runs commands, starts `sysmon serve` on an ephemeral port and follows its JSON log, stops it with SIGTERM and requires a clean exit |
| `test/integration/cli` | Every CLI subcommand, and the server's snapshot, interval and event-stream endpoints |
| `test/integration/fleet` | Fleets of real `sysmon serve` processes and stand-in peers: dead, slow, misbehaving and TLS peers, trees, loops, reloads, drill-ins and paging |
| `test/integration/config` | Configs refused at startup, flag/env/file layering, SIGHUP and file-watch reloads (ConfigMap swaps included), logging, systemd notify and watchdog, shutdown, memory limits from real cgroups |
| `test/integration/server` | Every API endpoint, security headers, static TLS, a reverse proxy, SSE in whole and delta form (decoded with `pkg/delta`), alerts, shutdown, and `pkg/server` embedded as a library |
| `test/integration/prom` | The `prometheus,nvml` build against a Prometheus stand-in: remote write, history queries, lookback, the history cadence watch, `/metrics` |
| `test/integration/tools` | `checklatest`, `checkpins`, `buildtags`, `tlscheck` and `tsgen` against stand-ins for every release source, a Go module proxy, git mirrors and the GitHub REST API |
| `test/integration/library` | The importable packages (the watchdog, the monitor, the configuration loader and the metric writer) driven the way an embedding application drives them, against real sockets, files and goroutines |
| `test/integration/projectdocs` | `docs/SPEC.md`, the root `ROADMAP.md` and the feature folders: well-formed features, a folder for each, a roadmap that agrees with the spec, and links between the documents |
| `test/integration/collector` | A Docker API stand-in, real qemu and Firecracker-named processes, real container cgroups, network devices in a private namespace, install detection, `sysmon doctor` |

Each suite that starts a binary has the `TestMain` `os.Exit(harness.Main(m))`;
`library` and `projectdocs` start none and have no `TestMain`. The harness builds the default `sysmon`, the
`prometheus,nvml` server build and the development tools. Under
`scripts/pkgtest.sh integration` (`SYSMON_COVERDIR` set), each binary is built
with every package of the module instrumented, and every process the suites
start writes its coverage into one directory ([coverage](#coverage)).

External services are never reached. A suite that needs one runs an
in-process stand-in for it.

### One environment: the devcontainer

The suite runs in one place only, the devcontainer built from
`build/docker/devcontainer/Dockerfile`. It never runs on the host, with three
exceptions that need no Docker. The first two read files the devcontainer's
build context leaves out:

- `make integration-test-project-docs` reads `docs/`. In the devcontainer the
  `projectdocs` suite skips. The log is `test-logs/integration-project-docs.log`.
- `make integration-test-ci-pipeline` reads `.github/`
  ([CI tiers](architecture.md#what-holds-the-tiers-in-place)).
- `make integration-test-lockfile-registry` runs a Python script on the
  fixtures in `scripts/testdata/lockfile-registry/`
  ([CI tiers](architecture.md#ci-tiers)).

How the devcontainer is built and run:

- The image carries the pinned Go toolchain (the `FROM` line matches `go.mod`,
  which `make check-pins` enforces).
- Its base is the `Dockerfile`'s builder image, pinned by the same digest
  (`make check-devcontainer-base` enforces it), so the suite runs on the
  toolchain that builds the container image and the release binaries.
- It also carries the tools the collectors shell out to, `smartmontools` and
  `dmidecode`, and `iproute2`, with which the network tests create bridges,
  bonds, VLANs and veth pairs.
- The container runs `--privileged`, so the collectors see real devices. It is
  not a security boundary: a test must keep its changes to the container.
- Its entrypoint (`build/docker/devcontainer/entrypoint.sh`) delegates the cpu,
  io, memory and pids controllers, so the collector suite can create real
  container and VM cgroups. It does so only inside the container's own cgroup
  namespace.
- `SYSMON_DEVCONTAINER=1` is set in the image. A test that changes
  container-wide state (a socket at `/run/docker.sock`, cgroups, network
  devices) fails with the reason unless it is set.

| Target | What it does |
|---|---|
| `make integration-test` | Builds the devcontainer, runs the whole suite in it, and reports every package's integration coverage |
| `make integration-test-<pkg>` | The same run, holding one package's integration coverage to the 90% floor ([coverage](#coverage)). The log is `test-logs/integration-<pkg>.log` |
| `make docker-build` | Builds the devcontainer image only |

To work on one suite, name it in `INTEGRATION_SUITES`, and set
`INTEGRATION_PROFILE` to keep the merged coverage profile, read file by file
with `go tool cover -func`:

```sh
docker build -t go-sysmon-test-config -f build/docker/devcontainer/Dockerfile .
docker run --rm --privileged -v "$PWD/out:/out" \
    -e INTEGRATION_SUITES=./test/integration/config -e INTEGRATION_PROFILE=/out/profile.txt \
    go-sysmon-test-config ./scripts/pkgtest.sh integration 0
```

`DOCKER_IMAGE` names the image (default `go-sysmon-test`). Override it when
several checkouts share one Docker daemon, so one does not run the image
another just built:

```sh
make integration-test DOCKER_IMAGE=go-sysmon-test-mybranch
```

CI's Integration Tests job runs `make integration-test`, so a local run and
the CI run use the same image. The suite's output is kept in
`test-logs/integration.log` ([CI artifacts](architecture.md#ci-artifacts)).

## Browser tests

```bash
make test-e2e
```

Builds the server and the frontend, installs Playwright's Chromium, and runs the
specs in `cmd/sysmon/frontend/tests` against a real `sysmon-server` in a headless
browser. It does not install system packages: if the browser fails to launch,
install the libraries it needs by hand. CI runs it as the Browser Tests job
([CI tiers](architecture.md#ci-tiers)). How the specs are served is under
[Named traps](#named-traps).

## Desktop tests

A panel applet cannot be tested the way a Go package can: it runs inside a
compositor, against a JavaScript binding to a C toolkit, on a display. So its
tests come in three tiers, by how much of that stack each one stands up.

The first two are fast and hermetic and run in `make ci`, `make ci-fast` and
CI's full tier ([CI tiers](architecture.md#ci-tiers)). The third stands up a
real Cinnamon session in `desktop.yml`, which runs on `workflow_dispatch` and
on a pull request that changes `extensions/`, `test/desktop/` or `pkg/server/`.

| Tier | What it proves | Where it runs |
|------|----------------|---------------|
| 1 | Formatting, parsing and the section model | `make ci` |
| 2 | `applet.js` loads and behaves against a stand-in platform | `make ci` |
| 3 | Cinnamon really loads and drives the applet | `desktop.yml` |

### Tier 1: pure logic

```bash
make test-extensions
```

Everything that does not need a desktop lives in `extensions/shared/`: byte and
rate formatting, snapshot aggregation, the server-sent events parser, and the
popup's section model. These are plain CommonJS modules with no GObject
Introspection imports, so `node --test` runs them directly.

A rate in the wrong unit, a field that renders as `undefined` on hardware that
does not report it, and a stream frame parsed wrongly are all reachable here.

The section tests double as the parity tests. `sections.test.js` asserts that
each subsystem the CLI reports has a section, that the rows carrying the
debugging detail are present, and that no value ever renders as `undefined`,
`null` or `NaN`. A screenshot cannot catch a field silently dropped from the
popup.

### Tier 2: the applet against a stand-in platform

Same command; the tests live in `extensions/tests/applet.test.js`.

`applet.js` is GObject Introspection glue, so its failure mode is a typo or a
misused API, which normally appears only when Cinnamon loads it, in
`~/.xsession-errors`, after a restart.

`extensions/tests/harness/cinnamon.js` supplies stand-ins for `St`, `Soup`,
`Gio`, `GLib`, `PopupMenu`, `Mainloop` and `AppletSettings`, then executes the
real `applet.js` against them with Node's `vm` module. The applet code runs for
real; only the toolkit underneath is substituted. These are test doubles for a
desktop toolkit that cannot run headless, not stand-ins for go-sysmon's own
code.

That is enough to drive the things that matter:

- the applet constructs and opens the stream
- a snapshot populates the panel and the tooltip, and all ten popup sections
  once the popup opens
- a second snapshot refreshes the menu instead of duplicating it
- malformed data is ignored rather than crashing the applet
- end of stream, a non-200 response, a failed connect and a `bye` event each
  schedule the right reconnect
- backoff grows against a server that never delivers, and resets when data does
- removal from the panel cancels timers and closes the stream

The harness models the platform behaviour the applet depends on:

- **Clutter's paint rule.** The drawing area has no natural width, takes its
  height from the panel box, and `repaint()` does nothing while either
  dimension is zero, because Clutter never paints a zero-width actor. The
  applet sets the width from the gauge's segments whenever the snapshot or a
  gauge setting changes, before any paint.
- **The main loop's idle sources, with their priorities.** Clutter paints at
  `CLUTTER_PRIORITY_REDRAW` (`G_PRIORITY_HIGH_IDLE + 50`), so work at a higher
  priority that outlasts the interval stops the desktop painting. The tests
  require a snapshot to be applied from an idle source at
  `GLib.PRIORITY_DEFAULT_IDLE`, below the paint priority, only the newest of
  several to be applied, and the last snapshot of an ended stream to be shown
  before the disconnect.
- **Cinnamon's menus.** Menus construct through `_init`, `toggle()` goes
  through `open()`, `open()` records what the menu held as it opened (Cinnamon
  sizes the popup there), and an item's `destroy()` removes it from its menu.
  The popup tests require a closed popup to be left alone as snapshots arrive,
  an opening one to be filled first, and an open one to update its rows in
  place.
- **GJS's legacy class system.** Cinnamon's applet base classes dispatch
  construction to `_init` rather than to a `constructor`. Subclasses rely on
  that, so the stand-in does the same, or the applet loads without running its
  initialiser.

### Tier 3: a real Cinnamon session

```bash
make test-extensions-desktop
```

Builds `test/desktop/Dockerfile` and runs `test/desktop/run-cinnamon-tests.sh`
inside it. The container starts a real `sysmon-server serve`, a headless Xorg
display (the dummy video driver), a D-Bus session bus and Cinnamon itself under
llvmpipe, with the applet installed exactly as
`make install-extension-cinnamon` would install it.

Assertions go through the **`org.Cinnamon` D-Bus `Eval` method**, which runs
JavaScript inside the running Cinnamon process and returns the result:

```bash
gdbus call --session \
    --dest org.Cinnamon \
    --object-path /org/Cinnamon \
    --method org.Cinnamon.Eval \
    "String(applet.snapshot !== null)"
```

What only this tier can prove:

- Cinnamon's `require()` resolves the shared modules
- the applet takes its settings from its settings file, and the server ends up
  polling at the interval set there. The runner writes the file where Cinnamon
  6.4 reads it, `~/.config/cinnamon/spices/<uuid>/<uuid>.json` (a
  single-instance applet's file is named after its UUID), with a 500 ms
  interval, and starts the server at 2000 ms. The schema default is 1000 ms,
  so the server reports 500 ms only if Cinnamon read the file and the applet
  pushed what it read
- a change saved to that file reaches the server without a restart. As its last
  check the runner rewrites the file with a 60000 ms interval and the schema's
  `__md5__`, as Cinnamon saves it, and waits for the server to report 60000 ms
- the GObject Introspection calls are real, not just plausible
- the popup builds against the actual `PopupMenu` implementation, opened by a
  click as a user would open it
- a closed popup is left alone while snapshots arrive: the same row actors and
  no text change on any of them. Opening it then brings it up to date before
  Cinnamon lays it out; the runner marks a row stale and checks it was
  rewritten by the time `open-state-changed` fired
- the panel gauge gets a non-zero allocation and Clutter actually paints it
- the gauge keeps being painted while every snapshot takes twice the interval
  to apply. The runner slows the applet's popup rebuild down on purpose, so a
  starved frame clock is produced on every run. Each paint check logs the
  gauge's paints, the stage's frames, and whether the gauge is mapped and
  visible, so a failure says whether Clutter painted nothing or painted around
  the gauge
- the applet reaches a real server over a real event stream

#### The session gate

No applet assertion may pass until the run has proven the desktop is there to
be asserted on. Every setup step either proves it worked or ends the run: the
server has to answer, Xorg has to report its display ready (`-displayfd`, not a
sleep), RandR has to report a real refresh rate for the current mode, and
`gsettings` has to enable the applet. After that, in order:

1. Cinnamon finished starting: `Main.runState` is `RUNNING`, which Cinnamon
   sets only after `AppletManager.init()` has resolved
2. mutter accepted the display mode: the log has no `Invalid mode` or `(-nan)`
   line
3. the panel exists
4. the sysmon applet is in the loaded set
5. `Main.xlet_startup_error` is false
6. the log says `Loaded applet sysmon-go@sysmon` and has no error tagged with
   the UUID
7. the log has no warning or error of any kind: GLib `WARNING`/`CRITICAL`/`ERROR`,
   GJS `JS WARNING`/`JS ERROR`, LookingGlass error or warning, muffin's
   `Window manager warning:`, `Window manager error:` or
   `Bug in window manager:`, or Xlib. The same check runs again over the whole
   log after the applet checks.

Each step runs only if the one before it passed. When one fails, every later
check prints as `n/a ... (not run)` instead of being evaluated, and the run
exits non-zero even if the counters say otherwise. A desktop that never came up
reports one failure and a list of checks that were never made.

Eval answers D-Bus before the panel exists and before applets load, so the
runner waits for Cinnamon's own run state instead of racing startup. It waits
up to 90 seconds for a startup step (`STARTUP_TIMEOUT`) and 30 seconds for data
(`DATA_TIMEOUT`).

`extensions/tests/desktop-runner.test.js` runs the real script against
stand-in executables for the desktop stack, one scenario per startup shape. It
runs under `make test-extensions`. Healthy, slow and broken starts are covered.
In every broken one the stand-in `gdbus` would pass any applet assertion put to
it, so a single `ok` after a failed gate step fails the test.

#### Warnings: two exempt, the rest removed at the source

Two lines are exempt. The first is matched as a whole line, byte for byte,
display included:

```
Xlib:  extension "DPMS" missing on display ":99".
```

muffin calls `DPMSCapable()` unconditionally
(`meta-monitor-manager-xrandr.c:150` in muffin 6.0.1), and libXext prints this
line when the server lacks DPMS. Xorg only registers DPMS when a screen's
driver implements it (`Xext/dpms.c`, `DPMSSupported()`). No headless server
that runs in a container does: not xf86-video-dummy, not Xvfb, not Xvnc.
Getting it would take a kernel DRM device such as vkms on the host. Any other
Xlib line, this line on another display, or a warning next to it still fails
the run; the runner tests pin each case.

The second is XApp's fallback when switcheroo-control is absent, described
under [GPUs](#gpus-one-view-on-every-host-and-no-switcheroo-control).

The runner prevents two more instead of exempting them. It clears the
media-keys `pause` binding, which muffin reports as overwriting an existing
binding, and turns off Cinnamon's polkit authentication agent, which cannot
register without a login session.

The system bus's own stderr is held to the same standard: anything
`dbus-daemon --system` prints at startup aborts the run. cinnamon hard-depends
on network-manager-gnome, and NetworkManager's bus policy names a `whoopsie`
user. So the image installs `whoopsie` for its system user (the daemon is
never started), which removes the bus's `Unknown username "whoopsie"` warning
at its source.

#### The display: Xorg with the dummy driver, not Xvfb

On Xvfb, mutter logs `Invalid mode 1280x1024 (-nan)`: Xvfb's only RandR mode
has no timings (dot clock, htotal and vtotal all 0), so mutter rejects its own
layouts and falls back to a display mode nobody configured. Adding a timed mode
later with `xrandr --newmode` does not work either, because Xvfb frees the mode
as soon as the `xrandr` client that created it exits.

`test/desktop/xorg-dummy.conf` runs Xorg with `xserver-xorg-video-dummy`
instead, the standard way to get real mode timings from a headless X server.
Its Modeline is the VESA 1280x1024 @ 60 Hz timing (108 MHz / (1688 x 1066) =
60.02 Hz), so the mode has timings from the moment the server starts. The
runner checks this twice. Before Cinnamon starts, the current mode's RandR
refresh rate must be a positive number. Once Cinnamon is running, the log must
have no `Invalid mode` line. Either one failing fails the run.

#### The buses and their services

At startup Cinnamon reaches udisks2 on the system bus, through GVFS's volume
monitor, and a container has no init to start it. Before starting Cinnamon, the
runner starts a real system bus (`dbus-daemon --system`) and `udisksd`, and
waits for `org.freedesktop.UDisks2` to be owned. polkitd is started by bus
activation.

The session bus and the script's `gdbus` calls have to share one bus, so the
script uses `dbus-launch` and exports the address rather than
`dbus-run-session`, which would give Cinnamon a private bus nothing else could
reach.

#### GPUs: one view on every host, and no switcheroo-control

What the desktop stack logs at startup depends on the DRM devices it can see.
switcheroo-control 2.6 lists only cards whose driver is `nvidia` or that udev
tagged with `ID_PATH_TAG`, and a container has no udev database, so its answer
would depend on the host's cards. When it reports no default GPU, XApp 2.8.2
logs `No default GPU exists` and a CRITICAL.

- `make test-extensions-desktop` mounts an empty tmpfs over `/sys/class/drm`,
  so every host shows the container the same zero DRM devices. The runner
  refuses to start on any other view.
- switcheroo-control is not installed. The runner aborts if its bus name is
  owned. XApp then takes its designed fallback: it finds no name owner, logs
  one warning, and continues with a synthetic default GPU. That warning is the
  second exempt line:

  ```
  (cinnamon:<pid>): XApp-WARNING **: <hh:mm:ss.mmm>: Switcheroo-control doesn't appear to be running, checking for Ubuntu support...
  ```

  GLib stamps the process id and the time into the line, so those two fields
  are the only ones not compared. The rest is compared byte for byte. Any
  other XApp line fails the run, including the same text at another level or
  with another message.

#### The session's logs

The runner writes every session log to `/var/log/sysmon-desktop` in the
container (`LOG_DIR`): `cinnamon.log`, `xorg.log`, `system-bus.log` and
`udisksd.log`. `make test-extensions-desktop` copies that directory to
`test-logs/desktop/` on the host, with the runner's own output beside it as
`run.log`, whether the run passed or failed. When `desktop.yml` fails it
uploads the directory as the `desktop-session-logs` artifact
([CI artifacts](architecture.md#ci-artifacts)).

#### Why it is not in `make ci`

It needs a Cinnamon install and software GL. The image is large, the run takes
minutes, and GL in a container is not fully reliable. Run it before changing
`applet.js`.

#### Rules this tier holds

- The shared modules are installed flat. Cinnamon resolves an applet's
  `require()` against the applet directory and rejects a path with a
  subdirectory, and the tier 2 harness enforces the same rule.
- `gdbus` prints an Eval result as `(true, '<value>')`, where the boolean is the
  success flag. The runner parses the value out of the tuple before comparing,
  so an expression that throws cannot pass.
- Never call the applet's `_onRepaint` from Eval: `get_context()` is valid only
  inside a paint cycle, and the call takes Cinnamon down. The runner queues a
  repaint instead. The Cairo drawing is asserted call by call in tier 2.
- Cinnamon releases keep loaded applet instances in different places:
  `appletManager.appletObj`, or `appletManager.definitions[id].applet`. The
  probe reads both.

### What stays manual

Whether the gauge actually looks right in a 22-pixel panel. Nothing above
checks pixels, and a screenshot diff on a software rasteriser would be more
maintenance than it is worth. Install it and look at it.

### Other desktop environments

A second desktop would reuse tier 1 unchanged and the approach of tier 2, since
the logic lives in `extensions/shared/`. The glue file, its stand-in platform
and the tier 3 container would be new.

GNOME Shell exposes an equivalent `Eval` and is normally driven with
`dbus-run-session gnome-shell --devkit --wayland`, wrapped in
`xvfb-run -a dbus-run-session` for CI; `gjsify/unit` offers BDD-style GJS
tests. KDE plasmoids are a different stack again.
