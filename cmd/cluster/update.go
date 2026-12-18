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

package cluster

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"pvecli/config"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"
	"pvecli/internal/ssh"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var (
	updateAutoApprove bool
	updateSSHUser     string
	updateSSHKeyPath  string
	updateSSHPort     int
	updateMaintenance bool
	// updateAcceptNewHostKeys records unknown node host keys on first use.
	updateAcceptNewHostKeys bool
)

// fullUpgradeCommand is the upgrade Proxmox VE documents (apt full-upgrade;
// plain upgrade can hold back packages and leave a node half-updated).
// Changed config files keep the local version instead of prompting.
const fullUpgradeCommand = "DEBIAN_FRONTEND=noninteractive apt-get -y " +
	"-o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold dist-upgrade"

// maintenanceWait bounds how long HA guests may take to leave a node.
var maintenanceWait = 15 * time.Minute

// commandRunner is the part of the SSH client the maintenance helpers need.
type commandRunner interface {
	RunCommand(cmd string) (string, error)
}

// enterMaintenance asks the HA manager to put the node into maintenance and
// waits until no HA service is placed on it any more.
func enterMaintenance(client commandRunner, node string) error {
	if _, err := client.RunCommand("ha-manager crm-command node-maintenance enable " + shellQuote(node)); err != nil {
		return err
	}
	deadline := time.Now().Add(maintenanceWait)
	for {
		status, err := client.RunCommand("ha-manager status")
		if err != nil {
			return err
		}
		// An answer without the quorum line is not a status we can read;
		// "no services listed" must not be inferred from it.
		if !strings.Contains(status, "quorum") {
			return fmt.Errorf("unexpected ha-manager status output on %s", node)
		}
		if haServicesOn(status, node) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("HA services are still on %s after %s", node, maintenanceWait)
		}
		time.Sleep(maintenancePoll)
	}
}

var maintenancePoll = 10 * time.Second

// prepareMaintenance enters maintenance mode. If that fails part-way (for
// example the HA wait times out after maintenance was switched on), nothing
// has been upgraded yet, so maintenance is switched off again.
func prepareMaintenance(client commandRunner, node string) error {
	err := enterMaintenance(client, node)
	if err == nil {
		return nil
	}
	if leaveErr := leaveMaintenance(client, node); leaveErr != nil {
		return fmt.Errorf("%w; maintenance mode may still be on, disable it with: pvecli ha maintenance %s disable (%v)", err, node, leaveErr)
	}
	return err
}

// leaveMaintenance lifts maintenance mode again.
func leaveMaintenance(client commandRunner, node string) error {
	_, err := client.RunCommand("ha-manager crm-command node-maintenance disable " + shellQuote(node))
	return err
}

// haServicesOn counts the `ha-manager status` service lines placed on node
// that the HA manager still has to move away, e.g.
// "service vm:100 (node1, started)". Services in a resting state (stopped,
// disabled, ignored) are not moved by maintenance mode, so they are not
// counted: on Proxmox VE 9.3.1 a stopped HA guest stays on its node, and
// waiting for it would always run into the timeout (lab finding L5).
func haServicesOn(status, node string) int {
	count := 0
	for _, line := range strings.Split(status, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "service ") || !strings.Contains(line, "("+node+",") {
			continue
		}
		state := ""
		if open := strings.Index(line, "("+node+","); open >= 0 {
			rest := line[open+len(node)+2:]
			if end := strings.Index(rest, ")"); end >= 0 {
				state = strings.TrimSpace(rest[:end])
			}
		}
		switch state {
		case "stopped", "disabled", "ignored":
			continue
		}
		count++
	}
	return count
}

// shellQuote quotes a value for a POSIX shell.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

var clusterUpdateCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "update",
	Short:         "Update all cluster nodes via SSH",
	Long: `Update all cluster nodes by running apt update and apt-get dist-upgrade via SSH.

The command will:
1. Get node IPs from Proxmox API
2. Connect via SSH. Host keys must already be in ~/.ssh/known_hosts; unknown and
   changed keys are refused. --accept-new-host-keys records unknown keys (trust on
   first use) but still refuses changed ones.
3. Check for available updates: this runs "apt update" (refreshes the package
   lists, installs nothing) on every node BEFORE the confirmation, and with
   --accept-new-host-keys records new host keys at this point
4. Show what will be updated
5. Ask for confirmation (unless --yes is used)
6. Apply updates one node at a time, in node-name order, and stop at the first failure
   (with --maintenance, each node is put into HA maintenance mode first)`,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}

		client := pve.NewClient(cfg)

		// Get cluster config
		cluster, err := config.GetCurrentCluster()
		if err != nil {
			return err
		}

		// Get SSH settings from config or flags
		sshUser := updateSSHUser
		if sshUser == "" && cluster.SSHUser != "" {
			sshUser = cluster.SSHUser
		}
		if sshUser == "" {
			sshUser = "root" // Default to root
		}

		sshKeyPath := updateSSHKeyPath
		if sshKeyPath == "" && cluster.SSHKeyPath != "" {
			sshKeyPath = cluster.SSHKeyPath
		}
		if sshKeyPath == "" {
			sshKeyPath = ssh.GetDefaultSSHKeyPath()
		}
		sshKeyPath = config.ExpandHome(sshKeyPath)
		acceptNew, err := cluster.AcceptNewHostKeys(updateAcceptNewHostKeys)
		if err != nil {
			return err
		}
		sshOpts := ssh.Options{AcceptNewHostKey: acceptNew}

		sshPort := updateSSHPort
		if sshPort == 0 && cluster.SSHPort != 0 {
			sshPort = cluster.SSHPort
		}
		if sshPort == 0 {
			sshPort = 22 // Default SSH port
		}

		// Check if SSH key exists
		if _, err := os.Stat(sshKeyPath); os.IsNotExist(err) {
			return fmt.Errorf("SSH key not found: %s\n\nPlease ensure:\n1. SSH key exists at the specified path\n2. SSH public key is added to nodes' authorized_keys\n3. Use: ssh-copy-id -i %s root@<node-ip>", sshKeyPath, sshKeyPath)
		}

		// Get all nodes
		nodes, err := client.GetNodes()
		if err != nil {
			return err
		}

		// Get output format
		outputFormat := config.GetOutputFormat()

		if outputFormat == config.OutputFormatText {
			fmt.Printf("Found %d nodes in cluster\n", len(nodes))
			fmt.Printf("SSH User: %s\n", sshUser)
			fmt.Printf("SSH Key: %s\n", sshKeyPath)
			fmt.Printf("SSH Port: %d\n\n", sshPort)
		}

		// Check for updates on all nodes (in parallel for speed)
		type nodeUpdate struct {
			name    string
			ip      string
			updates string
			err     error
		}

		if outputFormat == config.OutputFormatText {
			fmt.Println("Checking for updates on all nodes...")
		}

		// Use channels for parallel execution
		resultsChan := make(chan nodeUpdate, len(nodes))

		for _, node := range nodes {
			go func(n pve.Node) {
				result := nodeUpdate{
					name: n.Node,
					ip:   n.IP,
				}

				sshClient, err := ssh.NewClientWithOptions(n.IP, sshUser, sshKeyPath, sshPort, sshOpts)
				if err != nil {
					result.err = fmt.Errorf("SSH connection failed: %w", err)
					resultsChan <- result
					return
				}

				// Run apt update
				_, err = sshClient.RunCommand("apt update -qq")
				if err != nil {
					_ = sshClient.Close()
					result.err = fmt.Errorf("apt update failed: %w", err)
					resultsChan <- result
					return
				}

				// Check what would be upgraded
				output, err := sshClient.RunCommand("apt list --upgradable 2>/dev/null | grep -v 'Listing' || true")
				_ = sshClient.Close()

				if err != nil {
					result.err = fmt.Errorf("failed to check updates: %w", err)
					resultsChan <- result
					return
				}

				result.updates = strings.TrimSpace(output)
				resultsChan <- result
			}(node)
		}

		// Collect results from channel, then upgrade in node-name order (not
		// in the order the checks happened to finish).
		nodeUpdates := make([]nodeUpdate, 0, len(nodes))
		for i := 0; i < len(nodes); i++ {
			nodeUpdates = append(nodeUpdates, <-resultsChan)
		}
		sort.Slice(nodeUpdates, func(a, b int) bool { return nodeUpdates[a].name < nodeUpdates[b].name })
		for _, result := range nodeUpdates {

			if outputFormat == config.OutputFormatText {
				if result.err != nil {
					fmt.Printf("  → %s (%s)... ✗ %v\n", result.name, result.ip, result.err)
				} else if result.updates == "" {
					fmt.Printf("  → %s (%s)... ✓ No updates available\n", result.name, result.ip)
				} else {
					lines := strings.Split(strings.TrimSpace(result.updates), "\n")
					fmt.Printf("  → %s (%s)... ✓ %d updates available\n", result.name, result.ip, len(lines))
				}
			}
		}

		// Show updates summary
		hasUpdates := false
		for _, nu := range nodeUpdates {
			if nu.err == nil && nu.updates != "" {
				hasUpdates = true
				break
			}
		}

		// Format output based on config
		switch outputFormat {
		case config.OutputFormatJSON:
			type nodeResult struct {
				Node           string   `json:"node"`
				IP             string   `json:"ip"`
				Status         string   `json:"status"`
				Error          string   `json:"error,omitempty"`
				UpdatesCount   int      `json:"updates_count,omitempty"`
				UpdatesPreview []string `json:"updates_preview,omitempty"`
			}

			results := make([]nodeResult, 0, len(nodeUpdates))
			for _, nu := range nodeUpdates {
				result := nodeResult{
					Node: nu.name,
					IP:   nu.ip,
				}

				if nu.err != nil {
					result.Status = "error"
					result.Error = nu.err.Error()
				} else if nu.updates == "" {
					result.Status = "up_to_date"
				} else {
					result.Status = "updates_available"
					lines := strings.Split(strings.TrimSpace(nu.updates), "\n")
					result.UpdatesCount = len(lines)
					if len(lines) > 10 {
						result.UpdatesPreview = lines[:10]
					} else {
						result.UpdatesPreview = lines
					}
				}
				results = append(results, result)
			}

			output := map[string]interface{}{
				"nodes":       results,
				"has_updates": hasUpdates,
			}
			b, _ := json.MarshalIndent(output, "", "  ")
			fmt.Println(string(b))

		case config.OutputFormatYAML:
			type nodeResult struct {
				Node           string   `yaml:"node"`
				IP             string   `yaml:"ip"`
				Status         string   `yaml:"status"`
				Error          string   `yaml:"error,omitempty"`
				UpdatesCount   int      `yaml:"updates_count,omitempty"`
				UpdatesPreview []string `yaml:"updates_preview,omitempty"`
			}

			results := make([]nodeResult, 0, len(nodeUpdates))
			for _, nu := range nodeUpdates {
				result := nodeResult{
					Node: nu.name,
					IP:   nu.ip,
				}

				if nu.err != nil {
					result.Status = "error"
					result.Error = nu.err.Error()
				} else if nu.updates == "" {
					result.Status = "up_to_date"
				} else {
					result.Status = "updates_available"
					lines := strings.Split(strings.TrimSpace(nu.updates), "\n")
					result.UpdatesCount = len(lines)
					if len(lines) > 10 {
						result.UpdatesPreview = lines[:10]
					} else {
						result.UpdatesPreview = lines
					}
				}
				results = append(results, result)
			}

			output := map[string]interface{}{
				"nodes":       results,
				"has_updates": hasUpdates,
			}
			b, _ := yaml.Marshal(output)
			fmt.Print(string(b))

		case config.OutputFormatText:
			fmt.Println("\n═══════════════════════════════════════")
			fmt.Println("Updates Summary:")
			fmt.Println("═══════════════════════════════════════")

			for _, nu := range nodeUpdates {
				if nu.err != nil {
					fmt.Printf("\n%s (%s): ✗ Error\n", nu.name, nu.ip)
					fmt.Printf("  %v\n", nu.err)
				} else if nu.updates == "" {
					fmt.Printf("\n%s (%s): ✓ Up to date\n", nu.name, nu.ip)
				} else {
					fmt.Printf("\n%s (%s): Updates available\n", nu.name, nu.ip)
					lines := strings.Split(strings.TrimSpace(nu.updates), "\n")
					for i, line := range lines {
						if i < 10 { // Show first 10 packages
							fmt.Printf("  • %s\n", line)
						}
					}
					if len(lines) > 10 {
						fmt.Printf("  ... and %d more\n", len(lines)-10)
					}
				}
			}
		}

		if !hasUpdates {
			failed := 0
			for _, nu := range nodeUpdates {
				if nu.err != nil {
					failed++
				}
			}
			if failed > 0 {
				return fmt.Errorf("could not check %d of %d nodes", failed, len(nodeUpdates))
			}
			if outputFormat == config.OutputFormatText {
				fmt.Println("\n✓ All nodes are up to date!")
			}
			return nil
		}

		var toUpdate, unchecked []string
		for _, nu := range nodeUpdates {
			switch {
			case nu.err != nil:
				unchecked = append(unchecked, nu.name)
			case nu.updates != "":
				toUpdate = append(toUpdate, nu.name)
			}
		}
		if err := prompt.Confirm(updateAutoApprove, applyQuestion(toUpdate, unchecked)); err != nil {
			// Answering "no" is a normal end of a check, as before.
			if errors.Is(err, prompt.ErrCancelled) {
				fmt.Println("Update cancelled.")
				return nil
			}
			return err
		}

		// Apply updates
		if outputFormat == config.OutputFormatText {
			fmt.Println("\n═══════════════════════════════════════")
			fmt.Println("Applying updates...")
			fmt.Println("═══════════════════════════════════════")
			fmt.Println()
		}

		successCount := 0
		failCount := 0
		type applyResult struct {
			node   string
			ip     string
			status string
			error  string
		}
		applyResults := make([]applyResult, 0)
		skipCount := 0
		stopped := false

		// Nodes are upgraded one at a time. After the first failure the
		// remaining nodes are skipped, so one bad update cannot spread to the
		// whole cluster.
		for _, nu := range nodeUpdates {
			if nu.err != nil || nu.updates == "" {
				continue // Skip nodes with errors or no updates
			}
			if stopped {
				skipCount++
				applyResults = append(applyResults, applyResult{node: nu.name, ip: nu.ip, status: "skipped", error: "stopped after an earlier failure"})
				continue
			}

			if outputFormat == config.OutputFormatText {
				fmt.Printf("%s (%s):\n", nu.name, nu.ip)
			}

			sshClient, err := ssh.NewClientWithOptions(nu.ip, sshUser, sshKeyPath, sshPort, sshOpts)
			if err != nil {
				if outputFormat == config.OutputFormatText {
					fmt.Printf("  ✗ SSH connection failed: %v\n\n", err)
				}
				failCount++
				stopped = true
				applyResults = append(applyResults, applyResult{
					node:   nu.name,
					ip:     nu.ip,
					status: "failed",
					error:  err.Error(),
				})
				continue
			}

			if updateMaintenance {
				if outputFormat == config.OutputFormatText {
					fmt.Println("  → Enabling HA maintenance mode and waiting for HA guests to move...")
				}
				if err := prepareMaintenance(sshClient, nu.name); err != nil {
					_ = sshClient.Close()
					if outputFormat == config.OutputFormatText {
						fmt.Printf("  ✗ Maintenance mode failed: %v\n\n", err)
					}
					failCount++
					stopped = true
					applyResults = append(applyResults, applyResult{node: nu.name, ip: nu.ip, status: "failed", error: err.Error()})
					continue
				}
			}

			if outputFormat == config.OutputFormatText {
				fmt.Println("  → Running apt full-upgrade...")
			}
			output, err := sshClient.RunCommand(fullUpgradeCommand)
			if updateMaintenance {
				if err == nil {
					if leaveErr := leaveMaintenance(sshClient, nu.name); leaveErr != nil {
						err = fmt.Errorf("upgrade succeeded but maintenance mode is still on: %w", leaveErr)
					}
				}
				// After a failed upgrade the node stays in maintenance on
				// purpose, so HA does not move guests back to it.
				if err != nil {
					err = fmt.Errorf("%w; %s stays in HA maintenance mode, disable it with: pvecli ha maintenance %s disable", err, nu.name, nu.name)
				}
			}
			_ = sshClient.Close()

			if err != nil {
				if outputFormat == config.OutputFormatText {
					fmt.Printf("  ✗ Update failed: %v\n", err)
					if output != "" {
						fmt.Printf("  Output: %s\n", output)
					}
					fmt.Println()
				}
				failCount++
				stopped = true
				applyResults = append(applyResults, applyResult{
					node:   nu.name,
					ip:     nu.ip,
					status: "failed",
					error:  err.Error(),
				})
				continue
			}

			if outputFormat == config.OutputFormatText {
				fmt.Println("  ✓ Updates applied successfully")
				fmt.Println()
			}
			successCount++
			applyResults = append(applyResults, applyResult{
				node:   nu.name,
				ip:     nu.ip,
				status: "success",
			})
		}

		// Final summary
		switch outputFormat {
		case config.OutputFormatJSON:
			type resultNode struct {
				Node   string `json:"node"`
				IP     string `json:"ip"`
				Status string `json:"status"`
				Error  string `json:"error,omitempty"`
			}

			results := make([]resultNode, 0, len(applyResults))
			for _, r := range applyResults {
				results = append(results, resultNode{
					Node:   r.node,
					IP:     r.ip,
					Status: r.status,
					Error:  r.error,
				})
			}

			summary := map[string]interface{}{
				"results":       results,
				"success_count": successCount,
				"failed_count":  failCount,
				"skipped_count": skipCount,
			}
			b, _ := json.MarshalIndent(summary, "", "  ")
			fmt.Println(string(b))

		case config.OutputFormatYAML:
			type resultNode struct {
				Node   string `yaml:"node"`
				IP     string `yaml:"ip"`
				Status string `yaml:"status"`
				Error  string `yaml:"error,omitempty"`
			}

			results := make([]resultNode, 0, len(applyResults))
			for _, r := range applyResults {
				results = append(results, resultNode{
					Node:   r.node,
					IP:     r.ip,
					Status: r.status,
					Error:  r.error,
				})
			}

			summary := map[string]interface{}{
				"results":       results,
				"success_count": successCount,
				"failed_count":  failCount,
				"skipped_count": skipCount,
			}
			b, _ := yaml.Marshal(summary)
			fmt.Print(string(b))

		case config.OutputFormatText:
			fmt.Println("═══════════════════════════════════════")
			fmt.Println("Final Summary:")
			fmt.Printf("  ✓ Success: %d nodes\n", successCount)
			if failCount > 0 {
				fmt.Printf("  ✗ Failed:  %d nodes\n", failCount)
			}
			if skipCount > 0 {
				fmt.Printf("  - Skipped: %d nodes (stopped after the failure)\n", skipCount)
			}
			fmt.Println("═══════════════════════════════════════")
		}

		if failCount > 0 {
			return fmt.Errorf("updates failed on %d node(s); %d node(s) updated, %d skipped", failCount, successCount, skipCount)
		}
		return nil
	},
}

func init() {
	clusterUpdateCmd.Flags().BoolVarP(&updateAutoApprove, "yes", "y", false, "Auto-approve updates without confirmation")
	clusterUpdateCmd.Flags().StringVar(&updateSSHUser, "ssh-user", "", "SSH user (default: root or from config)")
	clusterUpdateCmd.Flags().StringVar(&updateSSHKeyPath, "ssh-key", "", "SSH private key path (default: ~/.ssh/id_rsa or from config)")
	clusterUpdateCmd.Flags().IntVar(&updateSSHPort, "ssh-port", 0, "SSH port (default: 22 or from config)")
	clusterUpdateCmd.Flags().BoolVar(&updateMaintenance, "maintenance", false, "Put each node into HA maintenance mode while it is upgraded")
	clusterUpdateCmd.Flags().BoolVar(&updateAcceptNewHostKeys, "accept-new-host-keys", false,
		"Record the SSH host key of nodes missing from ~/.ssh/known_hosts (trust on first use) instead of refusing them; a changed key is still refused")
	clusterCmd.AddCommand(clusterUpdateCmd)
}

// applyQuestion names the nodes that will be upgraded and those that could
// not be checked (and are therefore left alone).
func applyQuestion(toUpdate, unchecked []string) string {
	question := fmt.Sprintf("Apply the updates on %s (one node at a time)?", strings.Join(toUpdate, ", "))
	if len(unchecked) > 0 {
		question += fmt.Sprintf(" %s could not be checked and will NOT be updated.", strings.Join(unchecked, ", "))
	}
	return question
}
