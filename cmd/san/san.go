// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package san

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

var nodeName string

var sanCmd = &cobra.Command{
	Use:   "san",
	Short: "Shared SAN, multipath, and NVMe over Fabrics",
	Long:  "Cluster-wide SAN status, iSCSI multipath, and NVMe over Fabrics from Proxmox VE 9.3.",
}

var statusCmd = &cobra.Command{
	Use:           "status",
	Short:         "Show cluster SAN and multipath health",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.SANStatus()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var lunsCmd = &cobra.Command{
	Use:           "luns",
	Short:         "List SAN LUNs and paths on a node",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := client.ResolveNode(nodeName)
		if err != nil {
			return err
		}
		data, err := client.SANLuns(node)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": node, "luns": data})
	},
}

var iscsiCmd = &cobra.Command{
	Use:           "iscsi",
	Short:         "Show the node iSCSI initiator",
	Long:          "Growing an existing iSCSI LUN still needs a manual rescan on each node. New LUNs are discovered when the storage is activated.",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := client.ResolveNode(nodeName)
		if err != nil {
			return err
		}
		data, err := client.SANISCSIStatus(node)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": node, "iscsi": data})
	},
}

var nvmeCmd = &cobra.Command{
	Use:   "nvmeof",
	Short: "NVMe over Fabrics identity, controllers, and discovery",
}

var nvmeStatusCmd = &cobra.Command{
	Use:           "status",
	Short:         "Show the NVMe host identity",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return nodeCall(func(client *pve.Client, node string) (interface{}, error) {
			return client.SANNVMeStatus(node)
		}, "nvmeof")
	},
}

var nvmeControllersCmd = &cobra.Command{
	Use:           "controllers",
	Short:         "List connected NVMe over Fabrics controllers",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return nodeCall(func(client *pve.Client, node string) (interface{}, error) {
			return client.SANNVMeControllers(node)
		}, "controllers")
	},
}

var nvmeScanCmd = &cobra.Command{
	Use:           "scan",
	Short:         "Discover NVMe over TCP subsystems",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		portal, _ := cmd.Flags().GetString("portal")
		if portal == "" {
			return fmt.Errorf("--portal is required")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := client.ResolveNode(nodeName)
		if err != nil {
			return err
		}
		data, err := client.ScanNVMeoF(node, portal)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": node, "portal": portal, "subsystems": data})
	},
}

var multipathCmd = &cobra.Command{
	Use:   "multipath",
	Short: "Cluster-wide multipath entries and overrides",
}

var multipathListCmd = &cobra.Command{
	Use:           "list",
	Short:         "List explicit multipath WWID entries",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.MultipathWWIDs()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var multipathAddCmd = &cobra.Command{
	Use:           "add",
	Short:         "Add an explicit multipath entry",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		wwid, _ := cmd.Flags().GetString("wwid")
		if wwid == "" {
			return fmt.Errorf("--wwid is required")
		}
		form := map[string]string{"wwid": wwid}
		addString(cmd, form, "alias", "alias")
		addString(cmd, form, "nodes", "nodes")
		addString(cmd, form, "no-path-retry", "no-path-retry")
		if cmd.Flags().Changed("paths-expected") {
			value, _ := cmd.Flags().GetInt("paths-expected")
			form["paths-expected"] = fmt.Sprintf("%d", value)
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Put device %s under multipath on every node?", form["wwid"])); err != nil {
			return err
		}
		data, err := client.AddMultipathWWID(form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var multipathSetCmd = &cobra.Command{
	Use:           "set <wwid>",
	Short:         "Update an explicit multipath entry",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form := map[string]string{}
		addString(cmd, form, "alias", "alias")
		addString(cmd, form, "nodes", "nodes")
		addString(cmd, form, "no-path-retry", "no-path-retry")
		addString(cmd, form, "delete", "delete")
		if cmd.Flags().Changed("paths-expected") {
			value, _ := cmd.Flags().GetInt("paths-expected")
			form["paths-expected"] = fmt.Sprintf("%d", value)
		}
		if len(form) == 0 {
			return fmt.Errorf("set at least one multipath field")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Change the multipath settings of %s (%s)?", args[0], prompt.Keys(form))); err != nil {
			return err
		}
		data, err := client.UpdateMultipathWWID(args[0], form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var multipathDeleteCmd = &cobra.Command{
	Use:           "delete <wwid>",
	Short:         "Remove an explicit multipath entry",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Remove multipath entry %s?", args[0])); err != nil {
			return err
		}
		if _, err := client.DeleteMultipathWWID(args[0]); err != nil {
			return err
		}
		return output.PrintSuccess("multipath entry removed", map[string]interface{}{"wwid": args[0]})
	},
}

var multipathOverridesCmd = &cobra.Command{
	Use:           "overrides",
	Short:         "Show or replace multipath.conf override sections",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("set") {
			value, _ := cmd.Flags().GetString("set")
			if err := prompt.ConfirmCmd(cmd, "Replace the cluster-wide multipath overrides?"); err != nil {
				return err
			}
			data, err := client.SetMultipathOverrides(value)
			if err != nil {
				return err
			}
			return output.Print(data)
		}
		data, err := client.MultipathOverrides()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

func nodeCall(fetch func(*pve.Client, string) (interface{}, error), key string) error {
	client, err := newClient()
	if err != nil {
		return err
	}
	node, err := client.ResolveNode(nodeName)
	if err != nil {
		return err
	}
	data, err := fetch(client, node)
	if err != nil {
		return err
	}
	return output.Print(map[string]interface{}{"node": node, key: data})
}

func addString(cmd *cobra.Command, form map[string]string, flag, key string) {
	if cmd.Flags().Changed(flag) {
		value, _ := cmd.Flags().GetString(flag)
		form[key] = value
	}
}

// Init registers SAN commands.
func Init(root *cobra.Command) {
	// Node-local reads take --node; the SAN status and multipath settings are
	// cluster-wide, so --node is accepted there only for old scripts.
	for _, cmd := range []*cobra.Command{lunsCmd, iscsiCmd, nvmeStatusCmd, nvmeControllersCmd, nvmeScanCmd} {
		cmd.Flags().StringVar(&nodeName, "node", "", "Node to query (first online node by default)")
	}
	statusCmd.Flags().StringVar(&nodeName, "node", "", "Has no effect: the SAN status is cluster-wide")
	_ = statusCmd.Flags().MarkDeprecated("node", "it has no effect; the SAN status is cluster-wide")
	multipathCmd.PersistentFlags().StringVar(&nodeName, "node", "", "Has no effect: multipath settings are cluster-wide")
	_ = multipathCmd.PersistentFlags().MarkDeprecated("node", "it has no effect; multipath settings are cluster-wide")
	nvmeScanCmd.Flags().String("portal", "", "Discovery portal, host or [IPv6] with an optional port")
	multipathAddCmd.Flags().String("wwid", "", "WWID of the LUN")
	multipathAddCmd.Flags().String("alias", "", "Multipath map alias")
	multipathAddCmd.Flags().String("nodes", "", "Nodes that should assemble the map")
	multipathAddCmd.Flags().String("no-path-retry", "", "Action or retry count when all paths are down")
	multipathAddCmd.Flags().Int("paths-expected", 0, "Paths each node should have")
	multipathSetCmd.Flags().String("alias", "", "Multipath map alias")
	multipathSetCmd.Flags().String("nodes", "", "Nodes that should assemble the map")
	multipathSetCmd.Flags().String("no-path-retry", "", "Action or retry count when all paths are down")
	multipathSetCmd.Flags().String("delete", "", "Comma-separated settings to unset")
	multipathSetCmd.Flags().Int("paths-expected", 0, "Paths each node should have")
	multipathOverridesCmd.Flags().String("set", "", "Replacement multipath.conf override sections; omit the flag to read them")
	nvmeCmd.AddCommand(nvmeStatusCmd, nvmeControllersCmd, nvmeScanCmd)
	multipathCmd.AddCommand(multipathListCmd, multipathAddCmd, multipathSetCmd, multipathDeleteCmd, multipathOverridesCmd)
	sanCmd.AddCommand(statusCmd, lunsCmd, iscsiCmd, nvmeCmd, multipathCmd)
	root.AddCommand(sanCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(multipathOverridesCmd)
	prompt.AddYesFlag(multipathSetCmd)
	prompt.AddYesFlag(multipathAddCmd)
	prompt.AddYesFlag(multipathDeleteCmd)
}
