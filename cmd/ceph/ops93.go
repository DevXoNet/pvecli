// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package ceph

import (
	"fmt"
	"strings"

	"pvecli/internal/output"
	"pvecli/internal/prompt"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var flagsCmd = &cobra.Command{
	Use: "flags", Short: "Show cluster-wide Ceph flags", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		data, err := client.CephFlags()
		if err != nil {
			return err
		}
		return output.Print(data)
	},
}

var flagCmd = &cobra.Command{
	Use: "flag <name> <set|unset>", Short: "Set or clear one Ceph flag, including noautoscale", SilenceUsage: true, SilenceErrors: true,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		enabled := false
		switch args[1] {
		case "set":
			enabled = true
		case "unset":
			enabled = false
		default:
			return fmt.Errorf("action must be set or unset")
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		if err := prompt.ConfirmCmd(cmd, fmt.Sprintf("%s the cluster-wide Ceph flag %s?", map[bool]string{true: "Set", false: "Clear"}[enabled], args[0])); err != nil {
			return err
		}
		data, err := client.SetCephFlag(args[0], enabled)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"flag": args[0], "enabled": enabled, "result": data})
	},
}

var restartCmd = &cobra.Command{
	Use:   "restart",
	Short: "Rolling restart of Ceph daemons",
	Long: `Rolling restart of Ceph daemons, one at a time, run by Proxmox VE as a task.

Without --node, all daemons of --service (mon, mgr, mds or osd) in the cluster are
restarted (POST /cluster/ceph/restart-bulk). With --node, only the OSDs of that node
are restarted (POST /nodes/{node}/ceph/restart-bulk); --resume continues an
interrupted per-node run.

Two ways to look before restarting:

--dry-run asks Proxmox VE. pvecli still sends the POST request (the token needs
Sys.Modify on /), Proxmox VE starts a task that runs its checks, writes the restart
plan to the task log and restarts nothing; pvecli waits for that task (--timeout)
and prints its log. This is the server's own plan. It is not a guarantee: the
cluster can change before the real run.

--plan sends no request that changes anything: pvecli reads the daemon list
(GET /cluster/ceph/metadata) and prints which daemons the restart would cover.
It is an approximation: the order, the health and ok-to-stop checks and the
selection of --only-outdated are decided by Proxmox VE during the run. A plan
does not mean the restart will succeed or is safe.

A real restart waits for the Proxmox VE task to finish (--timeout, default one
hour) and fails when the task fails; --no-wait returns the task ID at once.
When the wait times out the restart keeps running: follow it with
'pvecli task wait <UPID>'.

Pause the PG autoscaler with 'pvecli ceph flag noautoscale set' before an upgrade.`,
	SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		service, _ := cmd.Flags().GetString("service")
		resume, _ := cmd.Flags().GetBool("resume")
		plan, _ := cmd.Flags().GetBool("plan")
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		perNode := cephNode != ""
		// The per-node endpoint restarts OSDs only (service-type enum: osd);
		// --node with another daemon type would silently become a
		// cluster-wide restart, so it is refused.
		if perNode && service != "" && service != "osd" {
			return fmt.Errorf("--node restarts the OSDs of one node only; --service %s restarts it cluster-wide, so drop --node", service)
		}
		if !perNode && service == "" {
			return fmt.Errorf("--service is required for a cluster-wide restart (or use --node <node> for its OSDs)")
		}
		if resume && !perNode {
			return fmt.Errorf("--resume applies to a per-node OSD restart; add --node")
		}
		if plan && (dryRun || resume) {
			return fmt.Errorf("--plan is a local preview; it cannot be combined with --dry-run or --resume")
		}
		timeout, _ := cmd.Flags().GetInt("timeout")
		if timeout <= 0 {
			return fmt.Errorf("--timeout must be at least 1 second")
		}
		if perNode {
			service = "osd"
		}
		if plan {
			onlyOutdated, _ := cmd.Flags().GetBool("only-outdated")
			return printLocalPlan(service, cephNode, onlyOutdated)
		}
		if !dryRun {
			question := fmt.Sprintf("Restart all Ceph %s daemons in the cluster, one at a time?", service)
			if perNode {
				question = fmt.Sprintf("Restart all Ceph OSDs on node %s, one at a time?", cephNode)
			}
			if err := prompt.ConfirmCmd(cmd, question); err != nil {
				return err
			}
		}
		form := map[string]string{"service-type": service}
		if cmd.Flags().Changed("only-outdated") {
			value, _ := cmd.Flags().GetBool("only-outdated")
			form["only-outdated"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("dry-run") {
			value, _ := cmd.Flags().GetBool("dry-run")
			form["dry-run"] = pve.BoolForm(value)
		}
		if cmd.Flags().Changed("resume") {
			value, _ := cmd.Flags().GetBool("resume")
			form["resume"] = pve.BoolForm(value)
		}
		client, err := newClient()
		if err != nil {
			return err
		}
		var data interface{}
		if perNode {
			data, err = client.CephRestartNode(cephNode, form)
		} else {
			data, err = client.CephRestartBulk(form)
		}
		if err != nil {
			return err
		}
		if dryRun {
			return printServerPlan(client, data, timeout)
		}
		return finishRestart(cmd, client, data, timeout, service, cephNode)
	},
}

// finishRestart waits for the restart task unless --no-wait: a UPID alone
// does not say whether the rolling restart succeeded. After a finished OSD
// restart (OK or failed) it warns about a 'noout' flag left behind, and after
// a failed one about OSDs left down.
func finishRestart(cmd *cobra.Command, client *pve.Client, data interface{}, timeout int, service, node string) error {
	upid, _ := data.(string)
	taskNode := pve.UPIDNode(upid)
	if taskNode == "" {
		return fmt.Errorf("unexpected answer to the restart request: %v", data)
	}
	result := map[string]interface{}{"task_id": upid, "node": taskNode}
	if noWait, _ := cmd.Flags().GetBool("no-wait"); noWait {
		return output.PrintSuccess("Restart task started (not waited for)", result)
	}
	output.Progressf("Waiting for the restart task %s ...\n", upid)
	waitErr := client.WaitForTask(taskNode, upid, timeout)
	// A task that is still running (timeout) or whose status cannot be read
	// may still hold its own 'noout': check only after it has ended.
	taskFailed := waitErr != nil && strings.HasPrefix(waitErr.Error(), "task failed")
	if service == "osd" && (waitErr == nil || taskFailed) {
		if left := checkLeftoverNoout(client, node); len(left) > 0 {
			result["noout_left"] = left
		}
	}
	// Proxmox VE waits for every restarted OSD to come back up, so only a
	// failed task can leave one down.
	if service == "osd" && taskFailed {
		checkDownOSDs(client, taskNode, node)
	}
	if waitErr != nil {
		return fmt.Errorf("ceph restart: %w", waitErr)
	}
	return output.PrintSuccess("Ceph restart finished", result)
}

var releasesCmd = &cobra.Command{
	Use: "releases", Short: "List Ceph releases that can be installed, including Umbrella", SilenceUsage: true, SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := newClient()
		if err != nil {
			return err
		}
		node, err := client.ResolveNode(cephNode)
		if err != nil {
			return err
		}
		data, err := client.CephReleases(node)
		if err != nil {
			return err
		}
		return output.Print(map[string]interface{}{"node": node, "releases": data})
	},
}

func init() {
	prompt.AddYesFlag(flagCmd)
	restartCmd.Flags().String("service", "", "Daemon type for a cluster-wide restart: mon, mgr, mds, or osd (with --node: osd only)")
	restartCmd.Flags().Bool("only-outdated", false, "Restart only OSDs running an older binary")
	restartCmd.Flags().Bool("dry-run", false, "Ask Proxmox VE for its restart plan: sends the request, waits for the task that only logs the plan, prints the log; restarts nothing")
	restartCmd.Flags().Bool("plan", false, "Local, approximate preview from the daemon list (GET only); not a guarantee of success or safety")
	restartCmd.Flags().Int("timeout", 3600, "Seconds to wait for the restart task (or the --dry-run task)")
	restartCmd.Flags().Bool("no-wait", false, "Return the task ID as soon as the restart is queued, without checking its result")
	restartCmd.Flags().Bool("resume", false, "Resume an interrupted per-node OSD restart")
	cephCmd.AddCommand(flagsCmd, flagCmd, restartCmd, releasesCmd)
}

// Destructive commands ask for confirmation; --yes skips the question.
func init() {
	prompt.AddYesFlag(restartCmd)
}
