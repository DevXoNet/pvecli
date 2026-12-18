// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package instance

import (
	"fmt"

	"github.com/spf13/cobra"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"
)

var rollbackSyncTime bool

var snapshotRollbackCmd = &cobra.Command{
	Use:           "rollback <vmid>",
	Short:         "Roll a guest back to a snapshot",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if snapshotName == "" {
			return fmt.Errorf("--name is required")
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		client := pve.NewClient(cfg)
		node, kind, err := FindInstance(client, args[0])
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Roll guest %s back to snapshot %q? Changes made since the snapshot are lost", args[0], snapshotName)); err != nil {
			return err
		}
		form := map[string]string{}
		if cmd.Flags().Changed("sync-time-on-resume") && kind == "qemu" {
			form["sync-time-on-resume"] = pve.BoolForm(rollbackSyncTime)
		}
		data, err := client.RollbackSnapshot(node, kind, args[0], snapshotName, form)
		if err != nil {
			return err
		}
		taskID, _ := data.(string)
		if err := waitForGuestTask(client, node, taskID, snapshotTimeout); err != nil {
			return fmt.Errorf("rollback to %s failed: %w", snapshotName, err)
		}
		return output.PrintSuccess(fmt.Sprintf("Guest %s rolled back to snapshot '%s'", args[0], snapshotName), map[string]interface{}{
			"vmid": args[0], "node": node, "type": kind, "snapshot": snapshotName, "task_id": taskID,
		})
	},
}

func init() {
	snapshotRollbackCmd.Flags().StringVar(&snapshotName, "name", "", "Snapshot name")
	snapshotRollbackCmd.Flags().BoolVar(&rollbackSyncTime, "sync-time-on-resume", false, "Override guest clock sync after a RAM rollback")
	snapshotRollbackCmd.Flags().IntVar(&snapshotTimeout, "timeout", 300, "Seconds to wait for the rollback task")
	_ = snapshotRollbackCmd.MarkFlagRequired("name")
	snapshotCmd.AddCommand(snapshotRollbackCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(snapshotRollbackCmd)
}
