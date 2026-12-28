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

package monitor

import "time"

// Ticker is the poll loop's ticker, exported to the external tests so they
// can pace the loop by hand.
type Ticker = ticker

// SubscriberBufSize is subscriberBufSize, exported to the external tests.
const SubscriberBufSize = subscriberBufSize

// SetTicker makes every later run of m's poll loop use a ticker from start
// instead of a time.Ticker. It must be called before Start.
func SetTicker(m *Monitor, start func(time.Duration) Ticker) {
	m.newTicker = start
}

// SetFanningOut makes m call f each time a publication has been stored and is
// about to be broadcast. It must be called before Start.
func SetFanningOut(m *Monitor, f func()) {
	m.fanningOut = f
}
