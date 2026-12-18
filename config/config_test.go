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

package config

import (
	"os"
	"os/user"
	"path/filepath"
	"testing"
)

func TestLoadConfig_MissingFile(t *testing.T) {
	// Set a non-existent config path
	tempDir := t.TempDir()
	t.Setenv("HOME", tempDir)
	cfg = nil // LoadConfig caches the configuration of an earlier test

	_, err := LoadConfig()
	if err == nil {
		t.Error("Expected error when config file doesn't exist, got nil")
	}
}

func TestLoadConfig_ValidConfig(t *testing.T) {
	// Create a temporary config file
	tempDir := t.TempDir()
	configDir := filepath.Join(tempDir, ".devxo")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatalf("create config directory: %v", err)
	}

	configFile := filepath.Join(configDir, "pve.yaml")
	configContent := `api_url: https://test.example.com:8006/api2/json
token_id: test@pam!test
token_secret: test-secret-123
insecure_skip_verify: true
`
	err := os.WriteFile(configFile, []byte(configContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create test config: %v", err)
	}

	// Set HOME to temp dir
	t.Setenv("HOME", tempDir)

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}

	if cfg.APIURL != "https://test.example.com:8006/api2/json" {
		t.Errorf("Expected APIURL 'https://test.example.com:8006/api2/json', got '%s'", cfg.APIURL)
	}
	if cfg.TokenID != "test@pam!test" {
		t.Errorf("Expected TokenID 'test@pam!test', got '%s'", cfg.TokenID)
	}
	if cfg.TokenSecret != "test-secret-123" {
		t.Errorf("Expected TokenSecret 'test-secret-123', got '%s'", cfg.TokenSecret)
	}
	if !cfg.InsecureSkipVerify {
		t.Error("Expected InsecureSkipVerify to be true")
	}
}

func TestDebug(t *testing.T) {
	// Test default (should be false)
	if Debug() {
		t.Error("Expected Debug to be false by default")
	}

	// Test with debug flag set
	SetDebug(true)
	if !Debug() {
		t.Error("Expected Debug to be true after SetDebug(true)")
	}

	// Reset
	SetDebug(false)
	if Debug() {
		t.Error("Expected Debug to be false after SetDebug(false)")
	}
}

// P11: strict host key checking is the default; accept-new is an explicit
// opt-in (config or flag); an unknown policy is an error.
func TestAcceptNewHostKeys(t *testing.T) {
	cases := []struct {
		policy   string
		override bool
		want     bool
		wantErr  bool
	}{
		{"", false, false, false},
		{"strict", false, false, false},
		{"", true, true, false},
		{"accept-new", false, true, false},
		{"yes", false, false, true},
	}
	for _, tc := range cases {
		got, err := (&ClusterConfig{SSHHostKeyPolicy: tc.policy}).AcceptNewHostKeys(tc.override)
		if got != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("policy %q override %v = %v, %v", tc.policy, tc.override, got, err)
		}
	}
	// The old setting no longer turns checking off when false.
	if got, _ := (&ClusterConfig{SSHStrictHostKey: false}).AcceptNewHostKeys(false); got {
		t.Error("ssh_strict_host_key: false enabled trust on first use")
	}
}

// R9: ~, ~user and environment variables are expanded in configured paths.
func TestExpandHomeVariants(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PVECLI_TEST_DIR", "/srv/certs")
	root, err := user.Lookup("root")
	if err != nil {
		t.Skip("no root account to look up")
	}
	cases := map[string]string{
		"~":                         home,
		"~/.ssh/id_ed25519":         filepath.Join(home, ".ssh/id_ed25519"),
		"~root/.ssh/id_ed25519":     filepath.Join(root.HomeDir, ".ssh/id_ed25519"),
		"$HOME/ca.pem":              filepath.Join(home, "ca.pem"),
		"${PVECLI_TEST_DIR}/ca.pem": "/srv/certs/ca.pem",
		"/etc/pve/pve-root-ca.pem":  "/etc/pve/pve-root-ca.pem",
		"~no-such-user-pvecli/x":    "~no-such-user-pvecli/x",
	}
	for in, want := range cases {
		if got := ExpandHome(in); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", in, got, want)
		}
	}
}
