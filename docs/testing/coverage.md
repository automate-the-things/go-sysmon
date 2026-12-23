# Coverage

> **Status: NORMATIVE** · Scope: coverage floors and measurement · Last verified: 2026-12-23
> Conflicts with this document are defects. Fix them here first.

Every package is held to a 90% statement-coverage floor, for its unit tests
and for the integration suite (CLAUDE.md, #167). This page says how coverage
is measured, which make targets measure it, and which files the integration
floor leaves out.

## How it is measured

`scripts/pkgtest.sh` does the measuring for every target below.

- **Unit coverage** runs the package's own tests once per distinct build
  among the test shapes ([build shapes](build-shapes.md)). A file behind a
  build tag is compiled, and so measured, only in the shapes that set the tag.
  Each run writes Go's binary coverage data (`-test.gocoverdir`), and the runs
  are merged. A block covered in any shape counts as covered. Shapes that
  compile the package from the same files are one build, and run once.
- **Integration coverage** runs the integration suite in the devcontainer
  ([integration tests](integration.md)).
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

## Make targets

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

`<pkg>` is the package directory with a leading `pkg/` or `internal/` dropped
and each remaining slash replaced by a dash. For example, `pkg/collector` is
`collector`, `internal/tsgen` is `tsgen`, `pkg/types/typestest` is
`types-typestest`, and `cmd/sysmon` is `cmd-sysmon`.

## Integration exceptions

`build/coverage-exceptions` is the one list of what the integration floor
leaves out, and `scripts/pkgtest.sh integration` reads it. Each entry gives a
path, a category, a reason and the owner's approval.
`make check-coverage-exceptions`, part of `make lint`, rejects an entry that
is malformed, unapproved, of an unknown category, or names a path that no
longer exists.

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
- **Below the floor:** `pkg/collector` and `pkg/alert`
  (hardware and host state a container host does not have), `pkg/cli` (it
  renders the host's own GPUs and NPUs, so what it reaches depends on the
  runner's hardware), and `pkg/delta`,
  `pkg/server`, `pkg/memlimit`, `pkg/types` and `cmd/sysmon` (defensive
  branches: refusals of malformed input, write failures on dropped
  connections, kernel output that does not occur). Code is not reorganised to
  raise the number. Each is measured and reported on every
  run, with the figure it reached recorded in the file, and never fails the
  gate.

`make integration-test` fails when any other package is below 90%.

The exceptions apply to integration coverage only. Unit coverage has none:
every excepted file is still covered by its unit tests and fixtures, which
`make coverage` holds to 90%.
