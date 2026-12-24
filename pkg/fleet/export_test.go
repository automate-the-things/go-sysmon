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

import "time"

// ManualClock exposes manualClock to the external tests.
type ManualClock = manualClock

// NewManualClock exposes newManualClock to the external tests.
var NewManualClock = newManualClock

// SetClock replaces p's clock. Call it before p polls.
func SetClock(p *Poller, now func() time.Time) {
	p.now = now
}

// Refresh runs one poll cycle of p against its current configuration, so an
// external test can step the poller cycle by cycle instead of racing Run.
func Refresh(p *Poller) {
	p.refresh(p.cfgFn())
}
