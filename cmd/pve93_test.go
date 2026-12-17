// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package cmd

import "testing"

func TestProxmox93Commands(t *testing.T) {
	required := [][]string{
		{"san", "status"},
		{"san", "luns"},
		{"san", "iscsi"},
		{"san", "nvmeof", "scan"},
		{"san", "nvmeof", "controllers"},
		{"san", "multipath", "add"},
		{"ha", "rules", "create"},
		{"ha", "maintenance"},
		{"ha", "migrate"},
		{"sdn", "zones", "create"},
		{"sdn", "fabrics", "neighbors"},
		{"sdn", "apply"},
		{"notify", "matchers", "create"},
		{"node", "journal"},
		{"node", "access-log"},
		{"node", "apt-history"},
		{"node", "network", "set"},
		{"node", "firewall", "set"},
		{"replication", "create"},
		{"pool", "vnet"},
		{"access", "tokens"},
		{"guest", "identity"},
		{"guest", "restore"},
		{"guest", "config"},
		{"storage", "add"},
		{"storage", "set"},
		{"ceph", "flag"},
		{"ceph", "restart"},
		{"ceph", "releases"},
		{"cluster", "options", "set"},
		{"cluster", "nextid"},
		{"backup", "create"},
		{"agent", "time"},
		{"lxc", "template"},
		{"lxc", "resize"},
		{"snapshot", "rollback"},
		{"vm", "migrate"},
	}
	for _, path := range required {
		cmd, _, err := rootCmd.Find(path)
		if err != nil || cmd == nil || cmd.Name() != path[len(path)-1] {
			t.Fatalf("missing command %v (%v)", path, err)
		}
	}
	migrate, _, err := rootCmd.Find([]string{"vm", "migrate"})
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"skip-config-check", "with-conntrack-state"} {
		if migrate.Flags().Lookup(flag) == nil {
			t.Fatalf("migrate is missing --%s", flag)
		}
	}
}
