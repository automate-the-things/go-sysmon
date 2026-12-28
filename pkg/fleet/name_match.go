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

package fleet

import "github.com/jeremyhahn/go-sysmon/pkg/types"

// compareName reports whether alias, the name the aggregator holds for a node
// and queries its history by, is the name the node reports writing under.
//
// A node that did not answer its latest poll, or answered without stating a
// name, yields types.NameUnknown rather than agreement: its silence has not been
// shown to match, and an older peer is exactly the one whose alias nobody has
// checked. Names are compared exactly, because a Prometheus label value is.
func compareName(alias, reported string, reachable bool) types.NameMatch {
	if !reachable || reported == "" {
		return types.NameUnknown
	}
	if alias == reported {
		return types.NameSame
	}
	return types.NameDifferent
}
