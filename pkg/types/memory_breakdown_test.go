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

package types_test

import (
	"testing"

	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

const gib = uint64(1) << 30

func ptr(v uint64) *uint64 { return &v }

// sum adds the five segments: they partition total RAM, so this is the total.
func sum(b types.MemoryBreakdown) uint64 {
	s := b.ApplicationsBytes + b.PageCacheBytes + b.SlabReclaimableBytes + b.FreeBytes
	if b.ARCBytes != nil {
		s += *b.ARCBytes
	}
	return s
}

// plainHost is a host without ZFS. CachedBytes carries SReclaimable, as the
// collector reads it.
func plainHost() types.MemoryInfo {
	return types.MemoryInfo{
		TotalBytes:           16 * gib,
		FreeBytes:            4 * gib,
		CachedBytes:          5 * gib, // Cached 4 GiB + SReclaimable 1 GiB
		SlabReclaimableBytes: 1 * gib,
		SharedBytes:          gib / 2,
		BuffersBytes:         gib / 2,
	}
}

func TestComputeBreakdown_PlainHost(t *testing.T) {
	b := plainHost().ComputeBreakdown()
	want := types.MemoryBreakdown{
		ApplicationsBytes:    7 * gib,
		PageCacheBytes:       4 * gib, // 5 - 1 - 0.5 + 0.5
		SlabReclaimableBytes: 1 * gib,
		FreeBytes:            4 * gib,
	}
	if b != want {
		t.Errorf("breakdown: got %+v, want %+v", b, want)
	}
	if b.ARCBytes != nil {
		t.Errorf("a host without an ARC has an ARC segment of %d", *b.ARCBytes)
	}
	if got := sum(b); got != 16*gib {
		t.Errorf("segments sum to %d, want total %d", got, 16*gib)
	}
}

func TestComputeBreakdown_ZFSHost(t *testing.T) {
	info := types.MemoryInfo{
		TotalBytes:           64 * gib,
		FreeBytes:            8 * gib,
		CachedBytes:          6 * gib,
		SlabReclaimableBytes: 1 * gib,
		SharedBytes:          1 * gib,
		BuffersBytes:         1 * gib,
		ARCBytes:             ptr(20 * gib),
		ARCMinBytes:          ptr(2 * gib),
		ARCReclaimableBytes:  ptr(18 * gib),
	}
	b := info.ComputeBreakdown()
	if b.ARCBytes == nil || *b.ARCBytes != 20*gib {
		t.Fatalf("ARC segment: got %v, want the whole ARC, 20 GiB", b.ARCBytes)
	}
	if b.PageCacheBytes != 5*gib {
		t.Errorf("page cache: got %d, want %d", b.PageCacheBytes, 5*gib)
	}
	if b.ApplicationsBytes != 30*gib {
		t.Errorf("applications: got %d, want %d", b.ApplicationsBytes, 30*gib)
	}
	if got := sum(b); got != 64*gib {
		t.Errorf("segments sum to %d, want total %d", got, 64*gib)
	}
}

// Shmem sits in Cached but cannot be dropped: it is counted once, with the
// applications, and never in the page cache.
func TestComputeBreakdown_ShmemCountsWithApplications(t *testing.T) {
	base := plainHost()
	more := plainHost()
	more.SharedBytes += 2 * gib

	a, b := base.ComputeBreakdown(), more.ComputeBreakdown()
	if d := b.ApplicationsBytes - a.ApplicationsBytes; d != 2*gib {
		t.Errorf("applications grew by %d with 2 GiB more Shmem, want %d", d, 2*gib)
	}
	if d := a.PageCacheBytes - b.PageCacheBytes; d != 2*gib {
		t.Errorf("page cache shrank by %d with 2 GiB more Shmem, want %d", d, 2*gib)
	}
	if got := sum(b); got != 16*gib {
		t.Errorf("segments sum to %d, want total %d", got, 16*gib)
	}
}

// The counters are read at slightly different moments, so a segment can come
// out negative. It is drawn as zero, and the segments still sum to total.
func TestComputeBreakdown_NegativeSegmentClampsToZero(t *testing.T) {
	info := plainHost()
	info.CachedBytes = 1 * gib // less than SReclaimable + Shmem
	info.BuffersBytes = 0
	b := info.ComputeBreakdown()
	if b.PageCacheBytes != 0 {
		t.Errorf("page cache: got %d, want a negative reading clamped to 0", b.PageCacheBytes)
	}
	if got := sum(b); got != 16*gib {
		t.Errorf("segments sum to %d, want total %d", got, 16*gib)
	}

	// More reclaimable memory than RAM: applications clamp to 0 and the
	// last segment counted gives way, so the bar is still total RAM.
	over := plainHost()
	over.ARCBytes = ptr(20 * gib)
	b = over.ComputeBreakdown()
	if b.ApplicationsBytes != 0 {
		t.Errorf("applications: got %d, want 0", b.ApplicationsBytes)
	}
	if b.ARCBytes == nil || *b.ARCBytes != 7*gib {
		t.Errorf("ARC segment: got %v, want what is left of total, 7 GiB", b.ARCBytes)
	}
	if got := sum(b); got != 16*gib {
		t.Errorf("segments sum to %d, want total %d", got, 16*gib)
	}
}

// A zero ARC is a reading and keeps its segment; no ARC has none.
func TestComputeBreakdown_ZeroARCIsASegment(t *testing.T) {
	info := plainHost()
	info.ARCBytes = ptr(0)
	b := info.ComputeBreakdown()
	if b.ARCBytes == nil || *b.ARCBytes != 0 {
		t.Errorf("ARC segment: got %v, want a zero segment", b.ARCBytes)
	}
}

func TestComputeBreakdown_NoReading(t *testing.T) {
	if b := (types.MemoryInfo{}).ComputeBreakdown(); b != (types.MemoryBreakdown{}) {
		t.Errorf("an unread MemoryInfo: got %+v, want all zero", b)
	}
}
