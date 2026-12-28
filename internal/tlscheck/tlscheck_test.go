package tlscheck

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// writeTree creates files under a temporary root and returns the root.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// broken checks one file and returns "line rule" for each violation.
func broken(t *testing.T, name, body string) []string {
	t.Helper()
	_, err := Check(writeTree(t, map[string]string{name: body}))
	if err == nil {
		return nil
	}
	var v *ViolationError
	if !errors.As(err, &v) {
		t.Fatalf("Check() error = %v, want a *ViolationError", err)
	}
	var got []string
	for _, f := range v.Violations {
		if f.File != name {
			t.Errorf("violation in %q, want %q", f.File, name)
		}
		got = append(got, strconv.Itoa(f.Line)+" "+string(f.Rule))
	}
	return got
}

// Three lines, so the line after each is line 4.
const (
	tlsHeader  = "package p\nimport \"crypto/tls\"\n\n"
	httpHeader = "package p\nimport \"net/http\"\n\n"
)

func TestCheck_ReportsEachWayToBreakARule(t *testing.T) {
	tests := map[string]struct {
		file string // default p/p.go
		body string
		want Rule
		line int // default 4
	}{
		"TLS 1.2 named":              {body: tlsHeader + "const v = tls.VersionTLS12", want: RuleVersion},
		"TLS 1.0 named":              {body: tlsHeader + "const v = tls.VersionTLS10", want: RuleVersion},
		"named under another import": {body: "package p\nimport ctls \"crypto/tls\"\n\nconst v = ctls.VersionTLS11", want: RuleVersion},
		"named in the package that builds configurations": {
			file: "internal/tlsconf/p.go", body: tlsHeader + "const v = tls.VersionTLS12", want: RuleVersion},
		"named in a test without an annotation": {
			file: "p/p_test.go", body: tlsHeader + "const v = tls.VersionTLS12", want: RuleVersion},
		"named in the integration suites without an annotation": {
			file: "test/integration/p/p.go", body: tlsHeader + "const v = tls.VersionTLS12", want: RuleVersion},
		"annotated in production code": {
			body: tlsHeader + "//tlscheck:allow a reason\nconst v = tls.VersionTLS12", want: RuleVersion, line: 5},
		"written as a number in a test": {
			file: "p/p_test.go", body: tlsHeader + "var c = tls.Config{MaxVersion: 0x0303}", want: RuleVersion},
		"written as a number in the package": {
			file: "internal/tlsconf/p.go", body: tlsHeader + "var c = tls.Config{MinVersion: 771}", want: RuleSetting},

		"configuration literal":            {body: tlsHeader + "var c = &tls.Config{}", want: RuleConfig},
		"new configuration":                {body: tlsHeader + "var c = new(tls.Config)", want: RuleConfig},
		"configuration variable":           {body: tlsHeader + "var c tls.Config", want: RuleConfig},
		"configuration field":              {body: tlsHeader + "type s struct{ tls.Config }", want: RuleConfig},
		"configuration element":            {body: tlsHeader + "var c = []*tls.Config{{}}", want: RuleConfig},
		"configuration map element":        {body: tlsHeader + "var c = map[string]*tls.Config{\"a\": {}}", want: RuleConfig},
		"connection made directly":         {body: tlsHeader + "var c, err = tls.Dial(\"tcp\", \"\", nil)", want: RuleConfig},
		"dot import":                       {body: "package p\nimport . \"crypto/tls\"", want: RuleConfig, line: 2},
		"net/http's own TLS configuration": {body: httpHeader + "func f(s *http.Server) error { return s.ListenAndServeTLS(\"\", \"\") }", want: RuleConfig},
		"net/http's TLS server":            {body: httpHeader + "var err = http.ListenAndServeTLS(\"\", \"\", \"\", nil)", want: RuleConfig},

		"a minimum set elsewhere": {body: tlsHeader + "func f(c *tls.Config) { c.MinVersion = tls.VersionTLS13 }", want: RuleSetting},
		"a maximum chosen by a variable in the package": {
			file: "internal/tlsconf/p.go", body: tlsHeader + "func f(c *tls.Config, v uint16) { c.MaxVersion = v }", want: RuleSetting},
		"a flag":              {body: "package p\n\n\nvar f = flags.String(\"tls-min-version\", \"\", \"\")", want: RuleSetting},
		"an environment key":  {body: "package p\n\n\nvar e = os.Getenv(\"SYSMON_TLS_MIN\")", want: RuleSetting},
		"a setting's field":   {body: "package p\n\n\ntype s struct{ MinVersion string }", want: RuleSetting},
		"a setting's key":     {body: "package p\n\n\ntype s struct{ Floor string `yaml:\"min_version,omitempty\"` }", want: RuleSetting},
		"a parameter":         {body: "package p\n\n\nfunc f(tlsVersion uint16) {}", want: RuleSetting},
		"a build tag":         {body: "//go:build linux && legacytls\n\npackage p", want: RuleSetting, line: 1},
		"a GODEBUG directive": {body: "//go:debug tls10server=1\npackage p", want: RuleSetting, line: 1},
		"key-exchange groups": {file: "internal/tlsconf/p.go", body: tlsHeader + "func f(c *tls.Config) { c.CurvePreferences = nil }", want: RuleGroups},
		"tickets left on":     {file: "internal/tlsconf/p.go", body: tlsHeader + "func f(c *tls.Config) { c.ClientAuth = tls.RequireAnyClientCert }", want: RuleResumption},
		"tickets left on, literal": {
			file: "internal/tlsconf/p.go", body: tlsHeader + "func f() any { return &tls.Config{ClientAuth: tls.RequireAnyClientCert} }", want: RuleResumption},
		"tickets left on, package-level literal": {
			file: "internal/tlsconf/p.go", body: tlsHeader + "var c = &tls.Config{ClientAuth: tls.RequireAnyClientCert}", want: RuleResumption},
		"tickets disabled on another literal": {
			file: "internal/tlsconf/p.go", body: tlsHeader + "func f() (*tls.Config, *tls.Config) {\n\ta := &tls.Config{ClientAuth: tls.RequireAnyClientCert}\n\tb := &tls.Config{SessionTicketsDisabled: true}\n\treturn a, b\n}",
			want: RuleResumption, line: 5},
		"tickets disabled on another configuration": {
			file: "internal/tlsconf/p.go", body: tlsHeader + "func f(a, b *tls.Config) { a.ClientAuth = tls.RequireAnyClientCert; b.SessionTicketsDisabled = true }", want: RuleResumption},
		"tickets disabled on another package-level literal": {
			file: "internal/tlsconf/p.go", body: tlsHeader + "var a = &tls.Config{ClientAuth: tls.RequireAnyClientCert}\nvar b = tls.Config{SessionTicketsDisabled: true}", want: RuleResumption},
		"tickets turned on":     {file: "internal/tlsconf/p.go", body: tlsHeader + "func f(c *tls.Config) { c.SessionTicketsDisabled = false }", want: RuleResumption},
		"ticket keys installed": {body: tlsHeader + "func f(c *tls.Config) { c.SetSessionTicketKeys(nil) }", want: RuleResumption},
		"session hook":          {body: tlsHeader + "func f(c *tls.Config) { c.UnwrapSession = nil }", want: RuleResumption},

		"an HTTP client":             {body: httpHeader + "var c = &http.Client{}", want: RuleClient},
		"an HTTP transport":          {body: httpHeader + "var c = &http.Transport{}", want: RuleClient},
		"the default client":         {body: httpHeader + "var r, err = http.Get(\"\")", want: RuleClient},
		"the default transport":      {body: httpHeader + "var c = http.DefaultTransport", want: RuleClient},
		"an annotation, no reason":   {body: httpHeader + "var c = &http.Client{} //tlscheck:allow", want: RuleAnnotation},
		"an annotation, no use":      {body: "package p\n\n\nvar c = 1 //tlscheck:allow a reason", want: RuleAnnotation},
		"an annotation two lines up": {body: httpHeader + "//tlscheck:allow a reason\n\nvar c = 1", want: RuleAnnotation},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			file, line := tt.file, tt.line
			if file == "" {
				file = "p/p.go"
			}
			if line == 0 {
				line = 4
			}
			want := []string{strconv.Itoa(line) + " " + string(tt.want)}
			if got := broken(t, file, tt.body+"\n"); !slices.Equal(got, want) {
				t.Errorf("violations = %q, want %q", got, want)
			}
		})
	}
}

func TestCheck_AcceptsWhatFollowsTheRules(t *testing.T) {
	tests := map[string]struct{ file, body string }{
		"the package that builds configurations": {"internal/tlsconf/p.go", tlsHeader + `func f(c *tls.Config) *tls.Config {
	c.MinVersion, c.MaxVersion = tls.VersionTLS13, 0
	c.ClientAuth = tls.RequireAndVerifyClientCert
	c.SessionTicketsDisabled = true
	return &tls.Config{MinVersion: tls.VersionTLS13}
}`},
		"both fields on a held name, tickets first": {"internal/tlsconf/p.go", tlsHeader + `func f(s struct{ c *tls.Config }, auth tls.ClientAuthType) {
	switch {
	case auth != 0:
		s.c.SessionTicketsDisabled = true
		s.c.ClientAuth = auth
	}
}`},
		"both fields in one statement":                  {"internal/tlsconf/p.go", tlsHeader + "func f(c *tls.Config) { c.ClientAuth, c.SessionTicketsDisabled = tls.RequireAnyClientCert, true }"},
		"a literal in a function with tickets disabled": {"internal/tlsconf/p.go", tlsHeader + "func f() any { return &tls.Config{SessionTicketsDisabled: true, ClientAuth: tls.RequireAnyClientCert} }"},
		"a package-level literal with tickets disabled": {"internal/tlsconf/p.go", tlsHeader + "var c = &tls.Config{ClientAuth: tls.RequireAnyClientCert, SessionTicketsDisabled: true}"},
		"no client certificate, tickets left on":        {"internal/tlsconf/p.go", tlsHeader + "func f(c *tls.Config) { c.ClientAuth = tls.NoClientCert }"},
		"a configuration passed along":                  {"p/p.go", tlsHeader + "type s struct{ c *tls.Config }\nfunc f(c *tls.Config) *tls.Config { return c }"},
		"the package that makes clients":                {"pkg/outbound/p.go", httpHeader + "var c = &http.Client{Transport: &http.Transport{}}"},
		"the package that serves TLS":                   {"pkg/server/p.go", httpHeader + "func f(s *http.Server) error { return s.ServeTLS(nil, \"\", \"\") }"},
		"a client passed along":                         {"p/p.go", httpHeader + "func f(c *http.Client) {}"},
		"an annotated client":                           {"p/p.go", httpHeader + "var c = &http.Client{} //tlscheck:allow HTTP over a unix socket"},
		"a test's annotation on the same line":          {"p/p_test.go", tlsHeader + "var c = tls.Config{MaxVersion: tls.VersionTLS12} //tlscheck:allow the refused peer"},
		"a test's annotation on the line above":         {"p/p_test.go", tlsHeader + "//tlscheck:allow the refused peer\nvar c = tls.Config{MaxVersion: 0x0303}"},
		"a test's own configuration":                    {"p/p_test.go", tlsHeader + "var c = tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS13}"},
		"names that choose no version":                  {"p/p.go", "package p\ntype s struct {\n\tTLSCert, Version, TLSTerminated string `json:\"tls_cert\"`\n}\nvar m = \"the peer's TLS version is too old\""},
		"another package called tls":                    {"p/p.go", "package p\nimport \"example.com/tls\"\nvar c = tls.Config{}"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := broken(t, tt.file, tt.body+"\n"); got != nil {
				t.Errorf("violations = %q, want none", got)
			}
		})
	}
}

// A configuration that asks for client certificates is never covered by what
// disables session tickets on another one, however alike the names.
func TestCheck_TicketsDisabledElsewhereCoverNothing(t *testing.T) {
	const ask, disable = "c.ClientAuth = tls.RequireAnyClientCert", "c.SessionTicketsDisabled = true"
	tests := map[string]string{ // each asks for certificates on its first line
		"a name that shadows the literal's": `c := &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	{
		c := &tls.Config{}
		c.SessionTicketsDisabled = true
	}`,
		"a name given another configuration": `c := &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	c = &tls.Config{}
	c.SessionTicketsDisabled = true`,
		"one branch only": `c := &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	if ok {
		c.SessionTicketsDisabled = true
	}`,
		"a held literal, disabled on the name": `c := &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	c.SessionTicketsDisabled = true`,
		"set, then shadowed":                   ask + "\n{\nc := d\n" + disable + "\n}",
		"set, then given another":              ask + "\nc = d\n" + disable,
		"set, then disabled in one branch":     ask + "\nif ok {\n" + disable + "\n}",
		"set, then left before it is disabled": ask + "\nif ok {\nreturn\n}\n" + disable,
		"set, then the embedded one replaced":  "s.ClientAuth = tls.RequireAnyClientCert\ns.Config = d\ns.SessionTicketsDisabled = true",
		"replaced in the same statement":       "c.ClientAuth, c = tls.RequireAnyClientCert, d\n" + disable,
		"set together with another variable":   "c, d.ClientAuth = d, tls.RequireAnyClientCert\nd.SessionTicketsDisabled = true",
		"two asked, one disabled":              "c.ClientAuth, d.ClientAuth = tls.RequireAnyClientCert, tls.RequireAnyClientCert\n" + disable,
		"a call that may replace it":           "c.ClientAuth = swap(&c)\n" + disable,
		"one of a call's results":              "c.ClientAuth, ok = both()\n" + disable,
		"a name found by a call":               "get().ClientAuth = tls.RequireAnyClientCert\nget().SessionTicketsDisabled = true",
		"set in an if's own statement":         "if " + ask + "; ok {\n" + disable + "\n}",
		"counted up":                           "c.ClientAuth++",
		"bound by its address":                 "bind(&c.ClientAuth)",
		"set by a loop":                        "for _, c.ClientAuth = range all {\n}",
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			want := []string{"4 " + string(RuleResumption)}
			body = tlsHeader + "func f(c, d *tls.Config, s holder, ok bool) { " + body + "\n}\n"
			if got := broken(t, "internal/tlsconf/p.go", body); !slices.Equal(got, want) {
				t.Errorf("violations = %q, want %q", got, want)
			}
		})
	}
}

func TestCheck_ReadsWhatTheGoCommandWould(t *testing.T) {
	bad := tlsHeader + "var c tls.Config\n"
	n, err := Check(writeTree(t, map[string]string{
		"go.mod": "module example.com/m\n", "a.go": "package a\n", "tagged.go": "//go:build never\n\npackage a\n",
		"testdata/x.go": bad, "vendor/x.go": bad, ".hidden/x.go": bad, "_x/x.go": bad, "_x.go": bad, "x.txt": bad,
		"nested/go.mod": "module example.com/nested\n", "nested/x.go": bad,
	}))
	if n != 2 || err != nil {
		t.Errorf("Check() = %d, %v; want 2 files read and nothing wrong", n, err)
	}
}

func TestCheck_WhatCannotBeReadFails(t *testing.T) {
	var source *SourceError
	root := writeTree(t, map[string]string{"bad.go": "package\n"})
	if _, err := Check(root); !errors.As(err, &source) || source.Path != filepath.Join(root, "bad.go") {
		t.Errorf("a file that does not parse: error = %v, want a *SourceError naming it", err)
	}
	if _, err := Check(filepath.Join(root, "absent")); !errors.As(err, &source) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing root: error = %v, want a *SourceError wrapping fs.ErrNotExist", err)
	}
	var empty *NoSourceError
	if _, err := Check(t.TempDir()); !errors.As(err, &empty) {
		t.Errorf("a root with no Go files: error = %v, want a *NoSourceError", err)
	}
}

func TestErrors_NameThePlaceAndTheRule(t *testing.T) {
	err := &ViolationError{Violations: []Violation{{File: "a/b.go", Line: 7, Rule: RuleVersion, What: "tls.VersionTLS12"}}}
	if want := "\n  a/b.go:7: tls.VersionTLS12 names a TLS version below 1.3"; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("Error() = %q, want it to end %q", err.Error(), want)
	}
	if got := (&NoSourceError{Root: "/x"}).Error(); !strings.Contains(got, "/x") {
		t.Errorf("Error() = %q, want the root named", got)
	}
	if got := (&SourceError{Path: "/x.go", Cause: fs.ErrPermission}).Error(); !strings.Contains(got, "/x.go: permission denied") {
		t.Errorf("Error() = %q, want the path and its cause", got)
	}
}
