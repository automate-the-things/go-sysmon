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

// Package prom runs the server build (prometheus,nvml) against an in-process
// stand-in for Prometheus: a remote-write receiver that decodes and checks
// what it is sent the way Prometheus does, and a query API that answers range
// queries from exactly what was written. It covers remote write, the history
// endpoints, the history cadence watch, the scrape endpoint, and an
// aggregator writing its peers' history.
package prom

import (
	"os"
	"testing"

	"github.com/jeremyhahn/go-sysmon/test/integration/harness"
)

func TestMain(m *testing.M) { os.Exit(harness.Main(m)) }
