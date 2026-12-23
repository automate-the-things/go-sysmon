### Fixed

- **An external label named `serial` or `volume` is refused at load.** The
  drive series already carry those labels, so such an entry under
  `prometheus.external_labels` repeated one, and Prometheus rejects the whole
  write that contains a repeated label. Rename the label if a configuration
  uses either name (#153).
