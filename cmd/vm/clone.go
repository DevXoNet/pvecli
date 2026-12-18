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
	"errors"
	"fmt"
	"strconv"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var (
	cloneNewID       int
	cloneName        string
	cloneDescription string
	clonePool        string
	cloneStorage     string
	cloneFull        bool
	cloneStart       bool
)

var cloneCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "clone <template-vmid>",
	Short:         "Clone a VM template",
	Long: `Clone a VM template to create a new VM.

Default mode is Full Clone (independent copy). Linked Clone is optional for same-node fast clones.

Examples:
  # Full clone (default, independent copy)
  pvecli vm clone 9005 --new-id 107 --name web-server-01

  # Linked clone (same node only, fast and space-efficient)
  pvecli vm clone 9005 --new-id 107 --name web-server-01 --full=false

  # Clone with custom storage (typically for full clone)
  pvecli vm clone 9005 --new-id 107 --name web-server-01 --storage local-lvm

  # Clone and start immediately
  pvecli vm clone 9005 --new-id 107 --name web-server-01 --start`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		templateID, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Errorf("invalid template ID: %s", args[0])
		}

		if cloneNewID == 0 {
			return fmt.Errorf("--new-id is required")
		}

		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}

		client := pve.NewClient(cfg)

		// Pre-check: ensure new ID is not already in use anywhere in the cluster.
		// Any error other than "not found" means the check itself failed.
		if _, _, err := client.FindVM(cloneNewID); err == nil {
			return fmt.Errorf("new VM ID %d is already in use", cloneNewID)
		} else if !errors.Is(err, pve.ErrNotFound) {
			return fmt.Errorf("cannot check whether VM ID %d is free: %w", cloneNewID, err)
		}

		// Find template VM
		output.Progressf("Looking for template VM %d...\n", templateID)
		node, vmType, err := client.FindVM(templateID)
		if err != nil {
			return fmt.Errorf("template VM %d not found: %w", templateID, err)
		}

		// Verify it's a template
		vmConfig, err := client.GetVMConfig(node, strconv.Itoa(templateID))
		if err != nil {
			return fmt.Errorf("failed to get template config: %w", err)
		}

		isTemplate := false
		if template, ok := vmConfig["template"]; ok {
			if tplVal, ok := template.(float64); ok && tplVal == 1 {
				isTemplate = true
			}
		}

		if !isTemplate {
			return fmt.Errorf("VM %d is not a template", templateID)
		}

		// Target node is always the source node (cross-node clone via API is not supported here)
		targetNode := node

		// Prepare clone parameters
		cloneMode := "full"
		if !cloneFull {
			cloneMode = "linked"
		}

		// Generate name if not provided
		if cloneName == "" {
			cloneName = fmt.Sprintf("vm-%d", cloneNewID)
		}

		output.Progressf("\n╔════════════════════════════════════════╗\n")
		output.Progressf("║         Cloning VM Template            ║\n")
		output.Progressf("╚════════════════════════════════════════╝\n\n")
		output.Progressf("Template ID:   %d\n", templateID)
		output.Progressf("New VM ID:     %d\n", cloneNewID)
		output.Progressf("Name:          %s\n", cloneName)
		output.Progressf("Source Node:   %s\n", node)
		output.Progressf("Target Node:   %s\n", targetNode)
		output.Progressf("Clone Mode:    %s\n", cloneMode)
		if cloneStorage != "" {
			output.Progressf("Storage:       %s\n", cloneStorage)
		}
		if clonePool != "" {
			output.Progressf("Pool:          %s\n", clonePool)
		}
		output.Progressf("\n")

		// Execute clone
		output.Progressf("Cloning VM %d -> %d...\n", templateID, cloneNewID)

		taskID, err := client.CloneVM(node, templateID, vmType, pve.CloneParams{
			NewID:       cloneNewID,
			Name:        cloneName,
			Description: cloneDescription,
			Target:      targetNode,
			Pool:        clonePool,
			Storage:     cloneStorage,
			Full:        cloneFull,
		})
		if err != nil {
			return fmt.Errorf("clone failed: %w", err)
		}

		output.Progressf("Clone task started: %s\n", taskID)
		output.Progressf("Waiting for clone to complete...\n")

		// Wait for task to complete
		err = client.WaitForTask(targetNode, taskID, 300) // 5 minute timeout
		if err != nil {
			return fmt.Errorf("clone task failed: %w", err)
		}

		output.Progressf("\n✓ VM %d cloned successfully to VM %d\n", templateID, cloneNewID)

		// Start VM if requested
		if cloneStart {
			output.Progressf("\nStarting VM %d...\n", cloneNewID)
			err = client.StartVM(targetNode, cloneNewID, vmType)
			if err != nil {
				return fmt.Errorf("failed to start VM: %w", err)
			}
			output.Progressf("✓ VM %d started successfully\n", cloneNewID)
		}

		// Prepare output data
		outputFormat := config.GetOutputFormat()
		if outputFormat == config.OutputFormatJSON || outputFormat == config.OutputFormatYAML {
			// Structured output for JSON/YAML
			data := map[string]interface{}{
				"template_id": templateID,
				"new_vm_id":   cloneNewID,
				"name":        cloneName,
				"node":        targetNode,
				"mode":        cloneMode,
				"started":     cloneStart,
			}
			if cloneStorage != "" {
				data["storage"] = cloneStorage
			}
			if clonePool != "" {
				data["pool"] = clonePool
			}
			return output.PrintSuccess(fmt.Sprintf("VM %d cloned successfully to VM %d", templateID, cloneNewID), data)
		}

		// Text output with formatted display
		fmt.Println("\n╔════════════════════════════════════════╗")
		fmt.Println("║           Clone Complete               ║")
		fmt.Println("╚════════════════════════════════════════╝")
		fmt.Printf("\nNew VM ID: %d\n", cloneNewID)
		fmt.Printf("Name:      %s\n", cloneName)
		fmt.Printf("Node:      %s\n", targetNode)
		fmt.Printf("Mode:      %s clone\n", cloneMode)
		if cloneStart {
			fmt.Printf("Status:    running\n")
		} else {
			fmt.Printf("Status:    stopped\n")
			fmt.Printf("\nTo start the VM, run:\n")
			fmt.Printf("  pvecli start %d\n", cloneNewID)
		}

		return nil
	},
}

func init() {
	cloneCmd.Flags().IntVar(&cloneNewID, "new-id", 0, "ID for the new VM (required)")
	cloneCmd.Flags().StringVar(&cloneName, "name", "", "Name for the new VM")
	cloneCmd.Flags().StringVar(&cloneDescription, "description", "", "Description for the new VM")
	cloneCmd.Flags().StringVar(&clonePool, "pool", "", "Resource pool")
	cloneCmd.Flags().StringVar(&cloneStorage, "storage", "", "Target storage for a full clone")
	cloneCmd.Flags().BoolVar(&cloneFull, "full", true, "Full clone. Pass --full=false for a linked clone on the same node")
	cloneCmd.Flags().BoolVar(&cloneStart, "start", false, "Start the new VM when the clone finishes")
	_ = cloneCmd.MarkFlagRequired("new-id")
}
