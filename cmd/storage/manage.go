// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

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

var storageCmd = &cobra.Command{
	Use:   "storage",
	Short: "Datacenter storage, including the Proxmox VE 9.3 shared LVM and NVMe-oF types",
	Long: `Proxmox VE 9.3 storage from the Add Storage dialog:

  pvecli storage add san-lvm --type lvm --vgname vg-san --base iscsi-san:0.0.1.scsi-LUN --shared --snapshot-as-volume-chain
  pvecli storage add san-iscsi --type iscsi --portal 10.0.0.1 --target iqn.example:target --managed-multipath
  pvecli storage add san-nvme --type nvmeof --portals 10.0.0.1 --subsysnqn nqn.2014-08.example:subsys

--content accepts the 9.3 volume classes vm-vol, vm-state, and ct-vol.
--discard-removed sends on-volume-remove=discard=1 for LVM.`,
}

var storageListCmd = &cobra.Command{
	Use: "list", Short: "List datacenter storages", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		data, err := pve.NewClient(cfg).GetAllStorages()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var storageAddCmd = &cobra.Command{
	Use: "add <id>", Short: "Add a storage", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		kind, _ := cmd.Flags().GetString("type")
		if kind == "" {
			return fmt.Errorf("--type is required")
		}
		form, err := storageForm(cmd, args[0], kind, true)
		if err != nil {
			return err
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Add %s storage %s (every node it applies to will use it)?", kind, args[0])); err != nil {
			return err
		}
		data, err := pve.NewClient(cfg).CreateStorage(form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var storageSetCmd = &cobra.Command{
	Use: "set <id>", Short: "Update a storage", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		kind, _ := cmd.Flags().GetString("type")
		form, err := storageForm(cmd, "", kind, false)
		if err != nil {
			return err
		}
		if len(form) == 0 {
			return fmt.Errorf("set at least one storage field")
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("Change storage %s (%s)? Guests using it may be affected.", args[0], prompt.Keys(form, "type"))); err != nil {
			return err
		}
		data, err := pve.NewClient(cfg).UpdateStorage(args[0], form)
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

func storageForm(cmd *cobra.Command, id, kind string, creating bool) (map[string]string, error) {
	form := map[string]string{}
	if id != "" {
		form["storage"] = id
	}
	if kind != "" {
		form["type"] = kind
	}
	add := func(flag, key string) {
		if cmd.Flags().Changed(flag) {
			value, _ := cmd.Flags().GetString(flag)
			form[key] = value
		}
	}
	add("content", "content")
	add("content-dirs", "content-dirs")
	add("nodes", "nodes")
	add("path", "path")
	add("portal", "portal")
	add("target", "target")
	add("portals", "portals")
	add("subsysnqn", "subsysnqn")
	add("vgname", "vgname")
	add("thinpool", "thinpool")
	add("base", "base")
	add("delete", "delete")
	if cmd.Flags().Changed("shared") {
		value, _ := cmd.Flags().GetBool("shared")
		form["shared"] = pve.BoolForm(value)
	}
	if cmd.Flags().Changed("snapshot-as-volume-chain") {
		value, _ := cmd.Flags().GetBool("snapshot-as-volume-chain")
		form["snapshot-as-volume-chain"] = pve.BoolForm(value)
	}
	if cmd.Flags().Changed("managed-multipath") {
		value, _ := cmd.Flags().GetBool("managed-multipath")
		form["managed-multipath"] = pve.BoolForm(value)
	}
	if cmd.Flags().Changed("discard-removed") {
		value, _ := cmd.Flags().GetBool("discard-removed")
		if value {
			form["on-volume-remove"] = "discard=1"
		}
	}
	if cmd.Flags().Changed("wipe-removed") {
		value, _ := cmd.Flags().GetBool("wipe-removed")
		form["saferemove"] = pve.BoolForm(value)
	}
	options, _ := cmd.Flags().GetStringArray("option")
	for _, option := range options {
		key, value, ok := strings.Cut(option, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid --option %q, expected key=value", option)
		}
		form[key] = value
	}
	if creating {
		switch kind {
		case "nvmeof":
			if form["portals"] == "" || form["subsysnqn"] == "" {
				return nil, fmt.Errorf("nvmeof storage requires --portals and --subsysnqn")
			}
		case "iscsi":
			if form["portal"] == "" || form["target"] == "" {
				return nil, fmt.Errorf("iscsi storage requires --portal and --target")
			}
		case "lvm":
			if form["vgname"] == "" {
				return nil, fmt.Errorf("lvm storage requires --vgname")
			}
		case "lvmthin":
			if form["vgname"] == "" || form["thinpool"] == "" {
				return nil, fmt.Errorf("lvmthin storage requires --vgname and --thinpool")
			}
		case "dir":
			if form["path"] == "" {
				return nil, fmt.Errorf("dir storage requires --path")
			}
		}
	}
	return form, nil
}

func storageFlags(cmd *cobra.Command) {
	cmd.Flags().String("type", "", "Storage type: dir, nfs, cifs, lvm, lvmthin, zfs, zfspool, btrfs, rbd, cephfs, iscsi, nvmeof, pbs, esxi, or a plugin")
	cmd.Flags().String("content", "", "Allowed content: images, rootdir, vm-vol, vm-state, ct-vol, backup, iso, vztmpl, snippets")
	cmd.Flags().String("base", "", "LUN volume ID for shared LVM on iSCSI, Fibre Channel, or NVMe-oF")
	cmd.Flags().String("content-dirs", "", "Overrides for content type directories")
	cmd.Flags().String("nodes", "", "Nodes this storage applies to")
	cmd.Flags().String("path", "", "Directory path")
	cmd.Flags().String("portal", "", "iSCSI portal")
	cmd.Flags().String("target", "", "iSCSI target")
	cmd.Flags().String("portals", "", "NVMe-oF TCP portals")
	cmd.Flags().String("subsysnqn", "", "NVMe subsystem NQN")
	cmd.Flags().String("vgname", "", "LVM volume group")
	cmd.Flags().String("thinpool", "", "LVM thin pool")
	cmd.Flags().String("delete", "", "Settings to remove when updating")
	cmd.Flags().Bool("shared", false, "Mark the storage as shared")
	cmd.Flags().Bool("snapshot-as-volume-chain", false, "Allow snapshots as a volume chain")
	cmd.Flags().Bool("managed-multipath", false, "Combine iSCSI LUN paths into multipath devices")
	cmd.Flags().Bool("discard-removed", false, "TRIM LVM volumes before they are removed")
	cmd.Flags().Bool("wipe-removed", false, "Zero LVM volumes before they are removed")
	cmd.Flags().StringArray("option", nil, "Extra plugin property as key=value")
}

func init() {
	prompt.AddYesFlag(storageSetCmd)
	prompt.AddYesFlag(storageAddCmd)
	storageFlags(storageAddCmd)
	storageFlags(storageSetCmd)
	storageCmd.AddCommand(storageListCmd, storageAddCmd, storageSetCmd)
}

// RegisterStorage adds the storage command. Called from Init so backup keeps its own command.
func RegisterStorage(root *cobra.Command) {
	root.AddCommand(storageCmd)
}
