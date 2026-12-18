// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package replication

import (
	"fmt"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

func newClient() (*pve.Client, error) {
	cfg, err := config.LoadConfig()
	if err != nil {
		return nil, err
	}
	return pve.NewClient(cfg), nil
}

var replicationCmd = &cobra.Command{
	Use:   "replication",
	Short: "Guest storage replication jobs",
}

var listCmd = &cobra.Command{
	Use: "list", Short: "List replication jobs", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.ReplicationJobs()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var createCmd = &cobra.Command{
	Use: "create <id>", Short: "Create a replication job", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		target, _ := cmd.Flags().GetString("target")
		if target == "" {
			return fmt.Errorf("--target is required")
		}
		form := map[string]string{"id": args[0], "type": "local", "target": target}
		fill(cmd, form)
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.CreateReplicationJob(form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var updateCmd = &cobra.Command{
	Use: "update <id>", Short: "Update a replication job", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form := map[string]string{}
		fill(cmd, form)
		if len(form) == 0 {
			return fmt.Errorf("set at least one replication field")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Change replication job %s (%s)?", args[0], prompt.Keys(form))); err != nil {
			return err
		}
		data, err := client.UpdateReplicationJob(args[0], form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var deleteCmd = &cobra.Command{
	Use: "delete <id>", Short: "Mark a replication job for removal", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Remove replication job %s (its replicated volumes are deleted on the target)?", args[0])); err != nil {
			return err
		}
		if _, err := client.DeleteReplicationJob(args[0]); err != nil {
			return err
		}
		return output.PrintSuccess("replication job marked for removal", map[string]interface{}{"id": args[0]})
	},
}

func fill(cmd *cobra.Command, form map[string]string) {
	if cmd.Flags().Changed("schedule") {
		value, _ := cmd.Flags().GetString("schedule")
		form["schedule"] = value
	}
	if cmd.Flags().Changed("comment") {
		value, _ := cmd.Flags().GetString("comment")
		form["comment"] = value
	}
	if cmd.Flags().Changed("rate") {
		value, _ := cmd.Flags().GetString("rate")
		form["rate"] = value
	}
	if cmd.Flags().Changed("skip-freeze-fs") {
		value, _ := cmd.Flags().GetBool("skip-freeze-fs")
		form["skip-freeze-fs"] = pve.BoolForm(value)
	}
	if cmd.Flags().Changed("disable") {
		value, _ := cmd.Flags().GetBool("disable")
		form["disable"] = pve.BoolForm(value)
	}
}

func jobFlags(cmd *cobra.Command, withTarget bool) {
	if withTarget {
		cmd.Flags().String("target", "", "Target node")
	}
	cmd.Flags().String("schedule", "", "Replication schedule")
	cmd.Flags().String("comment", "", "Description")
	cmd.Flags().String("rate", "", "Rate limit in MB/s")
	cmd.Flags().Bool("skip-freeze-fs", false, "Skip freezing and thawing the guest filesystem")
	cmd.Flags().Bool("disable", false, "Disable the job")
}

// Init registers replication commands.
func Init(root *cobra.Command) {
	jobFlags(createCmd, true)
	jobFlags(updateCmd, false)
	replicationCmd.AddCommand(listCmd, createCmd, updateCmd, deleteCmd)
	root.AddCommand(replicationCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(updateCmd)
	prompt.AddYesFlag(deleteCmd)
}
