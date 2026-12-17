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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListBackupsKeepsOnlyBackupContent(t *testing.T) {
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data": []map[string]interface{}{
				{"volid": "nf:100/vm-100-disk-0.raw", "content": "images"},
				{"volid": "nf:backup/vzdump-qemu-100.vma", "content": "backup"},
			},
		})
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, TokenID: "id", Secret: "secret", client: server.Client()}
	backups, err := client.ListBackups("node1", "nf", "100")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "content=backup") || !strings.Contains(query, "vmid=100") {
		t.Fatalf("query = %s", query)
	}
	if len(backups) != 1 || backups[0]["volid"] != "nf:backup/vzdump-qemu-100.vma" {
		t.Fatalf("backups = %#v", backups)
	}
}

func TestDeleteBackupRefusesDisk(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			t.Errorf("delete was called for %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data": []map[string]interface{}{
				{"volid": "nf:backup/vzdump-qemu-100.vma", "content": "backup"},
			},
		})
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, TokenID: "id", Secret: "secret", client: server.Client()}
	err := client.DeleteBackup("node1", "nf", "nf:100/vm-100-disk-0.raw")
	if err == nil || !strings.Contains(err.Error(), "not a backup archive") {
		t.Fatalf("error = %v", err)
	}
}

func TestDeleteBackupRemovesListedArchive(t *testing.T) {
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted = true
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": nil})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data": []map[string]interface{}{
				{"volid": "nf:backup/vzdump-qemu-100.vma", "content": "backup"},
			},
		})
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, TokenID: "id", Secret: "secret", client: server.Client()}
	if err := client.DeleteBackup("node1", "nf", "nf:backup/vzdump-qemu-100.vma"); err != nil {
		t.Fatal(err)
	}
	if !deleted {
		t.Fatal("archive was not deleted")
	}
}
