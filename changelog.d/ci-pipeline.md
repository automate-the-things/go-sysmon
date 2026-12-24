### Added

- **`make check-lockfile-registry`**, part of `make lint`, fails when a package
  in the frontend lockfile resolves from anywhere but
  `https://registry.npmjs.org/`. It names the package and not its URL. CI runs
  it before the frontend install, which would otherwise time out on a registry
  CI cannot reach. `make integration-test-lockfile-registry` runs its tests and
  needs no Docker (#126).

### Changed

- **Node.js 26.15.1 LTS.** `.node-version` and the Dockerfile's frontend stage
  move from 26.13.1 to 26.15.1 (#124).

### Security

- **Builds use Go 1.27.5 and `golang.org/x/net` v0.65.0**, which fix
  GO-2026-7052. The other Go modules, the pinned lint and scan tools, and the
  base image digests move to their current releases with them.
