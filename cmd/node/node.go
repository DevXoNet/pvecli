// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package node

import (
	"fmt"
	"io"
	"os"
	"time"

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

var nodeCmd = &cobra.Command{
	Use:   "node",
	Short: "Node journal, API access log, APT history, network, and firewall",
}

func resolved(client *pve.Client) (string, error) {
	return client.ResolveNode(nodeName)
}

var journalCmd = &cobra.Command{
	Use: "journal", Short: "Read the structured system journal", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		query := queryFrom(cmd, "since", "until", "priority", "service", "unit", "lastentries")
		// The journal API has no "limit"; --limit means the last N entries.
		if limit, _ := cmd.Flags().GetString("limit"); limit != "" && query["lastentries"] == "" {
			query["lastentries"] = limit
		}
		// Without a range the API returns the whole journal (gigabytes on a
		// long-running node), so a bounded default is used.
		if query["since"] == "" && query["until"] == "" && query["lastentries"] == "" {
			query["lastentries"] = "100"
		}
		structured, _ := cmd.Flags().GetBool("structured")
		query["structured"] = pve.BoolForm(structured)
		if config.GetOutputFormat() != config.OutputFormatText {
			return nodeGet(func(client *pve.Client, node string) (interface{}, error) {
				return client.NodeJournal(node, query)
			}, "journal")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := resolved(client)
		if err != nil {
			return err
		}
		data, err := client.NodeJournal(node, query)
		if err != nil {
			return err
		}
		printJournal(os.Stdout, data)
		return nil
	},
}

var accessLogCmd = &cobra.Command{
	Use: "access-log", Short: "Read a page of the API access log", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		query := queryFrom(cmd, "since", "until", "auth-id", "client", "method", "path", "search", "cursor", "limit", "min-status", "max-status")
		return nodeGet(func(client *pve.Client, node string) (interface{}, error) {
			return client.NodeAccessLog(node, query)
		}, "access_log")
	},
}

var aptHistoryCmd = &cobra.Command{
	Use: "apt-history", Short: "List past APT package transactions", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		query := queryFrom(cmd, "since", "until", "package", "limit")
		return nodeGet(func(client *pve.Client, node string) (interface{}, error) {
			return client.NodeAPTHistory(node, query)
		}, "apt_history")
	},
}

var networkCmd = &cobra.Command{Use: "network", Short: "Host network interfaces, forwarding, and VRF membership"}

var networkListCmd = &cobra.Command{
	Use: "list", Short: "List host network interfaces", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return nodeGet(func(client *pve.Client, node string) (interface{}, error) {
			return client.NodeNetworks(node)
		}, "networks")
	},
}

var networkSetCmd = &cobra.Command{
	Use: "set <iface>", Short: "Update a host network interface", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form := map[string]string{}
		if cmd.Flags().Changed("ip-forward") {
			value, _ := cmd.Flags().GetBool("ip-forward")
			form["ip-forward"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("vrf") {
			value, _ := cmd.Flags().GetString("vrf")
			form["vrf"] = value
		}
		if len(form) == 0 {
			return fmt.Errorf("set --ip-forward or --vrf")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := client.RequireNode(nodeName)
		if err != nil {
			return err
		}
		// Someone else's staged edit would be applied by the next reload
		// together with this one, so it is not mixed in silently.
		pending, err := client.PendingNetworkChanges(node)
		if err != nil {
			return err
		}
		if allow, _ := cmd.Flags().GetBool("allow-pending"); pending != "" && !allow {
			return fmt.Errorf("node %s already has staged network changes that are not applied yet:\n%s\n"+
				"Review them in the web UI (System > Network), then apply (pvecli node network reload) or revert them, "+
				"or pass --allow-pending to add this change to them", node, pending)
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Stage a change of interface %s on %s (%s)? It takes effect with 'node network reload'.", args[0], node, prompt.Keys(form))); err != nil {
			return err
		}
		result, err := client.UpdateNodeNetwork(node, args[0], form)
		if err != nil {
			return err
		}
		for _, field := range result.Mismatch {
			output.Progressf("Warning: %s reads back differently (%s); someone may have changed it at the same time. Review the pending changes before reloading.\n", args[0], field)
		}
		return output.Print(map[string]interface{}{"node": node, "iface": args[0], "result": result})
	},
}

var networkReloadCmd = &cobra.Command{
	Use: "reload", Short: "Reload the host network configuration", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := client.RequireNode(nodeName)
		if err != nil {
			return err
		}
		pending, err := client.PendingNetworkChanges(node)
		if err != nil {
			return err
		}
		if pending == "" {
			output.Progressf("Node %s reports no staged network changes; the reload re-applies the current configuration.\n", node)
		} else {
			// Show exactly what will be applied, including changes others staged.
			output.Progressf("Staged network changes on %s:\n%s\n", node, pending)
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Apply the staged network changes of node %s (shown above; anything staged after this listing is applied too) and reload its network? Connections may drop", node)); err != nil {
			return err
		}
		data, err := client.ReloadNodeNetwork(node)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": node, "task": data})
	},
}

var firewallCmd = &cobra.Command{Use: "firewall", Short: "Host firewall options, including the nftables backend"}

var firewallGetCmd = &cobra.Command{
	Use: "get", Short: "Show host firewall options", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return nodeGet(func(client *pve.Client, node string) (interface{}, error) {
			return client.NodeFirewallOptions(node)
		}, "firewall")
	},
}

var firewallSetCmd = &cobra.Command{
	Use: "set", Short: "Update host firewall options", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		form := map[string]string{}
		if cmd.Flags().Changed("nftables") {
			value, _ := cmd.Flags().GetBool("nftables")
			form["nftables"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("enable") {
			value, _ := cmd.Flags().GetBool("enable")
			form["enable"] = pve.BoolForm(value)
		}
		if len(form) == 0 {
			return fmt.Errorf("set --nftables or --enable")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := client.RequireNode(nodeName)
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Change the host firewall of %s (%s)? A wrong rule can cut off access to the node.", node, prompt.Keys(form))); err != nil {
			return err
		}
		data, err := client.SetNodeFirewallOptions(node, form)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": node, "result": data})
	},
}

func nodeGet(fetch func(*pve.Client, string) (interface{}, error), key string) error {
	client, err := newClient()
	if err != nil {
		return err
	}
	node, err := resolved(client)
	if err != nil {
		return err
	}
	data, err := fetch(client, node)
	if err != nil {
		return err
	}
	return output.Print(map[string]interface{}{"node": node, key: data})
}

// printJournal writes journal entries like journalctl: time, identifier[pid]
// and message. Cursor and host records are skipped; plain string lines (the
// non-structured format) are printed as they are.
func printJournal(w io.Writer, data interface{}) {
	entries, _ := data.([]interface{})
	for _, item := range entries {
		switch entry := item.(type) {
		case string:
			_, _ = fmt.Fprintln(w, entry)
		case map[string]interface{}:
			message, ok := entry["msg"]
			if !ok {
				continue
			}
			when := ""
			if micros, ok := entry["t"].(float64); ok {
				when = time.UnixMicro(int64(micros)).Format("2006-01-02 15:04:05") + " "
			}
			source := fmt.Sprint(entry["id"])
			if pid, ok := entry["pid"].(float64); ok {
				source = fmt.Sprintf("%s[%d]", source, int64(pid))
			}
			_, _ = fmt.Fprintf(w, "%s%s: %v\n", when, source, message)
		}
	}
}

func queryFrom(cmd *cobra.Command, names ...string) map[string]string {
	query := map[string]string{}
	for _, name := range names {
		if cmd.Flags().Changed(name) {
			value, _ := cmd.Flags().GetString(name)
			query[name] = value
		}
	}
	return query
}

// Init registers node commands.
func Init(root *cobra.Command) {
	// Each subcommand has its own --node, so its help says whether the node
	// is picked implicitly (reads) or must be named (changes, multi-node cluster).
	for _, cmd := range []*cobra.Command{journalCmd, accessLogCmd, aptHistoryCmd, networkListCmd, firewallGetCmd} {
		cmd.Flags().StringVar(&nodeName, "node", "", "Node to query (first online node by default)")
	}
	for _, cmd := range []*cobra.Command{networkSetCmd, networkReloadCmd, firewallSetCmd} {
		cmd.Flags().StringVar(&nodeName, "node", "", "Node to change (required when the cluster has more than one node)")
	}
	for _, cmd := range []*cobra.Command{journalCmd, accessLogCmd, aptHistoryCmd} {
		cmd.Flags().String("since", "", "Unix epoch lower bound")
		cmd.Flags().String("until", "", "Unix epoch upper bound")
		cmd.Flags().String("limit", "", "Maximum number of records")
	}
	journalCmd.Flags().String("priority", "", "Syslog priority, 0 emerg through 7 debug")
	journalCmd.Flags().String("service", "", "Syslog identifier glob")
	journalCmd.Flags().String("unit", "", "systemd unit")
	journalCmd.Flags().String("lastentries", "", "Limit to the last N lines (default 100 when no --since/--until is given)")
	journalCmd.Flags().Bool("structured", true, "Return one object per journal entry")
	accessLogCmd.Flags().String("auth-id", "", "User or API token text")
	accessLogCmd.Flags().String("client", "", "Client address")
	accessLogCmd.Flags().String("method", "", "HTTP method")
	accessLogCmd.Flags().String("path", "", "Request path text")
	accessLogCmd.Flags().String("search", "", "Search client, user, or path")
	accessLogCmd.Flags().String("cursor", "", "Continue from a previous next-cursor")
	accessLogCmd.Flags().String("min-status", "", "Minimum HTTP status")
	accessLogCmd.Flags().String("max-status", "", "Maximum HTTP status")
	aptHistoryCmd.Flags().String("package", "", "Only transactions that changed this package")
	networkSetCmd.Flags().Bool("ip-forward", false, "Enable IPv4 forwarding on the interface")
	networkSetCmd.Flags().String("vrf", "", "VRF master interface")
	firewallSetCmd.Flags().Bool("nftables", false, "Enable the nftables firewall backend")
	firewallSetCmd.Flags().Bool("enable", false, "Enable host firewall rules")
	networkCmd.AddCommand(networkListCmd, networkSetCmd, networkReloadCmd)
	firewallCmd.AddCommand(firewallGetCmd, firewallSetCmd)
	nodeCmd.AddCommand(journalCmd, accessLogCmd, aptHistoryCmd, networkCmd, firewallCmd)
	root.AddCommand(nodeCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	networkSetCmd.Flags().Bool("allow-pending", false, "Add the change even if the node already has staged network changes (they are applied together by the next reload)")
	prompt.AddYesFlag(firewallSetCmd)
	prompt.AddYesFlag(networkSetCmd)
	prompt.AddYesFlag(networkReloadCmd)
}
