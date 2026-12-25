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

//go:build prometheus

package server

import "github.com/jeremyhahn/go-sysmon/pkg/prom"

// HistoryQuerier reads date ranges back out of Prometheus.
//
// An alias rather than an interface: with the tag set this IS the querier, and
// naming it here is what lets Config carry the same field in both builds
// without pkg/server's public shape changing with a build flag (#100).
type HistoryQuerier = *prom.Querier

// MetricsExporter pushes samples to Prometheus.
type MetricsExporter = *prom.Exporter
