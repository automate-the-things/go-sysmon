package outbound

import (
	"context"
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
// No https request leaves before TLS 1.3 is certain:
//
//   - A dialer of the caller's own that makes the TLS connection itself
//     (DialTLSContext, or the older DialTLS) is kept, and the connection it
//     returns is checked before use: it must carry a TLS state, whose
//     handshake is completed first if need be, at TLS 1.3. Anything else is
//     closed unused, and the request fails with a *types.TLSVersionError or,
//     for a connection with no TLS state, a *types.TLSTransportError.
//   - A protocol registered with RegisterProtocol, on rt or by tune, is not
//     carried over.
//   - A TLSNextProto entry is handed only a connection made as above.
//
// An rt that is not an *http.Transport cannot be copied or looked into. It
// still carries plain http, but every https request through it is refused,
// unsent, with a *types.TLSTransportError. Before #181 such an rt carried
// https too; an embedder that passes one must now pass an *http.Transport.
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

	t := copyOf(base)
	t.TLSClientConfig = tlsconf.HardenClient(t.TLSClientConfig)
	if tune != nil {
		tune(t)
		// Copied again, which leaves behind any protocol tune registered, and
		// hardened again, in case tune replaced the configuration.
		t = copyOf(t)
		t.TLSClientConfig = tlsconf.HardenClient(t.TLSClientConfig)
	}
	checkDialers(t)
	return &Transport{base: t}
}

// copyOf clones t rather than building a transport, so the connection
// pooling, proxy handling and HTTP/2 the standard library sets up are kept. A
// bare &http.Transport{} silently loses all of it. A clone does not carry the
// protocols registered on t.
func copyOf(t *http.Transport) *http.Transport {
	c := t.Clone()
	if c.TLSClientConfig != nil && slices.Contains(c.TLSClientConfig.NextProtos, "h2") {
		// net/http offers h2 on t by writing it into t's TLS configuration, and
		// then takes that configuration in the copy as a reason not to speak it.
		// The copy would agree to HTTP/2 and read the answer as HTTP/1.1.
		c.ForceAttemptHTTP2 = true
	}
	return c
}

// checkDialers makes every TLS connection t is given by a dialer of the
// caller's own, or hands to a TLSNextProto entry, one checked to be TLS 1.3.
func checkDialers(t *http.Transport) {
	dial := t.DialTLSContext
	//nolint:staticcheck // SA1019: the deprecated dialer is still used by net/http, so it is a way round the check too.
	if old := t.DialTLS; dial == nil && old != nil {
		dial = func(_ context.Context, network, addr string) (net.Conn, error) { return old(network, addr) }
	}
	t.DialTLS = nil //nolint:staticcheck // SA1019: replaced by the checked DialTLSContext below.
	if dial != nil {
		t.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dial(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if err := atTLS13(ctx, conn, addr); err != nil {
				return nil, errors.Join(err, conn.Close())
			}
			return conn, nil
		}
	}
	for proto, next := range t.TLSNextProto {
		t.TLSNextProto[proto] = func(authority string, c *tls.Conn) http.RoundTripper {
			if c.ConnectionState().Version < tls.VersionTLS13 {
				return refused{&types.TLSVersionError{Peer: authority, Cause: c.Close()}}
			}
			return next(authority, c)
		}
	}
}

// atTLS13 reports why conn, from a dialer of the caller's own, may not carry an
// https request, or nil when it is TLS 1.3.
func atTLS13(ctx context.Context, conn net.Conn, addr string) error {
	tc, ok := conn.(interface{ ConnectionState() tls.ConnectionState })
	if !ok {
		return &types.TLSTransportError{Peer: addr, Reason: "the dialer's connection carries no TLS state"}
	}
	if h, ok := conn.(interface{ HandshakeContext(context.Context) error }); ok {
		if err := h.HandshakeContext(ctx); err != nil {
			return err
		}
	}
	if state := tc.ConnectionState(); !state.HandshakeComplete || state.Version < tls.VersionTLS13 {
		return &types.TLSVersionError{Peer: addr}
	}
	return nil
}

// refused is a RoundTripper that sends nothing and answers with err.
type refused struct{ err error }

func (r refused) RoundTrip(*http.Request) (*http.Response, error) { return nil, r.err }

// Base returns the RoundTripper t sends through: a copy of its own
// *http.Transport, so that changing it changes nothing, or the one NewTransport
// was given when that is another type.
func (t *Transport) Base() http.RoundTripper {
	if own, ok := t.base.(*http.Transport); ok {
		return own.Clone()
	}
	return t.base
}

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
	if _, ok := t.base.(*http.Transport); !ok {
		return nil, &types.TLSTransportError{Peer: req.URL.Host, Reason: "the transport is not an *http.Transport"}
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

	// An https answer that brings no TLS state, or a lower version, is refused
	// as well, should anything above have let one through.
	if resp.TLS == nil || resp.TLS.Version < tls.VersionTLS13 {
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
