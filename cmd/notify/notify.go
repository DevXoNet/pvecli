// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package notify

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

var notifyCmd = &cobra.Command{
	Use:   "notify",
	Short: "Notification matchers, including nested match expressions",
}

var matchersCmd = &cobra.Command{Use: "matchers", Short: "Notification matcher rules"}

var listCmd = &cobra.Command{
	Use: "list", Short: "List notification matchers", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.NotificationMatchers()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var createCmd = &cobra.Command{
	Use: "create <name>", Short: "Create a notification matcher", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form, err := matcherForm(cmd, args[0])
		if err != nil {
			return err
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.CreateNotificationMatcher(form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var updateCmd = &cobra.Command{
	Use: "update <name>", Short: "Update a notification matcher", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		form, err := matcherForm(cmd, "")
		if err != nil {
			return err
		}
		if len(form) == 0 {
			return fmt.Errorf("set at least one matcher field")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Change notification matcher %s (%s)? Alerts may stop reaching their target.", args[0], prompt.Keys(form))); err != nil {
			return err
		}
		data, err := client.UpdateNotificationMatcher(args[0], form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var deleteCmd = &cobra.Command{
	Use: "delete <name>", Short: "Delete a notification matcher", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Delete notification matcher %s?", args[0])); err != nil {
			return err
		}
		if _, err := client.DeleteNotificationMatcher(args[0]); err != nil {
			return err
		}
		return output.PrintSuccess("matcher deleted", map[string]interface{}{"name": args[0]})
	},
}

func matcherForm(cmd *cobra.Command, name string) (map[string]string, error) {
	form := map[string]string{}
	if name != "" {
		form["name"] = name
	}
	add := func(flag, key string) {
		if cmd.Flags().Changed(flag) {
			value, _ := cmd.Flags().GetString(flag)
			form[key] = value
		}
	}
	add("expression", "expression")
	add("mode", "mode")
	add("target", "target")
	add("comment", "comment")
	add("match-field", "match-field")
	add("match-severity", "match-severity")
	add("match-calendar", "match-calendar")
	if cmd.Flags().Changed("disable") {
		value, _ := cmd.Flags().GetBool("disable")
		form["disable"] = pve.BoolForm(value)
	}
	if cmd.Flags().Changed("invert-match") {
		value, _ := cmd.Flags().GetBool("invert-match")
		form["invert-match"] = pve.BoolForm(value)
	}
	if mode, ok := form["mode"]; ok && mode != "all" && mode != "any" {
		return nil, fmt.Errorf("--mode must be all or any")
	}
	if _, nested := form["expression"]; nested {
		for _, key := range []string{"mode", "match-field", "match-severity", "match-calendar", "invert-match"} {
			if _, ok := form[key]; ok {
				return nil, fmt.Errorf("--expression cannot be combined with --%s", key)
			}
		}
	}
	return form, nil
}

func matcherFlags(cmd *cobra.Command) {
	cmd.Flags().String("expression", "", "Nested match expression as JSON")
	cmd.Flags().String("mode", "", "all or any, used when no expression is set")
	cmd.Flags().String("target", "", "Notification targets")
	cmd.Flags().String("comment", "", "Comment")
	cmd.Flags().String("match-field", "", "Field match, for example exact:type=vzdump")
	cmd.Flags().String("match-severity", "", "Severities to match")
	cmd.Flags().String("match-calendar", "", "Calendar match")
	cmd.Flags().Bool("disable", false, "Disable the matcher")
	cmd.Flags().Bool("invert-match", false, "Invert the whole matcher")
}

// Init registers notification commands.
func Init(root *cobra.Command) {
	matcherFlags(createCmd)
	matcherFlags(updateCmd)
	matchersCmd.AddCommand(listCmd, createCmd, updateCmd, deleteCmd)
	notifyCmd.AddCommand(matchersCmd)
	root.AddCommand(notifyCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(updateCmd)
	prompt.AddYesFlag(deleteCmd)
}
