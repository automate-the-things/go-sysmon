package tlsconf

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

// deadline bounds one connection. Nothing here waits for it; it turns a hang
// into a failure.
const deadline = 10 * time.Second

// issue mints a self-signed certificate for localhost, usable at either end.
// Each one is its own authority, named cn.
func issue(t *testing.T, cn string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

// outcome is how one connection ended at each end.
type outcome struct {
	server, client error
	state          tls.ConnectionState
	clientAddr     string
}

// tcpPair returns the two ends of one loopback connection.
func tcpPair(t *testing.T) (server, client net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() {
		if err := ln.Close(); err != nil {
			t.Errorf("close listener: %v", err)
		}
	}()
	if client, err = net.DialTimeout("tcp", ln.Addr().String(), deadline); err != nil {
		t.Fatalf("dial: %v", err)
	}
	if server, err = ln.Accept(); err != nil {
		t.Fatalf("accept: %v", err)
	}
	for _, c := range []net.Conn{server, client} {
		if err := c.SetDeadline(time.Now().Add(deadline)); err != nil {
			t.Fatalf("set deadline: %v", err)
		}
		t.Cleanup(func() {
			if err := c.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				t.Errorf("close connection: %v", err)
			}
		})
	}
	return server, client
}

// connect runs one handshake between the two configurations. The server sends a
// byte once it is done and the client reads it, so the client has seen
// everything the server sends after a handshake, session tickets included.
func connect(t *testing.T, server, client *tls.Config) outcome {
	t.Helper()
	serverConn, clientConn := tcpPair(t)
	out := outcome{clientAddr: clientConn.LocalAddr().String()}

	done := make(chan error, 1)
	go func() {
		s := tls.Server(serverConn, server)
		_, err := s.Write([]byte{1})
		done <- err
	}()
	c := tls.Client(clientConn, client)
	_, out.client = io.ReadFull(c, make([]byte, 1))
	out.state = c.ConnectionState()
	// A client that stopped of its own accord leaves the server waiting.
	if err := clientConn.Close(); err != nil {
		t.Errorf("close client: %v", err)
	}
	out.server = <-done
	return out
}

func mustServer(t *testing.T, o ServerOptions) *tls.Config {
	t.Helper()
	cfg, err := Server(o)
	if err != nil {
		t.Fatalf("Server() error = %v", err)
	}
	return cfg
}

// everyWay returns a listener's configuration built each way it can be
// supplied. set adjusts the one that ends up serving the connection.
func everyWay(t *testing.T, cert tls.Certificate, set func(*tls.Config)) map[string]*tls.Config {
	t.Helper()
	build := func() *tls.Config {
		c := &tls.Config{Certificates: []tls.Certificate{cert}}
		set(c)
		return c
	}
	hook := func(*tls.ClientHelloInfo) (*tls.Config, error) { return build(), nil }
	return map[string]*tls.Config{
		"Config":        mustServer(t, ServerOptions{Config: build()}),
		"option's hook": mustServer(t, ServerOptions{Certificates: []tls.Certificate{cert}, GetConfigForClient: hook}),
		"Config's hook": mustServer(t, ServerOptions{Config: &tls.Config{
			Certificates: []tls.Certificate{cert}, GetConfigForClient: hook,
		}}),
	}
}

// A client offering at most TLS 1.2 is refused however the configuration
// arrived, even one that names a lower MinVersion, and is told the reason.
func TestServer_RefusesAClientWithoutTLS13(t *testing.T) {
	cert, roots := issue(t, "server")
	//tlscheck:allow an embedder's lower floor, which must be raised
	lower := func(c *tls.Config) { c.MinVersion = tls.VersionTLS12 }
	for name, server := range everyWay(t, cert, lower) {
		t.Run(name, func(t *testing.T) {
			got := connect(t, server, &tls.Config{
				RootCAs: roots, ServerName: "localhost",
				MaxVersion: tls.VersionTLS12, //tlscheck:allow the client the server must refuse
			})
			var refused *types.TLSVersionError
			if !errors.As(got.server, &refused) {
				t.Fatalf("server error = %T (%v), want *types.TLSVersionError", got.server, got.server)
			}
			if refused.Peer != got.clientAddr {
				t.Errorf("TLSVersionError.Peer = %q, want the client's address %q", refused.Peer, got.clientAddr)
			}
			var op *net.OpError
			if !errors.As(got.client, &op) || op.Err.Error() != tls.AlertError(70).Error() {
				t.Errorf("client error = %v, want the protocol_version alert", got.client)
			}

			client := HardenClient(&tls.Config{RootCAs: roots, ServerName: "localhost"})
			if ok := connect(t, server, client); ok.client != nil || ok.state.Version != tls.VersionTLS13 {
				t.Errorf("TLS 1.3 client: error = %v, version = %s", ok.client, tls.VersionName(ok.state.Version))
			}
		})
	}
}

// A client that is gone before the alert can be written is still refused with
// the same type, and the write failure is kept.
func TestServer_RefusalKeepsAFailedAlert(t *testing.T) {
	cert, _ := issue(t, "server")
	cfg := mustServer(t, ServerOptions{Certificates: []tls.Certificate{cert}})
	conn, _ := tcpPair(t)
	if err := conn.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	//tlscheck:allow the hello of a client that must be refused
	_, err := cfg.GetConfigForClient(&tls.ClientHelloInfo{Conn: conn, SupportedVersions: []uint16{tls.VersionTLS12}})
	var refused *types.TLSVersionError
	if !errors.As(err, &refused) || !errors.Is(err, net.ErrClosed) {
		t.Errorf("error = %v, want a TLSVersionError wrapping net.ErrClosed", err)
	}
}

func TestServer_RefusesACapBelowTLS13(t *testing.T) {
	cert, roots := issue(t, "server")
	capped := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MaxVersion:   tls.VersionTLS12, //tlscheck:allow the cap that must be refused
	}

	var want *types.TLSConfigError
	if cfg, err := Server(ServerOptions{Config: capped}); cfg != nil || !errors.As(err, &want) {
		t.Errorf("Server(capped) = %v, %v; want a *types.TLSConfigError", cfg, err)
	}

	server := mustServer(t, ServerOptions{
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) { return capped, nil },
	})
	got := connect(t, server, HardenClient(&tls.Config{RootCAs: roots, ServerName: "localhost"}))
	if want = nil; !errors.As(got.server, &want) {
		t.Errorf("handshake error = %v, want a *types.TLSConfigError", got.server)
	}
}

// What a hook declines or fails to resolve is passed on, and what it returns is
// copied rather than written to.
func TestServer_HookResults(t *testing.T) {
	cert, roots := issue(t, "server")
	client := HardenClient(&tls.Config{RootCAs: roots, ServerName: "localhost"})
	certs := []tls.Certificate{cert}

	t.Run("nil serves the base configuration", func(t *testing.T) {
		server := mustServer(t, ServerOptions{Certificates: certs,
			GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) { return nil, nil }})
		if got := connect(t, server, client); got.client != nil {
			t.Errorf("client error = %v", got.client)
		}
	})
	t.Run("an error ends the handshake", func(t *testing.T) {
		server := mustServer(t, ServerOptions{Certificates: certs,
			GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) { return nil, io.ErrNoProgress }})
		if got := connect(t, server, client); !errors.Is(got.server, io.ErrNoProgress) {
			t.Errorf("server error = %v, want the hook's", got.server)
		}
	})
	t.Run("the result is not changed", func(t *testing.T) {
		own := &tls.Config{Certificates: certs, ClientAuth: tls.RequestClientCert}
		server := mustServer(t, ServerOptions{
			GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) { return own, nil }})
		if got := connect(t, server, client); got.client != nil {
			t.Fatalf("client error = %v", got.client)
		}
		if own.MinVersion != 0 || own.SessionTicketsDisabled || own.GetConfigForClient != nil {
			t.Errorf("the hook's configuration was written to: %+v", own)
		}
	})
}

// A returning client resumes its session, unless the listener checks a client
// certificate: then the handshake is a full one and the certificate is seen
// again.
func TestServer_ResumesNoSessionWithAClientCertificate(t *testing.T) {
	cert, roots := issue(t, "server")
	clientCert, clientCAs := issue(t, "client")

	resumes := func(t *testing.T, server *tls.Config) bool {
		t.Helper()
		client := &tls.Config{
			RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS13,
			Certificates:       []tls.Certificate{clientCert},
			ClientSessionCache: tls.NewLRUClientSessionCache(1),
		}
		if first := connect(t, server, client); first.client != nil || first.server != nil {
			t.Fatalf("first connection: client %v, server %v", first.client, first.server)
		}
		second := connect(t, server, client)
		if second.client != nil || second.server != nil {
			t.Fatalf("second connection: client %v, server %v", second.client, second.server)
		}
		return second.state.DidResume
	}

	for name, server := range everyWay(t, cert, func(c *tls.Config) {
		c.ClientAuth, c.ClientCAs = tls.RequireAndVerifyClientCert, clientCAs
	}) {
		t.Run(name+" with client certificates", func(t *testing.T) {
			if resumes(t, server) {
				t.Error("the second connection resumed a session, so its certificate was not checked")
			}
		})
	}
	// The control: without it the check above would hold for a client that never
	// resumes anything.
	for name, server := range everyWay(t, cert, func(*tls.Config) {}) {
		t.Run(name+" without", func(t *testing.T) {
			if !resumes(t, server) {
				t.Error("the second connection did not resume")
			}
		})
	}
}

// ticketState keeps the session state a client was given.
type ticketState struct{ state *tls.SessionState }

func (*ticketState) Get(string) (*tls.ClientSessionState, bool) { return nil, false }

func (s *ticketState) Put(_ string, cs *tls.ClientSessionState) {
	if cs == nil {
		return
	}
	if _, state, err := cs.ResumptionState(); err == nil {
		s.state = state
	}
}

// Early data is refused twice over: no ticket offers it, and a client that
// sends it unasked is cut off.
func TestServer_RefusesEarlyData(t *testing.T) {
	cert, roots := issue(t, "server")
	server := mustServer(t, ServerOptions{Certificates: []tls.Certificate{cert}})

	t.Run("no ticket offers it", func(t *testing.T) {
		var cache ticketState
		got := connect(t, server, &tls.Config{
			RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS13, ClientSessionCache: &cache,
		})
		if got.client != nil || cache.state == nil {
			t.Fatalf("client error = %v, ticket = %v; want a session ticket", got.client, cache.state)
		}
		if cache.state.EarlyData {
			t.Error("the session ticket permits early data")
		}
	})

	t.Run("a hello that announces it", func(t *testing.T) {
		serverConn, clientConn := tcpPair(t)
		if _, err := clientConn.Write(withEarlyData(t, recordHello(t))); err != nil {
			t.Fatalf("write hello: %v", err)
		}
		if err := tls.Server(serverConn, server).Handshake(); err == nil {
			t.Fatal("the server completed a handshake that announced early data")
		}
		alert := make([]byte, 7)
		if _, err := io.ReadFull(clientConn, alert); err != nil {
			t.Fatalf("read alert: %v", err)
		}
		const recordAlert, fatal, unsupportedExtension = 21, 2, 110
		if alert[0] != recordAlert || alert[5] != fatal || alert[6] != unsupportedExtension {
			t.Errorf("answer = % x, want a fatal unsupported_extension alert", alert)
		}
	})

	t.Run("the same hello without it", func(t *testing.T) {
		serverConn, clientConn := tcpPair(t)
		if _, err := clientConn.Write(recordHello(t)); err != nil {
			t.Fatalf("write hello: %v", err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			// Ends when the client closes; only the first answer matters here.
			if err := tls.Server(serverConn, server).Handshake(); err == nil {
				t.Error("the handshake completed without the client's half")
			}
		}()
		first := make([]byte, 1)
		if _, err := io.ReadFull(clientConn, first); err != nil {
			t.Fatalf("read answer: %v", err)
		}
		const recordHandshake = 22
		if first[0] != recordHandshake {
			t.Errorf("answer is record type %d, want a handshake record", first[0])
		}
		if err := clientConn.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
		<-done
	})
}

// recorder is a connection that keeps the first thing written to it.
type recorder struct {
	net.Conn
	wrote []byte
}

func (r *recorder) Write(b []byte) (int, error) {
	r.wrote = append(r.wrote, b...)
	return 0, io.ErrClosedPipe
}

// recordHello returns the record holding the hello this package's clients send.
func recordHello(t *testing.T) []byte {
	t.Helper()
	var r recorder
	cfg := HardenClient(&tls.Config{ServerName: "localhost"})
	if err := tls.Client(&r, cfg).Handshake(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("handshake error = %v, want the recorder's", err)
	}
	return r.wrote
}

// withEarlyData appends an empty early_data extension (type 42) to the hello in
// record and corrects the three lengths around it.
func withEarlyData(t *testing.T, record []byte) []byte {
	t.Helper()
	const recordHeader, handshakeHeader, versionAndRandom = 5, 4, 2 + 32
	at := recordHeader + handshakeHeader + versionAndRandom
	at += 1 + int(record[at])                        // session id
	at += 2 + int(record[at])<<8 + int(record[at+1]) // cipher suites
	at += 1 + int(record[at])                        // compression methods
	if n := int(record[at])<<8 + int(record[at+1]); at+2+n != len(record) {
		t.Fatalf("extensions of %d bytes at %d do not end the %d-byte record", n, at, len(record))
	}

	out := append(append([]byte{}, record...), 0, 42, 0, 0)
	grow := func(i int) {
		n := int(out[i])<<8 + int(out[i+1]) + 4
		out[i], out[i+1] = byte(n>>8), byte(n)
	}
	grow(3)                // record length
	grow(recordHeader + 2) // low two of the handshake length's three bytes
	grow(at)               // extensions length
	return out
}

func hybrid(id tls.CurveID) bool {
	return id == tls.X25519MLKEM768 || id == tls.SecP256r1MLKEM768 || id == tls.SecP384r1MLKEM1024
}

// The groups are the standard library's, so this is what notices if an upgrade
// or a FIPS build stops offering the hybrid ones first.
func TestClient_OffersHybridGroupsFirst(t *testing.T) {
	cert, roots := issue(t, "server")
	var offered []tls.CurveID
	server := mustServer(t, ServerOptions{Certificates: []tls.Certificate{cert},
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			offered = hello.SupportedCurves
			return nil, nil
		}})
	got := connect(t, server, HardenClient(&tls.Config{RootCAs: roots, ServerName: "localhost"}))
	if got.client != nil {
		t.Fatalf("client error = %v", got.client)
	}
	if len(offered) == 0 || !hybrid(offered[0]) {
		t.Fatalf("groups offered = %v, want a hybrid group first", offered)
	}
	classical := false
	for _, id := range offered {
		if hybrid(id) && classical {
			t.Errorf("groups offered = %v, want every hybrid group before the others", offered)
			break
		}
		classical = classical || !hybrid(id)
	}
	if !hybrid(got.state.CurveID) {
		t.Errorf("group agreed = %v, want a hybrid one", got.state.CurveID)
	}
}

func TestClient_RefusesAServerWithoutTLS13(t *testing.T) {
	cert, roots := issue(t, "server")
	server := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MaxVersion:   tls.VersionTLS12, //tlscheck:allow the server every client must refuse
	}
	// A caller's own configuration that asks for less gets no less.
	for name, client := range map[string]*tls.Config{
		"Client": Client(ClientOptions{RootCAs: roots, InsecureSkipVerify: true}),
		"HardenClient": HardenClient(&tls.Config{
			RootCAs: roots, ServerName: "localhost",
			MinVersion: tls.VersionTLS12, //tlscheck:allow a floor that must be raised
			MaxVersion: tls.VersionTLS12, //tlscheck:allow a cap that must be dropped
		}),
	} {
		t.Run(name, func(t *testing.T) {
			got := connect(t, server, client)
			var op *net.OpError
			if !errors.As(got.client, &op) || op.Err.Error() != tls.AlertError(70).Error() {
				t.Errorf("client error = %v at %s, want the protocol_version alert",
					got.client, tls.VersionName(got.state.Version))
			}
		})
	}
}

// A certificate the server did not ask for ends the handshake at the client.
// Left alone crypto/tls sends an empty one and a server that only requests a
// certificate serves the connection as anonymous.
func TestClient_NeverContinuesWithoutItsCertificate(t *testing.T) {
	cert, roots := issue(t, "server")
	mine, myCA := issue(t, "client")
	other, otherCA := issue(t, "somebody else")

	server := func(cas *x509.CertPool) *tls.Config {
		return mustServer(t, ServerOptions{Config: &tls.Config{
			Certificates: []tls.Certificate{cert},
			ClientAuth:   tls.VerifyClientCertIfGiven, ClientCAs: cas,
		}})
	}
	client := func(certs ...tls.Certificate) *tls.Config {
		cfg := Client(ClientOptions{RootCAs: roots, Certificates: certs})
		cfg.ServerName = "localhost"
		return cfg
	}

	if got := connect(t, server(myCA), client(mine)); got.client != nil || got.server != nil {
		t.Errorf("matching certificate: client %v, server %v", got.client, got.server)
	}
	if got := connect(t, server(myCA), client(other, mine)); got.client != nil || got.server != nil {
		t.Errorf("second of two matches: client %v, server %v", got.client, got.server)
	}

	got := connect(t, server(otherCA), client(mine))
	var unusable *types.TLSClientCertificateError
	if !errors.As(got.client, &unusable) || unusable.Cause == nil {
		t.Errorf("client error = %v, want a *types.TLSClientCertificateError with its cause", got.client)
	}
}

func TestHardenClient_KeepsTheCallbackAndRefusesAnEmptyChoice(t *testing.T) {
	cert, roots := issue(t, "server")
	mine, myCA := issue(t, "client")
	server := mustServer(t, ServerOptions{Config: &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.VerifyClientCertIfGiven, ClientCAs: myCA,
	}})
	client := func(choose func(*tls.CertificateRequestInfo) (*tls.Certificate, error)) *tls.Config {
		return HardenClient(&tls.Config{
			RootCAs: roots, ServerName: "localhost",
			Certificates: []tls.Certificate{mine}, GetClientCertificate: choose,
		})
	}

	if got := connect(t, server, client(func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return &mine, nil
	})); got.client != nil || got.server != nil {
		t.Errorf("the callback's own certificate: client %v, server %v", got.client, got.server)
	}

	refused := errors.New("the callback's own refusal")
	got := connect(t, server, client(func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return nil, refused
	}))
	if !errors.Is(got.client, refused) {
		t.Errorf("the callback's error: client error = %v, want it kept", got.client)
	}

	for name, empty := range map[string]*tls.Certificate{"an empty certificate": {}, "no certificate": nil} {
		got := connect(t, server, client(func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return empty, nil
		}))
		var unusable *types.TLSClientCertificateError
		if !errors.As(got.client, &unusable) {
			t.Errorf("%s: client error = %v, want a *types.TLSClientCertificateError", name, got.client)
		}
		if got.client != nil && got.client.Error() == "" {
			t.Errorf("%s: the error has no text", name)
		}
	}

	// A callback with no certificates configured is the caller's own choice.
	cfg := HardenClient(&tls.Config{RootCAs: roots, ServerName: "localhost",
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &tls.Certificate{}, nil }})
	if got := connect(t, server, cfg); got.client != nil {
		t.Errorf("a callback alone: client error = %v, want the handshake to go on", got.client)
	}
}

func TestHardenClient_LeavesTheOriginalAlone(t *testing.T) {
	if got := HardenClient(nil).MinVersion; got != tls.VersionTLS13 {
		t.Errorf("HardenClient(nil).MinVersion = %s, want TLS 1.3", tls.VersionName(got))
	}

	cert, _ := issue(t, "client")
	cache := tls.NewLRUClientSessionCache(1)
	original := &tls.Config{Certificates: []tls.Certificate{cert}, ClientSessionCache: cache}
	own := HardenClient(original)
	if own.ClientSessionCache != nil || own.GetClientCertificate == nil {
		t.Errorf("HardenClient() = %+v, want no session cache and a certificate callback", own)
	}
	if original.MinVersion != 0 || original.ClientSessionCache != cache || original.GetClientCertificate != nil {
		t.Errorf("the caller's configuration was written to: %+v", original)
	}

	called := false
	original.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		called = true
		return &cert, nil
	}
	if _, err := HardenClient(original).GetClientCertificate(nil); err != nil || !called {
		t.Errorf("the caller's own callback was replaced (called %v, error %v)", called, err)
	}
}
