// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package guest

import (
	"bufio"
	"errors"
	"fmt"
	"strconv"
	"strings"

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

var guestCmd = &cobra.Command{
	Use:   "guest",
	Short: "Guest identity, restore, and configuration for Proxmox VE 9.3",
}

var identityCmd = &cobra.Command{
	Use: "identity <vmid>", Short: "Show the stable guest uid and cluster id", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Errorf("invalid guest id %s", args[0])
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		node, kind, err := client.FindVM(id)
		if err != nil {
			return err
		}
		configData, err := client.Get(fmt.Sprintf("/nodes/%s/%s/%d/config", node, kind, id), nil)
		if err != nil {
			return err
		}
		statusData, err := client.Get(fmt.Sprintf("/nodes/%s/%s/%d/status/current", node, kind, id), nil)
		if err != nil {
			return err
		}
		cluster, err := client.Get("/cluster/status", nil)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{
			"vmid":    id,
			"node":    node,
			"type":    kind,
			"uid":     guestUID(configData, statusData),
			"name":    guestName(configData),
			"status":  field(statusData, "status"),
			"cluster": clusterID(cluster),
			"config":  configData,
		})
	},
}

var restoreCmd = &cobra.Command{
	Use:   "restore <vmid>",
	Short: "Restore a guest, with an explicit identity-mismatch override",
	Args:  cobra.ExactArgs(1), SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if timeout, _ := cmd.Flags().GetInt("timeout"); timeout <= 0 {
			return fmt.Errorf("--timeout must be at least 1 second")
		}
		archive, _ := cmd.Flags().GetString("archive")
		if archive == "" {
			return fmt.Errorf("--archive is required")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		node, _ := cmd.Flags().GetString("node")
		kind, _ := cmd.Flags().GetString("type")
		if id, convErr := strconv.Atoi(args[0]); convErr == nil && (node == "" || kind == "") {
			foundNode, foundKind, findErr := client.FindVM(id)
			if findErr != nil && !errors.Is(findErr, pve.ErrNotFound) {
				return fmt.Errorf("cannot check whether guest %d exists: %w", id, findErr)
			}
			if findErr == nil {
				if node == "" {
					node = foundNode
				}
				if kind == "" {
					kind = foundKind
				}
			}
		}
		if node == "" {
			return fmt.Errorf("--node is required when the guest does not already exist")
		}
		if kind == "" {
			kind = "qemu"
		}
		if kind != "qemu" && kind != "lxc" {
			return fmt.Errorf("--type must be qemu or lxc")
		}
		form := map[string]string{"vmid": args[0]}
		if kind == "qemu" {
			form["archive"] = archive
		} else {
			form["ostemplate"] = archive
			form["restore"] = "1"
		}
		addString(cmd, form, "storage", "storage")
		if err := addPassword(cmd, form); err != nil {
			return err
		}
		addString(cmd, form, "ssh-public-keys", "ssh-public-keys")
		if cmd.Flags().Changed("allow-identity-mismatch") {
			value, _ := cmd.Flags().GetBool("allow-identity-mismatch")
			form["allow-identity-mismatch"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("force") {
			value, _ := cmd.Flags().GetBool("force")
			if value {
				if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Overwrite guest %s on %s with %s? Its current disks are destroyed", args[0], node, archive)); err != nil {
					return err
				}
			}
			form["force"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("unique") {
			value, _ := cmd.Flags().GetBool("unique")
			form["unique"] = pve.BoolForm(value)
		}
		noWait, _ := cmd.Flags().GetBool("no-wait")
		if !noWait {
			output.Progressf("Restoring %s %s on %s...\n", kind, args[0], node)
		}
		data, err := client.RestoreGuest(node, kind, form)
		if err != nil {
			return err
		}
		timeout, _ := cmd.Flags().GetInt("timeout")
		upid, err := client.WaitIfTask(node, data, !noWait, timeout)
		if err != nil {
			return fmt.Errorf("restore of %s: %w", args[0], err)
		}
		message := fmt.Sprintf("Guest %s restored", args[0])
		if noWait {
			message = "Restore task started"
			if upid != "" {
				message += "; follow it with: pvecli task wait " + upid
			}
		}
		return output.PrintSuccess(message, map[string]interface{}{"node": node, "type": kind, "vmid": args[0], "task_id": upid})
	},
}

var configCmd = &cobra.Command{
	Use:   "config <vmid>",
	Short: "Set guest configuration, including machine, NIC host-tunnel, and agent clock sync",
	Long: `Set one or more guest configuration keys.

Proxmox VE 9.3 examples:
  pvecli guest config 100 --set machine=11.0+pve2
  pvecli guest config 100 --set agent=enabled=1,sync-time-on-resume=1
  pvecli guest config 100 --set net0=virtio,bridge=vmbr0,host-tunnel=1
  pvecli guest config 200 --type lxc --set features=nesting=1,mknod=1`,
	Args: cobra.ExactArgs(1), SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		settings, _ := cmd.Flags().GetStringArray("set")
		if len(settings) == 0 {
			return fmt.Errorf("at least one --set key=value is required")
		}
		form := map[string]string{}
		for _, setting := range settings {
			key, value, ok := strings.Cut(setting, "=")
			if !ok || key == "" {
				return fmt.Errorf("invalid --set %q, expected key=value", setting)
			}
			form[key] = value
		}
		id, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Errorf("invalid guest id %s", args[0])
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		node, _ := cmd.Flags().GetString("node")
		kind, _ := cmd.Flags().GetString("type")
		foundNode, foundKind, findErr := client.FindVM(id)
		if findErr != nil && (node == "" || kind == "") {
			return findErr
		}
		if node == "" {
			node = foundNode
		}
		if kind == "" {
			kind = foundKind
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Change the configuration of %s %s on %s (%s)?", kind, args[0], node, prompt.Keys(form))); err != nil {
			return err
		}
		data, err := client.SetGuestConfig(node, kind, args[0], form)
		if err != nil {
			return err
		}
		upid, err := client.WaitIfTask(node, data, true, 300)
		if err != nil {
			return fmt.Errorf("configuration change of %d failed: %w", id, err)
		}
		return output.PrintSuccess(fmt.Sprintf("Configuration of guest %d updated", id), map[string]interface{}{"node": node, "type": kind, "vmid": id, "task_id": upid})
	},
}

func field(data interface{}, key string) interface{} {
	object, ok := data.(map[string]interface{})
	if !ok {
		return nil
	}
	return object[key]
}

func stringField(data interface{}, key string) string {
	value, _ := field(data, key).(string)
	return value
}

// guestUID reads the stable Proxmox VE 9.3 guest id.
// A running status exposes it directly. Older config keeps it inside meta.
func guestUID(configData, statusData interface{}) string {
	if uid := stringField(statusData, "uid"); uid != "" {
		return uid
	}
	if uid := stringField(configData, "uid"); uid != "" {
		return uid
	}
	for _, part := range strings.Split(stringField(configData, "meta"), ",") {
		key, value, ok := strings.Cut(part, "=")
		if ok && key == "uid" && value != "" {
			return value
		}
	}
	return ""
}

func guestName(configData interface{}) string {
	if name := stringField(configData, "name"); name != "" {
		return name
	}
	return stringField(configData, "hostname")
}

func clusterID(data interface{}) string {
	items, ok := data.([]interface{})
	if !ok {
		return ""
	}
	for _, item := range items {
		object, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if object["type"] == "cluster" {
			if id, ok := object["cluster-id"].(string); ok {
				return id
			}
		}
	}
	for _, item := range items {
		object, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if id, ok := object["cluster-id"].(string); ok && id != "" {
			return id
		}
	}
	return ""
}

// addPassword sets the container root password from --password or, so that
// it does not appear in the process list or shell history, from the first
// line of stdin with --password-stdin.
func addPassword(cmd *cobra.Command, form map[string]string) error {
	fromStdin, _ := cmd.Flags().GetBool("password-stdin")
	if !fromStdin {
		addString(cmd, form, "password", "password")
		return nil
	}
	if cmd.Flags().Changed("password") {
		return fmt.Errorf("--password and --password-stdin cannot be used together")
	}
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && line == "" {
		return fmt.Errorf("read password from stdin: %w", err)
	}
	password := strings.TrimRight(line, "\r\n")
	if password == "" {
		return fmt.Errorf("--password-stdin: stdin did not contain a password")
	}
	form["password"] = password
	return nil
}

func addString(cmd *cobra.Command, form map[string]string, flag, key string) {
	if cmd.Flags().Changed(flag) {
		value, _ := cmd.Flags().GetString(flag)
		form[key] = value
	}
}

// Init registers guest commands.
func Init(root *cobra.Command) {
	restoreCmd.Flags().String("archive", "", "Backup archive or container template")
	restoreCmd.Flags().String("storage", "", "Target storage")
	restoreCmd.Flags().String("node", "", "Node that runs the restore")
	restoreCmd.Flags().String("type", "", "qemu or lxc; detected from an existing guest when omitted")
	restoreCmd.Flags().Bool("allow-identity-mismatch", false, "Restore a backup whose guest uid belongs to another guest")
	restoreCmd.Flags().Bool("force", false, "Overwrite an existing guest")
	restoreCmd.Flags().Bool("unique", false, "Assign new MAC addresses and do not adopt the backup guest uid")
	restoreCmd.Flags().String("password", "", "Root password applied when restoring a container (visible in the process list; prefer --password-stdin)")
	restoreCmd.Flags().Bool("no-wait", false, "Return once the restore task is queued")
	restoreCmd.Flags().Int("timeout", 6*3600, "Seconds to wait for the restore task")
	restoreCmd.Flags().Bool("password-stdin", false, "Read the container root password from the first line of stdin")
	restoreCmd.Flags().String("ssh-public-keys", "", "SSH public keys applied when restoring a container")
	configCmd.Flags().StringArray("set", nil, "Configuration key=value; repeat for several keys")
	configCmd.Flags().String("node", "", "Node that owns the guest")
	configCmd.Flags().String("type", "", "qemu or lxc")
	guestCmd.AddCommand(identityCmd, restoreCmd, configCmd)
	root.AddCommand(guestCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(configCmd)
	prompt.AddYesFlag(restoreCmd)
}
