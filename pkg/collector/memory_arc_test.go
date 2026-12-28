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

package collector

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

const (
	gib = uint64(1) << 30
	kib = uint64(1) << 10
)

// arcFixture names one of the arcstats fixtures under testdata.
func arcFixture(name string) string {
	return filepath.Join("testdata", "proc", "spl", "kstat", "zfs", name)
}

// withARCStatsPath points the collector at an arcstats fixture for the
// duration of the test.
func withARCStatsPath(t *testing.T, path string) {
	t.Helper()
	orig := arcstatsPath
	arcstatsPath = path
	t.Cleanup(func() { arcstatsPath = orig })
}

// withZFSMeminfo makes gopsutil read the fixture meminfo of a 16 GiB ZFS host
// whose kernel MemAvailable is 2 GiB: by the kernel's count the host is 87.5%
// used, which is the misreading this change corrects.
func withZFSMeminfo(t *testing.T) {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("testdata", "meminfo-zfs"))
	if err != nil {
		t.Fatalf("resolve meminfo fixture: %v", err)
	}
	t.Setenv("HOST_PROC", dir)
	withVmstat(t, "pswpin 0\npswpout 0\n")
}

// kernelView is what gopsutil reports for the fixture host: Used is Total
// minus MemAvailable.
func kernelView() *types.MemoryInfo {
	return &types.MemoryInfo{
		TotalBytes:           16 * gib,
		AvailableBytes:       2 * gib,
		KernelAvailableBytes: 2 * gib,
		UsedBytes:            14 * gib,
		UsedPercent:          87.5,
	}
}

func TestReadARCStats_ParsesSizeAndFloor(t *testing.T) {
	arc, err := readARCStats(arcFixture("arcstats"))
	if err != nil {
		t.Fatalf("readARCStats: %v", err)
	}
	if arc.sizeBytes != 10*gib {
		t.Errorf("size: got %d, want %d", arc.sizeBytes, 10*gib)
	}
	if arc.minBytes != 1*gib {
		t.Errorf("c_min: got %d, want %d", arc.minBytes, 1*gib)
	}
}

func TestReadARCStats_MissingFileIsNotExist(t *testing.T) {
	arc, err := readARCStats(filepath.Join(t.TempDir(), "arcstats"))
	if arc != nil {
		t.Errorf("got a reading %+v for a missing file, want nil", arc)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error: got %v, want one wrapping fs.ErrNotExist", err)
	}
}

func TestReadARCStats_MalformedIsNoReading(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"fixture with a bad size": "",
		"empty":                   "",
		"header only":             "13 1 0x01 2 96 1 2\nname type data\n",
		"no c_min":                "13 1 0x01 2 96 1 2\nname type data\nsize 4 1024\n",
		"no size":                 "13 1 0x01 2 96 1 2\nname type data\nc_min 4 1024\n",
		"negative size":           "13 1 0x01 2 96 1 2\nname type data\nsize 4 -1\nc_min 4 1024\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := arcFixture("arcstats-malformed")
			if name != "fixture with a bad size" {
				path = filepath.Join(dir, filepath.Base(t.Name()))
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					t.Fatalf("write fixture: %v", err)
				}
			}
			arc, err := readARCStats(path)
			if arc != nil {
				t.Errorf("got a reading %+v, want nil", arc)
			}
			if err == nil || errors.Is(err, fs.ErrNotExist) {
				t.Errorf("error: got %v, want a parse error", err)
			}
		})
	}
}

func TestApplyARC_ReclaimableARCCountsAsAvailable(t *testing.T) {
	info := kernelView()
	applyARC(info, &arcStats{sizeBytes: 10 * gib, minBytes: 1 * gib})

	if info.ARCBytes == nil || *info.ARCBytes != 10*gib {
		t.Errorf("ARCBytes: got %v, want %d", info.ARCBytes, 10*gib)
	}
	if info.ARCMinBytes == nil || *info.ARCMinBytes != 1*gib {
		t.Errorf("ARCMinBytes: got %v, want %d", info.ARCMinBytes, 1*gib)
	}
	if info.ARCReclaimableBytes == nil || *info.ARCReclaimableBytes != 9*gib {
		t.Errorf("ARCReclaimableBytes: got %v, want %d", info.ARCReclaimableBytes, 9*gib)
	}
	// MemAvailable (2 GiB) plus the ARC above its floor (9 GiB).
	if info.AvailableBytes != 11*gib {
		t.Errorf("AvailableBytes: got %d, want %d", info.AvailableBytes, 11*gib)
	}
	if info.UsedBytes != 5*gib {
		t.Errorf("UsedBytes: got %d, want %d", info.UsedBytes, 5*gib)
	}
	if info.UsedPercent != 31.25 {
		t.Errorf("UsedPercent: got %v, want 31.25", info.UsedPercent)
	}
	// The kernel's own figure is kept as it was read.
	if info.KernelAvailableBytes != 2*gib {
		t.Errorf("KernelAvailableBytes: got %d, want %d", info.KernelAvailableBytes, 2*gib)
	}
}

func TestApplyARC_NoARCLeavesTheKernelView(t *testing.T) {
	info := kernelView()
	applyARC(info, nil)

	want := kernelView()
	if !reflect.DeepEqual(info, want) {
		t.Errorf("got %+v, want the kernel view unchanged %+v", info, want)
	}
	if info.ARCBytes != nil || info.ARCMinBytes != nil || info.ARCReclaimableBytes != nil {
		t.Error("ARC fields set on a host without an ARC")
	}
}

func TestApplyARC_BelowFloorReclaimsNothing(t *testing.T) {
	info := kernelView()
	applyARC(info, &arcStats{sizeBytes: gib / 2, minBytes: 1 * gib})

	if info.ARCReclaimableBytes == nil || *info.ARCReclaimableBytes != 0 {
		t.Errorf("ARCReclaimableBytes: got %v, want 0 (present, not absent)", info.ARCReclaimableBytes)
	}
	if info.AvailableBytes != 2*gib || info.UsedBytes != 14*gib || info.UsedPercent != 87.5 {
		t.Errorf("got available=%d used=%d percent=%v, want the kernel view",
			info.AvailableBytes, info.UsedBytes, info.UsedPercent)
	}
}

func TestApplyARC_AvailableNeverExceedsTotal(t *testing.T) {
	info := kernelView()
	applyARC(info, &arcStats{sizeBytes: 64 * gib, minBytes: 0})

	if info.AvailableBytes != info.TotalBytes {
		t.Errorf("AvailableBytes: got %d, want it capped at total %d", info.AvailableBytes, info.TotalBytes)
	}
	if info.UsedBytes != 0 || info.UsedPercent != 0 {
		t.Errorf("got used=%d percent=%v, want 0 and 0", info.UsedBytes, info.UsedPercent)
	}
}

func TestMemoryCollect_ARCCountsAsAvailable(t *testing.T) {
	withZFSMeminfo(t)
	withARCStatsPath(t, arcFixture("arcstats"))

	c := NewMemoryCollector(quietLogger())
	if err := c.Collect(); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	info := c.Info()

	if info.KernelAvailableBytes != 2*gib {
		t.Errorf("KernelAvailableBytes: got %d, want MemAvailable %d", info.KernelAvailableBytes, 2*gib)
	}
	if info.ARCReclaimableBytes == nil || *info.ARCReclaimableBytes != 9*gib {
		t.Errorf("ARCReclaimableBytes: got %v, want %d", info.ARCReclaimableBytes, 9*gib)
	}
	if info.AvailableBytes != 11*gib || info.UsedBytes != 5*gib || info.UsedPercent != 31.25 {
		t.Errorf("got available=%d used=%d percent=%v, want %d, %d and 31.25",
			info.AvailableBytes, info.UsedBytes, info.UsedPercent, 11*gib, 5*gib)
	}
}

func TestMemoryCollect_NoARCFileIsUnchanged(t *testing.T) {
	withZFSMeminfo(t)
	withARCStatsPath(t, filepath.Join(t.TempDir(), "arcstats"))

	c := NewMemoryCollector(quietLogger())
	if err := c.Collect(); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	info := c.Info()

	if info.ARCBytes != nil || info.ARCMinBytes != nil || info.ARCReclaimableBytes != nil {
		t.Error("ARC fields set on a host without arcstats")
	}
	if info.AvailableBytes != 2*gib || info.KernelAvailableBytes != 2*gib {
		t.Errorf("got available=%d kernel=%d, want both MemAvailable %d",
			info.AvailableBytes, info.KernelAvailableBytes, 2*gib)
	}
	if info.UsedBytes != 14*gib || info.UsedPercent != 87.5 {
		t.Errorf("got used=%d percent=%v, want %d and 87.5", info.UsedBytes, info.UsedPercent, 14*gib)
	}
}

func TestMemoryCollect_MalformedARCIsAbsentNotAnError(t *testing.T) {
	withZFSMeminfo(t)
	withARCStatsPath(t, arcFixture("arcstats-malformed"))
	resetWarnOnce()
	t.Cleanup(resetWarnOnce)

	c := NewMemoryCollector(quietLogger())
	if err := c.Collect(); err != nil {
		t.Fatalf("Collect() error = %v, want a malformed arcstats to be no reading", err)
	}
	info := c.Info()
	if info.ARCBytes != nil || info.ARCMinBytes != nil || info.ARCReclaimableBytes != nil {
		t.Error("ARC fields set from a malformed arcstats")
	}
	if info.AvailableBytes != 2*gib || info.UsedPercent != 87.5 {
		t.Errorf("got available=%d percent=%v, want the kernel view", info.AvailableBytes, info.UsedPercent)
	}
}

// TestMemoryCollect_PageCacheIsNotCountedTwice pins the identity a page-cache
// figure is drawn from: gopsutil folds SReclaimable into Cached, and Cached
// carries Shmem, which cannot be dropped. Subtracting both, and adding
// Buffers, gives the kernel's reclaimable file cache exactly; the ARC is in
// none of these, so counting its reclaimable part as available adds it once.
func TestMemoryCollect_PageCacheIsNotCountedTwice(t *testing.T) {
	withZFSMeminfo(t)
	withARCStatsPath(t, arcFixture("arcstats"))

	c := NewMemoryCollector(quietLogger())
	if err := c.Collect(); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	info := c.Info()

	// The fixture's meminfo, in kB.
	const cachedKB, sreclaimableKB, shmemKB, buffersKB = 1572864, 262144, 65536, 131072

	if info.SlabReclaimableBytes != sreclaimableKB*kib {
		t.Errorf("SlabReclaimableBytes: got %d, want %d", info.SlabReclaimableBytes, sreclaimableKB*kib)
	}
	if info.SharedBytes != shmemKB*kib {
		t.Errorf("SharedBytes: got %d, want Shmem %d", info.SharedBytes, shmemKB*kib)
	}
	if info.CachedBytes != (cachedKB+sreclaimableKB)*kib {
		t.Errorf("CachedBytes: got %d, want Cached plus SReclaimable %d",
			info.CachedBytes, (cachedKB+sreclaimableKB)*kib)
	}

	pageCache := info.CachedBytes - info.SlabReclaimableBytes - info.SharedBytes + info.BuffersBytes
	if want := (cachedKB - shmemKB + buffersKB) * kib; pageCache != want {
		t.Errorf("page cache: got %d, want Cached - Shmem + Buffers = %d", pageCache, want)
	}

	// Every byte is accounted for once: kernel-available, reclaimable ARC and
	// used sum to the total.
	sum := info.KernelAvailableBytes + *info.ARCReclaimableBytes + info.UsedBytes
	if sum != info.TotalBytes {
		t.Errorf("kernel available + reclaimable ARC + used = %d, want total %d", sum, info.TotalBytes)
	}
}

// The reading carries its breakdown, from the one formula, so the dashboard
// draws the bar without computing it again.
func TestMemoryCollect_CarriesTheBreakdown(t *testing.T) {
	withZFSMeminfo(t)
	withARCStatsPath(t, arcFixture("arcstats"))

	c := NewMemoryCollector(quietLogger())
	if err := c.Collect(); err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	info := c.Info()
	if info.Breakdown == nil {
		t.Fatal("Breakdown is nil after a reading")
	}
	if want := info.ComputeBreakdown(); !reflect.DeepEqual(*info.Breakdown, want) {
		t.Errorf("Breakdown: got %+v, want ComputeBreakdown's %+v", *info.Breakdown, want)
	}
	if info.Breakdown.ARCBytes == nil || *info.Breakdown.ARCBytes != *info.ARCBytes {
		t.Errorf("ARC segment: got %v, want the ARC %d", info.Breakdown.ARCBytes, *info.ARCBytes)
	}
}
