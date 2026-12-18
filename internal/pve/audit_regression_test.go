package pve

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func jsonHandler(t *testing.T, routes map[string]interface{}) (http.HandlerFunc, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"data":null,"message":"no such route"}`)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": body})
	}, &seen
}

// M1: a guest-agent error must not be reported as "instance agent is not running".
func TestAgentNotRunningIsNotAFriendlyStatusError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"data":null,"message":"QEMU guest agent is not running\n"}`)
	}))
	defer server.Close()

	err := testClient(server.URL).AgentPing("node1", "100")
	var friendly *FriendlyError
	if errors.As(err, &friendly) {
		t.Fatalf("agent error became a friendly status error: %q", friendly.Msg)
	}
	if err == nil || !strings.Contains(err.Error(), "guest agent is not running") {
		t.Fatalf("error = %v", err)
	}
}

func TestStartOfRunningGuestIsFriendly(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"data":null,"message":"VM 100 already running\n"}`)
	}))
	defer server.Close()

	_, err := testClient(server.URL).VMAction("node1", "qemu", "100", "start")
	var friendly *FriendlyError
	if !errors.As(err, &friendly) || friendly.Msg != "instance 100 is already running" {
		t.Fatalf("error = %v", err)
	}
}

// H5: debug output must not contain secrets and must not go to stdout.
func TestDebugRedactsSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":null}`)
	}))
	defer server.Close()

	var buf bytes.Buffer
	old := debugWriter
	debugWriter = &buf
	defer func() { debugWriter = old }()

	client := testClient(server.URL)
	client.Debug = true
	err := client.doRequestWithData(http.MethodPost, "/nodes/n/lxc", map[string]string{
		"password":       "hunter2-value",
		"encryption-key": "key-value",
		"storage":        "local",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "hunter2-value") || strings.Contains(out, "key-value") {
		t.Fatalf("debug output leaks a secret: %s", out)
	}
	if !strings.Contains(out, "storage:local") || !strings.Contains(out, "<redacted>") {
		t.Fatalf("debug output = %s", out)
	}
}

// M6: locating a guest must not read the configuration of every VM.
func TestFindNodeByVMIDDoesNotReadGuestConfigs(t *testing.T) {
	handler, seen := jsonHandler(t, map[string]interface{}{
		"/nodes":                    []map[string]interface{}{{"node": "n1", "status": "online"}, {"node": "n2", "status": "online"}},
		"/cluster/status":           []interface{}{},
		"/nodes/n1/qemu":            []map[string]interface{}{{"vmid": 100}, {"vmid": 101}},
		"/nodes/n1/lxc":             []map[string]interface{}{},
		"/nodes/n2/qemu":            []map[string]interface{}{{"vmid": "102"}},
		"/nodes/n2/lxc":             []map[string]interface{}{{"vmid": 200}},
		"/nodes/n1/qemu/100/config": map[string]interface{}{},
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	node, kind, err := testClient(server.URL).FindNodeByVMID("200")
	if err != nil || node != "n2" || kind != "lxc" {
		t.Fatalf("got %s %s %v", node, kind, err)
	}
	for _, request := range *seen {
		if strings.HasSuffix(request, "/config") {
			t.Fatalf("unexpected config read: %s (all: %v)", request, *seen)
		}
	}
}

func TestFindVMReportsNotFound(t *testing.T) {
	handler, _ := jsonHandler(t, map[string]interface{}{
		"/nodes":          []map[string]interface{}{{"node": "n1", "status": "online"}},
		"/cluster/status": []interface{}{},
		"/nodes/n1/qemu":  []map[string]interface{}{},
		"/nodes/n1/lxc":   []map[string]interface{}{},
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	_, _, err := testClient(server.URL).FindVM(999)
	if !errors.Is(err, ErrNotFound) || err.Error() != "VM 999 not found" {
		t.Fatalf("error = %v", err)
	}
}

// M16: an API failure is not "not found".
func TestFindVMKeepsAPIErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"data":null,"message":"authentication failure"}`)
	}))
	defer server.Close()

	_, _, err := testClient(server.URL).FindVM(100)
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v", err)
	}
}

// M6: a power action is one request; the guest is not looked up again.
func TestVMActionSendsOneRequest(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		_, _ = io.WriteString(w, `{"data":"UPID:n1:1:2:3:qmstop:100:u@pam:"}`)
	}))
	defer server.Close()

	if _, err := testClient(server.URL).VMAction("n1", "lxc", "100", "stop"); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "POST /nodes/n1/lxc/100/status/stop" {
		t.Fatalf("requests = %v", paths)
	}
	if _, err := testClient(server.URL).VMAction("n1", "bogus", "100", "stop"); err == nil {
		t.Fatal("unknown guest type was accepted")
	}
}

func shortPolling(t *testing.T) {
	t.Helper()
	old := taskPollInterval
	taskPollInterval = time.Millisecond
	t.Cleanup(func() { taskPollInterval = old })
}

// M7: one failed status read must not report a running task as failed.
func TestWaitForTaskToleratesTransientStatusErrors(t *testing.T) {
	shortPolling(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet {
			t.Errorf("non-read request %s", r.Method)
		}
		if calls == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"OK"}}`)
	}))
	defer server.Close()

	if err := testClient(server.URL).WaitForTask("n1", "UPID:x", 10); err != nil {
		t.Fatalf("WaitForTask() = %v", err)
	}
}

func TestWaitForTaskGivesUpAfterRepeatedStatusErrors(t *testing.T) {
	shortPolling(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	err := testClient(server.URL).WaitForTask("n1", "UPID:x", 10)
	if err == nil || !strings.Contains(err.Error(), "may still be running") {
		t.Fatalf("error = %v", err)
	}
}

func TestWaitForTaskTimeoutIsWallClock(t *testing.T) {
	shortPolling(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"status":"running"}}`)
	}))
	defer server.Close()

	start := time.Now()
	err := testClient(server.URL).WaitForTask("n1", "UPID:x", 0)
	if err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("error = %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timeout took %v", time.Since(start))
	}
}

func TestWaitForTaskReportsFailedTask(t *testing.T) {
	shortPolling(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"disk full"}}`)
	}))
	defer server.Close()

	err := testClient(server.URL).WaitForTask("n1", "UPID:x", 10)
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("error = %v", err)
	}
}

// L8: the repository must not add query parameters.
func TestQueryOCIRepoTagsEscapesReference(t *testing.T) {
	var query map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		_, _ = io.WriteString(w, `{"data":["latest"]}`)
	}))
	defer server.Close()

	if _, err := testClient(server.URL).QueryOCIRepoTags("n1", "nginx&evil=1"); err != nil {
		t.Fatal(err)
	}
	if got := query["reference"]; len(got) != 1 || got[0] != "nginx&evil=1" || len(query) != 1 {
		t.Fatalf("query = %v", query)
	}
}

// L5: an unexpected type in /cluster/status must not panic.
func TestGetNodesToleratesUnexpectedTypes(t *testing.T) {
	handler, _ := jsonHandler(t, map[string]interface{}{
		"/nodes":          []map[string]interface{}{{"node": "n1"}},
		"/cluster/status": []interface{}{map[string]interface{}{"type": "node", "name": 7, "ip": true}},
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	nodes, err := testClient(server.URL).GetNodes()
	if err != nil || len(nodes) != 1 || nodes[0].IP != "" {
		t.Fatalf("nodes = %v, err = %v", nodes, err)
	}
}

// Review finding: a node whose guest list cannot be read must not make the
// guest look absent (clone --new-id and restore pre-checks rely on this).
func TestFindNodeByVMIDReportsUnreadableNode(t *testing.T) {
	// n2's qemu list has no route, so it answers 404 like an unreadable node.
	handler, _ := jsonHandler(t, map[string]interface{}{
		"/nodes":          []map[string]interface{}{{"node": "n1", "status": "online"}, {"node": "n2", "status": "online"}},
		"/cluster/status": []interface{}{},
		"/nodes/n1/qemu":  []map[string]interface{}{{"vmid": 100}},
		"/nodes/n1/lxc":   []map[string]interface{}{},
		"/nodes/n2/lxc":   []map[string]interface{}{},
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := testClient(server.URL)

	_, _, err := client.FindNodeByVMID("105")
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("FindNodeByVMID(105) = %v, want a lookup error that is not ErrNotFound", err)
	}
	if node, _, err := client.FindNodeByVMID("100"); err != nil || node != "n1" {
		t.Fatalf("FindNodeByVMID(100) = %s, %v", node, err)
	}
}

// P3: commands that change a node never pick one implicitly in a cluster.
func TestRequireNode(t *testing.T) {
	handler, _ := jsonHandler(t, map[string]interface{}{
		"/nodes":          []map[string]interface{}{{"node": "n2", "status": "online"}, {"node": "n1", "status": "online"}},
		"/cluster/status": []interface{}{},
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := testClient(server.URL)
	if _, err := client.RequireNode(""); err == nil || !strings.Contains(err.Error(), "n1, n2") {
		t.Fatalf("RequireNode(\"\") = %v", err)
	}
	if node, err := client.RequireNode("n2"); err != nil || node != "n2" {
		t.Fatalf("RequireNode(n2) = %s, %v", node, err)
	}

	single, _ := jsonHandler(t, map[string]interface{}{
		"/nodes":          []map[string]interface{}{{"node": "solo", "status": "online"}},
		"/cluster/status": []interface{}{},
	})
	server2 := httptest.NewServer(single)
	defer server2.Close()
	if node, err := testClient(server2.URL).RequireNode(""); err != nil || node != "solo" {
		t.Fatalf("single node: %s, %v", node, err)
	}
}

// Review finding: debug output hides secrets in query strings and response bodies.
func TestDebugRedactsQueryAndBody(t *testing.T) {
	if got := redactPath("/access/x?password=hunter2&node=n1"); strings.Contains(got, "hunter2") || !strings.Contains(got, "node=n1") {
		t.Fatalf("redactPath = %s", got)
	}
	if got := redactPath("/nodes"); got != "/nodes" {
		t.Fatalf("redactPath(/nodes) = %s", got)
	}
	body := `{"data":{"value":"ok","token-secret":"s3cr\"et","name":"vm1"}}`
	got := redactBody(body)
	if strings.Contains(got, "s3cr") || !strings.Contains(got, `"name":"vm1"`) || !strings.Contains(got, `"value":"ok"`) {
		t.Fatalf("redactBody = %s", got)
	}
}

// Review finding: a node address that is not an IP is never used as an SSH target.
func TestGetNodesIgnoresInvalidNodeIP(t *testing.T) {
	handler, _ := jsonHandler(t, map[string]interface{}{
		"/nodes": []map[string]interface{}{{"node": "n1", "status": "online"}, {"node": "n2", "status": "online"}},
		"/cluster/status": []map[string]interface{}{
			{"type": "node", "name": "n1", "ip": "10.0.0.1"},
			{"type": "node", "name": "n2", "ip": "-oProxyCommand=x"},
		},
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	nodes, err := testClient(server.URL).GetNodes()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if n.Node == "n1" && n.IP != "10.0.0.1" || n.Node == "n2" && n.IP != "" {
			t.Fatalf("nodes = %+v", nodes)
		}
	}
}

// QA: an oversized response fails cleanly instead of exhausting memory.
func TestResponseSizeIsBounded(t *testing.T) {
	old := maxResponseBytes
	maxResponseBytes = 1024
	defer func() { maxResponseBytes = old }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":"`+strings.Repeat("x", 4096)+`"}`)
	}))
	defer server.Close()
	_, err := testClient(server.URL).Get("/nodes/n1/journal", nil)
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("err = %v", err)
	}
}

// QA Q22/Q20: API errors are readable, not raw JSON.
func TestAPIErrorFormatting(t *testing.T) {
	err := apiError("400 Parameter verification failed.", "POST", "/x",
		[]byte(`{"errors":{"snapname":"invalid format\n"},"message":"Parameter verification failed.\n","data":null}`))
	if err.Error() != "Parameter verification failed (snapname: invalid format)" {
		t.Fatalf("got %q", err)
	}
	err = apiError("500 Internal", "POST", "/x", []byte(`{"data":null,"message":"VM 1 already exists on node 'n1'\n"}`))
	if err.Error() != "VM 1 already exists on node 'n1'" {
		t.Fatalf("got %q", err)
	}
	err = apiError("596 Connection timed out", "POST", "/x", nil)
	if err.Error() != "POST /x failed: HTTP 596 Connection timed out" {
		t.Fatalf("got %q", err)
	}
}

// QA Q35: a timed-out GET is sent once more; a timed-out POST never is.
func TestReadRetriedOnceOnTimeout(t *testing.T) {
	var gets, posts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if atomic.AddInt32(&gets, 1) == 1 {
				time.Sleep(300 * time.Millisecond)
			}
		} else {
			atomic.AddInt32(&posts, 1)
			time.Sleep(300 * time.Millisecond)
		}
		_, _ = io.WriteString(w, `{"data":"ok"}`)
	}))
	defer server.Close()
	client := testClient(server.URL)
	client.client.Timeout = 100 * time.Millisecond

	if _, err := client.Get("/version", nil); err != nil {
		t.Fatalf("GET after one timeout: %v", err)
	}
	if gets != 2 {
		t.Fatalf("GET sent %d times, want 2", gets)
	}
	if _, err := client.Write(http.MethodPost, "/nodes/n1/qemu/1/status/start", nil); err == nil {
		t.Fatal("POST that timed out reported success")
	}
	time.Sleep(400 * time.Millisecond)
	if atomic.LoadInt32(&posts) != 1 {
		t.Fatalf("POST sent %d times, want 1", posts)
	}
}

// Review: the task error detail comes from the end of a long task log.
func TestTaskErrorDetailReadsLogTail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"migration aborted"}}`)
		case r.URL.Query().Get("start") == "950":
			_, _ = io.WriteString(w, `{"total":1000,"data":[{"n":999,"t":"ERROR: real reason"},{"n":1000,"t":"TASK ERROR: migration aborted"}]}`)
		default:
			_, _ = io.WriteString(w, `{"total":1000,"data":[{"n":1,"t":"first line"}]}`)
		}
	}))
	defer server.Close()
	err := testClient(server.URL).WaitForTask("n1", "UPID:x", 5)
	if err == nil || !strings.Contains(err.Error(), "real reason") {
		t.Fatalf("error = %v", err)
	}
}

// Review: a fabric with one failing sub-endpoint still shows the others.
func TestSDNFabricStatusKeepsPartialResults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/routes") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"message":"no routes\n"}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()
	data, err := testClient(server.URL).SDNFabricStatus("n1", "f1")
	var partial *PartialError
	if !errors.As(err, &partial) || partial.Failed != 1 {
		t.Fatalf("SDNFabricStatus error = %v, want a PartialError for 1 part", err)
	}
	status := data.(map[string]interface{})
	if _, ok := status["interfaces"].([]interface{}); !ok {
		t.Fatalf("interfaces missing: %v", status)
	}
	if routes, _ := status["routes"].(map[string]interface{}); routes["error"] != "no routes" {
		t.Fatalf("routes = %v", status["routes"])
	}
}

// Review: node network set sends the current settings back (Proxmox VE
// requires "type" and drops the address when it is missing).
func TestNetworkUpdateForm(t *testing.T) {
	form, err := networkUpdateForm(map[string]interface{}{
		"type": "bridge", "cidr": "192.0.2.10/24", "autostart": float64(1), "active": float64(1),
		"bridge_vlan_aware": true, "method": "static",
	}, map[string]string{"vrf": "vrf1"})
	if err != nil {
		t.Fatal(err)
	}
	// Only cidr known: it is sent instead of address/netmask.
	if form["cidr"] != "192.0.2.10/24" || form["type"] != "bridge" || form["autostart"] != "1" ||
		form["bridge_vlan_aware"] != "1" || form["vrf"] != "vrf1" {
		t.Fatalf("form = %v", form)
	}
	for _, key := range []string{"active", "method"} {
		if _, ok := form[key]; ok {
			t.Fatalf("%s sent: %v", key, form)
		}
	}
	if _, err := networkUpdateForm(map[string]interface{}{"address": "192.0.2.1"}, nil); err == nil {
		t.Fatal("missing type accepted")
	}
}

// Review R1: an update would turn DHCP/SLAAC into manual, so it is refused.
func TestNetworkUpdateFormRefusesDHCP(t *testing.T) {
	for _, config := range []map[string]interface{}{
		{"type": "bridge", "method": "dhcp"},
		{"type": "bridge", "method": "static", "address": "192.0.2.1", "method6": "auto"},
	} {
		if _, err := networkUpdateForm(config, map[string]string{"ip-forward": "1"}); err == nil || !strings.Contains(err.Error(), "refuses") {
			t.Errorf("%v: error = %v, want a refusal", config, err)
		}
	}
}

// Redaction: a secret value echoed back in an API error is hidden, both in
// the error and in debug output.
func TestSecretValueNotEchoedInErrors(t *testing.T) {
	const secret = `s3cr"et-Value`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.WriteHeader(http.StatusBadRequest)
		value, _ := json.Marshal("value '" + r.PostForm.Get("password") + "' is invalid")
		_, _ = io.WriteString(w, `{"data":null,"errors":{"password":`+string(value)+`},"message":"Parameter verification failed.\n"}`)
	}))
	defer server.Close()
	var debug bytes.Buffer
	client := testClient(server.URL)
	client.Debug = true
	oldWriter := debugWriter
	debugWriter = &debug
	defer func() { debugWriter = oldWriter }()

	_, err := client.Write(http.MethodPost, "/nodes/n1/qemu", map[string]string{"password": secret, "vmid": "100"})
	if err == nil {
		t.Fatal("expected an error")
	}
	for name, text := range map[string]string{"error": err.Error(), "debug": debug.String()} {
		if strings.Contains(text, "s3cr") {
			t.Errorf("%s contains the secret: %q", name, text)
		}
	}
	if !strings.Contains(err.Error(), "password: value '<redacted>' is invalid") {
		t.Errorf("error = %q", err)
	}
}

// Security review S6: query secrets are scrubbed too, and "otp" is secret
// while "hotplug" is not.
func TestQuerySecretsScrubbedAndOTPKey(t *testing.T) {
	got := string(scrubSecrets([]byte(`{"message":"bad otp 123456"}`), queryValues("/access/x?otp=123456&hotplug=disk")))
	if strings.Contains(got, "123456") {
		t.Errorf("query secret kept: %s", got)
	}
	if !isSensitiveKey("otp") || !isSensitiveKey("TOTP") || isSensitiveKey("hotplug") {
		t.Error("otp/totp/hotplug classification is wrong")
	}
}

// S8: fields that read back differently are reported; fields the API does
// not report are listed as unverified, not as success.
func TestCompareNetworkFields(t *testing.T) {
	after := map[string]interface{}{"address": "192.0.2.10", "mtu": "9000", "autostart": float64(1)}
	mismatch, unverified := compareNetworkFields(after, map[string]string{"address": "192.0.2.10", "mtu": "1500", "autostart": "1", "ip-forward": "1"})
	if len(mismatch) != 1 || !strings.Contains(mismatch[0], "mtu") {
		t.Errorf("mismatch = %v", mismatch)
	}
	if len(unverified) != 1 || unverified[0] != "ip-forward" {
		t.Errorf("unverified = %v", unverified)
	}
}

// S8: the staged diff is read from the "changes" attribute of the list call.
func TestPendingNetworkChanges(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":[],"changes":"+ mtu 9000\n"}`)
	}))
	defer server.Close()
	got, err := testClient(server.URL).PendingNetworkChanges("n1")
	if err != nil || got != "+ mtu 9000\n" {
		t.Fatalf("PendingNetworkChanges = %q, %v", got, err)
	}
}
