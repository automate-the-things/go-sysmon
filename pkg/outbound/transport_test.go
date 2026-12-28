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

// A dialer of the caller's own is out of the TLS configuration's reach, so the
// answer is what gets checked.
func TestTransport_RefusesAnAnswerOverALowerVersion(t *testing.T) {
	srv := tlsServer(t, withoutTLS13)
	custom := &http.Transport{DialTLSContext: func(_ context.Context, network, addr string) (net.Conn, error) {
		return tls.Dial(network, addr, &tls.Config{InsecureSkipVerify: true})
	}}
	other := srv.Client().Transport
	for name, rt := range map[string]http.RoundTripper{
		"own dialer":         custom,
		"other RoundTripper": roundTripper{other},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := get(t, &http.Client{Transport: NewTransport(rt, nil)}, srv.URL)
			wantVersionError(t, err, srv.Listener.Addr().String())
		})
	}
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
