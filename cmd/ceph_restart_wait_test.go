package cmd

import (
	"io"
	"os"
	"strings"
	"testing"
)

// taskStatusReads counts the task status polls of the last run.
func (m *mockPVE) taskStatusReads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.requests {
		if r.Method == "GET" && strings.Contains(r.Path, "/tasks/") && strings.HasSuffix(r.Path, "/status") {
			n++
		}
	}
	return n
}

func (m *mockPVE) setTaskExit(status string) {
	m.mu.Lock()
	m.taskExit = status
	m.mu.Unlock()
}

// L4: a real ceph restart waits for its task and reports a failed task as an
// error; --no-wait returns at once.
func TestCephRestartWaitsForTask(t *testing.T) {
	writes, err := run(t, "ceph", "restart", "--node", "n1", "--yes", "-o", "json")
	if err != nil || len(writes) != 1 {
		t.Fatalf("restart: writes %v, err %v", writes, err)
	}
	if mock.taskStatusReads() == 0 {
		t.Error("restart did not wait for its task")
	}

	writes, err = run(t, "ceph", "restart", "--service", "mgr", "--yes", "--no-wait", "-o", "json")
	if err != nil || len(writes) != 1 {
		t.Fatalf("--no-wait: writes %v, err %v", writes, err)
	}
	if n := mock.taskStatusReads(); n != 0 {
		t.Errorf("--no-wait read the task status %d times", n)
	}

	mock.setTaskExit("command 'systemctl restart ceph-osd@1' failed")
	t.Cleanup(func() { mock.setTaskExit("") })
	_, err = run(t, "ceph", "restart", "--node", "n1", "--yes", "-o", "json")
	if err == nil || !strings.Contains(err.Error(), "task failed") {
		t.Errorf("failed task: err = %v, want task failed", err)
	}

	writes, err = run(t, "ceph", "restart", "--node", "n1", "--yes", "--timeout", "0", "-o", "json")
	if err == nil || len(writes) != 0 {
		t.Errorf("--timeout 0: writes %v, err %v", writes, err)
	}
}

func (m *mockPVE) setCephStatus(status string) {
	m.mu.Lock()
	m.cephStatus = status
	m.mu.Unlock()
}

func (m *mockPVE) readsOf(path string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.requests {
		if r.Method == "GET" && r.Path == path {
			n++
		}
	}
	return n
}

// L8: after a finished OSD restart pvecli warns about a per-OSD noout that
// Proxmox VE left behind, limited to the node's OSDs with --node; it does not
// check while the task may still run, nor for other daemon types.
func TestCephRestartWarnsAboutLeftoverNoout(t *testing.T) {
	// The mock metadata has osd.0 and osd.1 on n1 and osd.2 on n2.
	mock.setCephStatus(`{"health":{"status":"HEALTH_WARN","checks":{"OSD_FLAGS":{"severity":"HEALTH_WARN",` +
		`"summary":{"message":"2 OSDs or CRUSH {nodes, device-classes} have {NOUP,NODOWN,NOIN,NOOUT} flags set"},` +
		`"detail":[{"message":"osd.1 has flags noout"},{"message":"osd.2 has flags noout"}]}}}}`)
	t.Cleanup(func() { mock.setCephStatus("") })

	var err error
	stderr := captureStderr(t, func() {
		out := captureStdout(t, func() {
			_, err = run(t, "ceph", "restart", "--node", "n1", "--resume", "--yes", "-o", "json")
		})
		if !strings.Contains(out, `"noout_left": [`) || !strings.Contains(out, `"osd.1"`) || strings.Contains(out, `"osd.2"`) {
			t.Errorf("--node n1 output:\n%s", out)
		}
	})
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if !strings.Contains(stderr, "osd.1 still has the 'noout' flag") || !strings.Contains(stderr, "refuses the next OSD restart") ||
		!strings.Contains(stderr, "ceph osd rm-noout osd.1\n") {
		t.Errorf("warning:\n%s", stderr)
	}

	stderr = captureStderr(t, func() {
		captureStdout(t, func() {
			_, err = run(t, "ceph", "restart", "--service", "osd", "--yes", "-o", "json")
		})
	})
	if err != nil || !strings.Contains(stderr, "ceph osd rm-noout osd.1 osd.2") {
		t.Errorf("cluster-wide: err %v, warning:\n%s", err, stderr)
	}

	// A failed task can leave the flag too (L6): still checked, still an error.
	mock.setTaskExit("received SIGTERM, aborting bulk-restart")
	stderr = captureStderr(t, func() {
		captureStdout(t, func() {
			_, err = run(t, "ceph", "restart", "--node", "n1", "--yes", "-o", "json")
		})
	})
	mock.setTaskExit("")
	if err == nil || !strings.Contains(err.Error(), "SIGTERM") || !strings.Contains(stderr, "rm-noout osd.1") {
		t.Errorf("failed task: err %v, warning:\n%s", err, stderr)
	}

	for _, args := range [][]string{
		{"ceph", "restart", "--node", "n1", "--yes", "--no-wait"},
		{"ceph", "restart", "--service", "mgr", "--yes"},
		{"ceph", "restart", "--node", "n1", "--dry-run"},
	} {
		captureStdout(t, func() {
			if _, err := run(t, append(args, "-o", "json")...); err != nil {
				t.Errorf("%v: %v", args, err)
			}
		})
		if n := mock.readsOf("/cluster/ceph/status"); n != 0 {
			t.Errorf("%v: read the Ceph status %d times", args, n)
		}
	}
}

// Without OSD_FLAGS nothing is reported.
func TestCephRestartNoWarningWhenClean(t *testing.T) {
	mock.setCephStatus(`{"health":{"status":"HEALTH_OK","checks":{}}}`)
	t.Cleanup(func() { mock.setCephStatus("") })
	var err error
	stderr := captureStderr(t, func() {
		out := captureStdout(t, func() {
			_, err = run(t, "ceph", "restart", "--node", "n1", "--yes", "-o", "json")
		})
		if strings.Contains(out, "noout_left") {
			t.Errorf("output:\n%s", out)
		}
	})
	if err != nil || strings.Contains(stderr, "noout") || mock.readsOf("/cluster/ceph/status") != 1 {
		t.Errorf("err %v, status reads %d, stderr:\n%s", err, mock.readsOf("/cluster/ceph/status"), stderr)
	}
}

// captureStderr returns what fn writes to stderr.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = writer
	done := make(chan string)
	go func() {
		data, _ := io.ReadAll(reader)
		done <- string(data)
	}()
	defer func() { os.Stderr = old }()
	fn()
	_ = writer.Close()
	os.Stderr = old
	return <-done
}

func (m *mockPVE) setCephOSDTree(tree string) {
	m.mu.Lock()
	m.cephOSDTree = tree
	m.mu.Unlock()
}

// L11: after a failed OSD restart task pvecli names the OSDs in scope that
// are down, with the commands to start them; not after a successful task.
func TestCephRestartReportsDownOSDsAfterFailure(t *testing.T) {
	mock.setCephOSDTree(`{"root":{"children":[{"type":"root","name":"default","children":[` +
		`{"type":"host","name":"n1","children":[{"type":"osd","name":"osd.1","host":"n1","status":"down"},{"type":"osd","name":"osd.0","host":"n1","status":"up"}]},` +
		`{"type":"host","name":"n2","children":[{"type":"osd","name":"osd.2","host":"n2","status":"down"}]}]}]}}`)
	mock.setCephStatus(`{"health":{"status":"HEALTH_OK","checks":{}}}`)
	t.Cleanup(func() { mock.setCephOSDTree(""); mock.setCephStatus(""); mock.setTaskExit("") })

	mock.setTaskExit("command '/bin/systemctl restart ceph-osd@1' failed: exit code 1")
	var err error
	stderr := captureStderr(t, func() {
		captureStdout(t, func() {
			_, err = run(t, "ceph", "restart", "--node", "n1", "--yes", "-o", "json")
		})
	})
	if err == nil || !strings.Contains(err.Error(), "ceph-osd@1") {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(stderr, "osd.1 is down after the failed restart") ||
		!strings.Contains(stderr, "on node n1") ||
		!strings.Contains(stderr, "systemctl reset-failed ceph-osd@1 && systemctl start ceph-osd@1") ||
		strings.Contains(stderr, "osd.2") || strings.Contains(stderr, "osd.0 is down") {
		t.Errorf("--node n1 warning:\n%s", stderr)
	}

	stderr = captureStderr(t, func() {
		captureStdout(t, func() {
			_, _ = run(t, "ceph", "restart", "--service", "osd", "--yes", "-o", "json")
		})
	})
	if !strings.Contains(stderr, "osd.1 is down") || !strings.Contains(stderr, "osd.2 is down") || !strings.Contains(stderr, "on node n2") {
		t.Errorf("cluster-wide warning:\n%s", stderr)
	}

	mock.setTaskExit("")
	captureStderr(t, func() {
		captureStdout(t, func() {
			if _, err := run(t, "ceph", "restart", "--node", "n1", "--yes", "-o", "json"); err != nil {
				t.Errorf("successful task: %v", err)
			}
		})
	})
	if n := mock.readsOf("/nodes/n1/ceph/osd"); n != 0 {
		t.Errorf("successful task read the OSD tree %d times", n)
	}
}
