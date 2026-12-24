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

package types

// MeanCPUUsage returns the mean UsagePercent over the cores whose usage was
// measured (UsageAvailable), and how many of them there were.
//
// A core whose usage is unknown is left out rather than counted as idle: a mean
// that included it would report a node's first collection, or a core whose
// /proc/stat line could not be read, as a machine doing nothing. measured is
// zero when no core was measured, and the mean is then unknown -- every caller
// must check it before using the mean, which is zero in that case.
//
// It is the one definition of a node's CPU utilisation, shared by the alert
// rule, the metrics gauge, the fleet summary, the CLI and the tray, so they
// cannot disagree about which cores count.
func MeanCPUUsage(cpus []CPUInfo) (mean float64, measured int) {
	var sum float64
	for i := range cpus {
		if !cpus[i].UsageAvailable {
			continue
		}
		sum += cpus[i].UsagePercent
		measured++
	}
	if measured == 0 {
		return 0, 0
	}
	return sum / float64(measured), measured
}
