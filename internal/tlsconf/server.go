package tlsconf

import (
	"crypto/tls"
	"slices"

	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

// protocolVersionAlert is the TLS record of a fatal protocol_version alert
// (RFC 8446, sections 5.1 and 6): content type 21, legacy version 3.3, a length
// of two, level fatal, description 70.
var protocolVersionAlert = []byte{21, 3, 3, 0, 2, 2, 70}

// ServerOptions is what a listener may choose about its TLS. The version is not
// among them.
type ServerOptions struct {
	// Config is the configuration to start from. It is copied, never changed.
	// Nil means the zero configuration.
	Config *tls.Config

	// Certificates are added to those Config carries.
	Certificates []tls.Certificate

	// GetConfigForClient resolves the configuration of one handshake, in place
	// of Config's own hook when it is set.
	GetConfigForClient func(*tls.ClientHelloInfo) (*tls.Config, error)
}

// Server returns the configuration of a listener. It accepts TLS 1.3 and
// nothing else.
//
// That holds for every connection: the configuration GetConfigForClient
// resolves for one handshake is copied and raised in the same way. A
// configuration that caps the version below TLS 1.3 cannot be served, and is a
// TLSConfigError, here for Config and at the handshake for the hook's result. A
// client that does not offer TLS 1.3 is refused with a TLSVersionError before
// the hook is consulted.
//
// A configuration that asks for a client certificate issues no session tickets
// and resumes no session, so every connection checks the certificate again.
func Server(o ServerOptions) (*tls.Config, error) {
	cfg, err := hardenServer(o.Config)
	if err != nil {
		return nil, err
	}
	cfg.Certificates = slices.Concat(cfg.Certificates, o.Certificates)

	resolve := o.GetConfigForClient
	if resolve == nil {
		resolve = cfg.GetConfigForClient
	}
	cfg.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if !slices.Contains(hello.SupportedVersions, tls.VersionTLS13) {
			return nil, refuseVersion(hello)
		}
		if resolve == nil {
			return nil, nil
		}
		own, err := resolve(hello)
		if err != nil || own == nil {
			return nil, err
		}
		return hardenServer(own)
	}
	return cfg, nil
}

// hardenServer returns a copy of cfg raised to TLS 1.3, or a TLSConfigError
// when its MaxVersion rules TLS 1.3 out.
func hardenServer(cfg *tls.Config) (*tls.Config, error) {
	own := cloneOrNew(cfg)
	if own.MaxVersion != 0 && own.MaxVersion < tls.VersionTLS13 {
		return nil, &types.TLSConfigError{
			Message: "MaxVersion is " + tls.VersionName(own.MaxVersion) + ", and only TLS 1.3 is served",
		}
	}
	own.MinVersion = tls.VersionTLS13
	if own.ClientAuth != tls.NoClientCert {
		own.SessionTicketsDisabled = true
	}
	return own, nil
}

// refuseVersion tells the client why it is being refused and returns the error
// the handshake ends with.
//
// The alert is written here because an error from GetConfigForClient is sent to
// the client as internal_error, which reads as a fault in this server. The
// client acts on the first fatal alert it receives.
func refuseVersion(hello *tls.ClientHelloInfo) error {
	refused := &types.TLSVersionError{Peer: hello.Conn.RemoteAddr().String()}
	if _, err := hello.Conn.Write(protocolVersionAlert); err != nil {
		refused.Cause = err
	}
	return refused
}
