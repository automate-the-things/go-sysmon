// Command tlscheck fails when Go source in the module could make or accept a
// TLS connection below TLS 1.3, or builds a TLS configuration or an HTTP client
// outside the packages that own them.
//
// Run it through the Makefile:
//
//	make check-tls
//
// The rules and the annotation that excuses a line are described in
// internal/tlscheck.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/jeremyhahn/go-sysmon/internal/tlscheck"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run checks the module under -root and returns the exit status: 0 when no rule
// is broken, 1 when one is or the check could not run, 2 for a malformed
// command line.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tlscheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "module root to check")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	n, err := tlscheck.Check(*root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "tls: all %d Go files keep to TLS 1.3\n", n)
	return 0
}
