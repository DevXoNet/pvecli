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
	"strings"
	"testing"
	"time"
)

func TestClusterPackage(t *testing.T) {
	// Test that cluster command is defined
	if clusterCmd == nil {
		t.Error("clusterCmd should not be nil")
	}
}

type fakeRunner struct {
	statuses []string
	commands []string
}

func (f *fakeRunner) RunCommand(cmd string) (string, error) {
	f.commands = append(f.commands, cmd)
	if cmd == "ha-manager status" {
		out := f.statuses[0]
		if len(f.statuses) > 1 {
			f.statuses = f.statuses[1:]
		}
		return out, nil
	}
	return "", nil
}

// P4: maintenance waits until no HA service is placed on the node.
func TestEnterMaintenanceWaitsForHAServices(t *testing.T) {
	oldPoll := maintenancePoll
	maintenancePoll = time.Millisecond
	defer func() { maintenancePoll = oldPoll }()

	runner := &fakeRunner{statuses: []string{
		"quorum OK\nservice vm:100 (node1, migrate)\nservice vm:101 (node2, started)\n",
		"quorum OK\nservice vm:100 (node2, started)\nservice vm:101 (node2, started)\n",
	}}
	if err := enterMaintenance(runner, "node1"); err != nil {
		t.Fatal(err)
	}
	if runner.commands[0] != "ha-manager crm-command node-maintenance enable 'node1'" {
		t.Fatalf("commands = %v", runner.commands)
	}
	if len(runner.commands) != 3 {
		t.Fatalf("expected two status polls, got %v", runner.commands)
	}
}

func TestHAServicesOnIgnoresOtherNodes(t *testing.T) {
	status := "service vm:1 (node10, started)\nservice ct:2 (node1, started)\n"
	if got := haServicesOn(status, "node1"); got != 1 {
		t.Fatalf("haServicesOn = %d", got)
	}
}

func TestFullUpgradeCommand(t *testing.T) {
	if !strings.Contains(fullUpgradeCommand, "dist-upgrade") || !strings.Contains(fullUpgradeCommand, "--force-confold") {
		t.Fatalf("unexpected upgrade command %q", fullUpgradeCommand)
	}
}

// Review R3: when the HA wait times out, maintenance is switched off again.
func TestPrepareMaintenanceUndoesOnTimeout(t *testing.T) {
	oldPoll, oldWait := maintenancePoll, maintenanceWait
	maintenancePoll, maintenanceWait = time.Millisecond, 5*time.Millisecond
	defer func() { maintenancePoll, maintenanceWait = oldPoll, oldWait }()

	runner := &fakeRunner{statuses: []string{"quorum OK\nservice vm:100 (node1, started)\n"}}
	if err := prepareMaintenance(runner, "node1"); err == nil || !strings.Contains(err.Error(), "still on") {
		t.Fatalf("error = %v, want the HA timeout", err)
	}
	last := runner.commands[len(runner.commands)-1]
	if last != "ha-manager crm-command node-maintenance disable 'node1'" {
		t.Fatalf("last command = %q, want maintenance disabled again", last)
	}
}

// Security review S4: unreadable ha-manager output is not "no services".
func TestEnterMaintenanceRefusesUnreadableStatus(t *testing.T) {
	runner := &fakeRunner{statuses: []string{""}}
	if err := enterMaintenance(runner, "node1"); err == nil {
		t.Fatal("empty ha-manager status accepted as 'no HA services on the node'")
	}
}

// Lab finding L3: the question names the nodes that are upgraded and those left alone.
func TestApplyQuestionNamesNodes(t *testing.T) {
	q := applyQuestion([]string{"node1", "node2"}, nil)
	if q != "Apply the updates on node1, node2 (one node at a time)?" {
		t.Fatalf("question = %q", q)
	}
	q = applyQuestion([]string{"node1"}, []string{"node2", "node3"})
	if !strings.Contains(q, "on node1 ") || !strings.Contains(q, "node2, node3 could not be checked and will NOT be updated") {
		t.Fatalf("question = %q", q)
	}
}

// Lab finding L5: maintenance mode does not move stopped HA guests; they must
// not keep the upgrade waiting until the timeout.
func TestHAServicesOnSkipsRestingServices(t *testing.T) {
	status := "quorum OK\n" +
		"service vm:210 (node1, stopped)\n" +
		"service vm:211 (node1, disabled)\n" +
		"service vm:212 (node1, ignored)\n" +
		"service vm:213 (node1, started)\n" +
		"service vm:214 (node1, migrate)\n" +
		"service vm:215 (node1, error)\n" +
		"service vm:216 (node2, started)\n"
	if got := haServicesOn(status, "node1"); got != 3 {
		t.Fatalf("haServicesOn = %d, want 3 (started, migrate, error)", got)
	}
}
