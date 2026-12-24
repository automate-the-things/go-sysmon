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

package cli

// RenderError indicates a failure during terminal rendering.
type RenderError struct {
	Function string
	Cause    error
}

func (e *RenderError) Error() string {
	return "cli render " + e.Function + ": " + e.Cause.Error()
}

func (e *RenderError) Unwrap() error {
	return e.Cause
}

// nilSnapshotError indicates a nil snapshot was passed to a render function.
type nilSnapshotError struct{}

func (e *nilSnapshotError) Error() string {
	return "nil snapshot"
}

// errNilSnapshot is the sentinel error value for nil snapshots.
var errNilSnapshot = &nilSnapshotError{}
