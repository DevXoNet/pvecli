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
	"fmt"
	"strconv"
	"strings"
)

// GetVMs returns list of VMs on a node with full config details
func (c *Client) GetVMs(node string) ([]Instance, error) {
	type instanceList struct {
		Data []Instance `json:"data"`
	}
	var out instanceList
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/qemu", node), &out)
	if err != nil {
		return nil, err
	}
	for i := range out.Data {
		out.Data[i].Type = "vm"
		config, err := c.GetVMConfig(node, fmt.Sprintf("%d", out.Data[i].VMID))
		if err == nil {
			if template, ok := config["template"]; ok {
				if tplVal, ok := template.(float64); ok && tplVal == 1 {
					out.Data[i].Template = true
				}
			}
			for key, value := range config {
				if strVal, ok := value.(string); ok {
					if (strings.HasPrefix(key, "ide") || strings.HasPrefix(key, "scsi")) && strings.Contains(strVal, "cloudinit") {
						out.Data[i].CloudInit = true
						break
					}
				}
			}
			out.Data[i].GuestAgent = AgentEnabled(config["agent"])
		}
	}
	return out.Data, nil
}

// GetVMConfig returns configuration for a VM
func (c *Client) GetVMConfig(node, vmid string) (map[string]interface{}, error) {
	type wrap struct {
		Data map[string]interface{} `json:"data"`
	}
	var out wrap
	vmidInt, err := strconv.Atoi(vmid)
	if err != nil {
		return nil, fmt.Errorf("invalid vmid: %s", vmid)
	}
	err = c.doRequest("GET", fmt.Sprintf("/nodes/%s/qemu/%d/config", node, vmidInt), &out)
	return out.Data, err
}

// StartVM starts a VM or container
func (c *Client) StartVM(node string, vmid int, vmType string) error {
	var out struct {
		Data string `json:"data"`
	}
	endpoint := fmt.Sprintf("/nodes/%s/%s/%d/status/start", node, vmType, vmid)
	return c.doRequestWithData("POST", endpoint, nil, &out)
}

// VMAction performs an action on a VM or container (start, stop, etc.).
// kind is "qemu" or "lxc", as returned by FindNodeByVMID.
// It returns the UPID of the task that carries out the action.
func (c *Client) VMAction(node, kind, vmid, action string) (string, error) {
	return c.VMActionForm(node, kind, vmid, action, nil)
}

// VMActionForm performs a guest power action with extra Proxmox form fields.
func (c *Client) VMActionForm(node, kind, vmid, action string, form map[string]string) (string, error) {
	if kind != "qemu" && kind != "lxc" {
		return "", fmt.Errorf("unknown guest type %q", kind)
	}
	var out struct {
		Data string `json:"data"`
	}
	endpoint := fmt.Sprintf("/nodes/%s/%s/%s/status/%s", seg(node), kind, seg(vmid), seg(action))
	if err := c.doRequestWithData("POST", endpoint, form, &out); err != nil {
		return "", err
	}
	return out.Data, nil
}

// FinishPowerAction waits for the task of a power action (unless wait is
// false) and turns a failed task into an error. Proxmox VE accepts the request
// first and reports problems such as "already running" only in the task.
func (c *Client) FinishPowerAction(node, vmid, upid string, wait bool, timeoutSeconds int) error {
	if !wait || upid == "" {
		return nil
	}
	return friendlyTaskError(vmid, c.WaitForTask(node, upid, timeoutSeconds))
}

// friendlyTaskError maps common task failures to the same short messages
// that synchronous API errors get.
func friendlyTaskError(vmid string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "already running"):
		return &FriendlyError{Msg: fmt.Sprintf("instance %s is already running", vmid)}
	case strings.HasSuffix(strings.TrimSpace(msg), " not running"):
		return &FriendlyError{Msg: fmt.Sprintf("instance %s is not running", vmid)}
	}
	return err
}

// SuspendVM suspends a VM
func (c *Client) SuspendVM(node, vmid string) (string, error) {
	return c.VMAction(node, "qemu", vmid, "suspend")
}

// ResumeVM resumes a suspended VM
func (c *Client) ResumeVM(node, vmid string) (string, error) {
	return c.ResumeVMForm(node, vmid, nil)
}

// ResumeVMForm resumes a VM and can override sync-time-on-resume.
func (c *Client) ResumeVMForm(node, vmid string, form map[string]string) (string, error) {
	return c.VMActionForm(node, "qemu", vmid, "resume", form)
}

// CreateTemplate converts a VM to a template
func (c *Client) CreateTemplate(node, vmid string) error {
	var out struct {
		Data string `json:"data"`
	}
	return c.doRequestWithData("POST", fmt.Sprintf("/nodes/%s/qemu/%s/template", node, vmid), nil, &out)
}

// ResizeDisk resizes a VM disk
func (c *Client) ResizeDisk(node, vmid, disk, size string) error {
	data := map[string]string{
		"disk": disk,
		"size": size,
	}
	return c.doRequestWithData("PUT", fmt.Sprintf("/nodes/%s/qemu/%s/resize", node, vmid), data, nil)
}

// CloneVM clones a VM or container
func (c *Client) CloneVM(node string, vmid int, vmType string, params CloneParams) (string, error) {
	data := map[string]string{
		"newid": fmt.Sprintf("%d", params.NewID),
	}
	if params.Name != "" {
		data["name"] = params.Name
	}
	if params.Description != "" {
		data["description"] = params.Description
	}
	if params.Pool != "" {
		data["pool"] = params.Pool
	}
	if params.Storage != "" {
		data["storage"] = params.Storage
	}
	if params.Full {
		data["full"] = "1"
	}
	var out struct {
		Data string `json:"data"`
	}
	endpoint := fmt.Sprintf("/nodes/%s/%s/%d/clone", node, vmType, vmid)
	err := c.doRequestWithData("POST", endpoint, data, &out)
	return out.Data, err
}

// GetVMAgentNetworkInterfaces gets network interfaces from VM guest agent
func (c *Client) GetVMAgentNetworkInterfaces(node, vmid string) ([]map[string]interface{}, error) {
	type wrap struct {
		Data struct {
			Result []map[string]interface{} `json:"result"`
		} `json:"data"`
	}
	var out wrap
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/qemu/%s/agent/network-get-interfaces", node, vmid), &out)
	return out.Data.Result, err
}

// GetVMIPFromAgent gets IP address from VM guest agent
func (c *Client) GetVMIPFromAgent(node, vmid string) (string, error) {
	interfaces, err := c.GetVMAgentNetworkInterfaces(node, vmid)
	if err != nil {
		return "", err
	}
	for _, iface := range interfaces {
		if name, ok := iface["name"].(string); ok && name != "lo" {
			if ipAddresses, ok := iface["ip-addresses"].([]interface{}); ok {
				for _, ipAddr := range ipAddresses {
					if ipMap, ok := ipAddr.(map[string]interface{}); ok {
						if ipType, ok := ipMap["ip-address-type"].(string); ok && ipType == "ipv4" {
							if ip, ok := ipMap["ip-address"].(string); ok {
								return ip, nil
							}
						}
					}
				}
			}
		}
	}
	return "", fmt.Errorf("no IP address found")
}

// AgentEnabled reads the VM option "agent", whose format is
// "[enabled=]<1|0>[,fstrim_cloned_disks=<1|0>][,freeze-fs-on-backup=<1|0>][,type=<virtio|isa>]":
// the first field may be the bare value of the default key "enabled", and the
// other fields do not matter. A missing option means disabled.
func AgentEnabled(value interface{}) bool {
	switch v := value.(type) {
	case float64:
		return v == 1
	case bool:
		return v
	case string:
		for i, field := range strings.Split(v, ",") {
			field = strings.TrimSpace(field)
			key, val, hasKey := strings.Cut(field, "=")
			if !hasKey {
				if i == 0 {
					return pveBool(key)
				}
				continue
			}
			if key == "enabled" {
				return pveBool(val)
			}
		}
	}
	return false
}

// pveBool parses a Proxmox VE boolean (1/0, yes/no, on/off, true/false).
func pveBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "yes", "on", "true":
		return true
	}
	return false
}
