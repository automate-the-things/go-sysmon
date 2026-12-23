### Fixed

- **An external label named `serial` or `volume` is refused at load.** The
  drive series already carry those labels, so such an entry under
  `prometheus.external_labels` was silently ignored on them and kept on every
  other series. Rename the label if a configuration uses either name (#153).
