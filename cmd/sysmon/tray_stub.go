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

import "github.com/jeremyhahn/go-sysmon/pkg/monitor"

// The tray is compiled only into a desktop build that carries the systray tag
// (make build-desktop, unless WITH_SYSTRAY=0). Every other build gets these.

// startSystray is a no-op without the tray. It exists so gui_desktop.go
// compiles against a single signature.
func startSystray(_ *monitor.Monitor, _ func(), _ func()) {} //nolint:unused

// stopSystray is a no-op without the tray, for the same reason.
func stopSystray() {} //nolint:unused

// trayRunning reports false: there is no tray to reopen the window from.
func trayRunning() bool { return false } //nolint:unused
