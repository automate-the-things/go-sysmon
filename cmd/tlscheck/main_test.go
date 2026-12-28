package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	module := func(t *testing.T, body string) string {
		t.Helper()
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return root
	}
	tests := map[string]struct {
		args           []string
		code           int
		stdout, stderr string
	}{
		"nothing wrong": {[]string{"-root", module(t, "package a\n")}, 0, "tls: all 1 Go files keep to TLS 1.3\n", ""},
		"a violation": {[]string{"-root", module(t, "package a\nimport \"crypto/tls\"\nvar c tls.Config\n")}, 1, "",
			"\n  a.go:3: tls.Config makes a TLS configuration or connection outside internal/tlsconf\n"},
		"an unknown flag": {[]string{"-version"}, 2, "", "flag provided but not defined"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.code {
				t.Errorf("run() = %d, want %d", code, tt.code)
			}
			if stdout.String() != tt.stdout {
				t.Errorf("stdout = %q, want %q", stdout.String(), tt.stdout)
			}
			if !strings.Contains(stderr.String(), tt.stderr) || (tt.stderr == "" && stderr.Len() > 0) {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.stderr)
			}
		})
	}
}
