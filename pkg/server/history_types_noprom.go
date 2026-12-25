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

//go:build !prometheus

package server

// HistoryQuerier and MetricsExporter exist in this build so Config keeps the
// same fields, and are `any` because nothing in this build can construct one:
// pkg/prom is not linked (#100).
//
// The fields remain rather than disappearing behind a tag of their own so that
// a caller compiles against one server.Config whichever way the binary is
// built, and a nil is the only value either field can hold here.
type HistoryQuerier = any

// MetricsExporter is the same, for the remote-write side.
type MetricsExporter = any
