// Copyright 2025 DevXo part of vByte Ltd //
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package instance

import (
	"fmt"
	"strconv"

	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

// FindInstance finds the node and instance type ("qemu" or "lxc") for a VMID.
func FindInstance(client *pve.Client, vmid string) (node, instanceType string, err error) {
	if id, convErr := strconv.Atoi(vmid); convErr != nil || id <= 0 || strconv.Itoa(id) != vmid {
		return "", "", fmt.Errorf("invalid VMID %q: expected a positive number", vmid)
	}
	return client.FindNodeByVMID(vmid)
}

// addWaitFlags registers --no-wait and --timeout on a command that starts a task.
func addWaitFlags(cmd *cobra.Command, defaultTimeout int) {
	cmd.Flags().Bool("no-wait", false, "Return as soon as the task is queued, without checking its result")
	cmd.Flags().Int("timeout", defaultTimeout, "Seconds to wait for the task to finish")
	requirePositiveTimeout(cmd)
}

// requirePositiveTimeout rejects --timeout 0 or less before anything runs;
// otherwise the action would start and the wait would end at once.
func requirePositiveTimeout(cmd *cobra.Command) {
	previous := cmd.PreRunE
	cmd.PreRunE = func(c *cobra.Command, args []string) error {
		if timeout, err := c.Flags().GetInt("timeout"); err == nil && timeout <= 0 {
			return fmt.Errorf("--timeout must be at least 1 second")
		}
		if previous != nil {
			return previous(c, args)
		}
		return nil
	}
}

// finishTask waits for a power-action task unless --no-wait was given.
func finishTask(cmd *cobra.Command, client *pve.Client, node, vmid, upid string) error {
	noWait, _ := cmd.Flags().GetBool("no-wait")
	timeout, _ := cmd.Flags().GetInt("timeout")
	return client.FinishPowerAction(node, vmid, upid, !noWait, timeout)
}

// doneMessage words a success message for waited and queued actions.
func doneMessage(cmd *cobra.Command, done, queued string) string {
	if noWait, _ := cmd.Flags().GetBool("no-wait"); noWait {
		return queued
	}
	return done
}
