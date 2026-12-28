### Changed

- **Breaking: every TLS connection is TLS 1.3.** A peer, Prometheus server, BMC,
  browser or script that speaks TLS 1.2 at most no longer connects, and no
  setting brings it back. The server, embedded or not, refuses such a client;
  the fleet poller, the Prometheus write and query clients and the Redfish
  client refuse such a server and name it in the error. Before upgrading, check
  that each of them speaks TLS 1.3. A BMC that does not can still be read over
  the local IPMI device (#181).
- **Breaking for embedders:** a `tls.Config` whose `MaxVersion` is below TLS 1.3
  is refused with a `types.TLSConfigError`, and one whose `MinVersion` is lower
  is served at TLS 1.3. The same holds for each configuration
  `GetConfigForClient` returns (#181).
- **Breaking for embedders: no https request leaves before TLS 1.3 is
  certain.** A transport passed to `outbound.NewTransport` or installed with
  `fleet.Poller.SetClient` that is not an `*http.Transport` now carries plain
  http only. Every https request through it is refused unsent with a
  `types.TLSTransportError`, where it used to be sent and only the answer
  checked. Pass an `*http.Transport` instead. Its own `DialTLSContext` or
  `DialTLS` is kept, and each connection it returns must be TLS 1.3 before a
  request goes over it. A protocol registered on it is not carried over
  (#181).
- **A client certificate the peer did not ask for ends the connection.** The
  monitor used to go on without presenting any certificate. It now reports
  `types.TLSClientCertificateError`, and does the same when a
  `GetClientCertificate` callback of the embedder's own chooses no certificate
  while one is configured (#181).
- **A server that checks client certificates resumes no session**, so a returning
  client shows its certificate again (#181).

### Added

- **`make check-tls`**, part of `make lint`, fails on Go code that could allow a
  TLS version below 1.3 (#181).
