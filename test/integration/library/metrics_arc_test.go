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

package library

import (
	"strings"
	"testing"

	"github.com/jeremyhahn/go-sysmon/pkg/metrics"
	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

// TestMetricsWrite_ZFSARCGauges drives pkg/metrics as a library consumer
// would, over a snapshot from a ZFS host. The integration host has no ZFS, so
// the scraped server never reaches these series; a snapshot built here is the
// only way the suite sees them.
func TestMetricsWrite_ZFSARCGauges(t *testing.T) {
	size, floor, reclaimable, zero := uint64(10<<30), uint64(1<<30), uint64(9<<30), uint64(0)
	arc, arcReclaimable := uint64(20<<30), uint64(19<<30)
	cases := []struct {
		name    string
		mem     types.MemoryInfo
		want    []string
		notWant string
	}{
		{
			name: "an ARC above its floor",
			mem: types.MemoryInfo{
				TotalBytes: 16 << 30, KernelAvailableBytes: 2 << 30,
				ARCBytes: &size, ARCMinBytes: &floor, ARCReclaimableBytes: &reclaimable,
			},
			want: []string{
				"sysmon_memory_kernel_available_bytes 2.147483648e+09\n",
				"sysmon_memory_arc_bytes 1.073741824e+10\n",
				"sysmon_memory_arc_min_bytes 1.073741824e+09\n",
				"sysmon_memory_arc_reclaimable_bytes 9.663676416e+09\n",
			},
		},
		{
			name: "an ARC at its floor reports zero reclaimable",
			mem: types.MemoryInfo{
				TotalBytes: 16 << 30, KernelAvailableBytes: 2 << 30,
				ARCBytes: &floor, ARCMinBytes: &floor, ARCReclaimableBytes: &zero,
			},
			want: []string{
				"sysmon_memory_arc_bytes 1.073741824e+09\n",
				"sysmon_memory_arc_reclaimable_bytes 0\n",
			},
		},
		{
			name: "a host without an ARC has no ARC series",
			mem: types.MemoryInfo{
				TotalBytes: 16 << 30, KernelAvailableBytes: 2 << 30,
			},
			want:    []string{"sysmon_memory_kernel_available_bytes 2.147483648e+09\n"},
			notWant: "sysmon_memory_arc_",
		},
		{
			name: "a ZFS host's total RAM in five segments",
			mem: withBreakdown(types.MemoryInfo{
				TotalBytes: 64 << 30, FreeBytes: 8 << 30, CachedBytes: 6 << 30,
				SlabReclaimableBytes: 1 << 30, SharedBytes: 1 << 30, BuffersBytes: 1 << 30,
				ARCBytes: &arc, ARCMinBytes: &floor, ARCReclaimableBytes: &arcReclaimable,
			}),
			want: []string{
				"sysmon_memory_applications_bytes 3.221225472e+10\n",
				"sysmon_memory_arc_bytes 2.147483648e+10\n",
				"sysmon_memory_page_cache_bytes 5.36870912e+09\n",
				"sysmon_memory_slab_reclaimable_bytes 1.073741824e+09\n",
				"sysmon_memory_free_bytes 8.589934592e+09\n",
			},
		},
		{
			name: "a host without an ARC has four segments",
			mem: withBreakdown(types.MemoryInfo{
				TotalBytes: 16 << 30, FreeBytes: 4 << 30, CachedBytes: 5 << 30,
				SlabReclaimableBytes: 1 << 30, SharedBytes: 1 << 29, BuffersBytes: 1 << 29,
			}),
			want: []string{
				"sysmon_memory_applications_bytes 7.516192768e+09\n",
				"sysmon_memory_page_cache_bytes 4.294967296e+09\n",
				"sysmon_memory_slab_reclaimable_bytes 1.073741824e+09\n",
				"sysmon_memory_free_bytes 4.294967296e+09\n",
			},
			notWant: "sysmon_memory_arc_",
		},
		{
			name:    "an unread memory block exports no segments",
			mem:     types.MemoryInfo{},
			notWant: "sysmon_memory_applications_bytes",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &metrics.TextWriter{}
			metrics.Write(w, &types.Snapshot{Memory: tc.mem})
			out := w.String()
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("exposition is missing %q", want)
				}
			}
			if tc.notWant != "" && strings.Contains(out, tc.notWant) {
				t.Errorf("exposition has %q series it should not", tc.notWant)
			}
		})
	}
}

// withBreakdown carries the breakdown as the collector sends it, so a row is
// the reading a node would publish.
func withBreakdown(m types.MemoryInfo) types.MemoryInfo {
	b := m.ComputeBreakdown()
	m.Breakdown = &b
	return m
}
