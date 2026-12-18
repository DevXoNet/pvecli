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
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// GetNodes returns list of all nodes in the cluster
func (c *Client) GetNodes() ([]Node, error) {
	type nodeList struct {
		Data []Node `json:"data"`
	}
	var out nodeList
	err := c.doRequest("GET", "/nodes", &out)
	if err != nil {
		return nil, err
	}

	// Get IP addresses from cluster status
	clusterStatus, err := c.GetClusterStatus()
	if err == nil && clusterStatus != nil {
		nodeIPMap := make(map[string]string)
		for _, item := range clusterStatus {
			if itemMap, ok := item.(map[string]interface{}); ok {
				if itemMap["type"] == "node" {
					nodeName, _ := itemMap["name"].(string)
					nodeIP, _ := itemMap["ip"].(string)
					// The address is used as an SSH target; ignore anything
					// that is not a literal IP address.
					if nodeName != "" && net.ParseIP(nodeIP) != nil {
						nodeIPMap[nodeName] = nodeIP
					}
				}
			}
		}

		for i := range out.Data {
			if ip, ok := nodeIPMap[out.Data[i].Node]; ok {
				out.Data[i].IP = ip
			}
		}
	}

	// /nodes has no defined order; sort so the implicit "first online node"
	// is the same on every call.
	sort.Slice(out.Data, func(i, j int) bool { return out.Data[i].Node < out.Data[j].Node })

	return out.Data, nil
}

// GetNodeStatus returns status information for a specific node
func (c *Client) GetNodeStatus(node string) (map[string]interface{}, error) {
	type wrap struct {
		Data map[string]interface{} `json:"data"`
	}
	var out wrap
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/status", node), &out)
	return out.Data, err
}

// GetStorages returns storage information for a node
func (c *Client) GetStorages(node string) ([]interface{}, error) {
	type wrap struct {
		Data []interface{} `json:"data"`
	}
	var out wrap
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/storage", node), &out)
	return out.Data, err
}

// GetTasks returns list of tasks for a node
func (c *Client) GetTasks(node string, limit int) ([]map[string]interface{}, error) {
	type wrap struct {
		Data []map[string]interface{} `json:"data"`
	}
	var out wrap
	path := fmt.Sprintf("/nodes/%s/tasks", node)
	if limit > 0 {
		path = fmt.Sprintf("%s?limit=%d", path, limit)
	}
	err := c.doRequest("GET", path, &out)
	return out.Data, err
}

// GetTaskStatus returns status of a specific task
func (c *Client) GetTaskStatus(node, upid string) (map[string]interface{}, error) {
	type wrap struct {
		Data map[string]interface{} `json:"data"`
	}
	var out wrap
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/tasks/%s/status", node, upid), &out)
	return out.Data, err
}

// GetTaskLog returns log lines for a specific task
func (c *Client) GetTaskLog(node, upid string, lines int) ([]string, error) {
	type logEntry struct {
		N int    `json:"n"`
		T string `json:"t"`
	}
	type wrap struct {
		Data []logEntry `json:"data"`
	}
	var out wrap
	path := fmt.Sprintf("/nodes/%s/tasks/%s/log", node, upid)
	if lines > 0 {
		path = fmt.Sprintf("%s?limit=%d", path, lines)
	}
	err := c.doRequest("GET", path, &out)
	if err != nil {
		return nil, err
	}
	var logLines []string
	for _, entry := range out.Data {
		logLines = append(logLines, entry.T)
	}
	return logLines, nil
}

// taskErrorDetail returns the last ERROR line of a task log when it says more
// than the exit status, e.g. "lxc live migration is currently not implemented"
// for the status "migration aborted". It is best effort.
func (c *Client) taskErrorDetail(node, upid, exitStatus string) string {
	lines := c.taskLogTailLines(node, upid)
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		index := strings.Index(line, "ERROR:")
		if index < 0 || strings.HasPrefix(line, "TASK ERROR:") {
			continue
		}
		detail := strings.TrimSpace(line[index+len("ERROR:"):])
		if detail != "" && detail != exitStatus {
			return detail
		}
	}
	return ""
}

// taskLogTailLines returns the last taskLogTail lines of a task log, or
// nothing when the log cannot be read (best effort).
func (c *Client) taskLogTailLines(node, upid string) []string {
	var out struct {
		Total int `json:"total"`
		Data  []struct {
			T string `json:"t"`
		} `json:"data"`
	}
	base := fmt.Sprintf("/nodes/%s/tasks/%s/log", node, upid)
	// The log is paged from the first line; errors and warnings are near the end.
	if err := c.doRequest("GET", base+"?limit=1", &out); err != nil {
		return nil
	}
	start := out.Total - taskLogTail
	if start < 0 {
		start = 0
	}
	out.Data = nil
	if err := c.doRequest("GET", fmt.Sprintf("%s?start=%d&limit=%d", base, start, taskLogTail), &out); err != nil {
		return nil
	}
	lines := make([]string, 0, len(out.Data))
	for _, entry := range out.Data {
		lines = append(lines, entry.T)
	}
	return lines
}

// IsTaskWarnings reports an exit status such as "WARNINGS: 1": Proxmox VE
// finished the task and logged warnings, so the task succeeded.
func IsTaskWarnings(exitStatus string) bool {
	return strings.HasPrefix(exitStatus, "WARNINGS:")
}

// TaskWarnings returns the "WARN:" lines near the end of a task log.
func (c *Client) TaskWarnings(node, upid string) []string {
	var warnings []string
	for _, line := range c.taskLogTailLines(node, upid) {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "WARN:") && !strings.HasPrefix(line, "TASK WARNINGS") {
			warnings = append(warnings, line)
		}
	}
	return warnings
}

// WarningWriter receives warnings of tasks that succeeded with "WARNINGS: n".
var WarningWriter io.Writer = os.Stderr

// ReportTaskWarnings writes the exit status and the warning lines of a task
// that finished with warnings to WarningWriter.
func (c *Client) ReportTaskWarnings(node, upid, exitStatus string) []string {
	warnings := c.TaskWarnings(node, upid)
	_, _ = fmt.Fprintf(WarningWriter, "Warning: task %s finished with %s\n", upid, exitStatus)
	for _, line := range warnings {
		_, _ = fmt.Fprintf(WarningWriter, "  %s\n", line)
	}
	return warnings
}

// taskLogTail is how many trailing task log lines taskErrorDetail reads.
const taskLogTail = 50

// taskPollInterval is the delay between task status polls. Tests shorten it.
var taskPollInterval = time.Second

// maxTaskStatusErrors is how many consecutive failed status reads WaitForTask
// tolerates. Only the read-only status request is repeated; the operation that
// started the task is never sent again.
const maxTaskStatusErrors = 3

// WaitForTask waits for a Proxmox task to complete.
// The timeout is wall-clock time. A failed status read does not mean the task
// failed, so a few consecutive read errors are tolerated before giving up.
func (c *Client) WaitForTask(node, taskID string, timeoutSeconds int) error {
	endpoint := fmt.Sprintf("/nodes/%s/tasks/%s/status", node, taskID)
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	readErrors := 0
	for {
		var out struct {
			Data struct {
				Status     string `json:"status"`
				ExitStatus string `json:"exitstatus"`
			} `json:"data"`
		}
		err := c.doRequest("GET", endpoint, &out)
		switch {
		case err != nil:
			readErrors++
			if readErrors >= maxTaskStatusErrors {
				return fmt.Errorf("cannot read status of task %s (it may still be running): %w", taskID, err)
			}
		case out.Data.Status == "stopped":
			if out.Data.ExitStatus == "OK" {
				return nil
			}
			if IsTaskWarnings(out.Data.ExitStatus) {
				// The task did its work; show what Proxmox VE warned about.
				c.ReportTaskWarnings(node, taskID, out.Data.ExitStatus)
				return nil
			}
			if strings.Contains(out.Data.ExitStatus, "can't lock file") {
				return fmt.Errorf("task failed with status: %s (another task still holds the guest lock; wait until it finishes and try again)", out.Data.ExitStatus)
			}
			if detail := c.taskErrorDetail(node, taskID, out.Data.ExitStatus); detail != "" {
				return fmt.Errorf("task failed with status: %s (%s)", out.Data.ExitStatus, detail)
			}
			return fmt.Errorf("task failed with status: %s", out.Data.ExitStatus)
		default:
			readErrors = 0
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("task is still running after %d seconds; follow it with: pvecli task wait %s", timeoutSeconds, taskID)
		}
		time.Sleep(taskPollInterval)
	}
}

// ListStorageContent returns volumes of one content class. An empty class returns every volume.
func (c *Client) ListStorageContent(node, storage, content, vmid string) ([]map[string]interface{}, error) {
	type wrap struct {
		Data []map[string]interface{} `json:"data"`
	}
	var out wrap
	query := url.Values{}
	if content != "" {
		query.Set("content", content)
	}
	if vmid != "" {
		query.Set("vmid", vmid)
	}
	path := fmt.Sprintf("/nodes/%s/storage/%s/content", node, storage)
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	if err := c.doRequest("GET", path, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// ListBackups returns backup volumes on a storage. Guest disks are excluded.
func (c *Client) ListBackups(node, storage, vmid string) ([]map[string]interface{}, error) {
	volumes, err := c.ListStorageContent(node, storage, "backup", vmid)
	if err != nil {
		return nil, err
	}
	backups := make([]map[string]interface{}, 0, len(volumes))
	for _, volume := range volumes {
		if volumeContent(volume) == "backup" {
			backups = append(backups, volume)
		}
	}
	return backups, nil
}

// DeleteBackup deletes one backup volume. Disks and other content types are refused.
func (c *Client) DeleteBackup(node, storage, volid string) error {
	if err := c.confirmBackupVolume(node, storage, volid); err != nil {
		return err
	}
	return c.doRequest("DELETE", fmt.Sprintf("/nodes/%s/storage/%s/content/%s", node, storage, volid), nil)
}

func (c *Client) confirmBackupVolume(node, storage, volid string) error {
	if storage == "" || !strings.HasPrefix(volid, storage+":") {
		return fmt.Errorf("volume %s is not on storage %s", volid, storage)
	}
	backups, err := c.ListBackups(node, storage, "")
	if err != nil {
		return fmt.Errorf("cannot confirm %s is a backup: %w", volid, err)
	}
	for _, volume := range backups {
		id, _ := volume["volid"].(string)
		if id == volid {
			return nil
		}
	}
	return fmt.Errorf("refusing to delete %s: it is not a backup archive", volid)
}

func volumeContent(volume map[string]interface{}) string {
	content, _ := volume["content"].(string)
	return content
}

// WaitIfTask waits for a task when an API call returned a UPID (as many write
// calls do) and returns that UPID. Other results are returned as "".
func (c *Client) WaitIfTask(node string, data interface{}, wait bool, timeoutSeconds int) (string, error) {
	upid, _ := data.(string)
	if !strings.HasPrefix(upid, "UPID:") {
		return "", nil
	}
	if !wait {
		return upid, nil
	}
	return upid, c.WaitForTask(node, upid, timeoutSeconds)
}

// ErrNotFound reports that a guest does not exist in the cluster.
var ErrNotFound = errors.New("not found")

// notFoundError keeps the original message and matches ErrNotFound.
type notFoundError struct{ msg string }

func (e *notFoundError) Error() string        { return e.msg }
func (e *notFoundError) Is(target error) bool { return target == ErrNotFound }

func notFound(format string, args ...interface{}) error {
	return &notFoundError{msg: fmt.Sprintf(format, args...)}
}

// listGuestIDs returns the guest IDs of one kind (qemu or lxc) on a node.
// Unlike GetVMs it does not read each guest's configuration.
func (c *Client) listGuestIDs(node, kind string) ([]int, error) {
	var out struct {
		Data []Instance `json:"data"`
	}
	if err := c.doRequest("GET", "/nodes/"+seg(node)+"/"+kind, &out); err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(out.Data))
	for _, guest := range out.Data {
		ids = append(ids, guest.VMID)
	}
	return ids, nil
}

// FindVMIDOnNode searches for a VMID on a specific node
// If a guest list cannot be read and the guest is not found in the other
// list, the list error is returned: the guest may exist there.
func (c *Client) FindVMIDOnNode(node, vmid string) (instanceType string, err error) {
	var firstErr error
	for _, kind := range []string{"qemu", "lxc"} {
		ids, listErr := c.listGuestIDs(node, kind)
		if listErr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("list %s guests on node %s: %w", kind, node, listErr)
			}
			continue
		}
		for _, id := range ids {
			if strconv.Itoa(id) == vmid {
				return kind, nil
			}
		}
	}
	if firstErr != nil {
		return "", firstErr
	}
	return "", notFound("Instance %s not found on node %s", vmid, node)
}

// FindNodeByVMID finds which node a VMID is on
func (c *Client) FindNodeByVMID(vmid string) (node string, instanceType string, err error) {
	nodes, err := c.GetNodes()
	if err != nil {
		return "", "", err
	}
	// A node whose guests cannot be listed (offline, permission, timeout) may
	// hold the guest, so "not found" is only reported when every node answered.
	var firstErr error
	for _, n := range nodes {
		instanceType, err := c.FindVMIDOnNode(n.Node, vmid)
		if err == nil {
			return n.Node, instanceType, nil
		}
		if !errors.Is(err, ErrNotFound) && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return "", "", fmt.Errorf("cannot tell whether instance %s exists: %w", vmid, firstErr)
	}
	return "", "", notFound("Instance %s not found", vmid)
}

// GetInstanceStatus returns detailed status information for a VM or CT
func (c *Client) GetInstanceStatus(node, vmid string, instanceType string) (map[string]interface{}, error) {
	type wrap struct {
		Data map[string]interface{} `json:"data"`
	}
	var out wrap
	var apiType string
	switch instanceType {
	case "vm", "qemu":
		apiType = "qemu"
	case "ct", "lxc":
		apiType = "lxc"
	default:
		apiType = instanceType
	}
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/%s/%s/status/current", node, apiType, vmid), &out)
	return out.Data, err
}

// GetInstanceConfig returns configuration for a VM or CT
func (c *Client) GetInstanceConfig(node, vmid string, instanceType string) (map[string]interface{}, error) {
	type wrap struct {
		Data map[string]interface{} `json:"data"`
	}
	var out wrap
	var apiType string
	switch instanceType {
	case "vm", "qemu":
		apiType = "qemu"
	case "ct", "lxc":
		apiType = "lxc"
	default:
		apiType = instanceType
	}
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/%s/%s/config", node, apiType, vmid), &out)
	return out.Data, err
}

// GetSnapshots returns list of snapshots for a VM or container
func (c *Client) GetSnapshots(node, vmid, instanceType string) ([]map[string]interface{}, error) {
	var apiType string
	switch instanceType {
	case "vm", "qemu":
		apiType = "qemu"
	case "ct", "lxc":
		apiType = "lxc"
	default:
		apiType = instanceType
	}
	type wrap struct {
		Data []map[string]interface{} `json:"data"`
	}
	var out wrap
	err := c.doRequest("GET", fmt.Sprintf("/nodes/%s/%s/%s/snapshot", node, apiType, vmid), &out)
	return out.Data, err
}

// DeleteSnapshot deletes a snapshot of a VM or container
func (c *Client) DeleteSnapshot(node, vmid, instanceType, snapname string) (string, error) {
	snapshots, err := c.GetSnapshots(node, vmid, instanceType)
	if err != nil {
		return "", err
	}
	found := false
	for _, snap := range snapshots {
		if name, ok := snap["name"].(string); ok && name == snapname {
			found = true
			break
		}
	}
	if !found {
		return "", fmt.Errorf("snapshot '%s' not found", snapname)
	}
	var apiType string
	switch instanceType {
	case "vm", "qemu":
		apiType = "qemu"
	case "ct", "lxc":
		apiType = "lxc"
	default:
		apiType = instanceType
	}
	var out struct {
		Data string `json:"data"`
	}
	endpoint := fmt.Sprintf("/nodes/%s/%s/%s/snapshot/%s", node, apiType, vmid, seg(snapname))
	err = c.doRequest("DELETE", endpoint, &out)
	return out.Data, err
}

// CreateSnapshot creates a snapshot of a VM or container
func (c *Client) CreateSnapshot(node, vmid, instanceType, snapname, description string, includeRAM bool) (string, error) {
	snapshots, err := c.GetSnapshots(node, vmid, instanceType)
	if err != nil {
		return "", err
	}
	for _, snap := range snapshots {
		if name, ok := snap["name"].(string); ok && name == snapname {
			return "", fmt.Errorf("snapshot '%s' already exists", snapname)
		}
	}
	var apiType string
	switch instanceType {
	case "vm", "qemu":
		apiType = "qemu"
	case "ct", "lxc":
		apiType = "lxc"
	default:
		apiType = instanceType
	}
	data := map[string]string{
		"snapname": snapname,
	}
	if description != "" {
		data["description"] = description
	}
	if apiType == "qemu" && includeRAM {
		data["vmstate"] = "1"
	}
	var out struct {
		Data string `json:"data"`
	}
	endpoint := fmt.Sprintf("/nodes/%s/%s/%s/snapshot", node, apiType, vmid)
	err = c.doRequestWithData("POST", endpoint, data, &out)
	return out.Data, err
}

// RebootInstance reboots a VM or container
func (c *Client) RebootInstance(node, vmid, instanceType string) (string, error) {
	return c.VMAction(node, instanceType, vmid, "reboot")
}

// ShutdownInstance shuts down a VM or container gracefully
func (c *Client) ShutdownInstance(node, vmid, instanceType string, force bool) (string, error) {
	data := map[string]string{}
	if force {
		data["forceStop"] = "1"
	}
	return c.VMActionForm(node, instanceType, vmid, "shutdown", data)
}
