### Added

- **`make check-lockfile-registry`**, part of `make lint`, fails when a package
  in the frontend lockfile resolves from anywhere but
  `https://registry.npmjs.org/`. It names the package and not its URL. CI runs
  it before the frontend install, which would otherwise time out on a registry
  CI cannot reach. `make integration-test-lockfile-registry` runs its tests and
  needs no Docker (#126).
