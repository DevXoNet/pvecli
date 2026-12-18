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
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// OutputFormat defines the output format type
type OutputFormat string

const (
	OutputFormatJSON OutputFormat = "json"
	OutputFormatText OutputFormat = "text"
	OutputFormatYAML OutputFormat = "yaml"
)

// Debug returns whether debug mode is enabled
func Debug() bool {
	if cfg != nil {
		return debug || cfg.Debug
	}
	return debug
}

// SetDebug sets the debug mode for the current session
func SetDebug(d bool) {
	debug = d
}

// GetOutputFormat returns the command-line override or configured output format.
func GetOutputFormat() OutputFormat {
	if outputFormatOverride != "" {
		return outputFormatOverride
	}
	if cfg != nil && cfg.OutputFormat != "" {
		return cfg.OutputFormat
	}
	return OutputFormatText
}

// SetOutputFormat overrides the output format for the current command invocation.
func SetOutputFormat(format OutputFormat) error {
	switch format {
	case "":
		outputFormatOverride = ""
	case OutputFormatJSON, OutputFormatText, OutputFormatYAML:
		outputFormatOverride = format
	default:
		return fmt.Errorf("invalid output format %q (must be text, json, or yaml)", format)
	}
	return nil
}

// Global config instance
var cfg *Config
var debug bool
var currentEnv string
var outputFormatOverride OutputFormat

// ClusterConfig holds configuration for a single Proxmox cluster
type ClusterConfig struct {
	APIURL             string `yaml:"api_url"`
	TokenID            string `yaml:"token_id"`
	TokenSecret        string `yaml:"token_secret"`
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify"`
	// CACert is a PEM file with the CA that signed the API certificate, e.g. a
	// copy of /etc/pve/pve-root-ca.pem. It is trusted in addition to the system CAs.
	CACert string `yaml:"ca_cert,omitempty"`
	// SSHHostKeyPolicy decides what happens with an SSH host that is not in
	// known_hosts yet: "strict" (default, refused) or "accept-new" (recorded
	// on first use). A changed host key is refused in both.
	SSHHostKeyPolicy string `yaml:"ssh_host_key_policy,omitempty"`
	// SSHStrictHostKey is the setting of pvecli 1.x. Strict checking is now
	// the default, so it has no effect; it is still read so old files load.
	SSHStrictHostKey bool   `yaml:"ssh_strict_host_key,omitempty"`
	SSHUser          string `yaml:"ssh_user,omitempty"`
	SSHKeyPath       string `yaml:"ssh_key_path,omitempty"`
	SSHPort          int    `yaml:"ssh_port,omitempty"`
}

// Config holds the main configuration with multiple environments
type Config struct {
	Environments map[string]*ClusterConfig `yaml:"environments"`
	DefaultEnv   string                    `yaml:"default_env"`
	OutputFormat OutputFormat              `yaml:"output_format"`
	Debug        bool                      `yaml:"debug"`

	// Legacy fields for backward compatibility
	APIURL             string `yaml:"api_url,omitempty"`
	TokenID            string `yaml:"token_id,omitempty"`
	TokenSecret        string `yaml:"token_secret,omitempty"`
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify,omitempty"`
}

func LoadConfig() (*Config, error) {
	if cfg != nil {
		return cfg, nil
	}

	// Get user home directory
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("home dir: %w", err)
	}

	// Read configuration file from ~/.devxo/pve.yaml
	path := filepath.Join(home, ".devxo", "pve.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	warnIfReadableByOthers(path)

	// Initialize config with default values
	cfg = &Config{
		OutputFormat: OutputFormatText,
		Debug:        false,
		Environments: make(map[string]*ClusterConfig),
	}

	// Override with values from config file
	if err := yaml.Unmarshal(b, cfg); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}

	// Handle legacy config format (backward compatibility)
	if cfg.APIURL != "" && cfg.TokenID != "" && cfg.TokenSecret != "" {
		// Convert legacy format to new format
		if len(cfg.Environments) == 0 {
			cfg.Environments["default"] = &ClusterConfig{
				APIURL:             cfg.APIURL,
				TokenID:            cfg.TokenID,
				TokenSecret:        cfg.TokenSecret,
				InsecureSkipVerify: cfg.InsecureSkipVerify,
			}
			cfg.DefaultEnv = "default"
		}
	}

	// Validate that we have at least one environment
	if len(cfg.Environments) == 0 {
		return nil, fmt.Errorf("no environments configured in %s", path)
	}

	// Without default_env the only environment is the default. With several,
	// none is picked: Go map order is random, so "the first" would differ
	// between runs. GetCurrentCluster then asks for --env or default_env.
	if cfg.DefaultEnv == "" && len(cfg.Environments) == 1 {
		for env := range cfg.Environments {
			cfg.DefaultEnv = env
		}
	}

	return cfg, nil
}

// GetConfigPath returns the path to the configuration file
func GetConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".devxo", "pve.yaml"), nil
}

// SaveConfig saves the configuration to ~/.devxo/pve.yaml
func SaveConfig(cfg *Config) error {
	// Get user home directory
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("home dir: %w", err)
	}

	// The directory holds API tokens, so only the owner may list it.
	configDir := filepath.Join(home, ".devxo")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	// Get the path to the configuration file
	path, err := GetConfigPath()
	if err != nil {
		return err
	}

	// Clear legacy fields before saving
	cfg.APIURL = ""
	cfg.TokenID = ""
	cfg.TokenSecret = ""
	cfg.InsecureSkipVerify = false

	// Write to a temporary file in the same directory and rename it over the
	// config, so an interrupted write never leaves a truncated file. API tokens
	// are stored in it, so it must only be readable by the owner.
	// A symlinked config (e.g. from a dotfiles repository) is updated in place
	// of its target instead of being replaced by a regular file.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pve.yaml.tmp-*")
	if err != nil {
		return fmt.Errorf("create config file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }() // no-op after a successful rename
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure config file permissions: %w", err)
	}

	encoder := yaml.NewEncoder(tmp)
	encoder.SetIndent(2)
	if err := encoder.Encode(cfg); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// ExpandHome expands a path from the config file or a flag: environment
// variables ($HOME, ${XDG_CONFIG_HOME}) first, then a leading "~" (own home
// directory) or "~user" (that user's home directory). A path that cannot be
// expanded (unknown user) is returned as it is, so the error that follows
// names it.
func ExpandHome(path string) string {
	path = os.ExpandEnv(path)
	if !strings.HasPrefix(path, "~") {
		return path
	}
	name, rest, _ := strings.Cut(path[1:], "/")
	var home string
	if name == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		home = dir
	} else {
		account, err := user.Lookup(name)
		if err != nil {
			return path
		}
		home = account.HomeDir
	}
	return filepath.Join(home, rest)
}

// warnWriter receives configuration warnings. Tests replace it.
var warnWriter io.Writer = os.Stderr

// warnIfReadableByOthers warns when the token file can be read by other users.
func warnIfReadableByOthers(path string) {
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS == "windows" {
		return
	}
	if mode := info.Mode().Perm(); mode&0077 != 0 {
		_, _ = fmt.Fprintf(warnWriter, "Warning: %s contains API tokens but has mode %04o; run: chmod 600 %s\n", path, mode, path)
	}
	dir := filepath.Dir(path)
	if dirInfo, err := os.Stat(dir); err == nil && dirInfo.Mode().Perm()&0022 != 0 {
		// A writable directory lets other users replace the config file.
		_, _ = fmt.Fprintf(warnWriter, "Warning: %s is writable by other users (mode %04o); run: chmod 700 %s\n", dir, dirInfo.Mode().Perm(), dir)
	}
}

// SetEnvironment sets the current environment to use
func SetEnvironment(env string) {
	currentEnv = env
}

// GetCurrentEnvironment returns the current environment name
func GetCurrentEnvironment() string {
	if currentEnv != "" {
		return currentEnv
	}
	if cfg != nil && cfg.DefaultEnv != "" {
		return cfg.DefaultEnv
	}
	return "default"
}

// SSH host key policies (ssh_host_key_policy).
const (
	HostKeyPolicyStrict    = "strict"
	HostKeyPolicyAcceptNew = "accept-new"
)

// AcceptNewHostKeys reports whether SSH hosts missing from known_hosts may be
// recorded on first use. override is the --accept-new-host-keys flag.
func (c *ClusterConfig) AcceptNewHostKeys(override bool) (bool, error) {
	switch c.SSHHostKeyPolicy {
	case "", HostKeyPolicyStrict:
		return override, nil
	case HostKeyPolicyAcceptNew:
		return true, nil
	default:
		return false, fmt.Errorf("ssh_host_key_policy %q is not valid; use %q (default) or %q",
			c.SSHHostKeyPolicy, HostKeyPolicyStrict, HostKeyPolicyAcceptNew)
	}
}

// GetCurrentCluster returns the ClusterConfig for the current environment
func GetCurrentCluster() (*ClusterConfig, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config not loaded")
	}

	env := GetCurrentEnvironment()
	cluster, ok := cfg.Environments[env]
	if !ok && currentEnv == "" && cfg.DefaultEnv == "" {
		return nil, fmt.Errorf("%d environments are configured (%s) and default_env is not set: "+
			"pass --env <name> or run 'pvecli config set default_env <name>'",
			len(cfg.Environments), strings.Join(EnvironmentNames(cfg), ", "))
	}
	if !ok {
		return nil, fmt.Errorf("environment '%s' not found in config", env)
	}

	return cluster, nil
}

// EnvironmentNames returns the configured environment names, sorted.
func EnvironmentNames(c *Config) []string {
	names := make([]string, 0, len(c.Environments))
	for name := range c.Environments {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
