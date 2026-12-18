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

package instance

import (
	"fmt"
	"time"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var rebootCmd = &cobra.Command{
	Use:           "reboot <vmid>",
	Short:         "Reboot VM or container",
	Args:          cobra.ExactArgs(1),
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		vmid := args[0]

		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Find node
		node, instanceType, err := FindInstance(client, vmid)
		if err != nil {
			return err
		}

		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Reboot %s %s on %s?", instanceType, vmid, node)); err != nil {
			return err
		}
		upid, err := client.RebootInstance(node, vmid, instanceType)
		if err != nil {
			return fmt.Errorf("failed to reboot: %w", err)
		}
		if err := finishTask(cmd, client, node, vmid, upid); err != nil {
			return err
		}
		// The reboot task ends once the guest has shut down; Proxmox VE then
		// starts it again in the background. Wait until it reports running.
		if noWait, _ := cmd.Flags().GetBool("no-wait"); !noWait {
			timeout, _ := cmd.Flags().GetInt("timeout")
			if err := waitUntilRunning(client, node, vmid, instanceType, time.Duration(timeout)*time.Second); err != nil {
				return err
			}
		}

		return output.PrintSuccess(doneMessage(cmd, fmt.Sprintf("Instance %s rebooted successfully", vmid), fmt.Sprintf("Reboot of %s queued (task %s)", vmid, upid)), map[string]interface{}{
			"vmid":   vmid,
			"node":   node,
			"type":   instanceType,
			"action": "reboot",
		})
	},
}

func init() {
	prompt.AddYesFlag(rebootCmd)
	addWaitFlags(rebootCmd, 300)
}

// rebootPoll is the delay between status checks after a reboot. Tests shorten it.
var rebootPoll = time.Second

func waitUntilRunning(client *pve.Client, node, vmid, kind string, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		status, err := client.GetInstanceStatus(node, vmid, kind)
		if err == nil && status["status"] == "running" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("instance %s shut down for the reboot but is not running again after %s", vmid, limit)
		}
		time.Sleep(rebootPoll)
	}
}
