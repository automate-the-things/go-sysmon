### Fixed

- **The container healthcheck probes the address the server listens on.** The
  image's `HEALTHCHECK` and the compose file's requested
  `http://127.0.0.1:8080/readyz` whatever the address, so a container moved to
  another port, or serving HTTPS, was reported `unhealthy` while serving
  normally. They now run the new `sysmon-server healthcheck`, which resolves
  the listen address exactly as `serve` does (flags, `SYSMON_SERVER_*`, the
  config file, defaults), probes a wildcard host on loopback and uses https
  when a certificate is configured. The image's address moves from `CMD` to
  `ENV SYSMON_SERVER_ADDR=:8080`, read by both, and the image no longer
  installs curl. An `--addr` given only to `serve` is not seen by the probe;
  set `SYSMON_SERVER_ADDR` or `server.addr` instead. `serve` now logs one
  warning at start when the address it listens on is not the one the probe
  would find, naming both (#104).
