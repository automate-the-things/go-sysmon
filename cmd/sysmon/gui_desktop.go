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

//go:build desktop

package main

import (
	"context"
	"log/slog"

	"github.com/jeremyhahn/go-sysmon/pkg/collector"
	"github.com/jeremyhahn/go-sysmon/pkg/monitor"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// hasDesktopGUI reports whether this build has a GUI compiled in.
func hasDesktopGUI() bool { return true }

// launchGUI creates a Wails desktop application, wires up the monitor and
// bindings, and runs the event loop. It blocks until the window is closed.
func launchGUI() error {
	sc := collector.NewSystemCollector(slog.Default())
	snap := newMonitorSnapshotter(sc)

	mon, err := monitor.New(snap, defaultInterval)
	if err != nil {
		return err
	}

	binding := NewMonitorBinding(mon)

	// wailsCtx is stored once the Wails runtime calls OnStartup so that the
	// tray callbacks can reference it.
	var wailsCtx context.Context

	window := &windowControl{
		trayRunning: trayRunning,
		show:        func() { wailsruntime.WindowShow(wailsCtx) },
		hide:        func() { wailsruntime.WindowHide(wailsCtx) },
		quit:        func() { wailsruntime.Quit(wailsCtx) },
	}

	app := &options.App{
		Title:  "System Monitor",
		Width:  1400,
		Height: 900,
		AssetServer: &assetserver.Options{
			Assets: frontendAssets,
		},
		OnStartup: func(ctx context.Context) {
			wailsCtx = ctx
			binding.startup(ctx)

			if !noTray {
				startSystray(mon, window.open, window.requestQuit)
			}
		},
		OnShutdown: func(ctx context.Context) {
			stopSystray()
			binding.shutdown(ctx)
		},
		// When the tray is running, closing the window hides it instead of
		// terminating the application so that the user can reopen it from
		// the tray; the tray's Quit still terminates it. Asked of the tray
		// itself rather than of --no-tray: a build without the systray tag
		// has no tray to reopen the window from, whatever the flag says.
		OnBeforeClose: func(context.Context) (prevent bool) {
			return window.beforeClose()
		},
		Bind: []interface{}{
			binding,
		},
	}

	return wails.Run(app)
}
