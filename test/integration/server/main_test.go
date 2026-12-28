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

//go:build integration

// Package server runs `sysmon serve` end to end as a client and a reverse
// proxy see it: every API endpoint and its refusals, the security headers,
// TLS, the event stream in both of its protocols, alerts raised by the real
// host, and a graceful shutdown with a stream open. It also embeds pkg/server
// in a TLS application of its own, the way the library is meant to be used.
package server

import (
	"os"
	"testing"

	"github.com/jeremyhahn/go-sysmon/test/integration/harness"
)

func TestMain(m *testing.M) { os.Exit(harness.Main(m)) }
