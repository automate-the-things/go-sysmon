# Testing architecture

> **Status: NORMATIVE** · Scope: build shapes, CI tiers, CI artifacts and version pins · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

How the gates are built: which builds they cover, when CI runs each one, what
CI keeps from a failed run, and how the toolchain stays on the latest release.
How to write and run the tests is in [engineering](engineering.md).

- [Build shapes](#build-shapes)
- [CI tiers](#ci-tiers)
- [CI artifacts](#ci-artifacts)
- [Toolchain](#toolchain)

## Build shapes

go-sysmon is compiled with several build-tag sets. `go vet` and `go test`
report success over the files their tags select and say nothing about the rest,
so a file behind a tag that no gate passes can stop compiling with every check
green.

So every tag set the project ships is a named **shape** in the Makefile, and
the gates run over all of them.

### The shapes

| Shape | Tags | What ships with it |
|---|---|---|
| `default` | none | What an embedder of `pkg/*` gets. Also built with `CGO_ENABLED=0` (`check-cgo-clean`) and in FIPS mode (`test-fips`) |
| `image` | `nvml` | The published container image (`Dockerfile`) |
| `server` | `prometheus,nvml` | `sysmon-server`: releases and `make deploy` |
| `desktop` | `desktop,production,webkit2_41,nvml,systray` | `sysmon`, the desktop binary, with the tray |
| `desktop-notray` | `desktop,production,webkit2_41,nvml` | `sysmon` built with `WITH_SYSTRAY=0` |

Two more are compiled but ship nothing:

| Shape | Tags | Why |
|---|---|---|
| `nomegaraid` | `nomegaraid` | Stands in for a target without the RAID passthrough, which cannot otherwise be compiled on this host |
| `integration` | `integration` | The integration suite. Vetted here; it runs in the devcontainer, `build/docker/devcontainer` (`make integration-test`) |

### What runs where

| Target | Shapes |
|---|---|
| `make vet` | all seven |
| `make lint` | golangci-lint in all seven, plus `check-build-tags` and `check-tls` |
| `make test` | the five shipped shapes and `nomegaraid`, with `-race` |
| `make test-fips` | `default` and `prometheus`, with `GOFIPS140=latest` and `GODEBUG=fips140=on` |
| `make gosec` | all seven |
| `make vulncheck` | the five shipped shapes |

Each shape is also a target of its own: `make vet-shape-desktop`,
`make lint-shape-server`, `make test-shape-image`, `make gosec-shape-desktop`,
`make vulncheck-shape-server`.

The desktop shapes link GTK and WebKit, so vet, lint and test need the
development packages `make deps` installs. CI installs them in the lint, test
and security jobs.

### The guard

`make check-build-tags` (part of `make lint`) fails when a build constraint
names a tag that no shape sets, and names the file and line:

```
buildtags: 1 use(s) of a build tag that no shipped build shape sets, so no gate compiles the files behind them.
Add the tag set to BUILD_SHAPES in the Makefile, or remove the constraint:
  pkg/collector/foo.go:1: newtag
```

Tags the toolchain sets itself (every GOOS and GOARCH, `unix`, `cgo`, release
tags) are accepted. The scan walks the module the way `./...` does, skipping
`testdata`, `vendor`, dot and underscore directories and nested modules. It
also fails when the `Dockerfile` builds the image with tags other than
`IMAGE_TAGS`.

The implementation is `internal/buildtags`, run by `cmd/buildtags`.

| Flag | Default | Meaning |
|---|---|---|
| `-root` | `.` | Module root to scan |
| `-shapes` | empty | Build shapes, separated by spaces. Each is a comma-separated tag list, as passed to `-tags` |

`make check-build-tags` passes every shape the Makefile defines. The command
exits `0` when every tag is set by some shape or by the toolchain, `1` when one
is not or the check could not run, and `2` for a bad command line.

### Adding a tag

1. Add the shape that sets it to `BUILD_SHAPES` (or `ALL_SHAPES` for one that
   ships nothing) at the top of the `Makefile`.
2. Put a test beside any file the tag selects, under the same constraint. A test
   file must carry the constraint of the code it tests: a test of shared code
   carries none, so every shape runs it.

## TLS 1.3 only

`make check-tls` (part of `make lint`) reads every Go file in the module,
whatever its build tags, and fails on anything that could let a connection be
made below TLS 1.3. It names the file and line:

```
tlscheck: every TLS connection is TLS 1.3, built by internal/tlsconf; see docs/testing/architecture.md#tls-13-only
  pkg/collector/foo.go:12: tls.VersionTLS12 names a TLS version below 1.3
```

| Rule | What fails |
|---|---|
| Version | `tls.VersionTLS12` or older, anywhere |
| Configuration | A `tls.Config`, or a `crypto/tls` call that dials or listens, outside `internal/tlsconf`; `ServeTLS` outside `pkg/server` |
| Setting | A flag, key, environment variable, field, parameter, build tag or `//go:debug` line that selects a TLS version, and a `MinVersion` or `MaxVersion` set outside `internal/tlsconf` |
| Groups | `CurvePreferences`, which would replace Go's hybrid post-quantum default |
| Resumption | A configuration that sets `ClientAuth` without `SessionTicketsDisabled: true` beside it. A literal must carry both. On a name, the two must be set in one statement or in two with nothing between them, from plain values and not from a call. Also session ticket keys and hooks |
| Client | An `http.Client`, an `http.Transport` or one of the `net/http` defaults outside `pkg/outbound` |

Test files, and everything under `test/`, answer only to the version rule. A
test that needs an old version to prove it is refused says so:

```go
MaxVersion: tls.VersionTLS12, //tlscheck:allow the client the server must refuse
```

The annotation covers its own line and the next one, and must give a reason. One
that covers nothing also fails. In production code it can excuse only the client
rule, for a client that never speaks TLS or ships in no binary.

The check reads names, not types. It does not see a version reached through a
constant of another package, or a setting whose name does not mention TLS.

The implementation is `internal/tlscheck`, run by `cmd/tlscheck`. Its one flag is
`-root`, the module root, `.` by default. The command exits `0` when nothing is
wrong, `1` when a rule is broken or the check could not run, and `2` for a bad
command line.

## CI tiers

`ci.yml` runs in two tiers. The PR tier is what every pull request waits on.
The full tier adds the slow and the network-bound suites, and runs where a red
result is worth the wait: on `main`, on demand, and on a pull request that asks
for it.

| Tier | Runs on | Jobs (check names) |
|---|---|---|
| PR | every `pull_request` event on a PR into `main` (`opened`, `synchronize`, `reopened`), every `merge_group` run (the merge queue runs the PR tier only), and every full-tier run | Format, Vet & Lint · Unit Tests (race) · Build Binaries · Bundle Currency |
| Full | a push to `main`; `workflow_dispatch`; a `pull_request` whose PR carries the `ci:full` label | PR tier, plus Security Scan · FIPS · Integration Tests · Browser Tests · Desktop Extension Tests · Container Image |

**CI Passed** `needs` every job in both tiers and is the only required check. A
PR-tier job must succeed. A full-tier job must succeed too, except that it may
be skipped in a run that did not ask for the full tier. A full-tier job skipped
in a full-tier run fails the gate, as does any failed, cancelled or unreadable
result.

The unit suite runs under `-race` (`make test`) in the PR tier. The same job then
runs the `pkg/` and `cmd/` tests of the default build shape again, without
`-race`, for the coverage report.

Three suites run by hand on the host, not in `ci.yml`:
`make integration-test-ci-pipeline` ([below](#what-holds-the-tiers-in-place)),
`make integration-test-project-docs`
([integration tests](engineering.md#integration-tests)) and
`make integration-test-lockfile-registry`, which proves on fixtures that
`make check-lockfile-registry` rejects a package from another registry.

`make check-lockfile-registry` (`scripts/check-lockfile-registry.py`, part of
`make lint`) fails when a package in `cmd/sysmon/frontend/package-lock.json`
resolves from anywhere but `https://registry.npmjs.org/`, and names the package
without printing its URL. The Format, Vet & Lint job also runs it as its own
step before the frontend install, because an entry from a registry CI cannot
reach would make that install time out before `make lint` starts.

The latest-version check is its own workflow, `check-latest.yml`, run daily on
a schedule, with `workflow_dispatch`, and on a PR that changes the check
([the daily workflow](#the-daily-workflow)).

### Running the full tier on a pull request

Put the `ci:full` label on the PR when it is opened; every later push then runs
the full tier while the label stays on. Adding the label to an open PR starts no
run by itself (the next push picks it up): `ci.yml` does not listen for
`labeled` or `unlabeled`, which would start a run per label change. To run the
full tier on a PR that is already open, dispatch `ci.yml` with
`workflow_dispatch` on its branch.

The workflow reads the label from the PR's label list
(`github.event.pull_request.labels.*.name`), never from `github.event.label`,
which only a `labeled` event carries.

### What holds the tiers in place

`make check-ci-pipeline` (`scripts/check-ci-pipeline.py`, part of `make lint`)
fails when CI stops holding the `ci-pipeline` row of the
[specification](../SPEC.md):

- `vet`, `lint` and `gosec` run in every shape (`ALL_SHAPES`), `test` in every
  shape but the integration one, `vulncheck` in every shipped build
  (`BUILD_SHAPES`) ([build shapes](#build-shapes)); `ci.yml` runs each, and
  the PR tier runs `vet`, `lint` and `test`.
- `ci.yml` runs on a push to `main`, on `pull_request` and on
  `workflow_dispatch`, and does not list `labeled` or `unlabeled`.
- The PR-tier jobs carry no `if:`, every other job carries the full-tier test
  above, and CI Passed needs every job and reads each in its own tier.
- No workflow or Makefile line runs an image at `:latest`; Trivy is pinned by
  digest, the same one in `ci.yml` and the Makefile's `TRIVY_SCANNER`.
- No workflow and no Makefile recipe uses `docker.sock`: a scanner gets the
  image as a tarball by `docker cp`, and the integration suite runs in its own
  privileged devcontainer. The checker skips comment lines, and exempts
  `code-review.yml`, which names the socket only to refuse to run where it is
  present.

`make integration-test-ci-pipeline` runs the checker's tests: a fixture
pipeline that holds the row passes, each rule fails on a fixture that breaks
it, and the checker passes over this repository. It reads `.github/`, which
the devcontainer's build context leaves out, so it runs on the host and needs
no Docker.

### Scheduled runs

Two workflows have a `schedule:` trigger: `check-latest.yml` runs daily at
05:17 UTC, and `codeql.yml` runs every Monday at 05:41 UTC. `ci.yml` has none:
start a full-tier run with `workflow_dispatch`.

`codeql.yml` also runs on a push to `main`, on `merge_group` and on
`workflow_dispatch`. Its job is skipped unless the repository variable
`CODEQL_ADVANCED` is `true`. When a weekly run fails, it opens or updates one
issue through `failure-issue.yml`, and the next green weekly run closes it.

`desktop.yml`, the [real Cinnamon session](engineering.md#desktop-tests), runs
on `workflow_dispatch` and on a pull request that changes `extensions/`,
`test/desktop/` or `pkg/server/`.

## CI artifacts

When one of these jobs fails, it uploads what it knows about the failure as an
artifact. Each is kept for 7 days.

| Artifact | Job | Workflow | What is in it |
|---|---|---|---|
| `playwright-results` | Browser Tests | `ci.yml` | `cmd/sysmon/frontend/test-results/`: for each failed test, `test-failed-1.png` (the screenshot), `error-context.md` (the error and an accessibility snapshot of the page) and, from the retry, `trace.zip` |
| `unit-test-logs` | Unit Tests (race) | `ci.yml` | `unit-<shape>.log`, one per [build shape](#build-shapes) that ran. `make test` stops at the first failing shape, so the last log is the one that failed |
| `fips-test-logs` | FIPS | `ci.yml` | `fips.log` and `fips-prometheus.log` |
| `integration-test-logs` | Integration Tests | `ci.yml` | `integration.log`, the containerised suite's output |
| `desktop-session-logs` | Cinnamon Applet (real session) | `desktop.yml` | `cinnamon.log`, `xorg.log`, `system-bus.log`, `udisksd.log`, and the runner's own output as `run.log` ([the session's logs](engineering.md#the-sessions-logs)) |

The other jobs in `ci.yml` upload nothing when they fail: their output is in
the job log.

Two more artifacts, `coverage` and `binaries`, are uploaded when their jobs'
earlier steps pass, and are also kept for 7 days.

### Where the files come from

The Go suites and the desktop session write their logs to `TEST_LOG_DIR`
(`test-logs/` by default, git-ignored) as well as to the terminal, so a local
`make test`, `make test-fips`, `make integration-test` or
`make test-extensions-desktop` leaves the same files the CI artifact would
hold. The Browser Tests artifact is Playwright's own output directory.
`playwright.config.ts` sets `screenshot: 'only-on-failure'` and
`trace: 'on-first-retry'`. Playwright writes `error-context.md` for every
failed test without being asked.

### Downloading

The run's summary page lists the artifacts, and each one downloads as a zip.
From the command line:

```sh
gh run list --workflow ci.yml --commit "$(git rev-parse HEAD)"   # find the run
gh run download <run id> -n playwright-results
```

Open a trace with `npx playwright show-trace trace.zip` from
`cmd/sysmon/frontend`, or at trace.playwright.dev.

### The upload action

`ci.yml`, `desktop.yml` and `release.yml` use `actions/upload-artifact` at the
same major version, which `make check-latest` keeps at the latest one
([check-latest](#check-latest)). The code review workflows pin the action by
commit SHA instead.

## Toolchain

go-sysmon uses the latest stable release of everything it pins. That covers Go,
the dev tools, Node.js, the Debian and Ubuntu base images, the workflows'
actions, and the GitHub-hosted runner labels. Two checks enforce it, and a
daily workflow acts on the second.

| Check | Network | Where it runs | Fails when |
|---|---|---|---|
| `make check-pins` | offline | `make lint`, so every PR | a version reference disagrees with its pin |
| `make check-latest` | online | by hand, and the daily workflow | a pin is not the latest stable release |

check-latest is not in `make lint` or `ci.yml`. An upstream release is not a
defect in whatever PR happens to be open, and it must not fail one.

### One source per version

| Pin | Source | Read by | Repeated in (checked by check-pins) |
|---|---|---|---|
| Go | `go` directive in `go.mod` | setup-go `go-version-file` | `golang:` image tags |
| Dev tools | `*_VERSION` in the `Makefile` (module in `*_MOD`, listed in `PINNED_TOOLS`) | `make tools` and every lint and scan target | none |
| Node.js | `.node-version` (`NODE_VERSION_FILE`) | setup-node `node-version-file` | `node:` image tags |
| Debian | `DEBIAN_RELEASE` in the `Makefile` | none | `debian:` tags, and the base variant of `golang:` and `node:` tags |
| Ubuntu | `UBUNTU_RELEASE` in the `Makefile` | none | `ubuntu:` tags |
| Hosted runners | `HOSTED_RUNNER_RELEASE` in the `Makefile` | none | every `ubuntu-NN.NN[-arm]` label in a workflow |
| Actions | each `uses:` ref | the runner | none: every ref is checked on its own |

Every pin names one exact release (`X.Y.Z` for Go and Node.js, a Debian
codename, an Ubuntu `YY.MM`), never a floating one. Actions are the exception:
they pin a major tag, an exact tag or a commit SHA ([below](#check-latest)).
Node.js is pinned to a patch release, like Go, so the image and CI build with
the same Node.js.

### check-pins

`cmd/checkpins` walks the repository through an `os.Root`, skipping `.git`,
`node_modules`, `vendor` and `testdata`. It checks:

- Every `FROM` of an official `golang`, `node`, `debian` or `ubuntu` image in a
  Dockerfile. A build argument in the tag resolves from an `ARG` default in the
  same file.
- The same images in compose files, and in workflow job containers, service
  containers and `docker://` steps.
- Every `actions/setup-go` and `actions/setup-node` step. Each must read the
  source file (`go.mod`, `.node-version`) or name the exact release.
  `${{ env.NAME }}` resolves from the step, job or workflow `env`.
- Every versioned GitHub-hosted runner label (`ubuntu-26.04`,
  `ubuntu-26.04-arm`) anywhere in a workflow's values: `runs-on`, a matrix
  entry, or a quoted label inside a `runs-on` expression. `ubuntu-latest` is
  not one: it names whichever release GitHub currently serves, so there is
  nothing to pin.

A floating tag fails, and so do these:

- a tag with no base variant (`golang:X.Y.Z`), whose Debian release floats
- a setup step with no version input
- an expression only a runner can evaluate (`${{ matrix.go }}`)

To bump a pin, change its source and run `make check-pins`. It names every file
still on the old release.

The target runs `cmd/checkpins`:

| Flag | Default | Meaning |
|---|---|---|
| `-root` | `.` | Repository root to scan |
| `-node-file` | `.node-version` | File under the root that holds the Node.js release |
| `-debian` | empty | Debian codename every Debian-based image uses |
| `-ubuntu` | empty | Ubuntu release every Ubuntu image uses |
| `-hosted-runner` | empty | Ubuntu release of every versioned GitHub-hosted runner label |

The last three have no built-in value. `make check-pins` fills them from
`DEBIAN_RELEASE`, `UBUNTU_RELEASE` and `HOSTED_RUNNER_RELEASE` in the Makefile,
so prefer the target to running the command by hand. The command exits `0` when
every reference agrees, `1` when one does not or a pin cannot be read, and `2`
for a bad command line.

### Image checks

Three more checks in `make lint` read the Dockerfiles and the workflows, and
need no network:

| Target | Fails when |
|---|---|
| `make check-release-builder` | a job container in `release.yml` is not the `Dockerfile`'s `builder` image, digest included |
| `make check-devcontainer-base` | the devcontainer is not built from that same image, digest included |
| `make check-runtime-uncached` | the `Dockerfile`'s last stage is not named `runtime`, or a workflow builds the image without `no-cache-filters: runtime`, so the stage's package upgrade could come from the build cache |

### check-latest

`cmd/checklatest` looks up the latest stable release of every pin:

| Pin | Latest from | Passes when |
|---|---|---|
| Go | `https://go.dev/VERSION?m=text` | the directive is that release |
| Tool | `go list -m -json <module>@latest`, through `GOPROXY` like `go install`; skips retracted versions | the pin is that version |
| Node.js | `https://nodejs.org/dist/index.json`, the newest release on an LTS line | `.node-version` is that release |
| Debian | `https://deb.debian.org/debian/dists/stable/Release` | `DEBIAN_RELEASE` is stable's codename |
| Ubuntu | Launchpad's series list, the newest released `YY.04` of an even year | `UBUNTU_RELEASE` is that release |
| Hosted runner | the `actions/runner-images` README table, the newest GA `ubuntu-NN.04[-arm]` label of the same architecture | the label is that one |
| Action | `git ls-remote --tags https://github.com/<owner>/<repo>`, the highest stable `vX.Y.Z` tag | see below |

**Node.js follows LTS, not Current.** The Current line changes
incompatibly from one major to the next within months, and Node.js does not
recommend it for production. The newest LTS line is always the Active one.
Older LTS lines are in Maintenance, so their releases are never the newest LTS
release.

**Hosted runners follow GitHub's GA images, not Ubuntu's releases.** An image
badged beta or preview in the runner-images table is not generally available
and never counts as the latest; pinning one is `prerelease`. A label the table
does not list gets a typed error and no verdict: GitHub offers no such runner,
and a job asking for one waits forever. check-latest judges the pinned release
on both architectures, and every label a workflow names.

**Actions keep their pin's form.** Most actions are pinned to a major tag
(`@v7`); `actions/checkout` and `actions/upload-artifact` are pinned to an exact
tag (`@v7.0.1`, `@v7.0.2`). The exceptions are `code-review.yml`,
`code-review-claude.yml` and `codeql.yml`, which pin each action by commit SHA
with a version comment.

- A major tag is current while the latest release is on its line: `v7` passes
  against `v7.0.1` and fails against `v8.0.0`.
- A minor tag is compared the same way at minor precision.
- An exact tag is compared exactly.
- A SHA pin is the newest release tag that points at that commit (annotated
  tags resolve through their peeled `^{}` line), compared exactly.
- A branch, or a commit no release points at, gets no verdict.

`git ls-remote` needs no API token and has no rate limit.

| Verdict | Meaning | Passes |
|---|---|---|
| `current` | the pin is the latest stable release | yes |
| `behind` | a newer stable release exists | no |
| `ahead` | the pin is newer than the latest reported, so it was retracted or never released | no |
| `prerelease` | the pin is an rc, a beta, a pseudo-version, Debian testing, or a preview runner image | no |

The command exits 0 when everything is current, 1 when something lags and 2
when an item could not be checked. Through `make`, either failure is a failed
target, and the message says which. An item whose latest release is unknown
gets no verdict and is never reported as current. That covers being offline, a
source that is down, and an answer that is not a version.

Comparison rules, all unit-tested in `internal/pins`:

- Go versions compare with the standard library's `go/version`. `X.Y.Z` and
  `goX.Y.Z` are the same release, a vendor suffix (`goX.Y.Z-bigcorp`) is
  ignored, and a bare language version (`X.Y`) is behind any `X.Y.Z`.
- Module, Node.js and action versions compare as semantic versions
  (`golang.org/x/mod/semver`). `v1.7.12` is newer than `v1.7.9`, and build
  metadata does not count in the order.
- Ubuntu releases compare as fixed-width `YY.MM`. They are not semantic
  versions, because semver rejects the leading zero in `04`.
- Debian codenames do not order, so a pin that is not stable is placed by its
  own `Release` file. A lower major version is behind, and no version at all
  (testing) is prerelease.
- A source that reports an rc, or a bare language version, as the latest Go is
  refused as an invalid answer. It is not trusted.

#### Flags

`cmd/checklatest` takes the same `-root`, `-node-file`, `-debian`, `-ubuntu`
and `-hosted-runner` flags as [check-pins](#check-pins), and these:

| Flag | Default | Meaning |
|---|---|---|
| `-tool` | none | A pinned tool, as `name=module@version`. Repeat it for each tool |
| `-timeout` | `5m` | Limit on the whole check |

`make check-latest` passes the pins and the tools. Add other flags through
`CHECK_LATEST_FLAGS`:

```bash
make check-latest CHECK_LATEST_FLAGS="-timeout 10m"
```

The next section covers the mirror flags. [The daily
workflow](#the-daily-workflow) covers the flags that file an issue.

#### Mirrors and air-gapped runs

Each source is fetched from a URL a flag names. Every flag defaults to the
public source in the table above, so `make check-latest` passes none:

| Flag | Default | Accepts |
|---|---|---|
| `-go-releases-url` | `https://go.dev/VERSION?m=text` | `http`, `https` |
| `-node-index-url` | `https://nodejs.org/dist/index.json` | `http`, `https` |
| `-debian-dists-url` | `https://deb.debian.org/debian/dists` | `http`, `https` |
| `-ubuntu-series-url` | `https://api.launchpad.net/devel/ubuntu/series` | `http`, `https` |
| `-runner-images-url` | the `actions/runner-images` README on `raw.githubusercontent.com` | `http`, `https` |
| `-actions-base-url` | `https://github.com` | `http`, `https`, `file` |

A mirror serves the same documents at the paths the defaults use: the Debian
URL is the `dists` directory, under which `<suite>/Release` is read, and the
actions URL is where `<owner>/<repo>` is listed with `git ls-remote`. A `file`
URL there names a directory of repository mirrors, which is how an air-gapped
host checks its actions. Tool versions come from `go list -m`, so they follow
`GOPROXY` rather than a flag.

A URL that is not absolute, has no host (for `file`, no path), or uses a scheme
the source cannot be fetched over is a usage error (exit 2) before anything is
fetched.

The integration suite (`test/integration/tools`) runs the command this way,
against in-process stand-ins for every source, a module proxy and the GitHub
REST API.

### The daily workflow

`.github/workflows/check-latest.yml` runs `make check-latest` daily at 05:17
UTC with `-file-issue`. When something lags, it files one issue through the
GitHub REST API with the workflow's own `GITHUB_TOKEN` (`issues: write`,
`contents: read`):

- The issue is labelled `task:ready`, a label the repository must already
  have: without it nothing is filed and the run fails. The label is checked on
  the issue GitHub returns, and applied again if GitHub dropped it.
- It files nothing while an earlier issue is open. It finds that issue by a
  marker comment in the body, so editing the title does not produce a
  duplicate. It never comments on, edits or closes an issue: a person closes
  it once the pins are bumped, and the next lag files a new one.
- The run fails when an item could not be checked. What lags is still filed
  first. A lag alone goes into the issue and the run stays green.

It also runs on `workflow_dispatch`, with a `dry_run` input, and on pull
requests that change the workflow file, `cmd/checklatest/`, `internal/pins/` or
`internal/github/`. Pull-request runs are always dry runs. A dry run still
looks for an open issue, then prints the issue it would file and files nothing.
To see one locally (`-github-api` defaults to `https://api.github.com`,
`-token-env` names the variable that holds the token, `GITHUB_TOKEN` by
default, and the optional `-run-url` is a workflow run to link from the issue):

```bash
GITHUB_TOKEN=$(gh auth token) make check-latest \
  CHECK_LATEST_FLAGS="-file-issue -dry-run -repo jeremyhahn/go-sysmon"
```
