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

//go:build !desktop

package main

import "context"

// emitFrame is a no-op in non-desktop builds. The streaming goroutine in
// bindings.go still runs so that the monitor subscription is properly drained,
// but without a Wails context there is nowhere to send frames.
func emitFrame(_ context.Context, _ string, _ []byte) {}
