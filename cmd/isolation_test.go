package cmd

// Command-level tests for cluster-wide write commands. They never reach a real
// Proxmox VE cluster: TestMain points HOME at a temporary directory whose
// config names only a local httptest server, and clears proxy variables. The
// server records every request, so each test can check exactly what a command
// would have sent.
//
// cluster update is not run here: it opens SSH connections to the node IPs.
// Its logic is covered with a fake runner in cmd/cluster.

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"pvecli/config"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type recordedRequest struct {
	Method string
	Path   string
	Form   url.Values
}

type mockPVE struct {
	mu         sync.Mutex
	requests   []recordedRequest
	violations []string
	// failNode makes every request under /nodes/<failNode>/ fail with 500,
	// like a node that is offline or does not answer.
	failNode string
	// taskExit, when set, is the exitstatus of every finished task.
	taskExit string
	// cephStatus, when set, is the data of GET /cluster/ceph/status.
	cephStatus string
	// cephOSDTree, when set, is the data of GET /nodes/{node}/ceph/osd.
	cephOSDTree string
}

func (m *mockPVE) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	form, _ := url.ParseQuery(string(body))
	// Parameters may come in the query string (GET, DELETE) or the body.
	for key, values := range r.URL.Query() {
		form[key] = append(form[key], values...)
	}
	path := strings.TrimPrefix(r.URL.Path, "/api2/json")
	problems := apiSpec.validate(r.Method, path, form)
	m.mu.Lock()
	m.requests = append(m.requests, recordedRequest{Method: r.Method, Path: path, Form: form})
	m.violations = append(m.violations, problems...)
	failNode := m.failNode
	taskExit := m.taskExit
	cephStatus := m.cephStatus
	cephOSDTree := m.cephOSDTree
	m.mu.Unlock()
	if taskExit == "" {
		taskExit = "OK"
	}
	if failNode != "" && strings.HasPrefix(path, "/nodes/"+failNode+"/") {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"data":null,"message":"node unreachable in mock\n"}`)
		return
	}
	if len(problems) > 0 {
		// Answer like Proxmox VE does for a request it rejects.
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"data":null,"message":"schema violation in mock\n"}`)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	switch {
	case path == "/nodes":
		_, _ = io.WriteString(w, `{"data":[{"node":"n1","status":"online"},{"node":"n2","status":"online"}]}`)
	case path == "/cluster/status":
		ips := nodeIPs()
		_, _ = io.WriteString(w, `{"data":[{"type":"node","name":"n1","ip":"`+ips[0]+`"},{"type":"node","name":"n2","ip":"`+ips[1]+`"}]}`)
	case path == "/nodes/n2/network" && r.Method == http.MethodGet:
		// Someone staged an edit on n2 that is not applied yet.
		_, _ = io.WriteString(w, `{"data":[],"changes":"--- /etc/network/interfaces\n+++ /etc/network/interfaces.new\n-\tmtu 1500\n+\tmtu 9000\n"}`)
	case strings.HasPrefix(path, "/nodes/") && strings.HasSuffix(path, "/ceph/osd") && r.Method == http.MethodGet && cephOSDTree != "":
		_, _ = io.WriteString(w, `{"data":`+cephOSDTree+`}`)
	case path == "/cluster/ceph/status" && cephStatus != "":
		_, _ = io.WriteString(w, `{"data":`+cephStatus+`}`)
	case path == "/cluster/ceph/metadata":
		// Shape as documented for 9.3.1: mon/mgr/mds keyed by name@host, osd a list.
		_, _ = io.WriteString(w, `{"data":{`+
			`"mon":{"n1@n1":{"name":"n1","hostname":"n1","ceph_version_short":"20.2.0"},"n2@n2":{"name":"n2","hostname":"n2","ceph_version_short":"20.2.0"}},`+
			`"mgr":{"n1@n1":{"name":"n1","hostname":"n1","ceph_version_short":"20.2.0"}},"mds":{},`+
			`"osd":[{"id":0,"hostname":"n1","ceph_version_short":"20.2.0"},{"id":1,"hostname":"n1","ceph_version_short":"20.1.0"},{"id":2,"hostname":"n2","ceph_version_short":"20.2.0"}],`+
			`"node":{"n1":{"version":{"str":"20.2.0"}},"n2":{"version":{"str":"20.2.0"}}}}}`)
	case strings.HasSuffix(path, "/log") && strings.Contains(path, "/tasks/"):
		_, _ = io.WriteString(w, `{"data":[{"n":1,"t":"dry-run: would restart osd.0, then osd.1"},{"n":2,"t":"TASK OK"}],"total":2}`)
	case path == "/nodes/n1/qemu" && r.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"data":[{"vmid":100,"name":"vm100","status":"running"},{"vmid":101,"name":"vm101","status":"stopped"},`+
			`{"vmid":102,"name":"vm102","status":"stopped"},{"vmid":103,"name":"vm103","status":"running"},`+
			`{"vmid":104,"name":"vm104","status":"stopped"},{"vmid":105,"name":"vm105","status":"stopped"}]}`)
	case path == "/nodes/n1/qemu/104/status/current":
		// Lab finding: right after "ha-manager set --state started" the HA
		// manager still reports request_stop; only the resource shows "started".
		_, _ = io.WriteString(w, `{"data":{"vmid":104,"name":"vm104","status":"stopped","ha":{"managed":1,"state":"request_stop"}}}`)
	case path == "/nodes/n1/qemu/105/status/current":
		_, _ = io.WriteString(w, `{"data":{"vmid":105,"name":"vm105","status":"stopped","ha":{"managed":1,"state":"stopped"}}}`)
	case path == "/cluster/ha/resources/vm:104":
		_, _ = io.WriteString(w, `{"data":{"sid":"vm:104","type":"vm","state":"started","digest":"d"}}`)
	case path == "/cluster/ha/resources/vm:105":
		_, _ = io.WriteString(w, `{"data":{"sid":"vm:105","type":"vm","state":"stopped","digest":"d"}}`)
	case path == "/nodes/n1/qemu/103/status/current":
		_, _ = io.WriteString(w, `{"data":{"vmid":103,"name":"vm103","status":"running","qmpstatus":"running"}}`)
	case path == "/nodes/n1/qemu/101/status/current":
		_, _ = io.WriteString(w, `{"data":{"vmid":101,"name":"vm101","status":"stopped","qmpstatus":"stopped","ha":{"managed":0}}}`)
	case path == "/nodes/n1/qemu/102/status/current":
		// Stopped, but HA is set to start it again.
		_, _ = io.WriteString(w, `{"data":{"vmid":102,"name":"vm102","status":"stopped","ha":{"managed":1,"state":"started"}}}`)
	case strings.HasPrefix(path, "/nodes/n1/qemu/") && strings.HasSuffix(path, "/config") && r.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"data":{"agent":"1,fstrim_cloned_disks=1","scsi0":"local-lvm:vm-100-disk-0"}}`)
	case path == "/nodes/n1/lxc" && r.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"data":[{"vmid":200,"name":"ct200","status":"running"}]}`)
	case path == "/cluster/ha/rules/r1":
		_, _ = io.WriteString(w, `{"data":{"rule":"r1","type":"resource-affinity","resources":"vm:100,vm:101","affinity":"negative","digest":"d"}}`)
	case path == "/nodes/n1/network/vmbr0":
		// A management bridge with a static address, as GET returns it.
		_, _ = io.WriteString(w, `{"data":{"iface":"vmbr0","type":"bridge","method":"static","method6":"manual","families":["inet"],`+
			`"address":"192.0.2.10","netmask":"24","cidr":"192.0.2.10/24","gateway":"192.0.2.1","bridge_ports":"eno1",`+
			`"bridge_stp":"off","bridge_fd":"0","autostart":1,"active":1,"priority":4}}`)
	case strings.HasSuffix(path, "/status") && strings.Contains(path, "/tasks/") && strings.Contains(path, "longrun"):
		// A task that never ends, for wait timeouts.
		_, _ = io.WriteString(w, `{"data":{"status":"running"}}`)
	case strings.HasSuffix(path, "/status") && strings.Contains(path, "/tasks/"):
		_, _ = io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"`+taskExit+`"}}`)
	default:
		// The answer has the shape the schema documents for this endpoint.
		_, _ = io.WriteString(w, `{"data":`+apiSpec.responseData(r.Method, path)+`}`)
	}
}

func (m *mockPVE) reset() {
	m.mu.Lock()
	m.requests = nil
	m.violations = nil
	m.mu.Unlock()
}

// setFailNode survives reset; tests clear it with t.Cleanup.
func (m *mockPVE) setFailNode(node string) {
	m.mu.Lock()
	m.failNode = node
	m.mu.Unlock()
}

func (m *mockPVE) schemaViolations() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.violations...)
}

func (m *mockPVE) writes() []recordedRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []recordedRequest
	for _, r := range m.requests {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

var (
	mock = &mockPVE{}
	// mockNodeIPs are the node addresses /cluster/status reports (TEST-NET-1
	// by default, never reachable; the SSH test points them at 127.0.0.1).
	// Guarded by mockNodeIPsMu: the handler runs on the server's goroutines.
	mockNodeIPs   = [2]string{"192.0.2.1", "192.0.2.2"}
	mockNodeIPsMu sync.Mutex
	mockURL       string
	mockHome      string
	apiSpec       *apiSchema
)

func TestMain(m *testing.M) {
	spec, err := loadAPISchema(filepath.Join("testdata", "pve-api-9.3.1-subset.json"))
	if err != nil {
		panic(err)
	}
	apiSpec = spec
	server := httptest.NewServer(mock)
	mockURL = server.URL + "/api2/json"

	home, err := os.MkdirTemp("", "pvecli-cmd-test-")
	if err != nil {
		panic(err)
	}
	mockHome = home
	// Only the mock server can be reached: no real config, no proxies.
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "ALL_PROXY", "all_proxy"} {
		_ = os.Unsetenv(name)
	}
	_ = os.Setenv("HOME", home)
	_ = os.Unsetenv("SSH_AUTH_SOCK")
	dir := filepath.Join(home, ".devxo")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		panic(err)
	}
	content := fmt.Sprintf("environments:\n  mock:\n    api_url: %q\n    token_id: \"test@pve!mock\"\n    token_secret: \"not-a-real-secret\"\ndefault_env: mock\noutput_format: text\n", mockURL)
	if err := os.WriteFile(filepath.Join(dir, "pve.yaml"), []byte(content), 0o600); err != nil {
		panic(err)
	}

	code := m.Run()
	server.Close()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

// resetFlags puts every flag of the command chain back to its default, since
// cobra keeps parsed values between runs in one process.
func resetFlags(cmd *cobra.Command) {
	for c := cmd; c != nil; c = c.Parent() {
		for _, set := range []*pflag.FlagSet{c.Flags(), c.PersistentFlags()} {
			set.VisitAll(func(f *pflag.Flag) {
				if slice, ok := f.Value.(pflag.SliceValue); ok {
					_ = slice.Replace(nil)
				} else {
					_ = f.Value.Set(f.DefValue)
				}
				f.Changed = false
			})
		}
	}
}

// run executes pvecli with args against the mock and returns the write
// requests the command sent and its error.
func run(t *testing.T, args ...string) ([]recordedRequest, error) {
	t.Helper()
	target, _, err := rootCmd.Find(args)
	if err != nil {
		t.Fatalf("find %v: %v", args, err)
	}
	resetFlags(target)
	mock.reset()
	rootCmd.SetArgs(args)
	_, err = rootCmd.ExecuteC()
	for _, problem := range mock.schemaViolations() {
		t.Errorf("%v: request does not match the Proxmox VE %s API schema: %s", args, apiSpec.PVEVersion, problem)
	}
	return mock.writes(), err
}

func TestIsolationUsesTemporaryConfig(t *testing.T) {
	if _, err := config.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	path, err := config.GetConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, mockHome) {
		t.Fatalf("config path %s is outside the temporary HOME", path)
	}
	cluster, err := config.GetCurrentCluster()
	if err != nil {
		t.Fatal(err)
	}
	if cluster.APIURL != mockURL {
		t.Fatalf("api_url = %q, want the local mock", cluster.APIURL)
	}
}

// Without --yes, destructive cluster-wide commands refuse and send nothing.
func TestClusterWriteCommandsRefuseWithoutYes(t *testing.T) {
	cases := [][]string{
		{"ha", "rules", "delete", "r1"},
		{"ha", "maintenance", "n1", "enable"},
		{"sdn", "apply"},
		{"node", "network", "reload", "--node", "n1"},
		{"replication", "delete", "100-0"},
		{"san", "multipath", "delete", "3600a0b80001"},
		{"notify", "matchers", "delete", "m1"},
		{"ceph", "restart", "--service", "osd"},
		// P10: disruptive and infrastructure-changing commands.
		{"shutdown", "100"},
		{"reboot", "100"},
		{"vm", "suspend", "100"},
		{"vm", "migrate", "100", "--target", "n2"},
		{"vm", "disk", "resize", "100", "--size", "+1G"},
		{"lxc", "resize", "200", "--size", "+1G"},
		{"backup", "create", "--node", "n1", "--vmid", "100", "--mode", "stop"},
		{"backup", "create", "--node", "n1", "--all", "--mode", "suspend"},
		{"agent", "exec", "100", "--", "ls"},
		{"guest", "config", "100", "--node", "n1", "--type", "qemu", "--set", "memory=1024"},
		{"storage", "add", "s1", "--type", "dir", "--path", "/srv/s1"},
		{"storage", "set", "s1", "--content", "backup"},
		{"node", "firewall", "set", "--node", "n1", "--nftables"},
		{"node", "network", "set", "vmbr0", "--node", "n1", "--ip-forward"},
		{"ceph", "flag", "noautoscale", "set"},
		{"cluster", "options", "set", "--next-id-unique"},
		{"ha", "rules", "create", "r1", "--resources", "vm:100", "--nodes", "n1"},
		{"ha", "rules", "update", "r1", "--comment", "x"},
		{"ha", "migrate", "vm:100", "--target", "n2"},
		{"san", "multipath", "add", "--wwid", "3600a0b80001"},
		{"san", "multipath", "set", "3600a0b80001", "--delete", "alias"},
		{"san", "multipath", "overrides", "--set", "devices {}"},
		// Review F2 / F4: the remaining confirmed commands.
		{"pool", "vnet", "p1", "z1/v1", "--remove"},
		{"replication", "update", "100-0", "--schedule", "*/30"},
		{"notify", "matchers", "update", "m1", "--comment", "x"},
		{"stop", "100"},
		{"snapshot", "del", "100", "--name", "s1"},
		{"snapshot", "rollback", "100", "--name", "s1"},
		{"lxc", "template", "200"},
		{"vm", "template", "100"},
		// Q17
		{"vm", "destroy", "101"},
	}
	for _, args := range cases {
		args = append(args, "-o", "json")
		writes, err := run(t, args...)
		if err == nil || !strings.Contains(err.Error(), "not confirmed") {
			t.Errorf("%v: error = %v, want a refusal", args, err)
		}
		if len(writes) != 0 {
			t.Errorf("%v: sent %v without confirmation", args, writes)
		}
	}
}

// Review F4: in text mode without a terminal (go test has no TTY on stdin)
// the question is not asked and nothing is sent.
func TestConfirmationRefusedWithoutTerminal(t *testing.T) {
	for _, args := range [][]string{{"shutdown", "100"}, {"ceph", "flag", "noout", "set"}, {"storage", "set", "s1", "--content", "backup"}} {
		writes, err := run(t, args...)
		if err == nil || !strings.Contains(err.Error(), "stdin is not a terminal") {
			t.Errorf("%v: error = %v, want a no-terminal refusal", args, err)
		}
		if len(writes) != 0 {
			t.Errorf("%v: sent %v", args, writes)
		}
	}
}

// Commands that act on one node need --node in a multi-node cluster.
func TestSingleNodeCommandsRequireNode(t *testing.T) {
	cases := [][]string{
		{"node", "network", "reload", "--yes"},
		{"node", "network", "set", "vmbr0", "--ip-forward"},
		{"node", "firewall", "set", "--nftables"},
	}
	for _, args := range cases {
		args = append(args, "-o", "json")
		writes, err := run(t, args...)
		if err == nil || !strings.Contains(err.Error(), "--node is required") {
			t.Errorf("%v: error = %v, want --node required", args, err)
		}
		if len(writes) != 0 {
			t.Errorf("%v: sent %v", args, writes)
		}
	}
}

// With confirmation or valid flags, each command sends exactly the expected
// request, and only to the mock.
func TestClusterWriteCommandsSendExpectedRequest(t *testing.T) {
	cases := []struct {
		args   []string
		method string
		path   string
		form   map[string]string
	}{
		{[]string{"ha", "rules", "delete", "r1", "--yes"}, "DELETE", "/cluster/ha/rules/r1", nil},
		{[]string{"ha", "rules", "create", "r1", "--resources", "vm:100", "--nodes", "n1", "--yes"}, "POST", "/cluster/ha/rules", map[string]string{"rule": "r1", "resources": "vm:100"}},
		{[]string{"ha", "migrate", "vm:100", "--target", "n2", "--yes"}, "POST", "/cluster/ha/resources/vm:100/migrate", map[string]string{"node": "n2"}},
		{[]string{"sdn", "apply", "--yes"}, "PUT", "/cluster/sdn", nil},
		{[]string{"sdn", "zones", "create", "z1"}, "POST", "/cluster/sdn/zones", map[string]string{"zone": "z1", "type": "simple"}},
		{[]string{"node", "network", "reload", "--node", "n1", "--yes"}, "PUT", "/nodes/n1/network", nil},
		{[]string{"node", "firewall", "set", "--node", "n1", "--nftables", "--yes"}, "PUT", "/nodes/n1/firewall/options", map[string]string{"nftables": "1"}},
		{[]string{"replication", "delete", "100-0", "--yes"}, "DELETE", "/cluster/replication/100-0", nil},
		{[]string{"notify", "matchers", "delete", "m1", "--yes"}, "DELETE", "/cluster/notifications/matchers/m1", nil},
		{[]string{"ceph", "restart", "--service", "osd", "--dry-run"}, "POST", "/cluster/ceph/restart-bulk", map[string]string{"dry-run": "1", "service-type": "osd"}},
		{[]string{"ceph", "restart", "--node", "n1", "--dry-run"}, "POST", "/nodes/n1/ceph/restart-bulk", map[string]string{"dry-run": "1", "service-type": "osd"}},
		{[]string{"ceph", "restart", "--node", "n1", "--resume", "--yes"}, "POST", "/nodes/n1/ceph/restart-bulk", map[string]string{"resume": "1", "service-type": "osd"}},
		{[]string{"ceph", "flag", "noautoscale", "set", "--yes"}, "PUT", "/cluster/ceph/flags/noautoscale", map[string]string{"value": "1"}},
		{[]string{"cluster", "options", "set", "--next-id-unique", "--yes"}, "PUT", "/cluster/options", map[string]string{"next-id": "unique=1"}},
		{[]string{"pool", "vnet", "p1", "z1/v1"}, "PUT", "/pools", map[string]string{"poolid": "p1", "network": "vnet/z1/v1"}},
		{[]string{"ha", "maintenance", "n1", "enable", "--yes"}, "PUT", "/nodes/n1/maintenance", map[string]string{"maintenance-mode": "enable"}},
		{[]string{"san", "multipath", "delete", "3600a0b80001", "--yes"}, "DELETE", "/cluster/multipath/wwid/3600a0b80001", nil},
		{[]string{"ha", "rules", "create", "r2", "--type", "resource-affinity", "--resources", "vm:100,vm:101", "--affinity", "negative", "--yes"}, "POST", "/cluster/ha/rules", map[string]string{"type": "resource-affinity", "affinity": "negative"}},
		{[]string{"ha", "rules", "update", "r1", "--comment", "x", "--yes"}, "PUT", "/cluster/ha/rules/r1", map[string]string{"comment": "x", "type": "resource-affinity"}},
		{[]string{"node", "network", "set", "vmbr0", "--node", "n1", "--ip-forward", "--yes"}, "PUT", "/nodes/n1/network/vmbr0", map[string]string{"ip-forward": "1", "type": "bridge"}},
		{[]string{"replication", "create", "100-0", "--target", "n2", "--schedule", "*/15"}, "POST", "/cluster/replication", map[string]string{"id": "100-0", "target": "n2"}},
		{[]string{"notify", "matchers", "create", "m1", "--target", "mail-to-root", "--match-severity", "error"}, "POST", "/cluster/notifications/matchers", map[string]string{"name": "m1"}},
		{[]string{"storage", "add", "s1", "--type", "dir", "--path", "/srv/s1", "--content", "backup", "--yes"}, "POST", "/storage", map[string]string{"storage": "s1", "type": "dir"}},
		{[]string{"storage", "set", "s1", "--content", "backup,iso", "--yes"}, "PUT", "/storage/s1", map[string]string{"content": "backup,iso"}},
	}
	for _, tc := range cases {
		args := append(tc.args, "-o", "json")
		writes, err := run(t, args...)
		if err != nil {
			t.Errorf("%v: %v", tc.args, err)
			continue
		}
		if len(writes) != 1 {
			t.Errorf("%v: sent %d writes %v, want 1", tc.args, len(writes), writes)
			continue
		}
		got := writes[0]
		if got.Method != tc.method || got.Path != tc.path {
			t.Errorf("%v: sent %s %s, want %s %s", tc.args, got.Method, got.Path, tc.method, tc.path)
		}
		for key, want := range tc.form {
			if got.Form.Get(key) != want {
				t.Errorf("%v: form %s = %q, want %q (form %v)", tc.args, key, got.Form.Get(key), want, got.Form)
			}
		}
		t.Logf("%v -> %s %s %v", tc.args, got.Method, got.Path, got.Form)
	}
}

// node network set must not drop the interface address. Proxmox VE requires
// "type" and sets the method to manual when "address" is missing
// (pve-manager PVE/API2/Network.pm, update_network), and it rejects cidr
// together with address/netmask.
func TestNodeNetworkSetKeepsAddressing(t *testing.T) {
	writes, err := run(t, "node", "network", "set", "vmbr0", "--node", "n1", "--ip-forward", "--yes", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if len(writes) != 1 {
		t.Fatalf("writes = %v", writes)
	}
	form := writes[0].Form
	want := map[string]string{
		"type": "bridge", "address": "192.0.2.10", "netmask": "24", "gateway": "192.0.2.1",
		"bridge_ports": "eno1", "autostart": "1", "ip-forward": "1",
	}
	for key, value := range want {
		if form.Get(key) != value {
			t.Errorf("%s = %q, want %q (form %v)", key, form.Get(key), value, form)
		}
	}
	for _, key := range []string{"cidr", "method", "families", "active", "priority"} {
		if _, sent := form[key]; sent {
			t.Errorf("%s must not be sent (form %v)", key, form)
		}
	}
}

// ceph restart must not turn a node-scoped request into a cluster-wide one,
// and must not send parameters the endpoint does not have.
func TestCephRestartScope(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"ceph", "restart", "--node", "n1", "--service", "mon", "--yes"}, "drop --node"},
		{[]string{"ceph", "restart", "--resume", "--service", "osd", "--yes"}, "add --node"},
		{[]string{"ceph", "restart", "--yes"}, "--service is required"},
	}
	for _, tc := range cases {
		writes, err := run(t, append(tc.args, "-o", "json")...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: error = %v, want %q", tc.args, err, tc.want)
		}
		if len(writes) != 0 {
			t.Errorf("%v: sent %v", tc.args, writes)
		}
	}
}

// Security review S2: a confirmation names the environment and API host, so a
// wrong --env or default_env is visible before anything changes.
func TestConfirmationNamesEnvironment(t *testing.T) {
	requests, err := run(t, "sdn", "apply")
	if err == nil {
		t.Fatal("sdn apply ran without --yes")
	}
	if len(requests) != 0 {
		t.Fatalf("requests sent before confirmation: %v", requests)
	}
	if !strings.Contains(err.Error(), "[env mock @ 127.0.0.1]") {
		t.Errorf("confirmation does not name the environment: %v", err)
	}
}

// P10: with --yes the confirmed commands send their request; a backup in
// snapshot mode does not interrupt guests and is not asked about.
func TestConfirmedCommandsSendWithYes(t *testing.T) {
	cases := []struct {
		args         []string
		method, path string
	}{
		{[]string{"shutdown", "100", "--yes", "--no-wait"}, "POST", "/nodes/n1/qemu/100/status/shutdown"},
		{[]string{"reboot", "100", "--yes", "--no-wait"}, "POST", "/nodes/n1/qemu/100/status/reboot"},
		{[]string{"vm", "suspend", "100", "--yes", "--no-wait"}, "POST", "/nodes/n1/qemu/100/status/suspend"},
		{[]string{"lxc", "resize", "200", "--size", "+1G", "--yes"}, "PUT", "/nodes/n1/lxc/200/resize"},
		{[]string{"backup", "create", "--node", "n1", "--vmid", "100", "--mode", "stop", "--yes", "--no-wait"}, "POST", "/nodes/n1/vzdump"},
		{[]string{"backup", "create", "--node", "n1", "--vmid", "100", "--mode", "snapshot", "--no-wait"}, "POST", "/nodes/n1/vzdump"},
		{[]string{"san", "multipath", "add", "--wwid", "3600a0b80001", "--yes"}, "POST", "/cluster/multipath/wwid"},
	}
	for _, tc := range cases {
		writes, err := run(t, append(tc.args, "-o", "json")...)
		if err != nil {
			t.Errorf("%v: %v", tc.args, err)
			continue
		}
		if len(writes) != 1 || writes[0].Method != tc.method || writes[0].Path != tc.path {
			t.Errorf("%v: sent %v, want one %s %s", tc.args, writes, tc.method, tc.path)
		}
	}
}

// S8: an interface is not changed while another edit is staged on the node,
// unless --allow-pending is given.
func TestNodeNetworkSetRefusesWithPendingChanges(t *testing.T) {
	writes, err := run(t, "node", "network", "set", "vmbr0", "--node", "n2", "--ip-forward", "--yes", "-o", "json")
	if err == nil || !strings.Contains(err.Error(), "staged network changes") || !strings.Contains(err.Error(), "mtu 9000") {
		t.Fatalf("error = %v, want a refusal that shows the staged diff", err)
	}
	if len(writes) != 0 {
		t.Fatalf("sent %v despite staged changes", writes)
	}
}

// P9: --plan sends no request that changes anything and lists only the
// daemons in scope; P8: --dry-run sends the request and shows the task log.
func TestCephRestartPlanAndDryRun(t *testing.T) {
	out := captureStdout(t, func() {
		writes, err := run(t, "ceph", "restart", "--node", "n1", "--plan", "--only-outdated", "-o", "json")
		if err != nil || len(writes) != 0 {
			t.Fatalf("--plan: writes %v, err %v", writes, err)
		}
	})
	if !strings.Contains(out, `"osd.1"`) || strings.Contains(out, `"osd.0"`) || strings.Contains(out, `"osd.2"`) || !strings.Contains(out, "Approximate") {
		t.Errorf("--plan --only-outdated output:\n%s", out)
	}
	if _, err := run(t, "ceph", "restart", "--service", "mon", "--plan", "--dry-run", "-o", "json"); err == nil {
		t.Error("--plan with --dry-run accepted")
	}
	out = captureStdout(t, func() {
		writes, err := run(t, "ceph", "restart", "--service", "mgr", "--dry-run", "-o", "json")
		if err != nil || len(writes) != 1 || writes[0].Form.Get("dry-run") != "1" {
			t.Fatalf("--dry-run: writes %v, err %v", writes, err)
		}
	})
	if !strings.Contains(out, "would restart osd.0") {
		t.Errorf("--dry-run does not show the task log:\n%s", out)
	}
}

// captureStdout returns what fn writes to stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = writer
	done := make(chan string)
	go func() {
		data, _ := io.ReadAll(reader)
		done <- string(data)
	}()
	defer func() { os.Stdout = old }()
	fn()
	_ = writer.Close()
	os.Stdout = old
	return <-done
}

func nodeIPs() [2]string {
	mockNodeIPsMu.Lock()
	defer mockNodeIPsMu.Unlock()
	return mockNodeIPs
}

func setNodeIPs(ips [2]string) {
	mockNodeIPsMu.Lock()
	defer mockNodeIPsMu.Unlock()
	mockNodeIPs = ips
}
