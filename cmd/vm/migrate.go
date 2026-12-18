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
	"pvecli/internal/prompt"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var (
	migrateTarget     string
	migrateOnline     bool
	migrateWait       bool
	migrateTimeout    int
	migrateRestart    bool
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

		if err := checkMigration(client, node, vmType, id); err != nil {
			return err
		}

		question := fmt.Sprintf("Migrate %s %d from %s to %s?", vmType, id, node, migrateTarget)
		if migrateRestart {
			question = fmt.Sprintf("Migrate %s %d from %s to %s with --restart (the container is stopped and started again)?", vmType, id, node, migrateTarget)
		}
		if err := prompt.ConfirmCmd(cmd, question); err != nil {
			return err
		}
		output.Progressf("Migrating %s/%d from %s to %s (online=%v) ...\n", vmType, id, node, migrateTarget, migrateOnline)
		taskID, err := client.Migrate(node, id, vmType, pve.MigrateOptions{
			Target:             migrateTarget,
			Online:             migrateOnline,
			SkipConfigCheck:    migrateSkipConfig,
			WithConntrackState: migrateConntrack,
			Restart:            migrateRestart,
		})
		if err != nil {
			return err
		}

		output.Progressf("Task started: %s\n", taskID)
		if migrateWait {
			output.Progressf("Waiting for migration to complete...\n")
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
			output.Progressf("Hint: use --wait to wait for completion\n")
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

// checkMigration rejects requests that Proxmox VE would refuse, with a hint
// that says what to do instead.
func checkMigration(client *pve.Client, node, vmType string, id int) error {
	if migrateTarget == node {
		return fmt.Errorf("%s %d is already on node %s", vmType, id, node)
	}
	// These checks only give better messages; if a lookup fails, Proxmox VE
	// still validates the request itself.
	if nodes, err := client.GetNodes(); err == nil {
		known := false
		for _, n := range nodes {
			known = known || n.Node == migrateTarget
		}
		if !known {
			return fmt.Errorf("target node %q is not part of the cluster", migrateTarget)
		}
	}
	status, err := client.GetInstanceStatus(node, strconv.Itoa(id), vmType)
	if err != nil || status["status"] != "running" {
		return nil
	}
	if vmType == "lxc" && migrateOnline && !migrateRestart {
		return fmt.Errorf("containers cannot be migrated live; use --restart to stop, move and start container %d", id)
	}
	if vmType == "qemu" && !migrateOnline {
		return fmt.Errorf("VM %d is running: add --online for a live migration, or shut it down first", id)
	}
	if vmType == "lxc" && !migrateRestart {
		return fmt.Errorf("container %d is running: add --restart (it is stopped, moved and started again), or shut it down first", id)
	}
	return nil
}

func init() {
	prompt.AddYesFlag(migrateCmd)
	migrateCmd.Flags().BoolVar(&migrateRestart, "restart", false, "Containers: stop, migrate and start a running container")
	migrateCmd.Flags().StringVar(&migrateTarget, "target", "", "Target node (required)")
	migrateCmd.Flags().BoolVar(&migrateOnline, "online", false, "Use online migration when the guest is running")
	migrateCmd.Flags().BoolVar(&migrateWait, "wait", false, "Wait until the migration task finishes")
	migrateCmd.Flags().IntVar(&migrateTimeout, "timeout", 600, "Seconds to wait for the migration task")
	migrateCmd.Flags().BoolVar(&migrateSkipConfig, "skip-config-check", false, "Skip the Proxmox VE 9.3 check that the target can parse the guest configuration")
	migrateCmd.Flags().BoolVar(&migrateConntrack, "with-conntrack-state", false, "Migrate conntrack entries for a running VM")
}
