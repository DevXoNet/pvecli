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

package agent

import (
	"testing"
)

func TestAgentPackage(t *testing.T) {
	// Test that agent command is defined
	if agentCmd == nil {
		t.Error("agentCmd should not be nil")
	}
}

// L1: the root command prints errors; cobra must not print them a second time.
func TestAgentExecSilencesCobraErrors(t *testing.T) {
	if !agentExecCmd.SilenceErrors || !agentExecCmd.SilenceUsage {
		t.Fatal("agent exec must set SilenceErrors and SilenceUsage")
	}
}
