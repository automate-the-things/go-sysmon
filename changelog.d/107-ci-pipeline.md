### Changed

- **`make scan-image` no longer uses the host Docker socket.** It and
  `make scan-image-sarif` ran `aquasec/trivy:latest` with
  `/var/run/docker.sock` mounted. They now run the scanner pinned by the
  digest CI uses, and hand it the image as a tarball by `docker cp`, the way
  CI's Container Image job does (#107).

### Added

- **`make check-ci-pipeline`**, part of `make lint`, fails when CI stops
  vetting, linting, testing or scanning a shipped build-tag set, when a job
  leaves its tier, when an image runs at `:latest` or the Trivy digests
  disagree, or when anything mentions the host Docker socket.
  `make integration-test-ci-pipeline` runs its tests and needs no Docker.
