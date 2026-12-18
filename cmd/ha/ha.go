// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package ha

import (
	"fmt"
	"net/url"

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

var haCmd = &cobra.Command{
	Use:   "ha",
	Short: "HA rules and node maintenance",
	Long:  "Manage HA affinity rules, including negative affinity, and request node maintenance mode.",
}

var rulesCmd = &cobra.Command{Use: "rules", Short: "List and edit HA rules"}

var rulesListCmd = &cobra.Command{
	Use:           "list",
	Short:         "List HA rules",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		resource, _ := cmd.Flags().GetString("resource")
		ruleType, _ := cmd.Flags().GetString("type")
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.HARules(resource, ruleType)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var rulesCreateCmd = &cobra.Command{
	Use:           "create <rule>",
	Short:         "Create an HA affinity rule",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form, err := ruleForm(cmd, args[0], true)
		if err != nil {
			return err
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Create HA rule %s (%s)? HA may move guests to satisfy it.", args[0], form["type"])); err != nil {
			return err
		}
		data, err := client.CreateHARule(form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var rulesUpdateCmd = &cobra.Command{
	Use:           "update <rule>",
	Short:         "Update an HA affinity rule",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form, err := ruleForm(cmd, "", false)
		if err != nil {
			return err
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		if form["type"] == "" {
			ruleType, err := existingRuleType(client, args[0])
			if err != nil {
				return err
			}
			form["type"] = ruleType
		}
		if len(form) == 1 {
			return fmt.Errorf("set at least one rule field")
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Change HA rule %s (%s)? HA may move guests to satisfy it.", args[0], prompt.Keys(form, "type"))); err != nil {
			return err
		}
		data, err := client.UpdateHARule(args[0], form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var rulesDeleteCmd = &cobra.Command{
	Use:           "delete <rule>",
	Short:         "Delete an HA rule",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Delete HA rule %s?", args[0])); err != nil {
			return err
		}
		if _, err := client.DeleteHARule(args[0]); err != nil {
			return err
		}
		return output.PrintSuccess("HA rule deleted", map[string]interface{}{"rule": args[0]})
	},
}

var migrateCmd = &cobra.Command{
	Use:           "migrate <sid> --target <node>",
	Short:         "Request an HA migration, including conntrack state",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		target, _ := cmd.Flags().GetString("target")
		if target == "" {
			return fmt.Errorf("--target is required")
		}
		form := map[string]string{"node": target}
		if cmd.Flags().Changed("skip-config-check") {
			value, _ := cmd.Flags().GetBool("skip-config-check")
			form["skip-config-check"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("with-conntrack-state") {
			value, _ := cmd.Flags().GetBool("with-conntrack-state")
			form["with-conntrack-state"] = pve.BoolForm(value)
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Move HA resource %s to %s?", args[0], form["node"])); err != nil {
			return err
		}
		data, err := client.MigrateHAResource(args[0], form)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"sid": args[0], "target": target, "result": data})
	},
}

var maintenanceCmd = &cobra.Command{
	Use:           "maintenance <node> <enable|disable>",
	Short:         "Request or lift HA maintenance mode for a node",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if args[1] != "enable" && args[1] != "disable" {
			return fmt.Errorf("mode must be enable or disable")
		}
		if args[1] == "enable" {
			if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Put node %s into HA maintenance? HA guests are migrated away", args[0])); err != nil {
				return err
			}
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.SetNodeMaintenance(args[0], args[1])
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": args[0], "maintenance-mode": args[1], "result": data})
	},
}

func existingRuleType(client *pve.Client, rule string) (string, error) {
	data, err := client.Get("/cluster/ha/rules/"+url.PathEscape(rule), nil)
	if err != nil {
		return "", err
	}
	object, _ := data.(map[string]interface{})
	ruleType, _ := object["type"].(string)
	if ruleType == "" {
		return "", fmt.Errorf("HA rule %s has no type; pass --type", rule)
	}
	return ruleType, nil
}

func ruleForm(cmd *cobra.Command, rule string, creating bool) (map[string]string, error) {
	form := map[string]string{}
	if rule != "" {
		form["rule"] = rule
	}
	if creating || cmd.Flags().Changed("type") {
		value, _ := cmd.Flags().GetString("type")
		if value != "node-affinity" && value != "resource-affinity" {
			return nil, fmt.Errorf("--type must be node-affinity or resource-affinity")
		}
		form["type"] = value
	}
	add := func(flag, key string) {
		if cmd.Flags().Changed(flag) {
			value, _ := cmd.Flags().GetString(flag)
			form[key] = value
		}
	}
	add("affinity", "affinity")
	add("nodes", "nodes")
	add("resources", "resources")
	add("comment", "comment")
	if cmd.Flags().Changed("strict") {
		value, _ := cmd.Flags().GetBool("strict")
		form["strict"] = pve.BoolForm(value)
	}
	if cmd.Flags().Changed("disable") {
		value, _ := cmd.Flags().GetBool("disable")
		form["disable"] = pve.BoolForm(value)
	}
	if affinity, ok := form["affinity"]; ok && affinity != "positive" && affinity != "negative" {
		return nil, fmt.Errorf("--affinity must be positive or negative")
	}
	return form, nil
}

func addRuleFlags(cmd *cobra.Command) {
	cmd.Flags().String("type", "node-affinity", "Rule type: node-affinity or resource-affinity")
	cmd.Flags().String("affinity", "positive", "positive keeps resources on the listed nodes or together; negative keeps them off those nodes or apart")
	cmd.Flags().String("nodes", "", "Node list with optional priority, for example node1:2,node2:1")
	cmd.Flags().String("resources", "", "HA resources, for example vm:100,ct:101")
	cmd.Flags().String("comment", "", "Rule description")
	cmd.Flags().Bool("strict", false, "Stop the resource when no allowed node is available")
	cmd.Flags().Bool("disable", false, "Create or leave the rule disabled")
}

// Init registers HA commands.
func Init(root *cobra.Command) {
	rulesListCmd.Flags().String("resource", "", "Only rules affecting this resource")
	rulesListCmd.Flags().String("type", "", "Only this rule type")
	addRuleFlags(rulesCreateCmd)
	addRuleFlags(rulesUpdateCmd)
	rulesCmd.AddCommand(rulesListCmd, rulesCreateCmd, rulesUpdateCmd, rulesDeleteCmd)
	migrateCmd.Flags().String("target", "", "Target node")
	migrateCmd.Flags().Bool("skip-config-check", false, "Skip the check that the target can parse the guest configuration")
	migrateCmd.Flags().Bool("with-conntrack-state", false, "Migrate conntrack entries for a running VM")
	haCmd.AddCommand(rulesCmd, maintenanceCmd, migrateCmd)
	root.AddCommand(haCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(migrateCmd)
	prompt.AddYesFlag(rulesUpdateCmd)
	prompt.AddYesFlag(rulesCreateCmd)
	prompt.AddYesFlag(rulesDeleteCmd)
	prompt.AddYesFlag(maintenanceCmd)
}
