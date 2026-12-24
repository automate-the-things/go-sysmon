# go-sysmon documentation

> **Status: REFERENCE** · Last verified: 2026-12-23
> Index of the go-sysmon documentation.

How the pieces fit together, what each metric actually measures, and where to
look when something reads wrong.

If you just want to run it, the [README](../README.md) is enough. Come here
when you need to know why a number says what it says.

Every feature, its requirements and its status are in the
[specification](SPEC.md); the [roadmap](../ROADMAP.md) orders them in time.

## Components

| Component | What it covers |
|-----------|----------------|
| [Collector](collector/architecture.md) | Reading metrics from procfs, sysfs, hwmon and ioctls |
| [Virtualization](collector/architecture.md#virtualization) | Containers and VMs, without a runtime socket |
| [Disk and network detail](collector/architecture.md#disk-and-network) | Queue depth, peaks, interface classification, DNS |
| [Sensors](collector/architecture.md#sensors) | Where temperatures, power and PSI come from |
| [Drive slots](collector/architecture.md#drive-slots) | Drive-bay health from the BMC, over Redfish or IPMI |
| [Monitor](monitor/architecture.md) | Polling, and broadcasting to subscribers |
| [Server](server/architecture.md) | HTTP, server-sent events and TLS |
| [Containers](server/user.md#containers) | Running in Docker, and what it needs from the host |
| [Deployment](deployment/user.md) | Installing it on a remote host as a systemd service |
| [Configuration](configuration/user.md) | The YAML file, the environment, flags and reload |
| [Alerts](alerts/user.md) | Threshold and state rules and per-resource overrides |
| [Fleet](fleet/architecture.md) | Peers, aggregation and transport security |
| [Prometheus and history](prometheus-metrics/user.md) | `/metrics`, remote write and range queries |
| [Embedding](server/engineering.md#embedding) | Running the server inside a Go program |
| [Delta streaming](server/architecture.md#delta-streaming) | Sending what changed, and never showing a stale number |
| [API](server/api.md) | Connecting your own client |
| [CLI](cli/cli.md) | Every command and flag |
| [GUI](gui/architecture.md) | The Wails desktop app and table conventions |
| [House style](gui/engineering.md#house-style) | Colour, type, spacing and theming — the reference a sibling project implements against |
| [Types](types/engineering.md) | The shared structures everything speaks in |

## Desktop extensions

| Extension | What it does |
|-----------|--------------|
| [Cinnamon applet](extensions/user.md#cinnamon-applet) | Per-core bars and gauges on the panel, full detail in the popup |
| [System tray](extensions/user.md#system-tray) | Live CPU, RAM, swap and GPU in the notification area |
| [Desktop testing](testing/engineering.md#desktop-tests) | How the extensions are tested, in three tiers |

## Testing

| Topic | What it covers |
|-------|----------------|
| [Where testing effort pays](testing/engineering.md#writing-tests) | Six rules for where tests catch real defects, with examples |
| [Coverage](testing/engineering.md#coverage) | How unit and integration coverage are measured per package, the 90% floor, and where each package stands |
| [Integration tests](testing/engineering.md#integration-tests) | The devcontainer the integration suite runs in, and its make targets |
| [Build shapes](testing/architecture.md#build-shapes) | Every build-tag set the project ships, and the gates that vet, lint and test each one |
| [CI tiers](testing/architecture.md#ci-tiers) | Which CI jobs every pull request runs, which run only on `main`, on demand or with the `ci:full` label, and how CI Passed gates both |
| [CI failure artifacts](testing/architecture.md#ci-artifacts) | What a failed CI job keeps (Playwright traces, screenshots and error context, Go test logs, desktop session logs) and how to download it |
| [Latest toolchain](testing/architecture.md#toolchain) | Keeping Go, the dev tools, Node.js, the base images and the actions on their latest stable release, and the daily check that files an issue when one falls behind |

## Building, testing, releasing

| Task | Command |
|---|---|
| Run the CI targets locally | `make ci` (or `make ci-fast` to skip containers and browsers) |
| Scan Go dependencies and stdlib | `make vulncheck` |
| Scan the frontend | `make audit` |
| Build release binaries | `make release-build`, `make release-build-desktop` |
| Record a change for the next release | Add or extend `changelog.d/<feature>.md`, named after the feature's row in [SPEC.md](SPEC.md), holding the Keep a Changelog subsections it belongs under. A breaking change links [Upgrading](#upgrading) |
| Cut a release | In a PR: `make changelog-assemble RELEASE=vX.Y.Z-alpha` and set `VERSION` to `X.Y.Z-alpha`. Merging it publishes the release once CI is green ([below](#cutting-a-release)) |
| Deploy to a host | [deployment/user.md](deployment/user.md) — `make deploy` |
| Build prerequisites and the bare-binary path | [server/user.md](server/user.md#deployment) |

The workflows themselves are `.github/workflows/ci.yml`,
`.github/workflows/auto-release.yml` and `.github/workflows/release.yml`.
`make ci` runs the same Makefile targets as `ci.yml`, which also checks signed
commits and builds and scans the container image. A pull request runs the PR
tier only ([CI tiers](testing/architecture.md#ci-tiers)). GitHub is the only forge.

`.github/workflows/dependabot-automerge.yml` turns on GitHub's native
auto-merge (squash) for each Dependabot PR. Branch protection requires
**CI Passed**, so a Dependabot PR merges once CI is green and not before. The
workflow runs on `pull_request_target` for PRs Dependabot opened, and never
checks out the PR's code.

`release.yml` publishes a release: the binaries and checksums, the GitHub
release, and the multi-arch `ghcr.io/jeremyhahn/go-sysmon` image. Before it
builds anything, `make check-changelog` refuses a tag that doesn't match
`VERSION`, a `CHANGELOG.md` without a section for the version, and fragments
still left in `changelog.d/`. The verify job also refuses a tag whose commit is
not on `main`, then runs `make ci-fast`. Every job after the check builds the
commit that passed it, and each job that publishes first confirms the tag
still names that commit.

The binaries are built inside the `Dockerfile`'s builder image, not with the
runner's own C toolchain, and `make check-cpu-baseline` then fails the release
if one demands a CPU above its architecture's baseline
([why](server/user.md#deployment)).

Before 1.0 every release becomes GitHub's Latest release and the image's
`:latest`, `-alpha` included. From 1.0 on only a plain `vX.Y.Z` does, and an
`-alpha` or `-rc.N` is published as a pre-release. The verify job makes that
decision once, and the image and release jobs both follow it.

### Cutting a release

A release is a PR that sets `VERSION` and assembles the changelog:

```bash
make changelog-assemble RELEASE=vX.Y.Z-alpha   # folds changelog.d/ into CHANGELOG.md
printf 'X.Y.Z-alpha\n' > VERSION
make check-changelog RELEASE=vX.Y.Z-alpha
```

Merge it. When CI goes green on the merge commit, `auto-release.yml` finds that
`v$VERSION` is not a tag yet. It runs `make check-changelog` and
`scripts/release-version-check.sh` (the version must be newer than the previous
`VERSION` and every `v*` tag), tags the commit, and calls `release.yml`. A
merge that leaves `VERSION` alone publishes nothing. Only the tip of `main`
is released: if a newer commit is already on `main`, its own green CI run
decides.

To re-run a published release, start `release.yml` by hand with the tag
(`gh workflow run release.yml -f version=vX.Y.Z-alpha`). Pushing a `v*` tag
yourself also still starts it.

## Upgrading

The configuration file is checked when it is loaded, and a file the check
refuses stops `serve` at startup. A running service that is asked to reload such
a file keeps its current settings, so fix the file before restarting.

- **Every fleet peer needs a `name:`.** Give it the name that node
  calls itself: its `fleet.local_name`, else its hostname. For a peer that had
  no `name:`, its URL's host keeps its card, routes and history unchanged.
- **Names follow one rule.** A peer named with a URL, or with spaces or
  other punctuation, is refused. So is a `fleet.local_name` outside the rule
  and, with `fleet.local_name` unset, a hostname outside it. The rule is in
  [Fleet](fleet/architecture.md).
- **An unrecognised key is an error.** Remove or rename a key the error names.
- **An external label may not reuse a name go-sysmon sets**, such as `serial` or
  `volume`. Rename that key under `prometheus.external_labels`.

## Documentation layout

A feature folder holds up to five files: architecture, engineering, CLI, API and
user. A file exists only when it has content.

| Feature | Architecture | Engineering | CLI | API | User |
|---|---|---|---|---|---|
| CLI | [architecture](cli/architecture.md) | [engineering](cli/engineering.md) | [cli](cli/cli.md) | | [user](cli/user.md) |
| Collector | [architecture](collector/architecture.md) | [engineering](collector/engineering.md) | | | [user](collector/user.md) |
| GUI | [architecture](gui/architecture.md) | [engineering](gui/engineering.md) | [cli](gui/cli.md) | [api](gui/api.md) | [user](gui/user.md) |
| Monitor | [architecture](monitor/architecture.md) | [engineering](monitor/engineering.md) | | | [user](monitor/user.md) |
| Server | [architecture](server/architecture.md) | [engineering](server/engineering.md) | [cli](server/cli.md) | [api](server/api.md) | [user](server/user.md) |
| Deployment | [architecture](deployment/architecture.md) | [engineering](deployment/engineering.md) | [cli](deployment/cli.md) | | [user](deployment/user.md) |
| Configuration | | [engineering](configuration/engineering.md) | | | [user](configuration/user.md) |
| Alerts | | [engineering](alerts/engineering.md) | | | [user](alerts/user.md) |
| Fleet | [architecture](fleet/architecture.md) | [engineering](fleet/engineering.md) | | | |
| Prometheus metrics | | [engineering](prometheus-metrics/engineering.md) | | | [user](prometheus-metrics/user.md) |
| Extensions | | [engineering](extensions/engineering.md) | | | [user](extensions/user.md) |
| Types | | [engineering](types/engineering.md) | | | |
| Testing | [architecture](testing/architecture.md) | [engineering](testing/engineering.md) | | | |

The Detail column of the [specification](SPEC.md) names the folder for each
feature, this page for a feature described here, or `none` for a planned
feature. One folder can serve several features: `collector/` holds every host
metric, and `server/` holds the event stream, TLS, the HTTP API, the library and
the container image.
