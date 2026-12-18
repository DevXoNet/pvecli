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

package storage

import (
	"testing"
)

func TestStoragePackage(t *testing.T) {
	// Test that backup command is defined
	if backupCmd == nil {
		t.Error("backupCmd should not be nil")
	}

	if backupListCmd == nil {
		t.Error("backupListCmd should not be nil")
	}

	if backupDeleteCmd == nil {
		t.Error("backupDeleteCmd should not be nil")
	}
}

// QA Q12: disabled or inactive storages are never picked by the pbs/nfs shortcut.
func TestUsable(t *testing.T) {
	if usable(map[string]interface{}{"enabled": float64(0), "active": float64(0)}) {
		t.Fatal("disabled storage is usable")
	}
	if !usable(map[string]interface{}{"enabled": float64(1), "active": float64(1)}) {
		t.Fatal("enabled storage is not usable")
	}
	if !usable(map[string]interface{}{}) {
		t.Fatal("storage without status fields is not usable")
	}
}

// R8: shared is read in any form the API might use; without it, the
// storage type decides (as pve-storage does).
func TestIsShared(t *testing.T) {
	cases := []struct {
		info map[string]interface{}
		want bool
	}{
		{map[string]interface{}{"type": "dir", "shared": float64(1)}, true},
		{map[string]interface{}{"type": "nfs", "shared": float64(0)}, false},
		{map[string]interface{}{"type": "dir", "shared": true}, true},
		{map[string]interface{}{"type": "dir", "shared": "1"}, true},
		{map[string]interface{}{"type": "nfs"}, true},
		{map[string]interface{}{"type": "pbs"}, true},
		{map[string]interface{}{"type": "dir"}, false},
		{map[string]interface{}{"type": "lvmthin"}, false},
	}
	for _, tc := range cases {
		if got := isShared(tc.info); got != tc.want {
			t.Errorf("isShared(%v) = %v, want %v", tc.info, got, tc.want)
		}
	}
}
