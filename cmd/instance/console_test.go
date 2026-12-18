package instance

import (
	"net/url"
	"strings"
	"testing"
)

// M4: the console URL lives at the web root, not under /api2/json, and LXC
// guests use the lxc console.
func TestNoVNCURL(t *testing.T) {
	tests := []struct {
		name, apiURL, kind, wantBase, wantConsole string
	}{
		{"api path stripped", "https://pve.example.com:8006/api2/json", "qemu", "https://pve.example.com:8006/", "kvm"},
		{"trailing slash", "https://pve.example.com:8006/api2/json/", "lxc", "https://pve.example.com:8006/", "lxc"},
		{"node fallback", "", "qemu", "https://10.0.0.5:8006/", "kvm"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := noVNCURL(tt.apiURL, "10.0.0.5", "pve1", "100", tt.kind)
			parsed, err := url.Parse(got)
			if err != nil {
				t.Fatal(err)
			}
			if base := parsed.Scheme + "://" + parsed.Host + parsed.Path; base != tt.wantBase {
				t.Fatalf("base = %s, want %s (url %s)", base, tt.wantBase, got)
			}
			q := parsed.Query()
			if q.Get("console") != tt.wantConsole || q.Get("vmid") != "100" || q.Get("node") != "pve1" || q.Get("novnc") != "1" {
				t.Fatalf("query = %v", q)
			}
		})
	}
}

// L7: the VMID goes into a remote command, so only plain digits are accepted.
func TestIsDigits(t *testing.T) {
	for _, ok := range []string{"100", "0", "999999"} {
		if !isDigits(ok) {
			t.Errorf("isDigits(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "-5", "+5", "1 2", "100;id", "1e3"} {
		if isDigits(bad) {
			t.Errorf("isDigits(%q) = true", bad)
		}
	}
}

// P11: ssh is always told to check host keys strictly, or with the opt-in
// to accept new (never changed) keys; the user's laxer ssh config does not apply.
func TestHostKeyOptions(t *testing.T) {
	if got := strings.Join(hostKeyOptions(false), " "); got != "-o StrictHostKeyChecking=yes" {
		t.Errorf("default = %q", got)
	}
	if got := strings.Join(hostKeyOptions(true), " "); got != "-o StrictHostKeyChecking=accept-new" {
		t.Errorf("accept-new = %q", got)
	}
}

func TestWithOptionsInsertsBeforeDestination(t *testing.T) {
	got := withOptions([]string{"ssh", "-p", "22", "--", "root@h"}, []string{"-o", "StrictHostKeyChecking=yes"})
	want := []string{"ssh", "-o", "StrictHostKeyChecking=yes", "-p", "22", "--", "root@h"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// QA Q21: snapshot list hides "current" and orders by time.
func TestSnapshotRows(t *testing.T) {
	rows := snapshotRows([]interface{}{
		map[string]interface{}{"name": "current", "parent": "b"},
		map[string]interface{}{"name": "b", "snaptime": float64(200), "parent": "a"},
		map[string]interface{}{"name": "a", "snaptime": float64(100), "vmstate": float64(1)},
	})
	if len(rows) != 2 || rows[0]["name"] != "a" || rows[1]["name"] != "b" || rows[0]["vmstate"] != true {
		t.Fatalf("rows = %v", rows)
	}
}

// QA Q37: a TCP VNC port exists only with explicit "-vnc host:display" args.
func TestVNCPortFromArgs(t *testing.T) {
	cases := map[string]int{
		"-vnc 0.0.0.0:77":               5977,
		"-cpu host -vnc :1,password=on": 5901,
		"":                              0,
		"-vnc unix:/run/x.vnc":          0,
		"-vnc 0.0.0.0:abc":              0,
	}
	for args, want := range cases {
		got, ok := vncPortFromArgs(args)
		if got != want || ok != (want != 0) {
			t.Errorf("vncPortFromArgs(%q) = %d, %v; want %d", args, got, ok, want)
		}
	}
}
