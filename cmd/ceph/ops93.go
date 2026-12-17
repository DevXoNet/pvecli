// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package ceph

import (
	"fmt"

	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var flagsCmd = &cobra.Command{
	Use: "flags", Short: "Show cluster-wide Ceph flags", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.CephFlags()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var flagCmd = &cobra.Command{
	Use: "flag <name> <set|unset>", Short: "Set or clear one Ceph flag, including noautoscale", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		enabled := false
		switch args[1] {
		case "set":
			enabled = true
		case "unset":
			enabled = false
		default:
			return fmt.Errorf("action must be set or unset")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.SetCephFlag(args[0], enabled)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"flag": args[0], "enabled": enabled, "result": data})
	},
}

var restartCmd = &cobra.Command{
	Use:          "restart",
	Short:        "Rolling restart of Ceph daemons",
	Long:         "Restarts daemons one at a time and can pause the PG autoscaler with `ceph flag noautoscale set` before an upgrade.",
	SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		form := map[string]string{}
		service, _ := cmd.Flags().GetString("service")
		if service != "" {
			form["service-type"] = service
		}
		if cmd.Flags().Changed("only-outdated") {
			value, _ := cmd.Flags().GetBool("only-outdated")
			form["only-outdated"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("dry-run") {
			value, _ := cmd.Flags().GetBool("dry-run")
			form["dry-run"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("resume") {
			value, _ := cmd.Flags().GetBool("resume")
			form["resume"] = pve.BoolForm(value)
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		var data interface{}
		if cephNode != "" && (service == "" || service == "osd") {
			data, err = client.CephRestartNode(cephNode, form)
		} else {
			if service == "" {
				return fmt.Errorf("--service is required for a cluster-wide restart")
			}
			data, err = client.CephRestartBulk(form)
		}
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var releasesCmd = &cobra.Command{
	Use: "releases", Short: "List Ceph releases that can be installed, including Umbrella", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := client.ResolveNode(cephNode)
		if err != nil {
			return err
		}
		data, err := client.CephReleases(node)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": node, "releases": data})
	},
}

func init() {
	restartCmd.Flags().String("service", "", "Daemon type for a cluster-wide restart: mon, mgr, mds, or osd")
	restartCmd.Flags().Bool("only-outdated", false, "Restart only OSDs running an older binary")
	restartCmd.Flags().Bool("dry-run", false, "Print the restart plan without restarting")
	restartCmd.Flags().Bool("resume", false, "Resume an interrupted per-node OSD restart")
	cephCmd.AddCommand(flagsCmd, flagCmd, restartCmd, releasesCmd)
}
