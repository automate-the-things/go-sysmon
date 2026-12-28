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

package main

import (
	"encoding/json"

	"github.com/spf13/cobra"

	"github.com/jeremyhahn/go-sysmon/pkg/cli"
	"github.com/jeremyhahn/go-sysmon/pkg/types"
)

var overviewCmd = &cobra.Command{
	Use:   "overview",
	Short: "Display a one-shot system overview",
	Long:  "Collect and display a complete system overview including host, CPU, memory, storage, and network.",
	RunE:  runOverviewCmd,
}

func init() {
	rootCmd.AddCommand(overviewCmd)
}

func runOverviewCmd(cmd *cobra.Command, _ []string) error {
	return runWithRefresh(cmd, func(cmd *cobra.Command, snap *types.Snapshot) error {
		if jsonOutput {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(snap)
		}
		if err := cli.RenderOverview(cmd.OutOrStdout(), snap); err != nil {
			return &cli.RenderError{Function: "overview", Cause: err}
		}
		return nil
	})
}
