package cmd

// Tests for vm destroy (Q17), lxc create (Q31) and the help/behaviour fixes
// found in the wiki review. They run against the mock in isolation_test.go.

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pvecli/internal/output"

	cryptossh "golang.org/x/crypto/ssh"
)

func TestVMDestroyRefusesUnlessStopped(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"vm", "destroy", "103", "--yes"}, "VM 103 is running"},
		{[]string{"vm", "destroy", "102", "--yes"}, "managed by HA"},
		{[]string{"vm", "destroy", "104", "--yes"}, `requested state "started"`},
		{[]string{"vm", "destroy", "200", "--yes"}, "is a container"},
		{[]string{"vm", "destroy", "999", "--yes"}, "not found"},
		{[]string{"vm", "destroy", "abc", "--yes"}, "invalid VMID"},
		{[]string{"vm", "destroy", "101", "--yes", "--timeout", "0"}, "--timeout"},
	}
	for _, c := range cases {
		writes, err := run(t, append(c.args, "-o", "json")...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: error = %v, want %q", c.args, err, c.want)
		}
		if len(writes) != 0 {
			t.Errorf("%v: sent %v", c.args, writes)
		}
	}
}

func TestVMDestroyPurgesEverything(t *testing.T) {
	var writes []recordedRequest
	var err error
	out := captureStdout(t, func() { writes, err = run(t, "vm", "destroy", "101", "--yes", "-o", "json") })
	if err != nil {
		t.Fatalf("vm destroy 101: %v", err)
	}
	if len(writes) != 1 || writes[0].Method != "DELETE" || writes[0].Path != "/nodes/n1/qemu/101" {
		t.Fatalf("writes = %v, want one DELETE /nodes/n1/qemu/101", writes)
	}
	for key, want := range map[string]string{"purge": "1", "destroy-unreferenced-disks": "1"} {
		if got := writes[0].Form.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if writes[0].Form.Get("skiplock") != "" {
		t.Errorf("skiplock must never be sent")
	}
	if !strings.Contains(out, "destroyed") || !strings.Contains(out, "UPID:") {
		t.Errorf("output %q does not report the finished task", out)
	}
}

// An HA-managed VM whose requested state is stopped may be destroyed.
func TestVMDestroyAllowsHAStopped(t *testing.T) {
	writes, err := run(t, "vm", "destroy", "105", "--yes", "-o", "json")
	if err != nil {
		t.Fatalf("vm destroy 105: %v", err)
	}
	if len(writes) != 1 || writes[0].Path != "/nodes/n1/qemu/105" {
		t.Fatalf("writes = %v", writes)
	}
}

// writePublicKey creates an ed25519 public key file and returns its path and line.
func writePublicKey(t *testing.T, dir, name string) (string, string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := cryptossh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(cryptossh.MarshalAuthorizedKey(key))) + " test@example"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, line
}

const testTemplate = "local:vztmpl/debian-13-standard_13.1-2_amd64.tar.zst"

func TestLXCCreateDefaults(t *testing.T) {
	keyFile, keyLine := writePublicKey(t, t.TempDir(), "team.pub")
	rootCmd.SetIn(strings.NewReader("s3cret-pw\n"))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
	var writes []recordedRequest
	var err error
	out := captureStdout(t, func() {
		writes, err = run(t, "lxc", "create", "300", "--node", "n1", "--ostemplate", testTemplate,
			"--storage", "local-lvm", "--hostname", "web1", "--ssh-public-key-file", keyFile, "--password-stdin", "-o", "json")
	})
	if err != nil {
		t.Fatalf("lxc create: %v", err)
	}
	if len(writes) != 1 || writes[0].Method != "POST" || writes[0].Path != "/nodes/n1/lxc" {
		t.Fatalf("writes = %v, want one POST /nodes/n1/lxc", writes)
	}
	form := writes[0].Form
	for key, want := range map[string]string{
		"vmid": "300", "ostemplate": testTemplate, "rootfs": "local-lvm:8", "unprivileged": "1",
		"features": "nesting=1", "ssh-public-keys": keyLine, "password": "s3cret-pw", "hostname": "web1",
		"net0": "name=eth0,bridge=vmbr0,ip=dhcp", "memory": "512", "swap": "512", "cores": "1",
	} {
		if got := form.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if form.Get("start") != "" {
		t.Errorf("start sent without --start")
	}
	if strings.Contains(out, "s3cret-pw") {
		t.Errorf("output shows the password: %s", out)
	}
}

func TestLXCCreateUsesDefaultKeyAndPrivilegedOptIn(t *testing.T) {
	sshDir := filepath.Join(mockHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sshDir) })
	_, keyLine := writePublicKey(t, sshDir, "id_ed25519.pub")

	writes, err := run(t, "lxc", "create", "301", "--node", "n1", "--ostemplate", testTemplate,
		"--storage", "local-zfs", "--privileged", "--disk-size", "16", "--start", "-o", "json")
	if err != nil {
		t.Fatalf("lxc create: %v", err)
	}
	if len(writes) != 1 {
		t.Fatalf("writes = %v", writes)
	}
	form := writes[0].Form
	for key, want := range map[string]string{"ssh-public-keys": keyLine, "unprivileged": "0", "features": "", "password": "", "rootfs": "local-zfs:16", "start": "1"} {
		if got := form.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestLXCCreateRefusals(t *testing.T) {
	dir := t.TempDir()
	keyFile, _ := writePublicKey(t, dir, "ok.pub")
	privateKey := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(privateKey, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	garbage := filepath.Join(dir, "garbage.pub")
	if err := os.WriteFile(garbage, []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := []string{"lxc", "create", "302", "--ostemplate", testTemplate, "--storage", "local-lvm"}
	cases := []struct {
		args []string
		want string
	}{
		{append(base, "--node", "n1"), "no SSH public key found"},
		{append(base, "--node", "n1", "--ssh-public-key-file", privateKey), "is a private key"},
		{append(base, "--node", "n1", "--ssh-public-key-file", garbage), "not an OpenSSH public key"},
		{append(base, "--node", "n1", "--no-ssh-key"), "password is required"},
		{append(base, "--node", "n1", "--no-ssh-key", "--ssh-public-key-file", keyFile), "cannot be used together"},
		{append(base, "--ssh-public-key-file", keyFile), "--node is required"},
		{[]string{"lxc", "create", "100", "--node", "n1", "--ostemplate", testTemplate, "--storage", "local-lvm", "--ssh-public-key-file", keyFile}, "already used"},
		{[]string{"lxc", "create", "303", "--node", "n1", "--storage", "local-lvm", "--ssh-public-key-file", keyFile}, "--ostemplate is required"},
		{[]string{"lxc", "create", "303", "--node", "n1", "--ostemplate", testTemplate, "--ssh-public-key-file", keyFile}, "--storage is required"},
		{[]string{"lxc", "create", "99", "--node", "n1", "--ostemplate", testTemplate, "--storage", "local-lvm"}, "invalid CTID"},
	}
	for _, c := range cases {
		writes, err := run(t, append(c.args, "-o", "json")...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: error = %v, want %q", c.args, err, c.want)
		}
		if len(writes) != 0 {
			t.Errorf("%v: sent %v", c.args, writes)
		}
	}
	// A short password is refused before anything is sent.
	rootCmd.SetIn(strings.NewReader("abc\n"))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
	writes, err := run(t, append(base, "--node", "n1", "--no-ssh-key", "--password-stdin", "-o", "json")...)
	if err == nil || !strings.Contains(err.Error(), "at least 5") || len(writes) != 0 {
		t.Errorf("short password: error = %v, writes = %v", err, writes)
	}
}

// Review: list and task list skipped unreadable nodes and exited 0.
func TestListsReportUnreadableNodes(t *testing.T) {
	for _, args := range [][]string{{"list", "-o", "json"}, {"task", "list", "-o", "json"}} {
		if _, err := run(t, args...); err != nil {
			t.Errorf("%v with every node readable: %v", args, err)
		}
		mock.setFailNode("n2")
		var err error
		out := captureStdout(t, func() { _, err = run(t, args...) })
		mock.setFailNode("")
		var exitErr *output.ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("%v with n2 unreadable: error = %v, want exit status 1", args, err)
		}
		if args[0] == "list" && !strings.Contains(out, "vm100") {
			t.Errorf("%v: the guests that could be read are missing: %s", args, out)
		}
		if args[0] == "list" && !strings.Contains(out, `"GuestAgent": true`) {
			t.Errorf("agent \"1,fstrim_cloned_disks=1\" is not shown as enabled: %s", out)
		}
	}
}

// Review: task wait had no timeout.
func TestTaskWaitTimeout(t *testing.T) {
	upid := "UPID:n1:00000001:00000001:00000001:longrun:1:root@pam:"
	_, err := run(t, "task", "wait", upid, "--timeout", "1", "-o", "json")
	if err == nil || !strings.Contains(err.Error(), "still running after 1 seconds") {
		t.Errorf("error = %v, want a timeout", err)
	}
	if _, err := run(t, "task", "wait", upid, "--timeout", "-1"); err == nil {
		t.Errorf("--timeout -1 accepted")
	}
	if _, err := run(t, "task", "wait", "UPID:n1:00000001:00000001:00000001:mock:1:root@pam:", "-o", "json"); err != nil {
		t.Errorf("finished task: %v", err)
	}
}

// Review: --node help said "first online node" for commands that require it,
// and console --ssh help said it connects to the host node.
func TestHelpMatchesBehaviour(t *testing.T) {
	usage := func(path, flag string) string {
		cmd, _, err := rootCmd.Find(strings.Fields(path))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		f := cmd.Flags().Lookup(flag)
		if f == nil {
			f = cmd.InheritedFlags().Lookup(flag)
		}
		if f == nil {
			t.Fatalf("%s has no --%s", path, flag)
			return ""
		}
		return f.Usage
	}
	for _, path := range []string{"node network set", "node network reload", "node firewall set", "lxc create"} {
		if got := usage(path, "node"); !strings.Contains(got, "required") || strings.Contains(got, "first online") {
			t.Errorf("%s --node: %q", path, got)
		}
	}
	for _, path := range []string{"node journal", "node network list", "node firewall get", "san luns", "san nvmeof scan"} {
		if got := usage(path, "node"); !strings.Contains(got, "first online") {
			t.Errorf("%s --node: %q", path, got)
		}
	}
	for _, path := range []string{"san status", "san multipath add"} {
		if got := usage(path, "node"); !strings.Contains(got, "no effect") {
			t.Errorf("%s --node: %q", path, got)
		}
	}
	if got := usage("console", "ssh"); !strings.Contains(got, "guest") {
		t.Errorf("console --ssh: %q", got)
	}
}
