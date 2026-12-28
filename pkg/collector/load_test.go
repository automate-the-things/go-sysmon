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

package collector_test

import (
	"testing"

	"github.com/jeremyhahn/go-sysmon/pkg/collector"
)

// TestLoadCollector_Collect verifies that Collect returns sane load averages.
func TestLoadCollector_Collect(t *testing.T) {
	c := collector.NewLoadCollector(silentLogger())
	if err := c.Collect(); err != nil {
		t.Fatalf("Collect returned unexpected error: %v", err)
	}
	avg := c.Info()
	// Load averages must be non-negative.
	if avg.Load1 < 0 || avg.Load5 < 0 || avg.Load15 < 0 {
		t.Errorf("negative load average: load1=%v load5=%v load15=%v",
			avg.Load1, avg.Load5, avg.Load15)
	}
	// At least one of the averages should be non-zero on an active system.
	if avg.Load1 == 0 && avg.Load5 == 0 && avg.Load15 == 0 {
		// This is technically possible on an idle system, so warn rather than fail.
		t.Log("all load averages are zero; system may be completely idle")
	}
}

// TestLoadCollector_InfoBeforeCollect verifies safe zero-value access.
func TestLoadCollector_InfoBeforeCollect(t *testing.T) {
	c := collector.NewLoadCollector(silentLogger())
	avg := c.Info()
	if avg.Load1 != 0 || avg.Load5 != 0 || avg.Load15 != 0 {
		t.Error("expected all-zero LoadAverage before Collect")
	}
}
