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

package lxc

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
	cryptossh "golang.org/x/crypto/ssh"
)

// defaultPublicKeys are tried in this order when no --ssh-public-key-file is given.
var defaultPublicKeys = []string{"id_ed25519.pub", "id_ecdsa.pub", "id_rsa.pub"}

// maxKeyFileBytes bounds a public key file; authorized_keys lines are short.
const maxKeyFileBytes = 64 * 1024

var createCmd = &cobra.Command{
	Use:   "create <ctid>",
	Short: "Create an unprivileged container with SSH key login",
	Long: `Create a container from an OS template and wait for the create task.

Defaults:
  - unprivileged (unprivileged=1); --privileged creates a privileged container
  - features nesting=1 for unprivileged containers, as the Proxmox VE web UI
    sets it (needed by systemd in current templates); --features overrides it
  - root login with your SSH public key: the first of ~/.ssh/id_ed25519.pub,
    ~/.ssh/id_ecdsa.pub, ~/.ssh/id_rsa.pub, or the files given with
    --ssh-public-key-file (repeatable). Only public keys are accepted.
  - no root password; --password-stdin sets one from the first line of stdin
    (at least 5 characters). With --no-ssh-key a password is required.
  - network: one interface "name=eth0,bridge=vmbr0,ip=dhcp" (--net)

The command does not ask for confirmation: it only adds a container and fails
when the CTID is already in use.`,
	Example: `  pvecli lxc create 210 --ostemplate local:vztmpl/debian-13-standard_13.1-2_amd64.tar.zst \
      --storage local-lvm --hostname web1
  pvecli lxc create 211 --ostemplate local:vztmpl/debian-13-standard_13.1-2_amd64.tar.zst \
      --storage local-zfs --ssh-public-key-file ~/.ssh/team.pub --disk-size 16 --memory 2048 --start
  printf '%s\n' "$PW" | pvecli lxc create 212 --ostemplate ... --storage local-lvm --password-stdin`,
	Args:          cobra.ExactArgs(1),
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE:          runCreate,
}

func runCreate(cmd *cobra.Command, args []string) error {
	ctid := args[0]
	if id, err := strconv.Atoi(ctid); err != nil || id < 100 || strconv.Itoa(id) != ctid {
		return fmt.Errorf("invalid CTID %q (a number from 100)", ctid)
	}
	flags := cmd.Flags()
	ostemplate, _ := flags.GetString("ostemplate")
	storage, _ := flags.GetString("storage")
	if ostemplate == "" {
		return fmt.Errorf("--ostemplate is required (list templates with 'pvecli lxc templates')")
	}
	if storage == "" {
		return fmt.Errorf("--storage is required: the storage for the root disk, e.g. local-lvm or local-zfs")
	}
	diskSize, _ := flags.GetInt("disk-size")
	timeout, _ := flags.GetInt("timeout")
	if diskSize <= 0 {
		return fmt.Errorf("--disk-size must be at least 1 (GiB)")
	}
	if timeout <= 0 {
		return fmt.Errorf("--timeout must be at least 1 second")
	}

	form, err := createForm(cmd, ctid, ostemplate, storage, diskSize)
	if err != nil {
		return err
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		return err
	}
	client := pve.NewClient(cfg)
	nodeFlag, _ := flags.GetString("node")
	node, err := client.RequireNode(nodeFlag)
	if err != nil {
		return err
	}
	if foundNode, kind, err := client.FindNodeByVMID(ctid); err == nil {
		return fmt.Errorf("ID %s is already used by a %s on node %s", ctid, kind, foundNode)
	} else if !errors.Is(err, pve.ErrNotFound) {
		return fmt.Errorf("cannot check whether ID %s is free: %w", ctid, err)
	}

	if form["unprivileged"] == "0" {
		output.Progressf("Warning: creating a privileged container; root in the container is root on the host\n")
	}
	output.Progressf("Creating container %s on %s ...\n", ctid, node)
	upid, err := client.CreateContainer(node, form)
	if err != nil {
		return fmt.Errorf("create container %s: %w", ctid, err)
	}
	data := map[string]interface{}{
		"vmid":         ctid,
		"node":         node,
		"unprivileged": form["unprivileged"] == "1",
		"ssh_keys":     countLines(form["ssh-public-keys"]),
		"password_set": form["password"] != "",
		"task_id":      upid,
	}
	if noWait, _ := flags.GetBool("no-wait"); noWait {
		return output.PrintSuccess("Create task started (not waited for)", data)
	}
	if err := client.WaitForTask(node, upid, timeout); err != nil {
		return fmt.Errorf("create container %s: %w", ctid, err)
	}
	return output.PrintSuccess(fmt.Sprintf("Container %s created", ctid), data)
}

// createForm builds the POST /nodes/{node}/lxc parameters from the flags.
func createForm(cmd *cobra.Command, ctid, ostemplate, storage string, diskSize int) (map[string]string, error) {
	flags := cmd.Flags()
	privileged, _ := flags.GetBool("privileged")
	form := map[string]string{
		"vmid":         ctid,
		"ostemplate":   ostemplate,
		"rootfs":       fmt.Sprintf("%s:%d", storage, diskSize),
		"unprivileged": pve.BoolForm(!privileged),
	}
	for _, name := range []string{"memory", "swap", "cores"} {
		value, _ := flags.GetInt(name)
		if value < 0 || (value == 0 && name != "swap") {
			return nil, fmt.Errorf("--%s must be a positive number", name)
		}
		form[name] = strconv.Itoa(value)
	}
	for flag, key := range map[string]string{"hostname": "hostname", "net": "net0", "pool": "pool", "tags": "tags"} {
		if value, _ := flags.GetString(flag); value != "" {
			form[key] = value
		}
	}
	features, _ := flags.GetString("features")
	if !flags.Changed("features") && !privileged {
		features = "nesting=1"
	}
	if features != "" {
		form["features"] = features
	}
	if start, _ := flags.GetBool("start"); start {
		form["start"] = "1"
	}

	noKey, _ := flags.GetBool("no-ssh-key")
	keyFiles, _ := flags.GetStringArray("ssh-public-key-file")
	if noKey && len(keyFiles) > 0 {
		return nil, fmt.Errorf("--no-ssh-key and --ssh-public-key-file cannot be used together")
	}
	if !noKey {
		keys, err := publicKeys(keyFiles)
		if err != nil {
			return nil, err
		}
		form["ssh-public-keys"] = keys
	}
	if fromStdin, _ := flags.GetBool("password-stdin"); fromStdin {
		password, err := readPassword(cmd.InOrStdin())
		if err != nil {
			return nil, err
		}
		form["password"] = password
	}
	if form["ssh-public-keys"] == "" && form["password"] == "" {
		return nil, fmt.Errorf("with --no-ssh-key a root password is required (--password-stdin); otherwise nobody can log in over SSH")
	}
	return form, nil
}

// publicKeys reads the given public key files, or the first default key in
// ~/.ssh, and returns the keys one per line. Every line must parse as an
// OpenSSH public key, so a private key is never sent.
func publicKeys(files []string) (string, error) {
	if len(files) == 0 {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home directory for the default SSH key: %w", err)
		}
		for _, name := range defaultPublicKeys {
			path := filepath.Join(home, ".ssh", name)
			if _, err := os.Stat(path); err == nil {
				files = []string{path}
				break
			}
		}
		if len(files) == 0 {
			return "", fmt.Errorf("no SSH public key found (~/.ssh/%s): pass --ssh-public-key-file, "+
				"or --no-ssh-key with --password-stdin", strings.Join(defaultPublicKeys, ", ~/.ssh/"))
		}
	}
	var keys []string
	for _, file := range files {
		path := config.ExpandHome(file)
		found, err := readPublicKeyFile(path)
		if err != nil {
			return "", err
		}
		keys = append(keys, found...)
	}
	return strings.Join(keys, "\n"), nil
}

func readPublicKeyFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read SSH public key: %w", err)
	}
	defer func() { _ = f.Close() }()
	content, err := io.ReadAll(io.LimitReader(f, maxKeyFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read SSH public key %s: %w", path, err)
	}
	if len(content) > maxKeyFileBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes; it is not a public key file", path, maxKeyFileBytes)
	}
	if strings.Contains(string(content), "PRIVATE KEY") {
		return nil, fmt.Errorf("%s is a private key; pass the public key (.pub) instead", path)
	}
	var keys []string
	for number, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if _, _, _, _, err := cryptossh.ParseAuthorizedKey([]byte(line)); err != nil {
			return nil, fmt.Errorf("%s line %d is not an OpenSSH public key", path, number+1)
		}
		keys = append(keys, line)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%s contains no SSH public key", path)
	}
	return keys, nil
}

// readPassword reads the root password from the first line of stdin, so it
// does not appear in the process list or the shell history.
func readPassword(in io.Reader) (string, error) {
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}
	password := strings.TrimRight(line, "\r\n")
	if len(password) < 5 {
		return "", fmt.Errorf("--password-stdin: the password must have at least 5 characters")
	}
	return password, nil
}

// countLines counts the keys in a newline-separated key list.
func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func init() {
	f := createCmd.Flags()
	f.String("ostemplate", "", "OS template volume, e.g. local:vztmpl/debian-13-standard_13.1-2_amd64.tar.zst (required)")
	f.String("storage", "", "Storage for the root disk, e.g. local-lvm (required)")
	f.Int("disk-size", 8, "Root disk size in GiB")
	f.String("node", "", "Node to create the container on (required when the cluster has more than one node)")
	f.String("hostname", "", "Container host name")
	f.Int("memory", 512, "Memory in MiB")
	f.Int("swap", 512, "Swap in MiB")
	f.Int("cores", 1, "CPU cores")
	f.String("net", "name=eth0,bridge=vmbr0,ip=dhcp", "First network interface (net0)")
	f.StringArray("ssh-public-key-file", nil, "Public key file for root login; repeat for several (default: ~/.ssh/id_ed25519.pub, id_ecdsa.pub or id_rsa.pub)")
	f.Bool("no-ssh-key", false, "Do not install an SSH key (then --password-stdin is required)")
	f.Bool("password-stdin", false, "Set a root password read from the first line of stdin (optional)")
	f.Bool("privileged", false, "Create a privileged container (default: unprivileged)")
	f.String("features", "", "Container features (default for unprivileged: nesting=1)")
	f.String("pool", "", "Add the container to this pool")
	f.String("tags", "", "Tags, separated by ;")
	f.Bool("start", false, "Start the container when it is created")
	f.Bool("no-wait", false, "Return as soon as the create task is queued, without checking its result")
	f.Int("timeout", 600, "Seconds to wait for the create task")
	lxcCmd.AddCommand(createCmd)
}
