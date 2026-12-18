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

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var templateCmd = &cobra.Command{
	Use:           "template <vmid>",
	Short:         "Convert VM to template",
	Long:          "Convert a VM into a template (cannot be undone easily)",
	Args:          cobra.ExactArgs(1),
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		vmid := args[0]
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Convert VM %s into a template? This cannot be undone", vmid)); err != nil {
			return err
		}

		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Find node
		node, instanceType, err := client.FindNodeByVMID(vmid)
		if err != nil {
			return err
		}

		if instanceType != "qemu" {
			return fmt.Errorf("only VMs can be converted to templates")
		}

		// Convert to template
		err = client.CreateTemplate(node, vmid)
		if err != nil {
			return fmt.Errorf("failed to create template: %w", err)
		}

		return output.PrintSuccess(fmt.Sprintf("VM %s converted to template successfully", vmid), map[string]interface{}{
			"vmid":   vmid,
			"node":   node,
			"action": "template",
		})
	},
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(templateCmd)
}
