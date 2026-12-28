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
	"log/slog"
	"sync"
)

// warnedConditions records which permanent conditions have already been
// reported, keyed by a caller-supplied identifier.
var warnedConditions sync.Map

// warnOnce logs a warning the first time a given condition is seen and stays
// silent afterwards.
//
// Several conditions this collector reports cannot change while the process
// runs: an unreadable SMBIOS table, a SMART ioctl refused for lack of
// privileges. Logging them on every collection cycle produced 12 MB of
// identical lines per day on a 1-second poll and buried anything that mattered.
// The condition is still worth reporting once, because it explains missing
// data in the output.
//
// key must identify the condition, including any parameter that makes it
// distinct — for example the device name, so each disk warns separately.
func warnOnce(logger *slog.Logger, key, msg string, args ...any) {
	if logger == nil {
		logger = slog.Default()
	}
	if _, loaded := warnedConditions.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	logger.Warn(msg, args...)
}
