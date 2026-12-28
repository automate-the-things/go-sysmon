//go:build integration

package tools

import (
	"path/filepath"
	"testing"

	"github.com/jeremyhahn/go-sysmon/test/integration/harness"
)

// TestTlscheck_ThisRepositoryKeepsToTLS13 runs the check as `make check-tls`
// does.
func TestTlscheck_ThisRepositoryKeepsToTLS13(t *testing.T) {
	r := harness.Run(t, harness.Bins.Tlscheck, nil, "-root", harness.RepoRoot)

	wantExit(t, r, 0)
	wantContains(t, "stdout", r.Stdout, "Go files keep to TLS 1.3")
}

// tlsModule breaks every rule once, and uses both annotations as they are
// meant.
var tlsModule = map[string]string{
	"go.mod": "module example.com/m\n",
	"version.go": `package m

import "crypto/tls"

const old = tls.VersionTLS12
`,
	"config.go": `package m

import "crypto/tls"

var (
	literal  = &tls.Config{MinVersion: tls.VersionTLS13}
	elements = []*tls.Config{{}}
)

func serve(s interface{ ServeTLS(string) error }) error { return s.ServeTLS("") }
`,
	"setting.go": `//go:build !legacytls

package m

var flagName = "tls-min-version"

type settings struct {
	Floor string ` + "`yaml:\"min_version\"`" + `
}
`,
	"internal/tlsconf/tlsconf.go": `package tlsconf

import "crypto/tls"

func server(cfg *tls.Config, v uint16) {
	cfg.MinVersion = v
	cfg.ClientAuth = tls.RequireAnyClientCert
	cfg.CurvePreferences = nil
	cfg.SetSessionTicketKeys(nil)
	cfg.WrapSession = nil
	cfg.SessionTicketsDisabled = false
}
`,
	"client.go": `package m

import "net/http"

var client = &http.Client{}

var local = &http.Client{} //tlscheck:allow HTTP over a unix socket

var unexplained = &http.Client{} //tlscheck:allow
`,
	"client_test.go": `package m

import "crypto/tls"

var refused = &tls.Config{
	//tlscheck:allow the peer the client must refuse
	MaxVersion: tls.VersionTLS12,
}

var unannotated = &tls.Config{MaxVersion: 0x0303}
`,
}

func TestTlscheck_EveryBrokenRuleIsNamedWithItsPlace(t *testing.T) {
	r := harness.Run(t, harness.Bins.Tlscheck, nil, "-root", writeTree(t, tlsModule))

	wantExit(t, r, 1)
	for _, want := range []string{
		"version.go:5: tls.VersionTLS12 names a TLS version below 1.3",
		"config.go:6: tls.Config makes a TLS configuration",
		"config.go:6: MinVersion selects a TLS version",
		"config.go:7: an element of a literal of *tls.Config makes",
		"config.go:10: ServeTLS makes a TLS configuration",
		"setting.go:1: build tag legacytls selects a TLS version",
		`setting.go:5: "tls-min-version" selects a TLS version`,
		"setting.go:8: min_version selects a TLS version",
		"internal/tlsconf/tlsconf.go:6: MinVersion selects a TLS version",
		"internal/tlsconf/tlsconf.go:7: ClientAuth without SessionTicketsDisabled allows session resumption",
		"internal/tlsconf/tlsconf.go:8: CurvePreferences replaces the default key-exchange groups",
		"internal/tlsconf/tlsconf.go:9: SetSessionTicketKeys allows session resumption",
		"internal/tlsconf/tlsconf.go:10: WrapSession allows session resumption",
		"internal/tlsconf/tlsconf.go:11: SessionTicketsDisabled not set to true allows session resumption",
		"client.go:5: http.Client makes an HTTP client",
		"client.go:9: //tlscheck:allow is a //tlscheck:allow that gives no reason",
		"client_test.go:10: MaxVersion 0x0303 names a TLS version below 1.3",
	} {
		wantContains(t, "stderr", r.Stderr, want)
	}
}

// TestTlscheck_WhatCannotBeCheckedFails covers a file that does not parse, a
// root that is not there, one with nothing in it, and a bad command line.
func TestTlscheck_WhatCannotBeCheckedFails(t *testing.T) {
	tests := map[string]struct {
		args []string
		code int
		want string
	}{
		"a file that does not parse": {[]string{"-root", writeTree(t, map[string]string{"broken.go": "package\n"})}, 1, "broken.go"},
		"a missing root":             {[]string{"-root", filepath.Join(t.TempDir(), "absent")}, 1, "absent"},
		"no Go files":                {[]string{"-root", t.TempDir()}, 1, "no Go files under"},
		"an unknown flag":            {[]string{"-min"}, 2, "flag provided but not defined"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			r := harness.Run(t, harness.Bins.Tlscheck, nil, tt.args...)
			wantExit(t, r, tt.code)
			wantContains(t, "stderr", r.Stderr, tt.want)
		})
	}
}
