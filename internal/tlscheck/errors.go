package tlscheck

import (
	"strconv"
	"strings"
)

// SourceError reports a file or directory that could not be read or parsed.
type SourceError struct {
	Path  string
	Cause error
}

func (e *SourceError) Error() string { return "tlscheck: " + e.Path + ": " + e.Cause.Error() }

func (e *SourceError) Unwrap() error { return e.Cause }

// NoSourceError reports a root with no Go file under it, which would otherwise
// pass as a module with nothing wrong.
type NoSourceError struct {
	Root string
}

func (e *NoSourceError) Error() string { return "tlscheck: no Go files under " + e.Root }

// ViolationError lists every place that breaks a rule.
type ViolationError struct {
	Violations []Violation
}

func (e *ViolationError) Error() string {
	var b strings.Builder
	b.WriteString("tlscheck: every TLS connection is TLS 1.3, built by " + configPackage + "; see docs/testing/architecture.md#tls-13-only")
	for _, v := range e.Violations {
		b.WriteString("\n  " + v.File + ":" + strconv.Itoa(v.Line) + ": " + v.What + " " + string(v.Rule))
	}
	return b.String()
}
