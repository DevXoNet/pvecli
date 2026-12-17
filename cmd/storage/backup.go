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

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var (
	backupStorage string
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

		// Get any node (storage is accessible cluster-wide)
		nodes, err := client.GetNodes()
		if err != nil {
			return err
		}
		if len(nodes) == 0 {
			return fmt.Errorf("no nodes found")
		}

		// Resolve storage name (if type is given, find first matching storage)
		resolvedStorage := backupStorage
		if backupStorage == "pbs" || backupStorage == "nfs" {
			// Auto-detect storage by type
			storages, err := client.GetStorages(nodes[0].Node)
			if err != nil {
				return fmt.Errorf("failed to get storages: %w", err)
			}

			for _, storage := range storages {
				if storageMap, ok := storage.(map[string]interface{}); ok {
					storageName := ""
					storageType := ""
					if storageMap["storage"] != nil {
						storageName = storageMap["storage"].(string)
					}
					if storageMap["type"] != nil {
						storageType = storageMap["type"].(string)
					}

					if storageType == backupStorage {
						resolvedStorage = storageName
						break
					}
				}
			}

			if resolvedStorage == backupStorage {
				return fmt.Errorf("no %s storage found", backupStorage)
			}
		}

		// List all backups on the resolved storage
		backups, err := client.ListBackups(nodes[0].Node, resolvedStorage, backupVMID)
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

		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Get any node (storage is accessible cluster-wide)
		nodes, err := client.GetNodes()
		if err != nil {
			return err
		}
		if len(nodes) == 0 {
			return fmt.Errorf("no nodes found")
		}

		// Resolve storage name (if type is given, find first matching storage)
		resolvedStorage := backupStorage
		if backupStorage == "pbs" || backupStorage == "nfs" {
			// Auto-detect storage by type
			storages, err := client.GetStorages(nodes[0].Node)
			if err != nil {
				return fmt.Errorf("failed to get storages: %w", err)
			}

			for _, storage := range storages {
				if storageMap, ok := storage.(map[string]interface{}); ok {
					storageName := ""
					storageType := ""
					if storageMap["storage"] != nil {
						storageName = storageMap["storage"].(string)
					}
					if storageMap["type"] != nil {
						storageType = storageMap["type"].(string)
					}

					if storageType == backupStorage {
						resolvedStorage = storageName
						break
					}
				}
			}

			if resolvedStorage == backupStorage {
				return fmt.Errorf("no %s storage found", backupStorage)
			}
		}

		// Delete the specified backup
		err = client.DeleteBackup(nodes[0].Node, resolvedStorage, volid)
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
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		client := pve.NewClient(cfg)
		node, _ := cmd.Flags().GetString("node")
		node, err = client.ResolveNode(node)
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
		data, err := client.CreateBackup(node, form)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": node, "task": data})
	},
}

func init() {
	backupCmd.AddCommand(backupListCmd)
	backupCmd.AddCommand(backupDeleteCmd)

	backupListCmd.Flags().StringVarP(&backupStorage, "storage", "s", "", "Storage name or type (pbs/nfs)")
	backupListCmd.Flags().StringVarP(&backupVMID, "vmid", "v", "", "Filter by VMID")

	backupDeleteCmd.Flags().StringVarP(&backupStorage, "storage", "s", "", "Storage name where backup is located")

	backupCreateCmd.Flags().String("node", "", "Node that runs the backup")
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
