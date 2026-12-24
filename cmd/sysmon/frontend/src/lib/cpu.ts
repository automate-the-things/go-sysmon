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

import type { CPUInfo } from "./types";

/**
 * coreUsage is a core's measured usage, or null when it was not measured.
 *
 * Usage is the difference of two /proc/stat readings, so a node's first
 * collection has none, and nor does a core whose line could not be read. The
 * backend says so with `usage_available`; `usage_percent` is then 0, which is
 * not an idle core and must never be drawn as one.
 */
export function coreUsage(cpu: CPUInfo): number | null {
  return cpu.usage_available ? cpu.usage_percent : null;
}

/**
 * meanCpuUsage is the mean usage over the cores that were measured, or null
 * when none was. It is pkg/types MeanCPUUsage's rule on this side of the wire:
 * an unmeasured core is left out rather than averaged in as idle.
 */
export function meanCpuUsage(cpus: readonly CPUInfo[]): number | null {
  let sum = 0;
  let measured = 0;
  for (const cpu of cpus) {
    const usage = coreUsage(cpu);
    if (usage === null) continue;
    sum += usage;
    measured++;
  }
  return measured === 0 ? null : sum / measured;
}
