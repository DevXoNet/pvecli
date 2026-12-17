// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package pve

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestFormatNextIDAndTokenPolicy(t *testing.T) {
	lower, upper := 200, 5000
	unique, enforce := true, true
	if got, want := FormatNextID(&lower, &upper, &unique, &enforce), "lower=200,upper=5000,unique=1,enforce=1"; got != want {
		t.Fatalf("FormatNextID() = %q, want %q", got, want)
	}
	if FormatNextID(nil, nil, nil, nil) != "" {
		t.Fatal("empty next-id should stay empty")
	}
	lifetime := 86400
	require := true
	if got, want := FormatTokenPolicy(&lifetime, &require, nil, nil, nil, nil), "max-lifetime=86400,require-expiry=1"; got != want {
		t.Fatalf("FormatTokenPolicy() = %q, want %q", got, want)
	}
	if got, want := EncodeConsentText("hello"), "aGVsbG8="; got != want {
		t.Fatalf("EncodeConsentText() = %q, want %q", got, want)
	}
}

func TestProxmox93APICalls(t *testing.T) {
	var gotMethod, gotPath, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.RequestURI()
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		_, _ = io.WriteString(w, `{"data":"UPID:node:1"}`)
	}))
	defer server.Close()
	client := testClient(server.URL)

	checks := []struct {
		name   string
		method string
		path   string
		body   string
		call   func() error
	}{
		{"san", http.MethodGet, "/cluster/san/status", "", func() error { _, err := client.SANStatus(); return err }},
		{"nvme-scan", http.MethodGet, "/nodes/node1/scan/nvmeof?portal=10.0.0.1", "", func() error {
			_, err := client.ScanNVMeoF("node1", "10.0.0.1")
			return err
		}},
		{"multipath", http.MethodPost, "/cluster/multipath/wwid", "wwid=3600", func() error {
			_, err := client.AddMultipathWWID(map[string]string{"wwid": "3600"})
			return err
		}},
		{"maintenance", http.MethodPut, "/nodes/node1/maintenance", "maintenance-mode=enable", func() error {
			_, err := client.SetNodeMaintenance("node1", "enable")
			return err
		}},
		{"ha-rule", http.MethodPost, "/cluster/ha/rules", "affinity=negative", func() error {
			_, err := client.CreateHARule(map[string]string{"affinity": "negative", "type": "node-affinity"})
			return err
		}},
		{"zone", http.MethodPost, "/cluster/sdn/zones", "dedicated-vrf=1", func() error {
			_, err := client.CreateSDNZone(map[string]string{"zone": "simple1", "type": "simple", "dedicated-vrf": "1"})
			return err
		}},
		{"neighbors", http.MethodGet, "/nodes/node1/sdn/fabrics/wg1/neighbors", "", func() error {
			_, err := client.SDNFabricNeighbors("node1", "wg1")
			return err
		}},
		{"matcher", http.MethodPost, "/cluster/notifications/matchers", "expression=", func() error {
			_, err := client.CreateNotificationMatcher(map[string]string{"name": "ops", "expression": `{"op":"and"}`})
			return err
		}},
		{"journal", http.MethodGet, "/nodes/node1/journal?structured=1", "", func() error {
			_, err := client.NodeJournal("node1", map[string]string{"structured": "1"})
			return err
		}},
		{"access-log", http.MethodGet, "/nodes/node1/access-log", "", func() error {
			_, err := client.NodeAccessLog("node1", nil)
			return err
		}},
		{"apt", http.MethodGet, "/nodes/node1/apt/history", "", func() error {
			_, err := client.NodeAPTHistory("node1", nil)
			return err
		}},
		{"firewall", http.MethodPut, "/nodes/node1/firewall/options", "nftables=1", func() error {
			_, err := client.SetNodeFirewallOptions("node1", map[string]string{"nftables": "1"})
			return err
		}},
		{"replication", http.MethodPost, "/cluster/replication", "skip-freeze-fs=1", func() error {
			_, err := client.CreateReplicationJob(map[string]string{"id": "100-0", "skip-freeze-fs": "1"})
			return err
		}},
		{"storage", http.MethodPost, "/storage", "snapshot-as-volume-chain=1", func() error {
			_, err := client.CreateStorage(map[string]string{"storage": "san", "type": "lvm", "snapshot-as-volume-chain": "1"})
			return err
		}},
		{"ceph-flag", http.MethodPut, "/cluster/ceph/flags/noautoscale", "value=1", func() error {
			_, err := client.SetCephFlag("noautoscale", true)
			return err
		}},
		{"restore", http.MethodPost, "/nodes/node1/qemu", "allow-identity-mismatch=1", func() error {
			_, err := client.RestoreGuest("node1", "qemu", map[string]string{"vmid": "100", "allow-identity-mismatch": "1"})
			return err
		}},
		{"backup", http.MethodPost, "/nodes/node1/vzdump", "notification-mode=none", func() error {
			_, err := client.CreateBackup("node1", map[string]string{"vmid": "100", "notification-mode": "none"})
			return err
		}},
		{"migrate", http.MethodPost, "/nodes/node1/qemu/100/migrate", "with-conntrack-state=1", func() error {
			_, err := client.Migrate("node1", 100, "qemu", MigrateOptions{Target: "node2", SkipConfigCheck: true, WithConntrackState: true})
			return err
		}},
		{"ha-migrate", http.MethodPost, "/cluster/ha/resources/vm:100/migrate", "with-conntrack-state=1", func() error {
			_, err := client.MigrateHAResource("vm:100", map[string]string{"node": "node2", "with-conntrack-state": "1"})
			return err
		}},
	}

	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			gotMethod, gotPath, gotBody = "", "", ""
			if err := check.call(); err != nil {
				t.Fatal(err)
			}
			if gotMethod != check.method {
				t.Fatalf("method = %s, want %s", gotMethod, check.method)
			}
			if !strings.HasPrefix(gotPath, check.path) && gotPath != check.path {
				t.Fatalf("path = %s, want prefix %s", gotPath, check.path)
			}
			if check.body != "" && !strings.Contains(gotBody, check.body) {
				t.Fatalf("body = %s, want it to contain %s", gotBody, check.body)
			}
		})
	}

	if _, err := url.ParseQuery(gotBody); err != nil {
		t.Fatal(err)
	}
}
