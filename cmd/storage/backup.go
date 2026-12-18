// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package storage

import (
	"fmt"
	"strings"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var (
	backupStorage string
	backupNode    string
	backupVMID    string
)

var backupCmd = &cobra.Command{
	Use:   "backup",
	Short: "Backup management commands",
	Long:  "List and manage backups on PBS or NFS storage",
}

var backupListCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "list",
	Short:         "List backups",
	Long:          "List all backups on specified storage (use storage name or type: pbs/nfs)",
	RunE: func(cmd *cobra.Command, args []string) error {
		if backupStorage == "" {
			return fmt.Errorf("--storage flag is required")
		}

		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Shared storage is read through any node; node-local storage needs --node.
		node, resolvedStorage, err := resolveBackupStorage(client, backupStorage, backupNode)
		if err != nil {
			return err
		}

		// List all backups on the resolved storage
		backups, err := client.ListBackups(node, resolvedStorage, backupVMID)
		if err != nil {
			return fmt.Errorf("failed to list backups: %w", err)
		}

		// Output using output package
		return output.Print(backups)
	},
}

var backupDeleteCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "delete <volid>",
	Short:         "Delete a backup",
	Long:          "Delete a backup by its volume ID (use storage name or type: pbs/nfs)",
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		volid := args[0]

		if backupStorage == "" {
			return fmt.Errorf("--storage flag is required")
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Permanently delete backup %s?", volid)); err != nil {
			return err
		}

		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Shared storage is read through any node; node-local storage needs --node.
		node, resolvedStorage, err := resolveBackupStorage(client, backupStorage, backupNode)
		if err != nil {
			return err
		}

		// Delete the specified backup
		err = client.DeleteBackup(node, resolvedStorage, volid)
		if err != nil {
			return fmt.Errorf("failed to delete backup: %w", err)
		}

		// Output using output package
		data := map[string]interface{}{
			"volid":   volid,
			"storage": resolvedStorage,
		}
		return output.PrintSuccess(fmt.Sprintf("Backup %s deleted successfully", volid), data)
	},
}

var backupCreateCmd = &cobra.Command{
	Use:           "create",
	Short:         "Create a guest backup",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if timeout, _ := cmd.Flags().GetInt("timeout"); timeout <= 0 {
			return fmt.Errorf("--timeout must be at least 1 second")
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		client := pve.NewClient(cfg)
		// vzdump runs on one node and only backs up guests on that node, so the
		// node is taken from --node, from the guest (single --vmid), or from a
		// single-node cluster; it is never guessed.
		node, _ := cmd.Flags().GetString("node")
		if vmid, _ := cmd.Flags().GetString("vmid"); node == "" && vmid != "" && !strings.ContainsAny(vmid, ", ") {
			found, _, findErr := client.FindNodeByVMID(vmid)
			if findErr != nil {
				return findErr
			}
			node = found
		}
		node, err = client.RequireNode(node)
		if err != nil {
			return err
		}
		form := map[string]string{}
		if cmd.Flags().Changed("vmid") {
			value, _ := cmd.Flags().GetString("vmid")
			form["vmid"] = value
		}
		if cmd.Flags().Changed("storage") {
			value, _ := cmd.Flags().GetString("storage")
			form["storage"] = value
		}
		if cmd.Flags().Changed("mode") {
			value, _ := cmd.Flags().GetString("mode")
			form["mode"] = value
		}
		if cmd.Flags().Changed("notification-mode") {
			value, _ := cmd.Flags().GetString("notification-mode")
			form["notification-mode"] = value
		}
		if all, _ := cmd.Flags().GetBool("all"); all {
			form["all"] = "1"
		}
		if form["vmid"] == "" && form["all"] != "1" {
			return fmt.Errorf("--vmid or --all is required")
		}
		if _, ok := form["storage"]; !ok {
			output.Progressf("No --storage given: node %s uses its vzdump default storage (usually 'local').\n", node)
		}
		if mode := form["mode"]; mode == "stop" || mode == "suspend" {
			target := "guest " + form["vmid"]
			if form["all"] == "1" {
				target = "all guests"
			}
			if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Back up %s on %s in %s mode (running guests are interrupted)?", target, node, mode)); err != nil {
				return err
			}
		}
		data, err := client.CreateBackup(node, form)
		if err != nil {
			return err
		}
		noWait, _ := cmd.Flags().GetBool("no-wait")
		timeout, _ := cmd.Flags().GetInt("timeout")
		if !noWait {
			output.Progressf("Waiting for the backup task to finish...\n")
		}
		upid, err := client.WaitIfTask(node, data, !noWait, timeout)
		if err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		message := "Backup completed"
		if noWait {
			message = "Backup task started"
			if upid != "" {
				message += "; follow it with: pvecli task wait " + upid
			}
		}
		return output.PrintSuccess(message, map[string]interface{}{"node": node, "task_id": upid})
	},
}

// resolveBackupStorage picks the node to ask and resolves a storage name.
// The shortcuts "pbs" and "nfs" select the first enabled, active storage of
// that type that holds backups. A storage that is local to each node (such as
// "local") needs --node in a cluster, because each node has its own copy.
// sharedStorageTypes are the storage types Proxmox VE always marks as shared
// (@SHARED_STORAGE in pve-storage src/PVE/Storage/Plugin.pm, which sets
// shared=1 for them when it parses storage.cfg).
var sharedStorageTypes = map[string]bool{
	"iscsi": true, "nfs": true, "cifs": true, "rbd": true, "cephfs": true,
	"iscsidirect": true, "zfs": true, "drbd": true, "pbs": true, "nvmeof": true,
}

// isShared reports whether a storage is the same on every node. The API
// sends shared as 0/1; a boolean or string form is accepted too, and a
// missing value falls back to the storage type.
func isShared(info map[string]interface{}) bool {
	switch value := info["shared"].(type) {
	case float64:
		return value != 0
	case bool:
		return value
	case string:
		return value == "1" || value == "true"
	}
	kind, _ := info["type"].(string)
	return sharedStorageTypes[kind]
}

func resolveBackupStorage(client *pve.Client, storage, nodeFlag string) (node, resolved string, err error) {
	node, err = client.ResolveNode(nodeFlag)
	if err != nil {
		return "", "", err
	}
	storages, err := client.GetStorages(node)
	if err != nil {
		return "", "", fmt.Errorf("failed to get storages: %w", err)
	}
	shortcut := storage == "pbs" || storage == "nfs"
	for _, item := range storages {
		info, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		name, _ := info["storage"].(string)
		kind, _ := info["type"].(string)
		if shortcut {
			content, _ := info["content"].(string)
			if kind != storage || !usable(info) || (content != "" && !strings.Contains(content, "backup")) {
				continue
			}
		} else if name != storage {
			continue
		}
		if !usable(info) {
			return "", "", fmt.Errorf("storage %s is disabled or not active on node %s", name, node)
		}
		if !isShared(info) && nodeFlag == "" {
			if _, err := client.RequireNode(""); err != nil {
				return "", "", fmt.Errorf("storage %s is local to each node; pass --node", name)
			}
		}
		return node, name, nil
	}
	if shortcut {
		return "", "", fmt.Errorf("no enabled %s storage for backups found", storage)
	}
	return "", "", fmt.Errorf("storage %s not found on node %s", storage, node)
}

// usable reports whether a storage from /nodes/{node}/storage can be used.
func usable(info map[string]interface{}) bool {
	enabled, hasEnabled := info["enabled"].(float64)
	active, hasActive := info["active"].(float64)
	return (!hasEnabled || enabled == 1) && (!hasActive || active == 1)
}

func init() {
	prompt.AddYesFlag(backupCreateCmd)
	backupCmd.AddCommand(backupListCmd)
	backupCmd.AddCommand(backupDeleteCmd)

	backupListCmd.Flags().StringVarP(&backupStorage, "storage", "s", "", "Storage name or type (pbs/nfs)")
	backupListCmd.Flags().StringVar(&backupNode, "node", "", "Node to read from (required for node-local storage such as local)")
	backupDeleteCmd.Flags().StringVar(&backupNode, "node", "", "Node that holds the backup (required for node-local storage such as local)")
	backupListCmd.Flags().StringVarP(&backupVMID, "vmid", "v", "", "Filter by VMID")

	backupDeleteCmd.Flags().StringVarP(&backupStorage, "storage", "s", "", "Storage name where backup is located")

	backupCreateCmd.Flags().String("node", "", "Node that runs the backup")
	backupCreateCmd.Flags().Bool("no-wait", false, "Return once the backup task is queued")
	backupCreateCmd.Flags().Int("timeout", 6*3600, "Seconds to wait for the backup task")
	backupCreateCmd.Flags().String("vmid", "", "Guest ID, or a comma-separated list")
	backupCreateCmd.Flags().String("storage", "", "Target storage")
	backupCreateCmd.Flags().String("mode", "snapshot", "snapshot, suspend, or stop")
	backupCreateCmd.Flags().String("notification-mode", "", "auto, legacy-sendmail, notification-system, or none")
	backupCreateCmd.Flags().Bool("all", false, "Backup every guest on the node")
	backupCmd.AddCommand(backupCreateCmd)
}

// Init registers all storage commands
func Init(root *cobra.Command) {
	root.AddCommand(backupCmd)
	RegisterStorage(root)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(backupDeleteCmd)
}
