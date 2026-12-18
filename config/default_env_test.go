package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestConfig(t *testing.T, content string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".devxo")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pve.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg = nil // LoadConfig caches the configuration of an earlier test
	t.Cleanup(func() { SetEnvironment(""); cfg = nil })
}

const twoEnvs = `environments:
  lab:
    api_url: "https://lab.invalid:8006/api2/json"
    token_id: "a@pve!t"
    token_secret: "x"
  prod:
    api_url: "https://prod.invalid:8006/api2/json"
    token_id: "a@pve!t"
    token_secret: "x"
`

// Review: without default_env a random environment (Go map order) was used.
func TestNoDefaultEnvWithSeveralEnvironments(t *testing.T) {
	writeTestConfig(t, twoEnvs)
	for i := 0; i < 20; i++ {
		cfg = nil
		loaded, err := LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if loaded.DefaultEnv != "" {
			t.Fatalf("default_env picked implicitly: %q", loaded.DefaultEnv)
		}
		_, err = GetCurrentCluster()
		if err == nil || !strings.Contains(err.Error(), "lab, prod") || !strings.Contains(err.Error(), "--env") {
			t.Fatalf("GetCurrentCluster error = %v, want a request for --env naming lab, prod", err)
		}
	}
	SetEnvironment("prod")
	cluster, err := GetCurrentCluster()
	if err != nil || !strings.Contains(cluster.APIURL, "prod") {
		t.Fatalf("--env prod: %v %v", cluster, err)
	}
}

func TestSingleEnvironmentIsDefault(t *testing.T) {
	writeTestConfig(t, "environments:\n  only:\n    api_url: \"https://only.invalid:8006/api2/json\"\n    token_id: \"a@pve!t\"\n    token_secret: \"x\"\n")
	loaded, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DefaultEnv != "only" {
		t.Fatalf("DefaultEnv = %q, want only", loaded.DefaultEnv)
	}
	if _, err := GetCurrentCluster(); err != nil {
		t.Fatal(err)
	}
}

func TestExplicitDefaultEnvIsKept(t *testing.T) {
	writeTestConfig(t, twoEnvs+"default_env: lab\n")
	if _, err := LoadConfig(); err != nil {
		t.Fatal(err)
	}
	cluster, err := GetCurrentCluster()
	if err != nil || !strings.Contains(cluster.APIURL, "lab") {
		t.Fatalf("cluster = %v, err = %v", cluster, err)
	}
}
