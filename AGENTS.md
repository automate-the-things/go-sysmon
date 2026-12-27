# go-sysmon project rules

Rules for anyone changing this repository, person or coding agent. `CLAUDE.md`
and `AGENTS.md` have the same content: change both together.

go-sysmon is a standalone Linux system monitor. One collector feeds a CLI, a web
dashboard and a desktop app, and the server embeds as a Go library.

## Where things are written down

| Document | What it holds |
|---|---|
| [docs/SPEC.md](docs/SPEC.md) | What the project does: boundaries, features and their status |
| [ROADMAP.md](ROADMAP.md) | What is complete and what remains; it must agree with the SPEC |
| [docs/README.md](docs/README.md) | The index of the feature docs, `docs/<feature>/` |
| [docs/testing/engineering.md](docs/testing/engineering.md) | How to write tests, coverage, and the integration, browser and desktop suites |
| [docs/testing/architecture.md](docs/testing/architecture.md) | Build shapes, CI tiers and version pins |
| [test/integration/COVERAGE.md](test/integration/COVERAGE.md) | Which integration test covers each feature on each transport |

The SPEC is normative. A conflict with it is a defect, and is fixed in the SPEC
first. When behaviour changes, change the feature's docs with it.

## Boundaries

- Linux only.
- No in-house module dependencies.
- The live stream is server-sent events, not WebSockets.
- Containers and VMs are read from the host side. The one runtime socket use is
  the read-only image listing.

## Gates

Run these before a change is done.

| Command | What it checks |
|---|---|
| `make lint` | Formatting, vet, golangci-lint in every build shape, and the repository's own checks. Needs Node.js for the TypeScript check |
| `make test` | Unit tests with `-race`, in the five shipped shapes and `nomegaraid` |
| `make test-fips` | Unit tests in FIPS mode |
| `make coverage` | 90% unit statement coverage for every package. CI does not run it |
| `make integration-test` | The integration suites in the devcontainer, and the 90% integration coverage floor. Needs Docker |
| `make gosec` and `make vulncheck` | Security analysis and known vulnerabilities |

`make ci-fast` runs lint, the unit, FIPS and extension tests, the security
checks, the dashboard bundle check and the builds. `make ci` adds the
integration and browser suites. Neither runs `make coverage`.

Run these as well when the change touches their area:

| Change | Command |
|---|---|
| `pkg/types/types.go` | `make generate`, then commit the generated files |
| The dashboard, `cmd/sysmon/frontend/` | `make test-e2e`. The built bundle in `cmd/sysmon/frontend/dist` is committed; `make check-bundle-current` checks it |
| `extensions/` | `make test-extensions`, and `make test-extensions-desktop` before changing `applet.js` |
| `docs/SPEC.md`, `ROADMAP.md` or a feature folder | `make integration-test-project-docs` |

`make tools` installs the pinned analysis tools. `make deps` installs the GTK
and WebKit packages the desktop shapes link against.

## Build shapes and tags

Every set of build tags the project ships is a named shape in the `Makefile`,
and the gates run over all of them. A plain `go test ./...` compiles only the
default shape.

| Shape | Tags | Ships as |
|---|---|---|
| `default` | none | What an embedder of `pkg/*` gets. Must build with `CGO_ENABLED=0` |
| `image` | `nvml` | The container image |
| `server` | `prometheus,nvml` | `sysmon-server` |
| `desktop` | `desktop,production,webkit2_41,nvml,systray` | `sysmon`, with the tray |
| `desktop-notray` | `desktop,production,webkit2_41,nvml` | `sysmon` built with `WITH_SYSTRAY=0` |
| `nomegaraid` | `nomegaraid` | Nothing; checked only |
| `integration` | `integration` | Nothing; the integration suites |

- To run one gate in one shape, name the shape: `make test-shape-desktop`,
  `make lint-shape-server`.
- `make check-build-tags`, part of `make lint`, fails on a build tag that no
  shape sets. [Adding a tag](docs/testing/architecture.md#adding-a-tag) gives
  the steps.
- A test file carries the build constraint of the code it tests.

## Typed errors

- Every error in production code is a named type whose name ends in `Error`, so
  a caller matches it with `errors.As`.
- No sentinel values (`var ErrX = ...`) and no inline errors: `errors.New` and
  `fmt.Errorf` are not used in production code.
- A `_test.go` file may build a throwaway cause with either.
- Every returned error is checked, in test code too. `_ = f.Close()` is reported
  like `f.Close()`. `.golangci.yml` excludes only the `fmt.Fprint` family;
  errcheck itself also skips `fmt.Print` and writes to a `strings.Builder`.
- `//nolint` may not name `errcheck`, `errname`, `forbidigo` or `all`, and may
  not leave the linter out.

`make lint` enforces these through `.golangci.yml` and `make check-nolint`, with
one gap: it does not report a sentinel value built from a named error type.

## Package targets

Every Go package has its own make targets, generated from `go list`:

| Target | Present |
|---|---|
| `make test-<name>` | always |
| `make coverage-<name>` | always |
| `make integration-test-<name>` | always |
| `make bench-<name>` | when the package has a benchmark |

`<name>` is the package directory without a leading `pkg/` or `internal/`, each
remaining slash a dash: `pkg/collector` is `collector`, `cmd/sysmon` is
`cmd-sysmon`.

`make check-package-targets`, part of `make lint`, enforces this today. It fails
when a target is missing or when two directories map to one name. A new package
needs no `Makefile` edit.

## Coverage

- The floor is 90% of statements for every package, for unit tests and for the
  integration suites.
- What counts is the package's own statements. Test files are never
  instrumented. Mock files are left out: a file whose name contains `mock`, or
  any file under a `mock` or `mocks` directory.
- `build/coverage-exceptions` lists what the integration floor leaves out. Unit
  coverage has no exceptions.

[Coverage](docs/testing/engineering.md#coverage) has the details.

## Integration tests

- The suites live in `test/integration/`, one directory per area, behind the
  `integration` tag.
- The devcontainer, `build/docker/devcontainer/`, is the one integration
  environment. Every integration run, the whole suite or one package's, happens
  inside it and never on the host.
- Three targets are the exception. They run on the host and need no Docker:
  `integration-test-project-docs`, `integration-test-ci-pipeline` and
  `integration-test-lockfile-registry`.
- No suite reaches an external service. A suite that needs one runs a stand-in.
- When a test adds or removes coverage of a feature, update
  [COVERAGE.md](test/integration/COVERAGE.md).

[Integration tests](docs/testing/engineering.md#integration-tests) has the
details, and [Writing tests](docs/testing/engineering.md#writing-tests) the
rules for a useful test.

## Changelog

Release notes are written as fragments in `changelog.d/`. For a release,
`make changelog-assemble` folds them into `CHANGELOG.md`.
