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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// AgentPing pings the QEMU guest agent
func (c *Client) AgentPing(node, vmid string) error {
	return c.doRequest("POST", fmt.Sprintf("/nodes/%s/qemu/%s/agent/ping", seg(node), seg(vmid)), nil)
}

// AgentGetNetworkInterfaces gets network interfaces from guest agent
func (c *Client) AgentGetNetworkInterfaces(node, vmid string) ([]GuestAgentNetworkInterface, error) {
	type wrap struct {
		Data struct {
			Result []GuestAgentNetworkInterface `json:"result"`
		} `json:"data"`
	}
	var out wrap
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/qemu/%s/agent/network-get-interfaces", seg(node), seg(vmid)), &out)
	return out.Data.Result, err
}

// AgentGetOSInfo gets OS information from guest agent
func (c *Client) AgentGetOSInfo(node, vmid string) (*GuestAgentOSInfo, error) {
	type wrap struct {
		Data struct {
			Result GuestAgentOSInfo `json:"result"`
		} `json:"data"`
	}
	var out wrap
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/qemu/%s/agent/get-osinfo", seg(node), seg(vmid)), &out)
	return &out.Data.Result, err
}

// AgentExec executes a command in the guest via agent.
// The command is the program followed by its arguments. It is not a shell line.
func (c *Client) AgentExec(node, vmid string, command []string) (*GuestAgentExecResult, error) {
	if c.initErr != nil {
		return nil, c.initErr
	}
	if len(command) == 0 {
		return nil, fmt.Errorf("guest command is empty")
	}
	// A JSON array in one form field makes this API drop the connection.
	// Repeated command fields are one argv element each.
	form := url.Values{}
	for _, part := range command {
		form.Add("command", part)
	}
	path := fmt.Sprintf("/nodes/%s/qemu/%s/agent/exec", seg(node), seg(vmid))
	req, err := http.NewRequest(http.MethodPost, c.BaseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", fmt.Sprintf("PVEAPIToken=%s=%s", c.TokenID, c.Secret))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == 596 {
			// pveproxy answers 596 when the guest agent did not reply in time,
			// e.g. because the command could not be started in the guest.
			return nil, fmt.Errorf("guest agent did not run the command (HTTP %s); check that the program exists in the guest", resp.Status)
		}
		return nil, apiError(resp.Status, "POST", path, body)
	}
	var out struct {
		Data struct {
			PID int `json:"pid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode guest exec response: %w", err)
	}

	for i := 0; i < 30; i++ {
		status, err := c.Get(fmt.Sprintf("/nodes/%s/qemu/%s/agent/exec-status", seg(node), seg(vmid)), map[string]string{
			"pid": strconv.Itoa(out.Data.PID),
		})
		if err != nil {
			return nil, err
		}
		result := execStatus(status)
		result.PID = out.Data.PID
		if result.Exited {
			return result, nil
		}
		time.Sleep(1 * time.Second)
	}
	return nil, fmt.Errorf("command execution timeout")
}

func execStatus(data interface{}) *GuestAgentExecResult {
	object, _ := data.(map[string]interface{})
	outData, _ := object["out-data"].(string)
	errData, _ := object["err-data"].(string)
	return &GuestAgentExecResult{
		OutData:  outData,
		ErrData:  errData,
		Exited:   jsonBool(object["exited"]),
		ExitCode: jsonInt(object["exitcode"]),
		Signal:   jsonInt(object["signal"]),
	}
}

func jsonBool(value interface{}) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed != 0
	case string:
		return typed == "1" || typed == "true"
	default:
		return false
	}
}

func jsonInt(value interface{}) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	default:
		return 0
	}
}

// AgentGetFSInfo gets filesystem information from guest agent
func (c *Client) AgentGetFSInfo(node, vmid string) ([]GuestAgentFSInfo, error) {
	type wrap struct {
		Data struct {
			Result []GuestAgentFSInfo `json:"result"`
		} `json:"data"`
	}
	var out wrap
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/qemu/%s/agent/get-fsinfo", seg(node), seg(vmid)), &out)
	return out.Data.Result, err
}
