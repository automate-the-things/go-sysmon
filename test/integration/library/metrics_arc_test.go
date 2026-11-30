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
