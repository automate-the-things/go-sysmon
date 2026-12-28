package prom

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

// TestClients_RefuseAPrometheusWithoutTLS13: neither the write nor the query
// client reaches a server that speaks TLS 1.2 at most, and both name it.
func TestClients_RefuseAPrometheusWithoutTLS13(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("a request reached the server")
	}))
	srv.TLS = &tls.Config{MaxVersion: tls.VersionTLS12} //tlscheck:allow the server both clients must refuse
	srv.StartTLS()
	defer srv.Close()

	now := time.UnixMilli(1788300000000)
	for name, send := range map[string]func() error{
		"write": func() error {
			return NewWriter(srv.URL, 5*time.Second, discardLog).Write(context.Background(), goldenSeries())
		},
		"query": func() error {
			_, err := querier(srv.URL, 5*time.Second).QueryRange(context.Background(), "up", now.Add(-time.Minute), now, time.Second)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := send()
			var version *types.TLSVersionError
			if !errors.As(err, &version) {
				t.Fatalf("error = %T (%v), want *types.TLSVersionError", err, err)
			}
			if want := srv.Listener.Addr().String(); version.Peer != want {
				t.Errorf("TLSVersionError.Peer = %q, want %q", version.Peer, want)
			}
		})
	}
}
