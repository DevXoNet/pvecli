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

package vm

import (
	"fmt"
	"strconv"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var (
	destroyNoWait  bool
	destroyTimeout int
)

var destroyCmd = &cobra.Command{
	Use:   "destroy <vmid>",
	Short: "Destroy a stopped VM with all its disks and job entries",
	Long: `Destroy a VM and everything that belongs to it:

  - every disk in its configuration (and EFI/TPM state, cloud-init drive)
  - disks with its VMID on enabled storages that the configuration no longer
    references (destroy-unreferenced-disks=1)
  - its entries in backup jobs, replication jobs and HA (purge=1)
  - VM-specific permissions and firewall rules

Backup archives of the VM are NOT deleted; remove them with 'pvecli backup delete'.

The VM must be stopped. A running or paused VM is refused, and so is a VM that
HA is set to start: the requested HA state (GET /cluster/ha/resources) must be
stopped, disabled or ignored. pvecli never stops a VM for you: shut it down first with
'pvecli shutdown <vmid>' (or 'pvecli stop <vmid>').

The command asks for confirmation; --yes skips the question. It waits for the
destroy task and fails when the task fails.`,
	Example: `  pvecli shutdown 120 && pvecli vm destroy 120
  pvecli vm destroy 120 --yes --timeout 1200`,
	Args:          cobra.ExactArgs(1),
	SilenceUsage:  true,
	SilenceErrors: true,
	PreRunE: func(cmd *cobra.Command, args []string) error {
		if destroyTimeout <= 0 {
			return fmt.Errorf("--timeout must be at least 1 second")
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		vmid := args[0]
		if id, err := strconv.Atoi(vmid); err != nil || id <= 0 || strconv.Itoa(id) != vmid {
			return fmt.Errorf("invalid VMID %q", vmid)
		}
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		client := pve.NewClient(cfg)

		node, kind, err := client.FindNodeByVMID(vmid)
		if err != nil {
			return err
		}
		if kind != "qemu" {
			return fmt.Errorf("%s is a container, not a VM; 'vm destroy' only destroys VMs", vmid)
		}
		status, err := client.GetInstanceStatus(node, vmid, kind)
		if err != nil {
			return fmt.Errorf("cannot read the state of VM %s, so it is not destroyed: %w", vmid, err)
		}
		name, err := destroyAllowed(vmid, status)
		if err != nil {
			return err
		}
		if err := haAllowsDestroy(client, vmid, status); err != nil {
			return err
		}

		question := fmt.Sprintf("Destroy VM %s%s on %s with all its disks (also unreferenced disks with its VMID) "+
			"and its backup, replication and HA entries? This cannot be undone; backup archives are kept",
			vmid, name, node)
		if err := prompt.ConfirmCmd(cmd, question); err != nil {
			return err
		}

		output.Progressf("Destroying VM %s on %s ...\n", vmid, node)
		upid, err := client.DestroyVM(node, vmid)
		if err != nil {
			return fmt.Errorf("destroy VM %s: %w", vmid, err)
		}
		data := map[string]interface{}{"vmid": vmid, "node": node, "task_id": upid}
		if destroyNoWait {
			return output.PrintSuccess("Destroy task started (not waited for)", data)
		}
		if err := client.WaitForTask(node, upid, destroyTimeout); err != nil {
			return fmt.Errorf("destroy VM %s: %w", vmid, err)
		}
		return output.PrintSuccess(fmt.Sprintf("VM %s destroyed", vmid), data)
	},
}

// destroyAllowed refuses a VM that is not stopped, or that HA would start
// again, and returns " (name)" for the question.
func destroyAllowed(vmid string, status map[string]interface{}) (string, error) {
	state, _ := status["status"].(string)
	if state != "stopped" {
		if state == "" {
			state = "unknown"
		}
		return "", fmt.Errorf("VM %s is %s: only a stopped VM is destroyed; shut it down first (pvecli shutdown %s)", vmid, state, vmid)
	}
	if qmp, _ := status["qmpstatus"].(string); qmp != "" && qmp != "stopped" {
		return "", fmt.Errorf("VM %s reports QEMU state %q: only a stopped VM is destroyed", vmid, qmp)
	}
	if ha, ok := status["ha"].(map[string]interface{}); ok {
		managed, _ := ha["managed"].(float64)
		if haState, _ := ha["state"].(string); managed == 1 && (haState == "started" || haState == "starting" ||
			haState == "request_start" || haState == "migrate" || haState == "relocate" || haState == "recovery") {
			return "", fmt.Errorf("VM %s is managed by HA with state %q, so HA may start it again: "+
				"set its HA state to stopped first (ha-manager set vm:%s --state stopped)", vmid, haState, vmid)
		}
	}
	name := ""
	if n, _ := status["name"].(string); n != "" {
		name = " (" + n + ")"
	}
	return name, nil
}

// haAllowsDestroy checks the HA state that was *requested* for an HA-managed
// VM. The "ha" field of status/current only shows what the HA manager has
// processed so far: right after "ha-manager set --state started" it may still
// say "request_stop" (seen on Proxmox VE 9.3.1). A VM whose requested state is
// started (also the default when the state is not set) may be started at any
// moment, so it is refused; so is a VM whose HA resource cannot be read.
func haAllowsDestroy(client *pve.Client, vmid string, status map[string]interface{}) error {
	ha, _ := status["ha"].(map[string]interface{})
	if managed, _ := ha["managed"].(float64); managed != 1 {
		return nil
	}
	data, err := client.Get("/cluster/ha/resources/vm:"+vmid, nil)
	if err != nil {
		return fmt.Errorf("VM %s is managed by HA and its HA state cannot be read, so it is not destroyed: %w", vmid, err)
	}
	resource, _ := data.(map[string]interface{})
	requested, _ := resource["state"].(string)
	if requested == "" {
		requested = "started" // the schema default
	}
	switch requested {
	case "stopped", "disabled", "ignored":
		return nil
	}
	return fmt.Errorf("VM %s is managed by HA with requested state %q, so HA may start it at any moment: "+
		"set its HA state to stopped first (ha-manager set vm:%s --state stopped)", vmid, requested, vmid)
}

func init() {
	prompt.AddYesFlag(destroyCmd)
	destroyCmd.Flags().BoolVar(&destroyNoWait, "no-wait", false, "Return as soon as the destroy task is queued, without checking its result")
	destroyCmd.Flags().IntVar(&destroyTimeout, "timeout", 600, "Seconds to wait for the destroy task")
}
