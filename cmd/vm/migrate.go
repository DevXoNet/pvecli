// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package vm

import (
	"fmt"
	"strconv"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var (
	migrateTarget     string
	migrateOnline     bool
	migrateWait       bool
	migrateTimeout    int
	migrateSkipConfig bool
	migrateConntrack  bool
)

var migrateCmd = &cobra.Command{
	Use:           "migrate <vmid/ctid> --target <node>",
	Short:         "Migrate a VM or container to another node",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if migrateTarget == "" {
			return fmt.Errorf("--target is required")
		}

		id, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Errorf("invalid ID: %s", args[0])
		}

		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		client := pve.NewClient(cfg)

		// Find current node and type
		node, vmType, err := client.FindVM(id)
		if err != nil {
			return err
		}

		fmt.Printf("Migrating %s/%d from %s to %s (online=%v) ...\n", vmType, id, node, migrateTarget, migrateOnline)
		taskID, err := client.Migrate(node, id, vmType, pve.MigrateOptions{
			Target:             migrateTarget,
			Online:             migrateOnline,
			SkipConfigCheck:    migrateSkipConfig,
			WithConntrackState: migrateConntrack,
		})
		if err != nil {
			return err
		}

		fmt.Printf("Task started: %s\n", taskID)
		if migrateWait {
			fmt.Println("Waiting for migration to complete...")
			if migrateTimeout <= 0 {
				migrateTimeout = 600
			}
			if err := client.WaitForTask(node, taskID, migrateTimeout); err != nil {
				return fmt.Errorf("migration failed: %w", err)
			}

			// Output success
			data := map[string]interface{}{
				"vmid":        id,
				"type":        vmType,
				"source_node": node,
				"target_node": migrateTarget,
				"online":      migrateOnline,
				"task_id":     taskID,
			}
			return output.PrintSuccess("Migration completed successfully", data)
		} else {
			fmt.Println("Hint: use --wait to wait for completion")
			data := map[string]interface{}{
				"vmid":        id,
				"type":        vmType,
				"source_node": node,
				"target_node": migrateTarget,
				"online":      migrateOnline,
				"task_id":     taskID,
			}
			return output.PrintSuccess("Migration task started", data)
		}
	},
}

func init() {
	migrateCmd.Flags().StringVar(&migrateTarget, "target", "", "Target node (required)")
	migrateCmd.Flags().BoolVar(&migrateOnline, "online", false, "Use online migration when the guest is running")
	migrateCmd.Flags().BoolVar(&migrateWait, "wait", false, "Wait until the migration task finishes")
	migrateCmd.Flags().IntVar(&migrateTimeout, "timeout", 600, "Seconds to wait for the migration task")
	migrateCmd.Flags().BoolVar(&migrateSkipConfig, "skip-config-check", false, "Skip the Proxmox VE 9.3 check that the target can parse the guest configuration")
	migrateCmd.Flags().BoolVar(&migrateConntrack, "with-conntrack-state", false, "Migrate conntrack entries for a running VM")
}
