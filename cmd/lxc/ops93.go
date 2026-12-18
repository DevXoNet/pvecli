// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package lxc

import (
	"fmt"

	"github.com/spf13/cobra"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"
)

var (
	lxcDisk    string
	lxcSize    string
	lxcTimeout int
)

var templateCmd = &cobra.Command{
	Use:   "template <ctid>",
	Short: "Convert a container to a template",
	Long:  "Containers with volumes on LVM can be converted. Those templates support full clones.",
	Args:  cobra.ExactArgs(1), SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := lxcClient()
		if err != nil {
			return err
		}
		node, kind, err := client.FindNodeByVMID(args[0])
		if err != nil {
			return err
		}
		if kind != "lxc" {
			return fmt.Errorf("%s is not a container", args[0])
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Convert container %s into a template? This cannot be undone", args[0])); err != nil {
			return err
		}
		data, err := client.ConvertContainerTemplate(node, args[0])
		if err != nil {
			return err
		}
		upid, err := client.WaitIfTask(node, data, true, 300)
		if err != nil {
			return err
		}
		return output.PrintSuccess(fmt.Sprintf("Container %s converted to template", args[0]), map[string]interface{}{"vmid": args[0], "node": node, "task_id": upid})
	},
}

var resizeCmd = &cobra.Command{
	Use:   "resize <ctid>",
	Short: "Resize a container mount point and wait for the task result",
	Args:  cobra.ExactArgs(1), SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if lxcDisk == "" || lxcSize == "" {
			return fmt.Errorf("--size is required (for example --size +5G)")
		}
		client, err := lxcClient()
		if err != nil {
			return err
		}
		node, kind, err := client.FindNodeByVMID(args[0])
		if err != nil {
			return err
		}
		if kind != "lxc" {
			return fmt.Errorf("%s is not a container", args[0])
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Resize %s of container %s on %s to %s (a volume cannot be shrunk again)?", lxcDisk, args[0], node, lxcSize)); err != nil {
			return err
		}
		taskID, err := client.ResizeVolume(node, "lxc", args[0], lxcDisk, lxcSize)
		if err != nil {
			return err
		}
		if taskID != "" {
			if lxcTimeout <= 0 {
				lxcTimeout = 300
			}
			if err := client.WaitForTask(node, taskID, lxcTimeout); err != nil {
				return fmt.Errorf("container resize failed: %w", err)
			}
		}
		return output.PrintSuccess("container volume resized", map[string]interface{}{
			"vmid": args[0], "node": node, "disk": lxcDisk, "size": lxcSize, "task_id": taskID,
		})
	},
}

func lxcClient() (*pve.Client, error) {
	cfg, err := config.LoadConfig()
	if err != nil {
		return nil, err
	}
	return pve.NewClient(cfg), nil
}

func init() {
	prompt.AddYesFlag(resizeCmd)
	resizeCmd.Flags().StringVar(&lxcDisk, "disk", "rootfs", "Mount point to resize")
	resizeCmd.Flags().StringVar(&lxcSize, "size", "", "New size, for example +5G")
	resizeCmd.Flags().IntVar(&lxcTimeout, "timeout", 300, "Seconds to wait for the resize task")
	lxcCmd.AddCommand(templateCmd, resizeCmd)
}

func init() {
	prompt.AddYesFlag(templateCmd)
}
