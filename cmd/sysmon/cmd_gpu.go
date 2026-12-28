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

var gpuIndex int

var gpuCmd = &cobra.Command{
	Use:   "gpu",
	Short: "Display GPU information",
	Long:  "Display NVIDIA GPU utilization, memory, clocks, power, PCIe throughput, and ECC status.",
	RunE:  runGPUCmd,
}

func init() {
	gpuCmd.Flags().IntVar(&gpuIndex, "index", -1, "GPU index to display (0-based); omit to show all GPUs")
	rootCmd.AddCommand(gpuCmd)
}

func runGPUCmd(cmd *cobra.Command, _ []string) error {
	return runWithRefresh(cmd, func(cmd *cobra.Command, snap *types.Snapshot) error {
		if gpuIndex >= 0 {
			gpu, filterErr := filterGPUByIndex(snap.GPUs, gpuIndex)
			if filterErr != nil {
				return filterErr
			}
			snap.GPUs = []types.GPUInfo{gpu}
		}
		if jsonOutput {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
				GPUs interface{} `json:"gpus"`
			}{
				GPUs: snap.GPUs,
			})
		}
		if err := cli.RenderGPU(cmd.OutOrStdout(), snap); err != nil {
			return &cli.RenderError{Function: "gpu", Cause: err}
		}
		return nil
	})
}

func filterGPUByIndex(gpus []types.GPUInfo, index int) (types.GPUInfo, error) {
	for _, g := range gpus {
		if g.Index == index {
			return g, nil
		}
	}
	return types.GPUInfo{}, &types.GPUIndexNotFoundError{
		Index:     index,
		Available: len(gpus),
	}
}
