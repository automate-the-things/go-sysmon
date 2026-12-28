// Package tlsconf builds every TLS configuration this module uses: the
// server's, and that of every client that dials out.
//
// Both ends speak TLS 1.3 and nothing else. The package takes no version
// argument, so there is no setting, flag or field that could lower it, and it
// overrides or refuses a lower version in a configuration it is handed. The
// key-exchange groups are left at the standard library's default, which offers
// the hybrid post-quantum group first.
//
// It is the only package that may write a tls.Config literal; `make check-tls`
// fails on one anywhere else in production code.
package tlsconf

import "crypto/tls"

// cloneOrNew returns a copy of cfg the caller may change, or a new
// configuration when cfg is nil.
func cloneOrNew(cfg *tls.Config) *tls.Config {
	if cfg == nil {
		return &tls.Config{MinVersion: tls.VersionTLS13}
	}
	return cfg.Clone()
}
