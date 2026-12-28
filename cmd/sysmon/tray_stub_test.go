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

//go:build !desktop || !systray

package main

import "testing"

// TestSystrayStubs_NoOp verifies the tray stubs are safe no-ops, including
// with nil callbacks, and that a build without the tray never reports one
// running: the desktop window hides on close only when it does, and with no
// tray there would be no way to bring it back.
func TestSystrayStubs_NoOp(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("systray stub panicked: %v", r)
		}
	}()
	startSystray(nil, nil, nil)
	if trayRunning() {
		t.Error("trayRunning() = true after startSystray in a build without the tray")
	}
	stopSystray()
}
