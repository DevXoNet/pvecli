// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package cluster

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

var optionsCmd = &cobra.Command{
	Use:           "options",
	Short:         "Show datacenter options",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.ClusterOptions()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var optionsSetCmd = &cobra.Command{
	Use:           "set",
	Short:         "Update datacenter options introduced or changed in Proxmox VE 9.3",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		form := map[string]string{}
		if cmd.Flags().Changed("consent-text") {
			text, _ := cmd.Flags().GetString("consent-text")
			form["consent-text"] = pve.EncodeConsentText(text)
		}
		if cmd.Flags().Changed("delete") {
			value, _ := cmd.Flags().GetString("delete")
			form["delete"] = value
		}

		var lowerPtr, upperPtr *int
		var uniquePtr, enforcePtr *bool
		if cmd.Flags().Changed("next-id-lower") {
			value, _ := cmd.Flags().GetInt("next-id-lower")
			lowerPtr = &value
		}
		if cmd.Flags().Changed("next-id-upper") {
			value, _ := cmd.Flags().GetInt("next-id-upper")
			upperPtr = &value
		}
		if cmd.Flags().Changed("next-id-unique") {
			value, _ := cmd.Flags().GetBool("next-id-unique")
			uniquePtr = &value
		}
		if cmd.Flags().Changed("next-id-enforce") {
			value, _ := cmd.Flags().GetBool("next-id-enforce")
			enforcePtr = &value
		}
		if nextID := pve.FormatNextID(lowerPtr, upperPtr, uniquePtr, enforcePtr); nextID != "" {
			form["next-id"] = nextID
		}

		var maxLifetime *int
		var requireExpiry, disallowExtension, allowRegenerate, defaultToMax, requireSeparation *bool
		if cmd.Flags().Changed("token-max-lifetime") {
			value, _ := cmd.Flags().GetInt("token-max-lifetime")
			maxLifetime = &value
		}
		if cmd.Flags().Changed("token-require-expiry") {
			value, _ := cmd.Flags().GetBool("token-require-expiry")
			requireExpiry = &value
		}
		if cmd.Flags().Changed("token-disallow-expiry-extension") {
			value, _ := cmd.Flags().GetBool("token-disallow-expiry-extension")
			disallowExtension = &value
		}
		if cmd.Flags().Changed("token-allow-extension-on-regenerate") {
			value, _ := cmd.Flags().GetBool("token-allow-extension-on-regenerate")
			allowRegenerate = &value
		}
		if cmd.Flags().Changed("token-default-to-max-lifetime") {
			value, _ := cmd.Flags().GetBool("token-default-to-max-lifetime")
			defaultToMax = &value
		}
		if cmd.Flags().Changed("token-require-privilege-separation") {
			value, _ := cmd.Flags().GetBool("token-require-privilege-separation")
			requireSeparation = &value
		}
		if policy := pve.FormatTokenPolicy(maxLifetime, requireExpiry, disallowExtension, allowRegenerate, defaultToMax, requireSeparation); policy != "" {
			form["token-policy"] = policy
		}
		if len(form) == 0 {
			return fmt.Errorf("set at least one datacenter option")
		}

		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Change cluster-wide options (%s)?", prompt.Keys(form))); err != nil {
			return err
		}
		if _, err := client.SetClusterOptions(form); err != nil {
			return err
		}
		return output.PrintSuccess("datacenter options updated", map[string]interface{}{"options": form})
	},
}

var nextIDCmd = &cobra.Command{
	Use:           "nextid [vmid]",
	Short:         "Show the next free guest ID, honoring the unique and enforce policy",
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		vmid := ""
		if len(args) == 1 {
			vmid = args[0]
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.NextGuestID(vmid)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"vmid": data})
	},
}

func init() {
	prompt.AddYesFlag(optionsSetCmd)
	optionsCmd.AddCommand(optionsSetCmd)
	optionsSetCmd.Flags().String("consent-text", "", "Login consent text; it is base64-encoded before it is stored")
	optionsSetCmd.Flags().String("delete", "", "Comma-separated datacenter options to delete")
	optionsSetCmd.Flags().Int("next-id-lower", 100, "Lowest guest ID the next-id pool may suggest")
	optionsSetCmd.Flags().Int("next-id-upper", 1000000, "Upper, exclusive guest ID boundary")
	optionsSetCmd.Flags().Bool("next-id-unique", false, "Suggest only guest IDs that have never been used")
	optionsSetCmd.Flags().Bool("next-id-enforce", false, "Reject new guests outside the range and, with unique, previously used IDs")
	optionsSetCmd.Flags().Int("token-max-lifetime", 0, "Maximum API token lifetime in seconds")
	optionsSetCmd.Flags().Bool("token-require-expiry", false, "Require an expiration date on new API tokens")
	optionsSetCmd.Flags().Bool("token-disallow-expiry-extension", false, "Disallow extending the expiration of existing tokens")
	optionsSetCmd.Flags().Bool("token-allow-extension-on-regenerate", false, "Allow extending expiry when a token is regenerated")
	optionsSetCmd.Flags().Bool("token-default-to-max-lifetime", false, "Assign the maximum lifetime when a token is created without an expiry")
	optionsSetCmd.Flags().Bool("token-require-privilege-separation", false, "Require privilege separation for new API tokens")
}
