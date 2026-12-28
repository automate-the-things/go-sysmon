package main

import (
	"bytes"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

// readyServer starts a server answering /readyz with status on a random
// loopback port -- never 8080, so a pass proves the probe found the address
// rather than guessing the image's default. It returns the server's
// host:port.
func readyServer(t *testing.T, status int, useTLS bool) (*httptest.Server, string) {
	t.Helper()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
	})
	var srv *httptest.Server
	if useTLS {
		srv = httptest.NewTLSServer(h)
	} else {
		srv = httptest.NewServer(h)
	}
	t.Cleanup(srv.Close)
	return srv, srv.Listener.Addr().String()
}

// noConfig isolates a probe from the host: no SYSMON_SERVER_* variables and
// a config path that does not exist.
func noConfig(t *testing.T) string {
	t.Helper()
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "SYSMON_") {
			t.Setenv(k, "")
			if err := os.Unsetenv(k); err != nil {
				t.Fatal(err)
			}
		}
	}
	return filepath.Join(t.TempDir(), "absent.yaml")
}

func runHealthcheck(t *testing.T, args ...string) error {
	t.Helper()
	cmd := newHealthcheckCmd()
	cmd.SetArgs(args)
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&strings.Builder{})
	return cmd.Execute()
}

func TestHealthcheck_AddrFlag(t *testing.T) {
	path := noConfig(t)
	_, addr := readyServer(t, http.StatusOK, false)
	if err := runHealthcheck(t, "--config", path, "--addr", addr); err != nil {
		t.Fatalf("healthcheck --addr %s: %v", addr, err)
	}
}

func TestHealthcheck_WildcardHostProbesLoopback(t *testing.T) {
	path := noConfig(t)
	_, addr := readyServer(t, http.StatusOK, false)
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split %q: %v", addr, err)
	}
	for _, a := range []string{":" + port, "0.0.0.0:" + port} {
		if err := runHealthcheck(t, "--config", path, "--addr", a); err != nil {
			t.Errorf("healthcheck --addr %s: %v", a, err)
		}
	}
}

func TestHealthcheck_Environment(t *testing.T) {
	path := noConfig(t)
	_, addr := readyServer(t, http.StatusOK, false)
	t.Setenv("SYSMON_SERVER_ADDR", addr)
	if err := runHealthcheck(t, "--config", path); err != nil {
		t.Fatalf("healthcheck with SYSMON_SERVER_ADDR=%s: %v", addr, err)
	}
}

func TestHealthcheck_ConfigFile(t *testing.T) {
	noConfig(t)
	_, addr := readyServer(t, http.StatusOK, false)
	path := filepath.Join(t.TempDir(), "sysmon.yaml")
	if err := os.WriteFile(path, []byte("server:\n  addr: \""+addr+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runHealthcheck(t, "--config", path); err != nil {
		t.Fatalf("healthcheck with config addr %s: %v", addr, err)
	}
}

func TestHealthcheck_FlagOutranksEnvironment(t *testing.T) {
	path := noConfig(t)
	_, addr := readyServer(t, http.StatusOK, false)
	t.Setenv("SYSMON_SERVER_ADDR", closedAddr(t))
	if err := runHealthcheck(t, "--config", path, "--addr", addr); err != nil {
		t.Fatalf("healthcheck --addr %s over a dead env address: %v", addr, err)
	}
}

func TestHealthcheck_TLS(t *testing.T) {
	noConfig(t)
	_, addr := readyServer(t, http.StatusOK, true)
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	path := filepath.Join(dir, "sysmon.yaml")
	body := "server:\n  addr: \"" + addr + "\"\n  tls_cert: \"" + cert + "\"\n  tls_key: \"" + key + "\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runHealthcheck(t, "--config", path); err != nil {
		t.Fatalf("healthcheck over TLS at %s: %v", addr, err)
	}
}

// TestHealthcheck_RefusesAListenerWithoutTLS13: the probe skips the
// certificate check, never the version.
func TestHealthcheck_RefusesAListenerWithoutTLS13(t *testing.T) {
	noConfig(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the probe's request reached the listener")
	}))
	srv.TLS = &tls.Config{MaxVersion: tls.VersionTLS12} //tlscheck:allow the listener that must be refused
	srv.StartTLS()
	defer srv.Close()

	addr := srv.Listener.Addr().String()
	path := filepath.Join(t.TempDir(), "sysmon.yaml")
	body := "server:\n  addr: \"" + addr + "\"\n  tls_cert: \"cert.pem\"\n  tls_key: \"key.pem\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runHealthcheck(t, "--config", path)
	var version *types.TLSVersionError
	if !errors.As(err, &version) || version.Peer != addr {
		t.Fatalf("healthcheck error = %T (%v), want a *types.TLSVersionError naming %s", err, err, addr)
	}
}

func TestHealthcheck_NotReadyFails(t *testing.T) {
	path := noConfig(t)
	_, addr := readyServer(t, http.StatusServiceUnavailable, false)
	err := runHealthcheck(t, "--config", path, "--addr", addr)
	if err == nil {
		t.Fatal("healthcheck passed against a 503")
	}
	if msg := err.Error(); !strings.Contains(msg, "/readyz") || !strings.Contains(msg, "503") || strings.Contains(msg, "\n") {
		t.Errorf("error = %q, want one line naming the URL and the status", msg)
	}
}

// closedAddr returns a loopback address nothing listens on.
func closedAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func TestHealthcheck_ClosedPortFails(t *testing.T) {
	path := noConfig(t)
	addr := closedAddr(t)
	err := runHealthcheck(t, "--config", path, "--addr", addr)
	if err == nil {
		t.Fatalf("healthcheck passed against closed %s", addr)
	}
	if !strings.Contains(err.Error(), addr) {
		t.Errorf("error = %q, want it to name %s", err, addr)
	}
}

func TestHealthcheck_TimeoutFlag(t *testing.T) {
	path := noConfig(t)
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(block) })

	start := time.Now()
	err := runHealthcheck(t, "--config", path, "--addr", srv.Listener.Addr().String(), "--timeout", "200ms")
	if err == nil {
		t.Fatal("healthcheck passed against a server that never answered")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("healthcheck took %v, want it bounded by --timeout 200ms", took)
	}
}

func TestHealthcheck_BrokenConfigFails(t *testing.T) {
	noConfig(t)
	path := filepath.Join(t.TempDir(), "sysmon.yaml")
	if err := os.WriteFile(path, []byte("server: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runHealthcheck(t, "--config", path); err == nil {
		t.Fatal("healthcheck passed with an unparseable config file")
	}
}

func TestProbeURL(t *testing.T) {
	for _, tc := range []struct {
		addr   string
		tls    bool
		want   string
		wantOK bool
	}{
		{":8080", false, "http://127.0.0.1:8080/readyz", true},
		{"0.0.0.0:9000", false, "http://127.0.0.1:9000/readyz", true},
		{"[::]:9000", true, "https://[::1]:9000/readyz", true},
		{"192.0.2.7:9000", false, "http://192.0.2.7:9000/readyz", true},
		{"localhost:9000", false, "http://localhost:9000/readyz", true},
		{"no-port", false, "", false},
	} {
		got, err := probeURL(tc.addr, tc.tls)
		if (err == nil) != tc.wantOK || got != tc.want {
			t.Errorf("probeURL(%q, %v) = %q, %v; want %q, ok=%v", tc.addr, tc.tls, got, err, tc.want, tc.wantOK)
		}
	}
}

// serveStartWarning runs serve's start-up configuration path with the given
// --addr (none when addr is empty) and the image's SYSMON_SERVER_ADDR=:8080,
// and returns what it logged about the healthcheck.
func serveStartWarning(t *testing.T, addr string) string {
	t.Helper()
	probePath := noConfig(t)
	withServeConfig(t, "")
	t.Setenv("SYSMON_SERVER_ADDR", ":8080")

	cmd := &cobra.Command{Use: "serve"}
	cmd.Flags().StringVar(&serveAddr, "addr", serveAddr, "")
	if addr != "" {
		if err := cmd.Flags().Set("addr", addr); err != nil {
			t.Fatal(err)
		}
	}
	mgr, err := loadServeConfig(cmd)
	if err != nil {
		t.Fatalf("loadServeConfig(): %v", err)
	}

	var buf bytes.Buffer
	warnIfProbeMisses(slog.New(slog.NewTextHandler(&buf, nil)), mgr.Current(), probePath)
	return buf.String()
}

// The report's repro: the image run as `serve --addr 127.0.0.1:8081`.
func TestServeStart_WarnsWhenAddrFlagHidesTheListenerFromTheHealthcheck(t *testing.T) {
	got := serveStartWarning(t, "127.0.0.1:8081")
	for _, want := range []string{"level=WARN", "127.0.0.1:8081", ":8080", "SYSMON_SERVER_ADDR"} {
		if !strings.Contains(got, want) {
			t.Errorf("start-up log = %q, want it to contain %q", got, want)
		}
	}
	if n := strings.Count(got, "\n"); n != 1 {
		t.Errorf("start-up log has %d lines, want one warning: %q", n, got)
	}
}

func TestServeStart_NoWarningWhenTheHealthcheckFindsTheListener(t *testing.T) {
	for _, addr := range []string{"", ":8080", "0.0.0.0:8080"} {
		if got := serveStartWarning(t, addr); got != "" {
			t.Errorf("--addr %q: start-up log = %q, want no warning", addr, got)
		}
	}
}
