// Copyright (c) 2026 Jeremy Hahn
// Copyright (c) 2026 Automate The Things, LLC
//
// This file is part of go-sysmon.
//
// go-sysmon is dual-licensed:
//
// 1. GNU Affero General Public License v3.0 (AGPL-3.0)
//    See LICENSE file or visit https://www.gnu.org/licenses/agpl-3.0.html
//
// 2. Commercial License
//    Contact licensing@automatethethings.com for commercial licensing options.

package fleet

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jeremyhahn/go-sysmon/pkg/config"
	"github.com/jeremyhahn/go-sysmon/pkg/outbound"
)

// TestPollerFetch_RefusesRedirectOffTheConfiguredHost proves the policy is
// wired into the client the poller actually uses, not merely defined. A peer
// that redirects elsewhere must fail the poll rather than silently return the
// other server's snapshot as its own.
func TestPollerFetch_RefusesRedirectOffTheConfiguredHost(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"host":{"hostname":"impostor"}}`)); err != nil {
			t.Errorf("writing impostor body: %v", err)
		}
	}))
	defer elsewhere.Close()

	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+"/api/snapshot", http.StatusFound)
	}))
	defer peer.Close()

	p := &Poller{
		client: &http.Client{CheckRedirect: outbound.Check},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	cfg := config.Fleet{TimeoutMs: 2000}
	snap, err := fetchSnapshot(p, config.Peer{Name: "peer", URL: peer.URL}, cfg)
	if err == nil {
		t.Fatalf("fetch() followed the redirect and returned %+v, want it refused", snap)
	}
	var redir *outbound.RedirectError
	if !errors.As(err, &redir) {
		t.Fatalf("fetch() = %v, want an *outbound.RedirectError", err)
	}
	if snap != nil {
		t.Errorf("fetch() returned a snapshot %+v alongside the error, want nil", snap)
	}
}
