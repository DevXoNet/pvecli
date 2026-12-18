package cmd

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sshNode is an in-process SSH server on 127.0.0.1 that records the commands
// it is asked to run and answers each with "ok".
type sshNode struct {
	port     int
	key      ssh.Signer
	mu       sync.Mutex
	commands []string
}

func (n *sshNode) ran() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.commands...)
}

func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func startSSHNode(t *testing.T) *sshNode {
	t.Helper()
	node := &sshNode{key: newSigner(t)}
	config := &ssh.ServerConfig{
		PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil },
	}
	config.AddHostKey(node.key)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	node.port = listener.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go node.serve(conn, config)
		}
	}()
	return node
}

func (n *sshNode) serve(conn net.Conn, config *ssh.ServerConfig) {
	_, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		_ = conn.Close()
		return
	}
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		channel, chanRequests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go func() {
			for request := range chanRequests {
				if request.Type != "exec" {
					_ = request.Reply(false, nil)
					continue
				}
				var payload struct{ Command string }
				_ = ssh.Unmarshal(request.Payload, &payload)
				n.mu.Lock()
				n.commands = append(n.commands, payload.Command)
				n.mu.Unlock()
				_ = request.Reply(true, nil)
				_, _ = channel.Write([]byte("ok"))
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				_ = channel.Close()
			}
		}()
	}
}

// Local verification of the SSH logic of `cluster update` (P11): the real
// command runs against the mock API and an SSH server on 127.0.0.1 with an
// isolated known_hosts. No real node, key or known_hosts is touched.
func TestClusterUpdateHostKeyPolicyEndToEnd(t *testing.T) {
	node := startSSHNode(t)
	old := nodeIPs()
	setNodeIPs([2]string{"127.0.0.1", "127.0.0.1"})
	defer setNodeIPs(old)

	_, private, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_lab")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	knownHosts := filepath.Join(mockHome, ".ssh", "known_hosts")
	if !strings.HasPrefix(knownHosts, os.TempDir()) {
		t.Fatalf("known_hosts %s is not in a temporary directory", knownHosts)
	}
	_ = os.Remove(knownHosts)
	defer func() { _ = os.Remove(knownHosts) }()
	base := []string{"cluster", "update", "--ssh-key", keyPath, "--ssh-port", strconv.Itoa(node.port), "-o", "json"}

	// 1. Default: the unknown host is refused, nothing runs, nothing is recorded.
	out := captureStdout(t, func() { _, err = run(t, base...) })
	if err == nil || !strings.Contains(out, "is not in") || !strings.Contains(out, ssh.FingerprintSHA256(node.key.PublicKey())) {
		t.Fatalf("unknown host: error = %v, output:\n%s", err, out)
	}
	if got := node.ran(); len(got) != 0 {
		t.Fatalf("commands ran on an unknown host: %v", got)
	}
	if data, _ := os.ReadFile(knownHosts); len(data) != 0 {
		t.Fatalf("unknown host recorded by default: %q", data)
	}

	// 2. Opt-in: the key is recorded, the check runs, and the upgrade still
	//    waits for confirmation (no --yes in json mode).
	_, err = run(t, append(base, "--accept-new-host-keys")...)
	if err == nil || !strings.Contains(err.Error(), "not confirmed") {
		t.Fatalf("accept-new: error = %v, want a confirmation refusal", err)
	}
	data, _ := os.ReadFile(knownHosts)
	if !strings.Contains(string(data), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(node.key.PublicKey())))) {
		t.Fatalf("host key not recorded: %q", data)
	}
	for _, command := range node.ran() {
		if strings.Contains(command, "dist-upgrade") || strings.Contains(command, "full-upgrade") {
			t.Fatalf("upgrade ran without confirmation: %v", node.ran())
		}
	}

	// 3. A changed key is refused, also with the opt-in, and nothing runs.
	before := len(node.ran())
	address := knownhosts.Normalize(net.JoinHostPort("127.0.0.1", strconv.Itoa(node.port)))
	if err := os.WriteFile(knownHosts, []byte(knownhosts.Line([]string{address}, newSigner(t).PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stale, _ := os.ReadFile(knownHosts)
	out = captureStdout(t, func() { _, err = run(t, append(base, "--accept-new-host-keys")...) })
	if err == nil || !strings.Contains(out, "CHANGED") {
		t.Fatalf("changed host key: error = %v, output:\n%s", err, out)
	}
	if now, _ := os.ReadFile(knownHosts); string(now) != string(stale) {
		t.Fatal("known_hosts was modified after a changed key")
	}
	if got := node.ran(); len(got) != before {
		t.Fatalf("commands ran despite a changed key: %v", got[before:])
	}
}
