// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package pool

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

var poolCmd = &cobra.Command{
	Use:   "pool",
	Short: "Resource pools, including SDN VNet members",
}

var listCmd = &cobra.Command{
	Use: "list", Short: "List resource pools", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.Pools()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var vnetCmd = &cobra.Command{
	Use:   "vnet <pool> <zone/vnet>",
	Short: "Add or remove an SDN VNet from a pool",
	Long:  "VNets use the network id vnet/<zone>/<vnet>. A VNet may belong to several pools.",
	Args:  cobra.ExactArgs(2), SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		remove, _ := cmd.Flags().GetBool("remove")
		form := map[string]string{
			"poolid":  args[0],
			"network": "vnet/" + args[1],
		}
		if remove {
			form["delete"] = "1"
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		// Removing a VNet takes it away from the users of the pool.
		if remove {
			if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Remove VNet %s from pool %s (pool users lose access to it)?", args[1], args[0])); err != nil {
				return err
			}
		}
		data, err := client.UpdatePool(form)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"pool": args[0], "network": form["network"], "removed": remove, "result": data})
	},
}

var tokensCmd = &cobra.Command{
	Use: "tokens <userid>", Short: "List API tokens for a user", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.APITokens(args[0])
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var accessCmd = &cobra.Command{
	Use:   "access",
	Short: "API token listing",
}

// Init registers pool and token commands.
func Init(root *cobra.Command) {
	prompt.AddYesFlag(vnetCmd)
	vnetCmd.Flags().Bool("remove", false, "Remove the VNet from the pool")
	poolCmd.AddCommand(listCmd, vnetCmd)
	accessCmd.AddCommand(tokensCmd)
	root.AddCommand(poolCmd, accessCmd)
}
