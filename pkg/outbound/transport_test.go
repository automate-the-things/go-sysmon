package outbound

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

// tlsServer starts an https server that answers 200 with its configuration
// adjusted by set.
func tlsServer(t *testing.T, set func(*httptest.Server)) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = &tls.Config{}
	set(srv)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// withoutTLS13 is a server that speaks TLS 1.2 at most.
func withoutTLS13(srv *httptest.Server) {
	srv.TLS.MaxVersion = tls.VersionTLS12 //tlscheck:allow the server every client must refuse
}

// get sends one request and returns the answer with its body closed.
func get(t *testing.T, c *http.Client, target string) (*http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if err := resp.Body.Close(); err != nil {
		t.Errorf("close body: %v", err)
	}
	return resp, nil
}

func wantVersionError(t *testing.T, err error, peer string) {
	t.Helper()
	var version *types.TLSVersionError
	if !errors.As(err, &version) {
		t.Fatalf("error = %T (%v), want *types.TLSVersionError", err, err)
	}
	if version.Peer != peer {
		t.Errorf("TLSVersionError.Peer = %q, want %q", version.Peer, peer)
	}
}

// Every constructor's client refuses a server that has no TLS 1.3, and names
// it.
func TestTransport_NamesAServerWithoutTLS13(t *testing.T) {
	srv := tlsServer(t, withoutTLS13)
	verifying, err := NewTLSClient(0, TLS{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("NewTLSClient() error = %v", err)
	}
	for name, c := range map[string]*http.Client{
		"NewClient":     NewClient(0),
		"NewTLSClient":  verifying,
		"NewSelfClient": NewSelfClient(),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := get(t, c, srv.URL)
			wantVersionError(t, err, srv.Listener.Addr().String())
		})
	}
}

// Not every server ends the handshake with the alert the standard asks for.
func TestTransport_RecognisesEachRefusal(t *testing.T) {
	const alertRecord, handshakeRecord = 21, 22
	// A TLS 1.2 ServerHello: version 3.3, a random, no session, cipher suite
	// ECDHE_RSA_WITH_AES_128_GCM_SHA256, no compression, no extensions.
	hello := append([]byte{handshakeRecord, 3, 3, 0, 42, 2, 0, 0, 38, 3, 3}, make([]byte, 32)...)
	hello = append(hello, 0, 0xc0, 0x2f, 0)

	for name, tc := range map[string]struct {
		answer  []byte
		version bool
	}{
		"protocol_version":         {[]byte{alertRecord, 3, 3, 0, 2, 2, 70}, true},
		"handshake_failure":        {[]byte{alertRecord, 3, 3, 0, 2, 2, 40}, true},
		"a TLS 1.2 server hello":   {hello, true},
		"internal_error":           {[]byte{alertRecord, 3, 3, 0, 2, 2, 80}, false},
		"something other than TLS": {[]byte("HTTP/1.0 400 Bad Request\r\n\r\n"), false},
	} {
		t.Run(name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("listen: %v", err)
			}
			served := make(chan error, 1)
			go func() { served <- answerOnce(ln, tc.answer) }()

			_, err = get(t, NewSelfClient(), "https://"+ln.Addr().String())
			if tc.version {
				wantVersionError(t, err, ln.Addr().String())
			} else {
				var version *types.TLSVersionError
				if err == nil || errors.As(err, &version) {
					t.Errorf("error = %v, want a failure that is not about the version", err)
				}
			}
			if err := errors.Join(<-served, ln.Close()); err != nil {
				t.Errorf("stand-in server: %v", err)
			}
		})
	}
}

// answerOnce reads one record from the first connection, answers it, and waits
// for the client to hang up.
func answerOnce(ln net.Listener, answer []byte) error {
	conn, err := ln.Accept()
	if err != nil {
		return err
	}
	head := make([]byte, 5)
	if _, err := io.ReadFull(conn, head); err != nil {
		return errors.Join(err, conn.Close())
	}
	if _, err := io.CopyN(io.Discard, conn, int64(head[3])<<8+int64(head[4])); err != nil {
		return errors.Join(err, conn.Close())
	}
	_, err = conn.Write(answer)
	if _, drain := io.Copy(io.Discard, conn); drain != nil && err == nil {
		// A reset is one of the ways a client that has given up hangs up.
		var op *net.OpError
		if !errors.As(drain, &op) {
			err = drain
		}
	}
	return errors.Join(err, conn.Close())
}

// An https proxy is a TLS peer too, and it is the one to name.
func TestTransport_NamesTheProxy(t *testing.T) {
	proxy := tlsServer(t, withoutTLS13)
	at, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatalf("parse %s: %v", proxy.URL, err)
	}
	c := &http.Client{Transport: NewTransport(&http.Transport{Proxy: http.ProxyURL(at)}, nil)}
	_, err = get(t, c, "https://peer.example/")
	wantVersionError(t, err, "the proxy for peer.example")
}

// counted starts a server that counts the requests its handler receives: an
// https one speaking TLS 1.2 at most, or a plain http one.
func counted(t *testing.T, secure bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var got atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		got.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	if !secure {
		srv.Start()
		return srv, &got
	}
	srv.TLS = &tls.Config{}
	withoutTLS13(srv)
	srv.StartTLS()
	return srv, &got
}

// A dialer or a RoundTripper of the caller's own is out of the TLS
// configuration's reach. No https request may leave through one before TLS 1.3
// is certain: the connection a dialer returns is checked before use, and a
// RoundTripper that cannot be looked into is refused outright.
func TestTransport_SendsNothingBeforeTLS13IsCertain(t *testing.T) {
	old, oldGot := counted(t, true)
	plain, plainGot := counted(t, false)
	dialTLS := func(_ context.Context, network, addr string) (net.Conn, error) {
		return tls.Dial(network, addr, &tls.Config{InsecureSkipVerify: true})
	}
	unfinished := func(_ context.Context, network, addr string) (net.Conn, error) {
		conn, err := net.Dial(network, addr)
		if err != nil {
			return nil, err
		}
		return tls.Client(conn, &tls.Config{InsecureSkipVerify: true}), nil
	}
	plainDial := func(_ context.Context, network, addr string) (net.Conn, error) {
		return net.Dial(network, addr)
	}
	failing := func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no route")
	}
	plainAddr := plain.Listener.Addr().String()
	for name, tc := range map[string]struct {
		rt      http.RoundTripper
		target  string
		got     *atomic.Int32
		version bool // a TLSVersionError rather than a TLSTransportError
	}{
		"own DialTLSContext":           {&http.Transport{DialTLSContext: dialTLS}, old.URL, oldGot, true},
		"own DialTLS":                  {&http.Transport{DialTLS: func(n, a string) (net.Conn, error) { return dialTLS(t.Context(), n, a) }}, old.URL, oldGot, true}, //nolint:staticcheck // SA1019: the deprecated dialer is a way round the check too
		"a handshake not yet made":     {&http.Transport{DialTLSContext: unfinished}, old.URL, oldGot, true},
		"a connection without TLS":     {&http.Transport{DialTLSContext: plainDial}, "https://" + plainAddr, plainGot, false},
		"another RoundTripper":         {roundTripper{old.Client().Transport}, old.URL, oldGot, false},
		"a RoundTripper to plain":      {roundTripper{plainTransport{}}, "https://" + plainAddr, plainGot, false},
		"tuned to a dialer of its own": {nil, old.URL, oldGot, true},
	} {
		t.Run(name, func(t *testing.T) {
			var tr *Transport
			if tc.rt == nil {
				tr = NewTransport(&http.Transport{}, func(h *http.Transport) { h.DialTLSContext = dialTLS })
			} else {
				tr = NewTransport(tc.rt, nil)
			}
			before := tc.got.Load()
			_, err := get(t, &http.Client{Transport: tr}, tc.target)
			peer := strings.TrimPrefix(tc.target, "https://")
			if tc.version {
				wantVersionError(t, err, peer)
			} else {
				var unchecked *types.TLSTransportError
				if !errors.As(err, &unchecked) || unchecked.Peer != peer {
					t.Errorf("error = %v, want a *types.TLSTransportError naming %s", err, peer)
				}
			}
			if n := tc.got.Load() - before; n != 0 {
				t.Errorf("the server's handler received %d requests, want none", n)
			}
		})
	}

	// A dialer's own failure is passed on as it is.
	_, err := get(t, &http.Client{Transport: NewTransport(&http.Transport{DialTLSContext: failing}, nil)}, old.URL)
	var unchecked *types.TLSTransportError
	var version *types.TLSVersionError
	if err == nil || errors.As(err, &unchecked) || errors.As(err, &version) {
		t.Errorf("a failing dialer: error = %v, want its own error", err)
	}

	// Plain http goes through any of them, as before.
	for name, rt := range map[string]http.RoundTripper{
		"own dialer":           &http.Transport{DialTLSContext: dialTLS},
		"another RoundTripper": roundTripper{plain.Client().Transport},
	} {
		if _, err := get(t, &http.Client{Transport: NewTransport(rt, nil)}, plain.URL); err != nil {
			t.Errorf("%s: plain http error = %v, want none", name, err)
		}
	}
}

// wrapped is a connection of the caller's own round a *tls.Conn, with all of its
// methods.
type wrapped struct{ *tls.Conn }

// A dialer may return a *tls.Conn or a type that wraps one. net/http reads the
// TLS state of either through its ConnectionState method, so both carry the
// request at TLS 1.3, and the answer on a reused connection brings the state
// too.
func TestTransport_KeepsADialersTLS13Connection(t *testing.T) {
	for name, wrap := range map[string]func(*tls.Conn) net.Conn{
		"a *tls.Conn":           func(c *tls.Conn) net.Conn { return c },
		"a type that wraps one": func(c *tls.Conn) net.Conn { return wrapped{c} },
	} {
		t.Run(name, func(t *testing.T) {
			var dials atomic.Int32
			srv := tlsServer(t, func(*httptest.Server) {})
			c := &http.Client{Transport: NewTransport(&http.Transport{
				DialTLSContext: func(_ context.Context, network, addr string) (net.Conn, error) {
					dials.Add(1)
					conn, err := tls.Dial(network, addr, &tls.Config{InsecureSkipVerify: true})
					if err != nil {
						return nil, err
					}
					return wrap(conn), nil
				},
			}, nil)}
			defer c.CloseIdleConnections()
			for i := range 2 {
				resp, err := get(t, c, srv.URL)
				if err != nil {
					t.Fatalf("request %d: error = %v, want none", i+1, err)
				}
				if resp.TLS == nil || resp.TLS.Version != tls.VersionTLS13 {
					t.Errorf("request %d: TLS state = %+v, want TLS 1.3", i+1, resp.TLS)
				}
			}
			if n := dials.Load(); n != 1 {
				t.Errorf("two requests dialled %d connections, want 1 reused", n)
			}
		})
	}
}

// plainTransport sends https requests as plain http, as a RoundTripper of the
// caller's own may.
type plainTransport struct{}

func (plainTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.URL.Scheme = "http"
	return http.DefaultTransport.RoundTrip(out)
}

// A registered protocol and a TLSNextProto entry are ways round the dial too.
// A protocol registered on the transport given, or by tune, is not carried
// over, and the connection handed to a TLSNextProto entry is TLS 1.3.
func TestTransport_LeavesNoWayRoundTheCheck(t *testing.T) {
	old, oldGot := counted(t, true)
	var took atomic.Int32
	taker := takeOver{&took}

	given := &http.Transport{}
	given.RegisterProtocol("https", taker)
	for name, tr := range map[string]*Transport{
		"registered on the transport given": NewTransport(given, nil),
		"registered by tune":                NewTransport(&http.Transport{}, func(h *http.Transport) { h.RegisterProtocol("https", taker) }),
	} {
		_, err := get(t, &http.Client{Transport: tr}, old.URL)
		wantVersionError(t, err, old.Listener.Addr().String())
		if took.Load() != 0 || oldGot.Load() != 0 {
			t.Errorf("%s: the registered protocol took %d requests and the server %d, want none", name, took.Load(), oldGot.Load())
		}
	}

	// Base is a copy: a dialer set on it later changes nothing.
	tr := NewTransport(&http.Transport{}, nil)
	tr.Base().(*http.Transport).DialTLSContext = func(_ context.Context, network, addr string) (net.Conn, error) {
		return tls.Dial(network, addr, &tls.Config{InsecureSkipVerify: true})
	}
	_, err := get(t, &http.Client{Transport: tr}, old.URL)
	wantVersionError(t, err, old.Listener.Addr().String())
	if oldGot.Load() != 0 {
		t.Errorf("a dialer set on Base(): the server received %d requests, want none", oldGot.Load())
	}

	// A TLSNextProto entry is handed only a TLS 1.3 connection.
	srv := tlsServer(t, func(srv *httptest.Server) { srv.EnableHTTP2 = true })
	var versions []uint16
	var mu sync.Mutex
	next := &http.Transport{
		ForceAttemptHTTP2: true,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h2"}},
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{
			"h2": func(_ string, c *tls.Conn) http.RoundTripper {
				mu.Lock()
				versions = append(versions, c.ConnectionState().Version)
				mu.Unlock()
				return takeOver{&took}
			},
		},
	}
	// The entry's answer brings no TLS state, and is refused for it.
	_, err = get(t, &http.Client{Transport: NewTransport(next, nil)}, srv.URL)
	wantVersionError(t, err, srv.Listener.Addr().String())
	mu.Lock()
	defer mu.Unlock()
	if len(versions) != 1 || versions[0] != tls.VersionTLS13 {
		t.Errorf("the TLSNextProto entry was handed %v, want one TLS 1.3 connection", versions)
	}
}

// takeOver is a protocol that takes every request it is given.
type takeOver struct{ n *atomic.Int32 }

func (o takeOver) RoundTrip(*http.Request) (*http.Response, error) {
	o.n.Add(1)
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

// roundTripper hides the type of the transport inside it.
type roundTripper struct{ http.RoundTripper }

func TestTransport_LeavesTheGivenTransportAlone(t *testing.T) {
	srv := tlsServer(t, func(srv *httptest.Server) { srv.EnableHTTP2 = true })
	given := srv.Client().Transport.(*http.Transport)
	cfg := given.TLSClientConfig
	before := cfg.MinVersion

	first := NewTransport(given, nil)
	again := NewTransport(first, func(tr *http.Transport) { tr.MaxIdleConns = 7 })
	for name, tr := range map[string]*Transport{"once": first, "twice": again} {
		base, ok := tr.Base().(*http.Transport)
		if !ok || base == given {
			t.Fatalf("%s: Base() = %T %p, want a copy of the *http.Transport given", name, tr.Base(), base)
		}
		c := &http.Client{Transport: tr}
		resp, err := get(t, c, srv.URL)
		if err != nil {
			t.Fatalf("%s: get error = %v", name, err)
		}
		if resp.TLS.Version != tls.VersionTLS13 {
			t.Errorf("%s: version = %s, want TLS 1.3", name, tls.VersionName(resp.TLS.Version))
		}
		c.CloseIdleConnections()
	}
	if given.TLSClientConfig != cfg || cfg.MinVersion != before {
		t.Error("the given transport's TLS configuration was changed")
	}
	if base := again.Base().(*http.Transport); base.MaxIdleConns != 7 {
		t.Errorf("MaxIdleConns = %d, want what tune set", base.MaxIdleConns)
	}
	(&Transport{base: roundTripper{given}}).CloseIdleConnections()
}

// A copied transport must still speak the HTTP/2 it offers.
func TestTransport_KeepsHTTP2(t *testing.T) {
	srv := tlsServer(t, func(srv *httptest.Server) { srv.EnableHTTP2 = true })
	tr := NewTransport(&http.Transport{}, func(tr *http.Transport) {
		tr.TLSClientConfig.InsecureSkipVerify = true
	})
	resp, err := get(t, &http.Client{Transport: tr}, srv.URL)
	if err != nil {
		t.Fatalf("get error = %v", err)
	}
	if resp.ProtoMajor != 2 {
		t.Errorf("protocol = %s, want HTTP/2", resp.Proto)
	}
	// The caller sees its own request, not the traced copy that was sent.
	if resp.Request == nil || resp.Request.URL.String() != srv.URL {
		t.Errorf("Response.Request = %+v, want the request that was made", resp.Request)
	}
}

func TestNewSelfClient_OpensAConnectionPerRequest(t *testing.T) {
	var opened int
	srv := tlsServer(t, func(srv *httptest.Server) {
		srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
			if s == http.StateNew {
				opened++
			}
		}
	})
	c := NewSelfClient()
	for range 2 {
		if _, err := get(t, c, srv.URL); err != nil {
			t.Fatalf("get error = %v; the certificate must not be verified", err)
		}
	}
	srv.Close()
	if opened != 2 {
		t.Errorf("2 requests opened %d connections, want 2", opened)
	}
}

// A replaced http.DefaultTransport cannot carry the settings, and going on
// would drop them silently.
func TestNewTLSClient_RefusesAReplacedDefaultTransport(t *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = roundTripper{original}
	defer func() { http.DefaultTransport = original }()

	c, err := NewTLSClient(0, TLS{InsecureSkipVerify: true})
	var want *types.TLSConfigError
	if c != nil || !errors.As(err, &want) {
		t.Errorf("NewTLSClient() = %v, %v; want a *types.TLSConfigError", c, err)
	}
}
