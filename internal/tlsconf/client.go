package tlsconf

import (
	"crypto/tls"
	"crypto/x509"

	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

// ClientOptions is what a client may choose about its TLS connections. The
// version is not among them.
type ClientOptions struct {
	// RootCAs are the authorities allowed to have signed the server's
	// certificate. Nil means the system roots.
	RootCAs *x509.CertPool

	// Certificates are presented to a server that asks for one. When none of
	// them satisfies the request the handshake fails.
	Certificates []tls.Certificate

	// InsecureSkipVerify turns verification of the server's certificate off.
	InsecureSkipVerify bool
}

// Client returns the configuration of an outbound connection.
func Client(o ClientOptions) *tls.Config {
	return HardenClient(&tls.Config{
		MinVersion:   tls.VersionTLS13,
		RootCAs:      o.RootCAs,
		Certificates: o.Certificates,
		// #nosec G402 -- not a hardcoded true. It is either the operator's own
		// insecure_skip_verify, which has to take effect or the setting would
		// silently do nothing, or a command dialling its own listener, where
		// identity is not the question.
		InsecureSkipVerify: o.InsecureSkipVerify,
	})
}

// HardenClient returns a copy of cfg that offers TLS 1.3 and nothing else,
// whatever versions cfg names, resumes no session, and never continues without
// a certificate cfg carries. A nil cfg is the zero configuration.
func HardenClient(cfg *tls.Config) *tls.Config {
	own := cloneOrNew(cfg)
	own.MinVersion = tls.VersionTLS13
	own.MaxVersion = 0
	own.ClientSessionCache = nil

	// Left to itself, crypto/tls answers a request that none of Certificates
	// satisfies with an empty certificate and carries on. The callback is the
	// one way to stop there instead. A callback of the caller's own keeps its
	// choice and its errors, but may not choose nothing while a certificate is
	// configured.
	certs := own.Certificates
	if len(certs) == 0 {
		return own
	}
	if choose := own.GetClientCertificate; choose != nil {
		own.GetClientCertificate = func(req *tls.CertificateRequestInfo) (*tls.Certificate, error) {
			cert, err := choose(req)
			if err != nil {
				return nil, err
			}
			if cert == nil || len(cert.Certificate) == 0 {
				return nil, &types.TLSClientCertificateError{}
			}
			return cert, nil
		}
		return own
	}
	own.GetClientCertificate = func(req *tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return certificateFor(req, certs)
	}
	return own
}

// certificateFor returns the first of certs that satisfies req, or a
// TLSClientCertificateError with the reason the last one does not.
func certificateFor(req *tls.CertificateRequestInfo, certs []tls.Certificate) (*tls.Certificate, error) {
	var reason error
	for i := range certs {
		if reason = req.SupportsCertificate(&certs[i]); reason == nil {
			return &certs[i], nil
		}
	}
	return nil, &types.TLSClientCertificateError{Cause: reason}
}
