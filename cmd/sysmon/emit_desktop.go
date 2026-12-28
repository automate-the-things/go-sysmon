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

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// emitFrame sends one delta-protocol frame to the Wails frontend.
//
// The payload is the JSON envelope the hub already encoded, passed as a string
// so Wails hands the frontend exactly those bytes rather than re-marshalling a
// decoded copy of them -- which would undo the saving this exists for and, for
// a patch, would turn a tree of operations into an object the applier does not
// recognise.
func emitFrame(ctx context.Context, name string, payload []byte) {
	wailsruntime.EventsEmit(ctx, "sysmon:"+name, string(payload))
}
