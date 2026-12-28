### Added

- **`make sbom`** writes a CycloneDX SBOM for each built binary and one for the
  Go module into `sbom/`, with the version and licence of every Go module and of
  every npm package in the dashboard bundle. It fails when a licence is missing
  or when a file disagrees with its binary. It needs cyclonedx-gomod, which
  `make tool-cyclonedx-gomod` installs at the pinned version. CI runs it on
  every pull request. Releases do not carry the files yet (#149).
