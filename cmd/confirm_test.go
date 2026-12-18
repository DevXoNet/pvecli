package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// P2: every destructive command offers --yes/-y (and therefore asks without it).
func TestDestructiveCommandsHaveYesFlag(t *testing.T) {
	paths := []string{
		"stop", "snapshot del", "snapshot rollback", "backup delete", "vm template",
		"guest restore", "ha rules delete", "ha maintenance", "san multipath delete",
		"notify matchers delete", "replication delete", "sdn apply",
		"node network reload", "ceph restart", "cluster update",
		// P10
		"shutdown", "reboot", "vm suspend", "vm migrate", "vm disk resize", "lxc resize",
		"backup create", "agent exec", "guest config", "storage add", "storage set",
		"node firewall set", "node network set", "ceph flag", "cluster options set",
		"ha rules create", "ha rules update", "ha migrate",
		"san multipath add", "san multipath set", "san multipath overrides",
		// Q17
		"vm destroy",
	}
	for _, path := range paths {
		cmd, _, err := rootCmd.Find(strings.Fields(path))
		if err != nil || cmd.Name() != strings.Fields(path)[len(strings.Fields(path))-1] {
			t.Errorf("%s: command not found (%v)", path, err)
			continue
		}
		flag := cmd.Flags().Lookup("yes")
		if flag == nil || flag.Shorthand != "y" {
			t.Errorf("%s: missing --yes/-y", path)
		}
	}
}

// QA: commands without arguments in their usage refuse stray arguments.
func TestNoArgCommandsRejectArguments(t *testing.T) {
	var check func(*cobra.Command)
	check = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			check(sub)
		}
		if c.Runnable() && !strings.Contains(c.Use, " ") && c != rootCmd {
			if c.Args == nil || c.Args(c, []string{"x"}) == nil {
				t.Errorf("%s accepts a stray argument", c.CommandPath())
			}
		}
	}
	check(rootCmd)
}
