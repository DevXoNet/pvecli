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

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var RootCmd *cobra.Command

var startCmd = &cobra.Command{
	SilenceUsage:  true, // Don't show usage on error
	SilenceErrors: true, // Don't show error: prefix
	Use:           "start <vmid/ctid>",
	Short:         "Start VM or container by ID (node auto-detected)",
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		vmid := args[0]
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		client := pve.NewClient(cfg)
		node, vmType, err := FindInstance(client, vmid)
		if err != nil {
			return err
		}
		var form map[string]string
		if cmd.Flags().Changed("sync-time-on-resume") {
			if vmType != "qemu" {
				return fmt.Errorf("--sync-time-on-resume applies to VMs only")
			}
			enabled, _ := cmd.Flags().GetBool("sync-time-on-resume")
			form = map[string]string{"sync-time-on-resume": pve.BoolForm(enabled)}
		}
		upid, err := client.VMActionForm(node, vmType, vmid, "start", form)
		if err != nil {
			return err
		}
		if err := finishTask(cmd, client, node, vmid, upid); err != nil {
			return err
		}

		// Output success message
		data := map[string]interface{}{
			"vmid": vmid,
			"node": node,
			"type": vmType,
		}
		return output.PrintSuccess(doneMessage(cmd, fmt.Sprintf("VM/CT %s started successfully", vmid), fmt.Sprintf("Start of VM/CT %s queued (task %s)", vmid, upid)), data)
	},
}

func init() {
	addWaitFlags(startCmd, 120)
	startCmd.Flags().Bool("sync-time-on-resume", false, "Override the guest-agent clock sync when starting a hibernated VM")
}
