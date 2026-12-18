// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveConfigUsesOwnerOnlyPermissions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	configDir := filepath.Join(home, ".devxo")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(configDir, "pve.yaml")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{
		Environments: map[string]*ClusterConfig{
			"default": {
				APIURL:      "https://pve.example.com:8006/api2/json",
				TokenID:     "user@pam!test",
				TokenSecret: "secret",
			},
		},
		DefaultEnv: "default",
	}
	if err := SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0600); got != want {
		t.Fatalf("config permissions = %o, want %o", got, want)
	}
}

// M15: the directory is owner-only, no temporary file is left behind, and a
// symlinked config keeps its link.
func TestSaveConfigIsAtomicAndKeepsSymlink(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := &Config{
		Environments: map[string]*ClusterConfig{"default": {APIURL: "https://pve:8006/api2/json"}},
		DefaultEnv:   "default",
	}
	if err := SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	configDir := filepath.Join(home, ".devxo")
	if info, err := os.Stat(configDir); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("config dir mode = %v, %v", info.Mode(), err)
	}
	entries, _ := os.ReadDir(configDir)
	if len(entries) != 1 || entries[0].Name() != "pve.yaml" {
		t.Fatalf("config dir entries = %v", entries)
	}

	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "real.yaml")
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(configDir, "pve.yaml")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("config symlink was replaced: %v %v", info.Mode(), err)
	}
	data, err := os.ReadFile(target)
	if err != nil || !strings.Contains(string(data), "pve:8006") {
		t.Fatalf("symlink target = %q, %v", data, err)
	}
}

// L13: a token file readable by others produces a warning.
func TestLoadConfigWarnsAboutReadablePermissions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".devxo")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "pve.yaml")
	content := "environments:\n  default:\n    api_url: https://pve:8006/api2/json\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	old := warnWriter
	warnWriter = &buf
	oldCfg := cfg
	cfg = nil
	defer func() { warnWriter = old; cfg = oldCfg }()

	if _, err := LoadConfig(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "chmod 600") {
		t.Fatalf("warning = %q", buf.String())
	}
}

func TestExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := ExpandHome("~/.ssh/id_ed25519"); got != filepath.Join(home, ".ssh/id_ed25519") {
		t.Fatalf("ExpandHome = %s", got)
	}
	if got := ExpandHome("/abs/key"); got != "/abs/key" {
		t.Fatalf("ExpandHome(/abs/key) = %s", got)
	}
	if got := ExpandHome("~other/key"); got != "~other/key" {
		t.Fatalf("ExpandHome(~other/key) = %s", got)
	}
}
