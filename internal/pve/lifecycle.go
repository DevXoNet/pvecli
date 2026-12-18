// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package pve

import (
	"net/http"
	"net/url"
)

// DestroyVM deletes a VM with everything that belongs to it:
// DELETE /nodes/{node}/qemu/{vmid} with purge=1 (removes the VMID from backup
// jobs, replication jobs and HA) and destroy-unreferenced-disks=1 (also
// destroys disks with this VMID on enabled storages that the config no
// longer references). Backup archives are not touched. The parameters go in
// the query string, as for every DELETE. It returns the UPID of the task.
func (c *Client) DestroyVM(node, vmid string) (string, error) {
	query := url.Values{}
	query.Set("purge", "1")
	query.Set("destroy-unreferenced-disks", "1")
	var out struct {
		Data string `json:"data"`
	}
	path := "/nodes/" + seg(node) + "/qemu/" + seg(vmid) + "?" + query.Encode()
	if err := c.doRequest(http.MethodDelete, path, &out); err != nil {
		return "", err
	}
	return out.Data, nil
}

// CreateContainer creates a container: POST /nodes/{node}/lxc. form holds
// the API parameters (vmid, ostemplate, ...). It returns the UPID of the task.
func (c *Client) CreateContainer(node string, form map[string]string) (string, error) {
	var out struct {
		Data string `json:"data"`
	}
	if err := c.doRequestWithData(http.MethodPost, "/nodes/"+seg(node)+"/lxc", form, &out); err != nil {
		return "", err
	}
	return out.Data, nil
}
