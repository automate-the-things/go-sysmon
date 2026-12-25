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

import "github.com/jeremyhahn/go-sysmon/pkg/metrics"

// writeExporterMetrics emits nothing in a build with no prometheus support.
//
// The exposition is byte-for-byte what a node with no remote_write_url
// produces, which is what it has always been: these series describe the
// exporter's health, and there is no exporter to have any (#100).
func (s *Server) writeExporterMetrics(_ *metrics.TextWriter) {}
