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
	"testing"
)

func TestTaskPackage(t *testing.T) {
	// Test that task command is defined
	if taskCmd == nil {
		t.Error("taskCmd should not be nil")
	}
}

// L2: tasks from several nodes are sorted newest first even below the limit,
// and a limit of 0 keeps every task.
func TestNewestTasks(t *testing.T) {
	tasks := func() []map[string]interface{} {
		return []map[string]interface{}{
			{"upid": "a", "starttime": float64(10)},
			{"upid": "b", "starttime": float64(30)},
			{"upid": "c", "starttime": float64(20)},
		}
	}
	got := newestTasks(tasks(), 50)
	if len(got) != 3 || got[0]["upid"] != "b" || got[1]["upid"] != "c" || got[2]["upid"] != "a" {
		t.Fatalf("newestTasks(limit 50) = %v", got)
	}
	if got := newestTasks(tasks(), 0); len(got) != 3 {
		t.Fatalf("newestTasks(limit 0) kept %d tasks", len(got))
	}
	if got := newestTasks(tasks(), 1); len(got) != 1 || got[0]["upid"] != "b" {
		t.Fatalf("newestTasks(limit 1) = %v", got)
	}
}
