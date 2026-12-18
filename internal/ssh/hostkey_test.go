package ssh

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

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

// writeClientKey writes an OpenSSH private key and returns its path.
func writeClientKey(t *testing.T, passphrase string) string {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(private, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "id_test")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// startServer runs a minimal in-process SSH server on 127.0.0.1 that answers
// every exec request with "ok". It returns the host and port.
func startServer(t *testing.T, hostKeys ...ssh.Signer) (string, int) {
	t.Helper()
	config := &ssh.ServerConfig{
		PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil },
	}
	for _, hostKey := range hostKeys {
		config.AddHostKey(hostKey)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(conn, config)
		}
	}()
	addr := listener.Addr().(*net.TCPAddr)
	return addr.IP.String(), addr.Port
}

func serve(conn net.Conn, config *ssh.ServerConfig) {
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
				_ = request.Reply(true, nil)
				_, _ = channel.Write([]byte("ok"))
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				_ = channel.Close()
			}
		}()
	}
}

func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "") // never use the developer's ssh-agent
	return filepath.Join(home, ".ssh", "known_hosts")
}

// trustHost writes a known_hosts entry for host:port, the way a verified
// `ssh-keyscan -p <port> <host>` line looks.
func trustHost(t *testing.T, knownHosts, host string, port int, key ssh.PublicKey) {
	t.Helper()
	address := knownhosts.Normalize(net.JoinHostPort(host, strconv.Itoa(port)))
	if err := os.MkdirAll(filepath.Dir(knownHosts), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(knownHosts, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(knownhosts.Line([]string{address}, key) + "\n"); err != nil {
		t.Fatal(err)
	}
}

// P11: with the explicit opt-in, an unknown host is trusted on first use and recorded.
func TestAcceptNewRecordsUnknownHostKey(t *testing.T) {
	knownHosts := isolatedHome(t)
	hostKey := newSigner(t)
	host, port := startServer(t, hostKey)
	keyPath := writeClientKey(t, "")

	client, err := NewClientWithOptions(host, "root", keyPath, port, Options{AcceptNewHostKey: true})
	if err != nil {
		t.Fatalf("NewClient() = %v", err)
	}
	out, err := client.RunCommand("true")
	_ = client.Close()
	if err != nil || out != "ok" {
		t.Fatalf("RunCommand() = %q, %v", out, err)
	}

	data, err := os.ReadFile(knownHosts)
	if err != nil {
		t.Fatal(err)
	}
	wantKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hostKey.PublicKey())))
	if !strings.Contains(string(data), wantKey) {
		t.Fatalf("known_hosts does not contain the host key: %s", data)
	}
	info, err := os.Stat(knownHosts)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("known_hosts mode = %v, %v", info.Mode(), err)
	}

	// The recorded key is accepted on the next connection, also by default.
	client, err = NewClient(host, "root", keyPath, port)
	if err != nil {
		t.Fatalf("second NewClient() = %v", err)
	}
	_ = client.Close()
}

// H1/P11: a changed host key is refused, also when new hosts are accepted,
// and known_hosts is left as it was.
func TestNewClientRefusesChangedHostKey(t *testing.T) {
	for _, acceptNew := range []bool{false, true} {
		knownHosts := isolatedHome(t)
		hostKey := newSigner(t)
		host, port := startServer(t, hostKey)
		trustHost(t, knownHosts, host, port, newSigner(t).PublicKey())
		before, _ := os.ReadFile(knownHosts)

		_, err := NewClientWithOptions(host, "root", writeClientKey(t, ""), port, Options{AcceptNewHostKey: acceptNew})
		var keyErr *HostKeyError
		if !errors.As(err, &keyErr) || !keyErr.Changed || !strings.Contains(err.Error(), "CHANGED") {
			t.Fatalf("acceptNew=%v: error = %v, want a changed-key refusal", acceptNew, err)
		}
		if !strings.Contains(err.Error(), ssh.FingerprintSHA256(hostKey.PublicKey())) {
			t.Errorf("acceptNew=%v: error does not show the presented fingerprint: %v", acceptNew, err)
		}
		if after, _ := os.ReadFile(knownHosts); string(after) != string(before) {
			t.Errorf("acceptNew=%v: known_hosts changed", acceptNew)
		}
	}
}

// P11: a key added beforehand (verified, ssh-keyscan format) is accepted by default.
func TestDefaultAcceptsPreAddedHostKey(t *testing.T) {
	knownHosts := isolatedHome(t)
	hostKey := newSigner(t)
	host, port := startServer(t, hostKey)
	trustHost(t, knownHosts, host, port, hostKey.PublicKey())
	client, err := NewClient(host, "root", writeClientKey(t, ""), port)
	if err != nil {
		t.Fatalf("NewClient() = %v", err)
	}
	_ = client.Close()
}

// H3: an empty host would make net.Dial connect to the local machine.
func TestNewClientRejectsEmptyHost(t *testing.T) {
	isolatedHome(t)
	_, err := NewClient("", "root", writeClientKey(t, ""), 22)
	if err == nil || !strings.Contains(err.Error(), "no host address") {
		t.Fatalf("NewClient() error = %v", err)
	}
}

// L16: the reason a key cannot be used is reported.
func TestNewClientReportsPassphraseProtectedKey(t *testing.T) {
	isolatedHome(t)
	_, err := NewClient("127.0.0.1", "root", writeClientKey(t, "secret"), 22)
	if err == nil || !strings.Contains(err.Error(), "passphrase-protected") {
		t.Fatalf("NewClient() error = %v", err)
	}
}

// H1: without a home directory there is no known_hosts, so the connection is refused.
func TestHostKeyCallbackFailsWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")
	if _, err := getHostKeyCallback(false); err == nil {
		t.Fatal("getHostKeyCallback() accepted a missing home directory")
	}
}

// Review finding: a known_hosts file without a final newline must not have
// the new entry merged into its last line.
func TestAppendKnownHostAddsMissingNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, []byte("other.example ssh-ed25519 AAAA"), 0600); err != nil {
		t.Fatal(err)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := appendKnownHost(path, "10.0.0.1:22", nil, signer.PublicKey()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[1], "10.0.0.1 ") {
		t.Fatalf("known_hosts = %q", data)
	}
}

// P11: by default an unknown host is refused, with its fingerprint and the
// way to add it, and is not recorded.
func TestDefaultRefusesUnknownHost(t *testing.T) {
	knownHosts := isolatedHome(t)
	hostKey := newSigner(t)
	host, port := startServer(t, hostKey)
	_, err := NewClient(host, "root", writeClientKey(t, ""), port)
	var keyErr *HostKeyError
	if !errors.As(err, &keyErr) || keyErr.Changed {
		t.Fatalf("NewClient() error = %v, want an unknown-host refusal", err)
	}
	for _, want := range []string{"not in", ssh.FingerprintSHA256(hostKey.PublicKey()), "ssh_host_ed25519_key.pub", "--accept-new-host-keys"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	if data, _ := os.ReadFile(knownHosts); len(data) != 0 {
		t.Fatalf("unknown host was recorded: %q", data)
	}
}

// A passphrase-protected key works when it is loaded in ssh-agent.
func TestNewClientUsesSSHAgent(t *testing.T) {
	knownHosts := isolatedHome(t)
	hostKey := newSigner(t)
	host, port := startServer(t, hostKey)
	trustHost(t, knownHosts, host, port, hostKey.PublicKey())

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: priv}); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(t.TempDir(), "agent.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(keyring, conn) }()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", socket)

	client, err := NewClient(host, "root", writeClientKey(t, "secret"), port)
	if err != nil {
		t.Fatalf("NewClient() with agent = %v", err)
	}
	_ = client.Close()
}

// Review F1: a node offers several host key types (Proxmox VE: rsa, ecdsa,
// ed25519). A node known by one of them is accepted, not refused as changed.
func TestKnownHostWithSeveralServerKeyTypes(t *testing.T) {
	_, ecdsaPriv := newECDSA(t)
	ecdsaSigner, err := ssh.NewSignerFromKey(ecdsaPriv)
	if err != nil {
		t.Fatal(err)
	}
	for name, known := range map[string]func(ed, ec ssh.Signer) ssh.PublicKey{
		"ed25519 known": func(ed, ec ssh.Signer) ssh.PublicKey { return ed.PublicKey() },
		"ecdsa known":   func(ed, ec ssh.Signer) ssh.PublicKey { return ec.PublicKey() },
	} {
		knownHosts := isolatedHome(t)
		edSigner := newSigner(t)
		host, port := startServer(t, ecdsaSigner, edSigner)
		trustHost(t, knownHosts, host, port, known(edSigner, ecdsaSigner))
		client, err := NewClient(host, "root", writeClientKey(t, ""), port)
		if err != nil {
			t.Fatalf("%s: NewClient() = %v", name, err)
		}
		_ = client.Close()
	}
}

func newECDSA(t *testing.T) (*ecdsa.PublicKey, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &key.PublicKey, key
}

// Security review F3: a known RSA key is accepted with SHA-2 signatures only.
func TestRSAKeyNeverAllowsSHA1(t *testing.T) {
	for _, algorithm := range algorithmsForKeyType(ssh.KeyAlgoRSA) {
		if algorithm == ssh.KeyAlgoRSA {
			t.Fatal("ssh-rsa (SHA-1) allowed for a known RSA key")
		}
	}
	if got := algorithmsForKeyType(ssh.KeyAlgoED25519); len(got) != 1 || got[0] != ssh.KeyAlgoED25519 {
		t.Errorf("ed25519 algorithms = %v", got)
	}
}
