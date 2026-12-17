// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package pve

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentExecRepeatsCommandFields(t *testing.T) {
	var posted string
	var statusMethod string
	var statusLen int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/exec-status") {
			statusMethod = r.Method
			body, _ := io.ReadAll(r.Body)
			statusLen = len(body)
			if r.URL.Query().Get("pid") != "7" {
				t.Errorf("pid query = %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"data": map[string]interface{}{"exited": true, "exitcode": 0, "out-data": "pvecli-ok\n"},
			})
			return
		}
		body, _ := io.ReadAll(r.Body)
		posted = string(body)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": map[string]interface{}{"pid": 7}})
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, TokenID: "id", Secret: "secret", client: server.Client()}
	result, err := client.AgentExec("node1", "1997", []string{"/usr/bin/echo", "pvecli-ok"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(posted, "%5B") || strings.Contains(posted, "[") {
		t.Fatalf("command was sent as one JSON array: %s", posted)
	}
	if !strings.Contains(posted, "command=%2Fusr%2Fbin%2Fecho") || !strings.Contains(posted, "command=pvecli-ok") {
		t.Fatalf("posted form = %s", posted)
	}
	if statusMethod != http.MethodGet || statusLen != 0 {
		t.Fatalf("exec-status %s body %d bytes", statusMethod, statusLen)
	}
	if result.PID != 7 || result.OutData != "pvecli-ok\n" || result.ExitCode != 0 || !result.Exited {
		t.Fatalf("result = %+v", result)
	}
}
