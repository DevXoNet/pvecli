package pve

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Lab finding L2: "WARNINGS: n" means the task finished; it was reported as a failure.
func TestWaitForTaskAcceptsWarnings(t *testing.T) {
	shortPolling(t)
	var warned bytes.Buffer
	old := WarningWriter
	WarningWriter = &warned
	t.Cleanup(func() { WarningWriter = old })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"WARNINGS: 1"}}`)
		default: // task log, as Proxmox VE 9.3.1 wrote it for a privileged container
			_, _ = io.WriteString(w, `{"total":3,"data":[{"n":1,"t":"extracting archive"},`+
				`{"n":2,"t":"WARN: Systemd 257 detected. You may need to enable nesting."},{"n":3,"t":"TASK WARNINGS: 1"}]}`)
		}
	}))
	defer server.Close()

	if err := testClient(server.URL).WaitForTask("n1", "UPID:x", 5); err != nil {
		t.Fatalf("WaitForTask() = %v, want success", err)
	}
	out := warned.String()
	if !strings.Contains(out, "finished with WARNINGS: 1") || !strings.Contains(out, "Systemd 257 detected") || strings.Contains(out, "TASK WARNINGS") {
		t.Fatalf("warning output = %q", out)
	}
}

func TestIsTaskWarnings(t *testing.T) {
	for status, want := range map[string]bool{"WARNINGS: 1": true, "WARNINGS: 12": true, "OK": false, "disk full": false, "": false} {
		if got := IsTaskWarnings(status); got != want {
			t.Errorf("IsTaskWarnings(%q) = %v", status, got)
		}
	}
}
