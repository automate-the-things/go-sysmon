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

// TestProcessCollector_Collect verifies that Collect returns a summary with
// a positive Total and that the component counts are individually non-negative.
func TestProcessCollector_Collect(t *testing.T) {
	c := collector.NewProcessCollector(silentLogger())
	if err := c.Collect(); err != nil {
		t.Fatalf("Collect returned unexpected error: %v", err)
	}
	s := c.Info()
	if s.Total <= 0 {
		t.Errorf("expected positive Total, got %d", s.Total)
	}
	if s.Running < 0 || s.Sleeping < 0 || s.Stopped < 0 || s.Zombie < 0 {
		t.Errorf("negative state count: running=%d sleeping=%d stopped=%d zombie=%d",
			s.Running, s.Sleeping, s.Stopped, s.Zombie)
	}
}

// TestProcessCollector_InfoBeforeCollect verifies safe zero-value access.
func TestProcessCollector_InfoBeforeCollect(t *testing.T) {
	c := collector.NewProcessCollector(silentLogger())
	s := c.Info()
	if s.Total != 0 {
		t.Errorf("expected zero Total before Collect, got %d", s.Total)
	}
}
