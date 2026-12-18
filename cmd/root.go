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

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"pvecli/cmd/agent"
	"pvecli/cmd/ceph"
	"pvecli/cmd/cluster"
	"pvecli/cmd/guest"
	"pvecli/cmd/ha"
	"pvecli/cmd/instance"
	"pvecli/cmd/lxc"
	"pvecli/cmd/monitoring"
	"pvecli/cmd/node"
	"pvecli/cmd/notify"
	"pvecli/cmd/oci"
	"pvecli/cmd/pool"
	"pvecli/cmd/replication"
	"pvecli/cmd/san"
	"pvecli/cmd/sdn"
	"pvecli/cmd/storage"
	"pvecli/cmd/task"
	"pvecli/cmd/vm"
	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var debugFlag bool
var envFlag string
var outputFlag string

var rootCmd = &cobra.Command{
	// Execute prints every error once; cobra must not print it as well.
	SilenceErrors: true,
	SilenceUsage:  true,
	Use:           "pvecli",
	Short:         "Proxmox CLI tool",
	Long:          "pvecli - Simple CLI tool for managing Proxmox Cluster\n\nDeveloped by DevXo part of vByte Ltd",
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		config.SetDebug(debugFlag)
		if envFlag != "" {
			config.SetEnvironment(envFlag)
		}
		return config.SetOutputFormat(config.OutputFormat(outputFlag))
	},
}

func init() {
	rootCmd.PersistentFlags().BoolVarP(&debugFlag, "debug", "d", false, "Enable debug output")
	rootCmd.PersistentFlags().StringVarP(&envFlag, "env", "e", "", "Environment/cluster to use (prod, dev, staging, etc.)")
	rootCmd.PersistentFlags().StringVarP(&outputFlag, "output", "o", "", "Output format: text, json, or yaml (overrides config)")

	// Initialize all command packages
	instance.Init(rootCmd)
	vm.Init(rootCmd)
	lxc.Init(rootCmd)
	agent.Init(rootCmd)
	ceph.Init(rootCmd)
	cluster.Init(rootCmd)
	storage.Init(rootCmd)
	oci.Init(rootCmd)
	monitoring.Init(rootCmd)
	task.Init(rootCmd)
	san.Init(rootCmd)
	ha.Init(rootCmd)
	sdn.Init(rootCmd)
	notify.Init(rootCmd)
	node.Init(rootCmd)
	replication.Init(rootCmd)
	pool.Init(rootCmd)
	guest.Init(rootCmd)
	rejectStrayArgs(rootCmd)

	// Config command is registered in config.go init() function
}

// SetVersion sets the text printed by --version.
func SetVersion(version, build string) {
	rootCmd.Version = fmt.Sprintf("%s (build %s)", version, build)
	rootCmd.SetVersionTemplate("pvecli {{.Version}}\n")
}

// rejectStrayArgs makes commands whose usage names no arguments refuse them.
// Without this, "pvecli node journal node1" silently ignored "node1" and read
// the first online node instead.
func rejectStrayArgs(cmd *cobra.Command) {
	for _, sub := range cmd.Commands() {
		rejectStrayArgs(sub)
	}
	if cmd.Args == nil && cmd.Runnable() && !strings.Contains(cmd.Use, " ") {
		cmd.Args = func(c *cobra.Command, args []string) error {
			if len(args) > 0 && c.HasAvailableSubCommands() {
				return fmt.Errorf("unknown command %q for %q; see '%s --help'", args[0], c.CommandPath(), c.CommandPath())
			}
			if len(args) > 0 {
				return fmt.Errorf("%q takes no arguments, got %q (options are given as flags, e.g. --node <name>)", c.CommandPath(), args[0])
			}
			return nil
		}
	}
}

// Execute runs the root command.
func Execute() {
	// Hide fish completion command
	for _, cmd := range rootCmd.Commands() {
		if cmd.Name() == "completion" {
			for _, subCmd := range cmd.Commands() {
				if subCmd.Name() == "fish" {
					subCmd.Hidden = true
					break
				}
			}
			break
		}
	}

	if err := rootCmd.Execute(); err != nil {
		var exitErr *output.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.Code)
		}
		var friendlyErr *pve.FriendlyError
		if errors.As(err, &friendlyErr) {
			printFriendly(friendlyErr.Msg)
		} else {
			// Regular error - use output module
			output.PrintError(err)
		}
		os.Exit(1)
	}
}

// printFriendly prints an informational message, such as "instance 100 is
// already running", without the "Error:" prefix.
func printFriendly(msg string) {
	// Load config to get output format
	_, cfgErr := config.LoadConfig()
	outputFormat := config.OutputFormatText
	if cfgErr == nil {
		outputFormat = config.GetOutputFormat()
	}

	switch outputFormat {
	case config.OutputFormatJSON:
		b, _ := json.MarshalIndent(friendlyFields(msg), "", "  ")
		fmt.Println(string(b))
	case config.OutputFormatYAML:
		b, _ := yaml.Marshal(friendlyFields(msg))
		fmt.Print(string(b))
	default:
		fmt.Fprintln(os.Stderr, msg)
	}
}

// friendlyFields extracts vmid, action and status from a friendly message.
func friendlyFields(msg string) map[string]interface{} {
	fields := map[string]interface{}{
		"message": msg,
	}
	if strings.Contains(msg, "instance") {
		parts := strings.Fields(msg)
		if len(parts) >= 2 {
			fields["vmid"] = parts[1]
		}
		if strings.Contains(msg, "started") {
			fields["action"] = "start"
			fields["status"] = "success"
		} else if strings.Contains(msg, "stopped") {
			fields["action"] = "stop"
			fields["status"] = "success"
		} else if strings.Contains(msg, "already running") {
			fields["status"] = "already_running"
		} else if strings.Contains(msg, "not running") {
			fields["status"] = "not_running"
		}
	}
	return fields
}
