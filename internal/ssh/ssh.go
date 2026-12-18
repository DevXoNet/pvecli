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

package ssh

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Client represents an SSH client connection
type Client struct {
	client *ssh.Client
	host   string
}

// Options change how NewClientWithOptions connects.
type Options struct {
	// AcceptNewHostKey records the key of a host that is not in known_hosts
	// yet (trust on first use, OpenSSH StrictHostKeyChecking=accept-new).
	// Without it such a host is refused. A changed key is always refused.
	AcceptNewHostKey bool
}

// NewClient creates a new SSH client.
// The host key must already be in ~/.ssh/known_hosts (OpenSSH
// StrictHostKeyChecking=yes): an unknown host and a changed key are refused.
func NewClient(host, user, keyPath string, port int) (*Client, error) {
	return NewClientWithOptions(host, user, keyPath, port, Options{})
}

// NewClientWithOptions creates a new SSH client. It authenticates with the
// key file and, when SSH_AUTH_SOCK is set, with the keys in ssh-agent (which
// is how passphrase-protected keys are used).
func NewClientWithOptions(host, user, keyPath string, port int, opts Options) (*Client, error) {
	if host == "" {
		// An empty host makes net.Dial connect to the local machine.
		return nil, fmt.Errorf("no host address given")
	}

	agentSigners, closeAgent := agentSigners()
	defer closeAgent()

	var signers []ssh.Signer
	var keyErr error
	if keyPath == "" {
		keyErr = fmt.Errorf("no SSH key path")
	} else if key, err := os.ReadFile(keyPath); err != nil {
		keyErr = err
	} else if signer, err := ssh.ParsePrivateKey(key); err != nil {
		var missing *ssh.PassphraseMissingError
		if errors.As(err, &missing) {
			keyErr = fmt.Errorf("the key is passphrase-protected; load it into ssh-agent (ssh-add %s)", keyPath)
		} else {
			keyErr = err
		}
	} else {
		signers = append(signers, signer)
	}
	signers = append(signers, agentSigners...)
	if len(signers) == 0 {
		return nil, fmt.Errorf("no valid authentication methods available (key: %s): %w", keyPath, keyErr)
	}

	hostKeyCallback, err := getHostKeyCallback(opts.AcceptNewHostKey)
	if err != nil {
		return nil, err
	}

	// JoinHostPort brackets IPv6 addresses.
	addr := net.JoinHostPort(host, strconv.Itoa(port))

	// SSH client config
	config := &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signers...)},
		HostKeyCallback: hostKeyCallback,
		// A node offers several host key types. Ask only for the types that
		// known_hosts holds for it, so a node known by its ed25519 key is not
		// refused as "changed" because it offered its ecdsa key first.
		HostKeyAlgorithms: knownHostAlgorithms(addr, host, port),
		Timeout:           10 * time.Second,
	}
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		return nil, fmt.Errorf("failed to dial: %w", err)
	}

	return &Client{
		client: client,
		host:   host,
	}, nil
}

// RunCommand executes a command on the remote host
func (c *Client) RunCommand(cmd string) (string, error) {
	session, err := c.client.NewSession()
	if err != nil {
		return "", fmt.Errorf("failed to create session: %w", err)
	}
	defer func() { _ = session.Close() }()

	output, err := session.CombinedOutput(cmd)
	if err != nil {
		return string(output), fmt.Errorf("command failed: %w", err)
	}

	return string(output), nil
}

// Close closes the SSH connection
func (c *Client) Close() error {
	return c.client.Close()
}

// knownHostsMu serializes appends to known_hosts from parallel connections.
var knownHostsMu sync.Mutex

// knownHostsPath returns ~/.ssh/known_hosts and makes sure it exists.
func knownHostsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot verify SSH host keys: home directory unknown: %w", err)
	}
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("cannot verify SSH host keys: %w", err)
	}
	path := filepath.Join(dir, "known_hosts")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("cannot verify SSH host keys: %w", err)
	}
	_ = f.Close()
	return path, nil
}

// getHostKeyCallback verifies host keys with ~/.ssh/known_hosts.
// It never falls back to accepting any key: an unreadable known_hosts file
// is an error and a changed host key is refused. An unknown host is refused
// too, unless acceptNew is set; then its key is recorded.
func getHostKeyCallback(acceptNew bool) (ssh.HostKeyCallback, error) {
	path, err := knownHostsPath()
	if err != nil {
		return nil, err
	}
	verify, err := knownhosts.New(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := verify(hostname, remote, key)
		var keyErr *knownhosts.KeyError
		if err == nil || !errors.As(err, &keyErr) {
			return err
		}
		presented := key.Type() + " " + ssh.FingerprintSHA256(key)
		if len(keyErr.Want) > 0 {
			known := keyErr.Want[0]
			return &HostKeyError{Host: hostname, Changed: true, Fingerprint: presented, Message: fmt.Sprintf(
				"host key for %s has CHANGED: it presented %s, but %s:%d has %s %s. "+
					"This can be a man-in-the-middle attack; nothing was run. "+
					"Only if you know the host was reinstalled: check the new fingerprint on the node's console "+
					"(ssh-keygen -lf /etc/ssh/ssh_host_%s_key.pub), remove the old entry with ssh-keygen -R %s, "+
					"and add the verified key",
				hostname, presented, known.Filename, known.Line, known.Key.Type(), ssh.FingerprintSHA256(known.Key),
				keyAlgorithmFile(key.Type()), knownhosts.Normalize(hostname))}
		}
		if !acceptNew {
			return &HostKeyError{Host: hostname, Fingerprint: presented, Message: fmt.Sprintf(
				"host key for %s is not in %s; nothing was run. It presented %s. "+
					"Compare it with the node's own key (on its console: ssh-keygen -lf /etc/ssh/ssh_host_%s_key.pub) "+
					"and add it to known_hosts (see \"Adding SSH host keys\" in the README), "+
					"or accept unknown hosts on first use with --accept-new-host-keys or ssh_host_key_policy: accept-new",
				hostname, path, presented, keyAlgorithmFile(key.Type()))}
		}
		// Unknown host, explicitly allowed: trust on first use and remember it.
		return appendKnownHost(path, hostname, remote, key)
	}, nil
}

// knownHostAlgorithms returns the host key algorithms for the key types that
// ~/.ssh/known_hosts holds for addr, or nil (library default) when it holds
// none, which leaves the decision to the host key callback.
func knownHostAlgorithms(addr, host string, port int) []string {
	path, err := knownHostsPath()
	if err != nil {
		return nil
	}
	verify, err := knownhosts.New(path)
	if err != nil {
		return nil
	}
	// A throw-away key never matches, so the error lists the known keys.
	_, probe, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil
	}
	signer, err := ssh.NewSignerFromKey(probe)
	if err != nil {
		return nil
	}
	remote := &net.TCPAddr{IP: net.ParseIP(host), Port: port}
	var keyErr *knownhosts.KeyError
	if err := verify(addr, remote, signer.PublicKey()); !errors.As(err, &keyErr) {
		return nil
	}
	var algorithms []string
	seen := map[string]bool{}
	for _, known := range keyErr.Want {
		for _, algorithm := range algorithmsForKeyType(known.Key.Type()) {
			if !seen[algorithm] {
				seen[algorithm] = true
				algorithms = append(algorithms, algorithm)
			}
		}
	}
	return algorithms
}

// algorithmsForKeyType maps a public key type to the signature algorithms
// accepted for it. An RSA key is accepted with SHA-2 signatures only; SHA-1
// (ssh-rsa) is disabled by default in OpenSSH since 8.8.
func algorithmsForKeyType(keyType string) []string {
	if keyType == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{keyType}
}

// HostKeyError is a refused host key: unknown (not in known_hosts) or
// Changed (known_hosts has a different key for the host).
type HostKeyError struct {
	Host        string
	Changed     bool
	Fingerprint string // type and SHA256 fingerprint of the presented key
	Message     string
}

func (e *HostKeyError) Error() string { return e.Message }

// keyAlgorithmFile maps a key type to the name used in /etc/ssh/ssh_host_<x>_key.pub.
func keyAlgorithmFile(keyType string) string {
	switch {
	case strings.HasPrefix(keyType, "ssh-ed25519"):
		return "ed25519"
	case strings.HasPrefix(keyType, "ecdsa-"):
		return "ecdsa"
	default:
		return "rsa"
	}
}

func appendKnownHost(path, hostname string, remote net.Addr, key ssh.PublicKey) error {
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	addresses := []string{knownhosts.Normalize(hostname)}
	if remote != nil {
		if address := knownhosts.Normalize(remote.String()); address != addresses[0] {
			addresses = append(addresses, address)
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("record host key for %s: %w", hostname, err)
	}
	defer func() { _ = f.Close() }()
	line := knownhosts.Line(addresses, key) + "\n"
	// Start on a new line if the file does not end with one, so the new
	// entry does not merge into the last existing line.
	if info, statErr := f.Stat(); statErr == nil && info.Size() > 0 {
		last := make([]byte, 1)
		if r, openErr := os.Open(path); openErr == nil {
			if _, readErr := r.ReadAt(last, info.Size()-1); readErr == nil && last[0] != '\n' {
				line = "\n" + line
			}
			_ = r.Close()
		}
	}
	if _, err := f.WriteString(line); err != nil {
		return fmt.Errorf("record host key for %s: %w", hostname, err)
	}
	return nil
}

// agentSigners returns the keys offered by ssh-agent, if SSH_AUTH_SOCK is set.
// The returned function closes the agent connection.
func agentSigners() ([]ssh.Signer, func()) {
	socket := os.Getenv("SSH_AUTH_SOCK")
	if socket == "" {
		return nil, func() {}
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return nil, func() {}
	}
	signers, err := agent.NewClient(conn).Signers()
	if err != nil {
		_ = conn.Close()
		return nil, func() {}
	}
	return signers, func() { _ = conn.Close() }
}

// GetDefaultSSHKeyPath returns the default SSH key path
func GetDefaultSSHKeyPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	// Try common SSH key locations
	keys := []string{
		filepath.Join(home, ".ssh", "id_rsa"),
		filepath.Join(home, ".ssh", "id_ed25519"),
		filepath.Join(home, ".ssh", "id_ecdsa"),
	}

	for _, key := range keys {
		if _, err := os.Stat(key); err == nil {
			return key
		}
	}

	return filepath.Join(home, ".ssh", "id_rsa")
}
