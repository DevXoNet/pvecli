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

package task

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/olekukonko/tablewriter"
	"github.com/spf13/cobra"
)

var (
	taskFollow bool
	taskLines  int
	taskLimit  int
	taskNode   string
	// taskWaitTimeout is the --timeout of task wait in seconds; 0 waits without limit.
	taskWaitTimeout int
	// taskWaitPoll is the pause between status reads (tests shorten it).
	taskWaitPoll = 2 * time.Second
)

var taskCmd = &cobra.Command{
	Use:   "task",
	Short: "Task management commands",
	Long:  "Manage and monitor Proxmox tasks (backup, migration, etc.)",
}

var taskListCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "list",
	Short:         "List recent tasks",
	Long:          "List recent tasks from all nodes or a specific node",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		var allTasks []map[string]interface{}
		// Nodes whose tasks could not be read; the list is then incomplete.
		var failedNodes []string

		if taskNode != "" {
			// Get tasks from specified node only
			tasks, err := client.GetTasks(taskNode, taskLimit)
			if err != nil {
				return fmt.Errorf("failed to get tasks: %w", err)
			}
			allTasks = tasks
		} else {
			// Get tasks from all cluster nodes
			nodes, err := client.GetNodes()
			if err != nil {
				return err
			}

			// Collect tasks from each node
			for _, node := range nodes {
				tasks, err := client.GetTasks(node.Node, taskLimit)
				if err != nil {
					failedNodes = append(failedNodes, fmt.Sprintf("%s: %v", node.Node, err))
					continue
				}
				allTasks = append(allTasks, tasks...)
			}

			allTasks = newestTasks(allTasks, taskLimit)
		}

		if config.GetOutputFormat() == config.OutputFormatText {
			printTaskTable(os.Stdout, allTasks)
		} else if err := output.Print(allTasks); err != nil {
			return err
		}
		if len(failedNodes) > 0 {
			// Show what could be read, but do not report success.
			for _, node := range failedNodes {
				_, _ = fmt.Fprintf(os.Stderr, "Warning: tasks of node %s are missing from the list\n", node)
			}
			_, _ = fmt.Fprintf(os.Stderr, "Warning: the task list is incomplete: %d node(s) could not be read\n", len(failedNodes))
			return &output.ExitError{Code: 1}
		}
		return nil
	},
}

// printTaskTable shows tasks as a table with local times; the UPID column is
// what task status/log/wait take.
func printTaskTable(w io.Writer, tasks []map[string]interface{}) {
	if len(tasks) == 0 {
		_, _ = fmt.Fprintln(w, "(no tasks)")
		return
	}
	table := tablewriter.NewWriter(w)
	table.SetHeader([]string{"START", "NODE", "TYPE", "ID", "USER", "STATUS", "UPID"})
	table.SetAutoWrapText(false)
	for _, task := range tasks {
		start := ""
		if when, ok := task["starttime"].(float64); ok {
			start = time.Unix(int64(when), 0).Format("2006-01-02 15:04:05")
		}
		status := str(task["status"])
		if _, ended := task["endtime"]; !ended {
			status = "running"
		}
		table.Append([]string{start, str(task["node"]), str(task["type"]), str(task["id"]), str(task["user"]), status, str(task["upid"])})
	}
	table.Render()
}

func str(value interface{}) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

var taskStatusCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "status <upid>",
	Short:         "Get task status",
	Long:          "Get the current status of a task by its UPID",
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		upid := args[0]

		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Parse UPID to extract node
		node, err := parseUPIDNode(upid)
		if err != nil {
			return err
		}

		// Get task status
		status, err := client.GetTaskStatus(node, upid)
		if err != nil {
			return fmt.Errorf("failed to get task status: %w", err)
		}

		// Output using output package
		return output.Print(status)
	},
}

var taskLogCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "log <upid>",
	Short:         "Get task log",
	Long:          "Get the log output of a task",
	Args:          cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		upid := args[0]

		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Parse UPID to extract node
		node, err := parseUPIDNode(upid)
		if err != nil {
			return err
		}

		// Get task log
		log, err := client.GetTaskLog(node, upid, taskLines)
		if err != nil {
			return fmt.Errorf("failed to get task log: %w", err)
		}

		// Output using output package
		data := map[string]interface{}{
			"upid": upid,
			"log":  log,
		}
		return output.Print(data)
	},
}

var taskWaitCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "wait <upid>",
	Short:         "Wait for task completion",
	Long: `Wait for a task to complete and return its final status.

Exits 0 when the task ended OK or with warnings ("WARNINGS: n"; the warning
lines from the task log go to stderr), and 1 when it failed. With --timeout the wait
ends after that many seconds with exit 1 while the task keeps running on the
node (waiting never stops a task). Without --timeout it waits until the task ends.`,
	Example: `  pvecli task wait UPID:pve1:...
  pvecli task wait UPID:pve1:... --timeout 600`,
	Args: cobra.ExactArgs(1),
	PreRunE: func(cmd *cobra.Command, args []string) error {
		if taskWaitTimeout < 0 {
			return fmt.Errorf("--timeout must be 0 (no limit) or more seconds")
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		upid := args[0]

		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Parse UPID to extract node
		node, err := parseUPIDNode(upid)
		if err != nil {
			return err
		}

		// Wait for task completion
		var deadline time.Time
		if taskWaitTimeout > 0 {
			deadline = time.Now().Add(time.Duration(taskWaitTimeout) * time.Second)
		}
		for {
			status, err := client.GetTaskStatus(node, upid)
			if err != nil {
				return fmt.Errorf("failed to get task status: %w", err)
			}

			taskStatus, ok := status["status"].(string)
			if !ok {
				return fmt.Errorf("invalid task status response")
			}

			if taskStatus == "stopped" {
				// Task completed - check exit status
				exitStatus := "unknown"
				if es, ok := status["exitstatus"].(string); ok {
					exitStatus = es
				}

				if exitStatus == "OK" {
					// Success
					data := map[string]interface{}{
						"upid":   upid,
						"status": status,
					}
					return output.PrintSuccess("Task completed successfully", data)
				} else if pve.IsTaskWarnings(exitStatus) {
					// Finished with warnings: the task did its work.
					warnings := client.ReportTaskWarnings(node, upid, exitStatus)
					data := map[string]interface{}{
						"upid":     upid,
						"status":   status,
						"warnings": warnings,
					}
					return output.PrintSuccess("Task completed with warnings", data)
				} else {
					// Failed - output status and return error
					if err := output.Print(status); err != nil {
						return err
					}
					return fmt.Errorf("task failed with exit status: %s", exitStatus)
				}
			}

			if !deadline.IsZero() && !time.Now().Before(deadline) {
				return fmt.Errorf("task is still running after %d seconds (it was not stopped); wait again with: pvecli task wait %s", taskWaitTimeout, upid)
			}
			// Wait before checking again
			time.Sleep(taskWaitPoll)
		}
	},
}

// newestTasks sorts tasks from several nodes newest first and keeps at most
// limit of them. A limit of 0 or less keeps every task.
func newestTasks(tasks []map[string]interface{}, limit int) []map[string]interface{} {
	sort.SliceStable(tasks, func(i, j int) bool {
		ti, _ := tasks[i]["starttime"].(float64)
		tj, _ := tasks[j]["starttime"].(float64)
		return ti > tj
	})
	if limit > 0 && len(tasks) > limit {
		tasks = tasks[:limit]
	}
	return tasks
}

// parseUPIDNode extracts the node name from a UPID
// UPID format: UPID:node:PID:PSTART:STARTTIME:TYPE:ID:USER:
func parseUPIDNode(upid string) (string, error) {
	parts := strings.Split(upid, ":")
	if len(parts) < 2 {
		return "", fmt.Errorf("invalid UPID format")
	}
	return parts[1], nil
}

// Init registers all task commands
func Init(root *cobra.Command) {
	// Register subcommands to taskCmd
	taskCmd.AddCommand(taskListCmd)
	taskCmd.AddCommand(taskStatusCmd)
	taskCmd.AddCommand(taskLogCmd)
	taskCmd.AddCommand(taskWaitCmd)

	// Register flags
	taskListCmd.Flags().IntVar(&taskLimit, "limit", 50, "Limit number of tasks")
	taskListCmd.Flags().StringVar(&taskNode, "node", "", "Filter by node")
	taskWaitCmd.Flags().IntVar(&taskWaitTimeout, "timeout", 0, "Give up waiting after this many seconds (exit 1; the task keeps running); 0 waits without limit")

	taskLogCmd.Flags().BoolVar(&taskFollow, "follow", false, "Not implemented; has no effect")
	_ = taskLogCmd.Flags().MarkDeprecated("follow", "it has no effect; use 'pvecli task wait <upid>' to wait for a task")
	taskLogCmd.Flags().IntVar(&taskLines, "lines", 50, "Number of lines to show")

	// Register taskCmd to root
	root.AddCommand(taskCmd)
}
