// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package sdn

import (
	"errors"
	"fmt"
	"os"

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

var sdnCmd = &cobra.Command{
	Use:   "sdn",
	Short: "SDN zones, VRFs, static routes, and fabrics",
}

var zonesCmd = &cobra.Command{Use: "zones", Short: "SDN zones"}

var zonesListCmd = &cobra.Command{
	Use: "list", Short: "List SDN zones", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.SDNZones()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var zonesCreateCmd = &cobra.Command{
	Use: "create <zone>", Short: "Create an SDN zone", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form, err := zoneForm(cmd, args[0], true)
		if err != nil {
			return err
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.CreateSDNZone(form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var zonesUpdateCmd = &cobra.Command{
	Use: "update <zone>", Short: "Update an SDN zone", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form, err := zoneForm(cmd, "", false)
		if err != nil {
			return err
		}
		if len(form) == 0 {
			return fmt.Errorf("set at least one zone field")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.UpdateSDNZone(args[0], form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var fabricsCmd = &cobra.Command{Use: "fabrics", Short: "SDN fabrics, including WireGuard status"}

var fabricsListCmd = &cobra.Command{
	Use: "list", Short: "List SDN fabrics", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.SDNFabrics()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var fabricsCreateCmd = &cobra.Command{
	Use: "create <id>", Short: "Create an SDN fabric", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		protocol, _ := cmd.Flags().GetString("protocol")
		form := map[string]string{"id": args[0], "protocol": protocol}
		addString(cmd, form, "zone", "zone")
		addString(cmd, form, "ip-prefix", "ip_prefix")
		addString(cmd, form, "ip6-prefix", "ip6_prefix")
		if cmd.Flags().Changed("keepalive") {
			value, _ := cmd.Flags().GetInt("keepalive")
			form["persistent_keepalive"] = fmt.Sprintf("%d", value)
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.CreateSDNFabric(form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var fabricsStatusCmd = &cobra.Command{
	Use: "status <fabric>", Short: "Show fabric status on a node", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return fabricCall(args[0], func(client *pve.Client, node, fabric string) (interface{}, error) {
			return client.SDNFabricStatus(node, fabric)
		})
	},
}

var fabricsNeighborsCmd = &cobra.Command{
	Use: "neighbors <fabric>", Short: "Show fabric peers, including WireGuard handshakes", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return fabricCall(args[0], clientNeighbor)
	},
}

var fabricsInterfacesCmd = &cobra.Command{
	Use: "interfaces <fabric>", Short: "Show fabric interfaces and their state", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return fabricCall(args[0], func(client *pve.Client, node, fabric string) (interface{}, error) {
			return client.SDNFabricInterfaces(node, fabric)
		})
	},
}

func clientNeighbor(client *pve.Client, node, fabric string) (interface{}, error) {
	return client.SDNFabricNeighbors(node, fabric)
}

var applyCmd = &cobra.Command{
	Use: "apply", Short: "Apply the SDN configuration", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, "Apply the pending SDN configuration on all nodes?"); err != nil {
			return err
		}
		data, err := client.ApplySDN()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

func zoneForm(cmd *cobra.Command, zone string, creating bool) (map[string]string, error) {
	form := map[string]string{}
	if zone != "" {
		form["zone"] = zone
	}
	if creating || cmd.Flags().Changed("type") {
		value, _ := cmd.Flags().GetString("type")
		form["type"] = value
	}
	if cmd.Flags().Changed("dedicated-vrf") {
		value, _ := cmd.Flags().GetBool("dedicated-vrf")
		form["dedicated-vrf"] = pve.BoolForm(value)
	}
	addString(cmd, form, "route", "route")
	addString(cmd, form, "nodes", "nodes")
	addString(cmd, form, "ipam", "ipam")
	addString(cmd, form, "mtu", "mtu")
	if cmd.Flags().Changed("bridge") {
		zoneType := form["type"]
		if zoneType == "" {
			zoneType, _ = cmd.Flags().GetString("type")
		}
		if zoneType == "simple" {
			return nil, fmt.Errorf("--bridge applies to vlan, qinq, vxlan, and evpn zones; a simple zone uses --dedicated-vrf and --route")
		}
		value, _ := cmd.Flags().GetString("bridge")
		form["bridge"] = value
	}
	return form, nil
}

func addString(cmd *cobra.Command, form map[string]string, flag, key string) {
	if cmd.Flags().Changed(flag) {
		value, _ := cmd.Flags().GetString(flag)
		form[key] = value
	}
}

func fabricCall(fabric string, fetch func(*pve.Client, string, string) (interface{}, error)) error {
	client, err := newClient()
	if err != nil {
		return err
	}
	node, err := client.ResolveNode(nodeName)
	if err != nil {
		return err
	}
	data, err := fetch(client, node, fabric)
	var partial *pve.PartialError
	if err != nil && !errors.As(err, &partial) {
		return err
	}
	if printErr := output.Print(map[string]interface{}{"node": node, "fabric": fabric, "status": data}); printErr != nil {
		return printErr
	}
	if partial != nil {
		// Show what could be read, but do not report success.
		_, _ = fmt.Fprintf(os.Stderr, "Warning: fabric %s status is incomplete: %v\n", fabric, partial)
		return &output.ExitError{Code: 1}
	}
	return nil
}

func zoneFlags(cmd *cobra.Command) {
	cmd.Flags().String("type", "simple", "Zone type")
	cmd.Flags().Bool("dedicated-vrf", false, "Isolate the zone in its own VRF")
	cmd.Flags().String("route", "", "Static route installed in the dedicated VRF")
	cmd.Flags().String("bridge", "", "Bridge for vlan, qinq, vxlan, or evpn zones")
	cmd.Flags().String("nodes", "", "Cluster nodes")
	cmd.Flags().String("ipam", "", "IPAM plugin")
	cmd.Flags().String("mtu", "", "Zone MTU")
}

// Init registers SDN commands.
func Init(root *cobra.Command) {
	sdnCmd.PersistentFlags().StringVar(&nodeName, "node", "", "Node used for fabric status")
	zoneFlags(zonesCreateCmd)
	zoneFlags(zonesUpdateCmd)
	fabricsCreateCmd.Flags().String("protocol", "wireguard", "Fabric protocol: wireguard, ospf, bgp, or openfabric")
	fabricsCreateCmd.Flags().String("zone", "", "Simple zone whose VRF contains this fabric")
	fabricsCreateCmd.Flags().String("ip-prefix", "", "IPv4 prefix for node addresses")
	fabricsCreateCmd.Flags().String("ip6-prefix", "", "IPv6 prefix for node addresses")
	fabricsCreateCmd.Flags().Int("keepalive", 0, "WireGuard persistent keepalive interval in seconds")
	zonesCmd.AddCommand(zonesListCmd, zonesCreateCmd, zonesUpdateCmd)
	fabricsCmd.AddCommand(fabricsListCmd, fabricsCreateCmd, fabricsStatusCmd, fabricsNeighborsCmd, fabricsInterfacesCmd)
	sdnCmd.AddCommand(zonesCmd, fabricsCmd, applyCmd)
	root.AddCommand(sdnCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(applyCmd)
}
