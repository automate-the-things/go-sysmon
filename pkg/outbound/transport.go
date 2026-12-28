package outbound

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"

	"github.com/jeremyhahn/go-sysmon/internal/tlsconf"
	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

// Transport is a RoundTripper whose every TLS connection is TLS 1.3. A server
// that does not agree to it is reported as a *types.TLSVersionError naming the
// server.
type Transport struct {
	base http.RoundTripper
}

// NewTransport returns a Transport sending through a copy of rt that offers
// TLS 1.3 only. A nil rt means http.DefaultTransport, which is copied like any
// other and never modified. tune, when not nil, adjusts the copy.
//
// An rt that is not an *http.Transport cannot be copied or configured. It is
// used as given, and so is a dialer of the caller's own that makes the TLS
// connection itself (DialTLSContext): an answer either brings over a lower
// version is refused, though the request has been sent by then.
func NewTransport(rt http.RoundTripper, tune func(*http.Transport)) *Transport {
	if own, ok := rt.(*Transport); ok {
		rt = own.base
	}
	if rt == nil {
		rt = http.DefaultTransport
	}
	base, ok := rt.(*http.Transport)
	if !ok {
		return &Transport{base: rt}
	}

	// Cloned rather than built, so the connection pooling, proxy handling and
	// HTTP/2 the standard library sets up are kept. A bare &http.Transport{}
	// silently loses all of it.
	t := base.Clone()
	if t.TLSClientConfig != nil && slices.Contains(t.TLSClientConfig.NextProtos, "h2") {
		// net/http offers h2 on rt by writing it into rt's TLS configuration, and
		// then takes that configuration in the copy as a reason not to speak it.
		// The copy would agree to HTTP/2 and read the answer as HTTP/1.1.
		t.ForceAttemptHTTP2 = true
	}
	t.TLSClientConfig = tlsconf.HardenClient(t.TLSClientConfig)
	if tune != nil {
		tune(t)
	}
	return &Transport{base: t}
}

// Base returns the RoundTripper t sends through: its own *http.Transport, or
// the one NewTransport was given when that is another type.
func (t *Transport) Base() http.RoundTripper { return t.base }

// CloseIdleConnections closes the connections that are not in use, for
// http.Client.CloseIdleConnections.
func (t *Transport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL == nil || req.URL.Scheme != "https" {
		return t.base.RoundTrip(req)
	}

	var hs handshake
	traced := req.WithContext(httptrace.WithClientTrace(req.Context(),
		&httptrace.ClientTrace{TLSHandshakeDone: hs.done}))
	resp, err := t.base.RoundTrip(traced)
	if err != nil {
		if hs.versionRefused() {
			return nil, &types.TLSVersionError{Peer: peerOf(req, err), Cause: err}
		}
		return nil, err
	}
	resp.Request = req

	if resp.TLS != nil && resp.TLS.Version < tls.VersionTLS13 {
		return nil, &types.TLSVersionError{Peer: req.URL.Host, Cause: resp.Body.Close()}
	}
	return resp, nil
}

// peerOf names the end that refused: the host asked for, or the proxy in front
// of it when the handshake that failed was with an https proxy.
func peerOf(req *http.Request, err error) string {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "proxyconnect" {
		return "the proxy for " + req.URL.Host
	}
	return req.URL.Host
}

// handshake holds how a request's TLS handshake ended. It is locked because
// net/http dials on a goroutine of its own, which can outlive the request.
type handshake struct {
	mu  sync.Mutex
	err error
}

func (h *handshake) done(_ tls.ConnectionState, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.err = err
}

// The alerts a server ends a TLS 1.3-only handshake with when it has no TLS 1.3
// to offer. protocol_version is the one RFC 8446 asks for. handshake_failure
// comes from a server too old to look past the cipher suites, finding none it
// knows.
var versionAlerts = [...]tls.AlertError{70, 40}

// selectedLowerVersion is crypto/tls's text for a server that answered a TLS
// 1.3-only hello by choosing a lower version. The package exports no type for
// it; TestTransport_NamesAServerWithoutTLS13 fails if the text changes.
const selectedLowerVersion = "server selected unsupported protocol version"

// versionRefused reports whether the handshake failed because the server does
// not speak TLS 1.3.
func (h *handshake) versionRefused() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err == nil {
		return false
	}
	var op *net.OpError
	if errors.As(h.err, &op) && op.Op == "remote error" && op.Err != nil {
		for _, alert := range versionAlerts {
			if op.Err.Error() == alert.Error() {
				return true
			}
		}
	}
	return strings.Contains(h.err.Error(), selectedLowerVersion)
}
