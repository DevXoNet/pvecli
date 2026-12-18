// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package pve

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

func seg(value string) string {
	return url.PathEscape(value)
}

// EncodeConsentText base64-encodes a datacenter consent text.
// Proxmox VE 9.3 ignores consent texts that are not base64-encoded.
func EncodeConsentText(plain string) string {
	return base64.StdEncoding.EncodeToString([]byte(plain))
}

// FormatNextID builds the datacenter next-id option.
// Only fields with a non-nil pointer are included.
func FormatNextID(lower, upper *int, unique, enforce *bool) string {
	parts := make([]string, 0, 4)
	if lower != nil {
		parts = append(parts, fmt.Sprintf("lower=%d", *lower))
	}
	if upper != nil {
		parts = append(parts, fmt.Sprintf("upper=%d", *upper))
	}
	if unique != nil {
		parts = append(parts, "unique="+BoolForm(*unique))
	}
	if enforce != nil {
		parts = append(parts, "enforce="+BoolForm(*enforce))
	}
	return strings.Join(parts, ",")
}

// FormatTokenPolicy builds the datacenter token-policy option.
func FormatTokenPolicy(maxLifetime *int, requireExpiry, disallowExtension, allowRegenerate, defaultToMax, requireSeparation *bool) string {
	parts := make([]string, 0, 6)
	if maxLifetime != nil {
		parts = append(parts, fmt.Sprintf("max-lifetime=%d", *maxLifetime))
	}
	if requireExpiry != nil {
		parts = append(parts, "require-expiry="+BoolForm(*requireExpiry))
	}
	if disallowExtension != nil {
		parts = append(parts, "disallow-expiry-extension="+BoolForm(*disallowExtension))
	}
	if allowRegenerate != nil {
		parts = append(parts, "allow-extension-on-regenerate="+BoolForm(*allowRegenerate))
	}
	if defaultToMax != nil {
		parts = append(parts, "default-to-max-lifetime="+BoolForm(*defaultToMax))
	}
	if requireSeparation != nil {
		parts = append(parts, "require-privilege-separation="+BoolForm(*requireSeparation))
	}
	return strings.Join(parts, ",")
}

func (c *Client) ClusterOptions() (interface{}, error) {
	return c.Get("/cluster/options", nil)
}

func (c *Client) SetClusterOptions(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/options", form)
}

func (c *Client) NextGuestID(vmid string) (interface{}, error) {
	return c.Get("/cluster/nextid", map[string]string{"vmid": vmid})
}

func (c *Client) SANStatus() (interface{}, error) {
	return c.Get("/cluster/san/status", nil)
}

func (c *Client) SANLuns(node string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/san/luns", nil)
}

func (c *Client) SANISCSIStatus(node string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/san/iscsi/status", nil)
}

func (c *Client) SANNVMeStatus(node string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/san/nvmeof/status", nil)
}

func (c *Client) SANNVMeControllers(node string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/san/nvmeof/controller", nil)
}

func (c *Client) ScanNVMeoF(node, portal string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/scan/nvmeof", map[string]string{"portal": portal})
}

func (c *Client) MultipathWWIDs() (interface{}, error) {
	return c.Get("/cluster/multipath/wwid", nil)
}

func (c *Client) AddMultipathWWID(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/cluster/multipath/wwid", form)
}

func (c *Client) UpdateMultipathWWID(wwid string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/multipath/wwid/"+seg(wwid), form)
}

func (c *Client) DeleteMultipathWWID(wwid string) (interface{}, error) {
	return c.Write(http.MethodDelete, "/cluster/multipath/wwid/"+seg(wwid), nil)
}

func (c *Client) MultipathOverrides() (interface{}, error) {
	return c.Get("/cluster/multipath/overrides", nil)
}

func (c *Client) SetMultipathOverrides(overrides string) (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/multipath/overrides", map[string]string{"overrides": overrides})
}

func (c *Client) HARules(resource, ruleType string) (interface{}, error) {
	return c.Get("/cluster/ha/rules", map[string]string{"resource": resource, "type": ruleType})
}

func (c *Client) CreateHARule(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/cluster/ha/rules", form)
}

func (c *Client) UpdateHARule(rule string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/ha/rules/"+seg(rule), form)
}

func (c *Client) DeleteHARule(rule string) (interface{}, error) {
	return c.Write(http.MethodDelete, "/cluster/ha/rules/"+seg(rule), nil)
}

func (c *Client) MigrateHAResource(sid string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/cluster/ha/resources/"+seg(sid)+"/migrate", form)
}

func (c *Client) SetNodeMaintenance(node, mode string) (interface{}, error) {
	return c.Write(http.MethodPut, "/nodes/"+seg(node)+"/maintenance", map[string]string{
		"maintenance-mode": mode,
	})
}

func (c *Client) SDNZones() (interface{}, error) {
	return c.Get("/cluster/sdn/zones", nil)
}

func (c *Client) CreateSDNZone(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/cluster/sdn/zones", form)
}

func (c *Client) UpdateSDNZone(zone string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/sdn/zones/"+seg(zone), form)
}

func (c *Client) SDNFabrics() (interface{}, error) {
	return c.Get("/cluster/sdn/fabrics/all", nil)
}

func (c *Client) CreateSDNFabric(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/cluster/sdn/fabrics/fabric", form)
}

// PartialError means a combined result is incomplete: Failed of Total parts
// could not be read. The data returned with it holds the parts that worked.
type PartialError struct {
	Failed, Total int
	Err           error
}

func (e *PartialError) Error() string {
	return fmt.Sprintf("%d of %d parts could not be read: %v", e.Failed, e.Total, e.Err)
}

func (e *PartialError) Unwrap() error { return e.Err }

// SDNFabricStatus combines the interfaces, neighbors and routes of a fabric on
// a node. The fabric endpoint itself only lists these sub-directories.
func (c *Client) SDNFabricStatus(node, fabric string) (interface{}, error) {
	status := map[string]interface{}{}
	var firstErr error
	failed := 0
	parts := []string{"interfaces", "neighbors", "routes"}
	for _, part := range parts {
		data, err := c.Get("/nodes/"+seg(node)+"/sdn/fabrics/"+seg(fabric)+"/"+part, nil)
		if err != nil {
			// Keep the parts that worked; report the failed ones inline.
			status[part] = map[string]interface{}{"error": err.Error()}
			if firstErr == nil {
				firstErr = err
			}
			failed++
			continue
		}
		status[part] = data
	}
	if failed == len(parts) {
		return nil, firstErr
	}
	if failed > 0 {
		return status, &PartialError{Failed: failed, Total: len(parts), Err: firstErr}
	}
	return status, nil
}

func (c *Client) SDNFabricNeighbors(node, fabric string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/sdn/fabrics/"+seg(fabric)+"/neighbors", nil)
}

func (c *Client) SDNFabricInterfaces(node, fabric string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/sdn/fabrics/"+seg(fabric)+"/interfaces", nil)
}

func (c *Client) ApplySDN() (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/sdn", nil)
}

func (c *Client) NotificationMatchers() (interface{}, error) {
	return c.Get("/cluster/notifications/matchers", nil)
}

func (c *Client) CreateNotificationMatcher(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/cluster/notifications/matchers", form)
}

func (c *Client) UpdateNotificationMatcher(name string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/notifications/matchers/"+seg(name), form)
}

func (c *Client) DeleteNotificationMatcher(name string) (interface{}, error) {
	return c.Write(http.MethodDelete, "/cluster/notifications/matchers/"+seg(name), nil)
}

func (c *Client) NodeJournal(node string, query map[string]string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/journal", query)
}

func (c *Client) NodeAccessLog(node string, query map[string]string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/access-log", query)
}

func (c *Client) NodeAPTHistory(node string, query map[string]string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/apt/history", query)
}

func (c *Client) NodeNetworks(node string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/network", nil)
}

// networkUpdateKeys are the settings of PUT /nodes/{node}/network/{iface}
// (Proxmox VE 9.3 API schema) that describe an interface and are sent back
// unchanged on an update. cidr/cidr6 are left out because Proxmox VE rejects
// them together with address/netmask.
var networkUpdateKeys = []string{
	"type", "address", "netmask", "gateway", "address6", "netmask6", "gateway6",
	"autostart", "mtu", "comments", "comments6",
	"bridge_ports", "bridge_vlan_aware", "bridge_vids",
	"slaves", "bond_mode", "bond-primary", "bond_xmit_hash_policy",
	"ovs_bonds", "ovs_bridge", "ovs_options", "ovs_ports", "ovs_tag",
	"vlan-id", "vlan-raw-device", "vrf", "ip-forward",
}

// UpdateNodeNetwork changes settings of one host interface and keeps the rest.
//
// The Proxmox VE update is not a partial update: "type" is required, and an
// update without "address" sets the interface method to manual and drops its
// IPv4 address (PVE/API2/Network.pm, update_network). So the current settings
// are read first and sent back together with the changes.
//
// The API has no digest or lock for this call, so an edit made by someone
// else between the read and the write is overwritten. The interface is read
// again afterwards and differences are reported; that detects some races, it
// does not prevent them. Check PendingNetworkChanges before, and review the
// returned pending changes before 'node network reload'.
func (c *Client) UpdateNodeNetwork(node, iface string, changes map[string]string) (*NetworkUpdate, error) {
	path := "/nodes/" + seg(node) + "/network/" + seg(iface)
	current, err := c.Get(path, nil)
	if err != nil {
		return nil, fmt.Errorf("read interface %s on %s: %w", iface, node, err)
	}
	form, err := networkUpdateForm(current, changes)
	if err != nil {
		return nil, fmt.Errorf("interface %s on %s: %w", iface, node, err)
	}
	if _, err := c.Write(http.MethodPut, path, form); err != nil {
		return nil, err
	}
	result := &NetworkUpdate{}
	after, err := c.Get(path, nil)
	if err != nil {
		return nil, fmt.Errorf("the change was sent, but interface %s could not be read back: %w", iface, err)
	}
	result.Mismatch, result.Unverified = compareNetworkFields(after, form)
	if result.Changes, err = c.PendingNetworkChanges(node); err != nil {
		return nil, fmt.Errorf("the change was sent, but the pending changes could not be read: %w", err)
	}
	return result, nil
}

// NetworkUpdate is the outcome of UpdateNodeNetwork.
type NetworkUpdate struct {
	// Changes is the pending diff (interfaces -> interfaces.new) on the node.
	Changes string `json:"pending_changes" yaml:"pending_changes"`
	// Mismatch lists fields that read back differently from what was sent:
	// someone else changed the interface at the same time, or Proxmox VE
	// normalised the value.
	Mismatch []string `json:"mismatch,omitempty" yaml:"mismatch,omitempty"`
	// Unverified lists sent fields that the API does not report back.
	Unverified []string `json:"unverified,omitempty" yaml:"unverified,omitempty"`
}

// compareNetworkFields compares the interface as read back with the form
// that was sent.
func compareNetworkFields(after interface{}, sent map[string]string) (mismatch, unverified []string) {
	config, _ := after.(map[string]interface{})
	keys := make([]string, 0, len(sent))
	for key := range sent {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value, ok := formValue(config[key])
		switch {
		case !ok:
			unverified = append(unverified, key)
		case value != sent[key]:
			mismatch = append(mismatch, fmt.Sprintf("%s: sent %q, now %q", key, sent[key], value))
		}
	}
	return mismatch, unverified
}

// PendingNetworkChanges returns the diff between /etc/network/interfaces
// and the staged interfaces.new that GET /nodes/{node}/network reports in
// its "changes" attribute; "" means nothing is staged.
func (c *Client) PendingNetworkChanges(node string) (string, error) {
	var out struct {
		Changes string `json:"changes"`
	}
	if err := c.doRequest(http.MethodGet, "/nodes/"+seg(node)+"/network", &out); err != nil {
		return "", err
	}
	return out.Changes, nil
}

// networkUpdateForm merges the current interface settings with the changes.
func networkUpdateForm(current interface{}, changes map[string]string) (map[string]string, error) {
	config, ok := current.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected interface data %T", current)
	}
	form := map[string]string{}
	for _, key := range networkUpdateKeys {
		if value, ok := formValue(config[key]); ok {
			form[key] = value
		}
	}
	// Older data may carry only cidr; send it when there is no address.
	for _, pair := range [][2]string{{"cidr", "address"}, {"cidr6", "address6"}} {
		if _, has := form[pair[1]]; !has {
			if value, ok := formValue(config[pair[0]]); ok {
				form[pair[0]] = value
			}
		}
	}
	if form["type"] == "" {
		return nil, fmt.Errorf("the API did not report the interface type")
	}
	// The update always sets method/method6 to static (with an address) or
	// manual (without), so an interface configured by DHCP or SLAAC would
	// silently lose that. Such interfaces are refused.
	for _, key := range []string{"method", "method6"} {
		method, _ := config[key].(string)
		switch method {
		case "", "static", "manual":
		default:
			return nil, fmt.Errorf("%s is %q; Proxmox VE would change it to static/manual on this update, so pvecli refuses. Change it in the web UI or /etc/network/interfaces", key, method)
		}
	}
	for key, value := range changes {
		form[key] = value
	}
	return form, nil
}

// formValue renders a JSON value from the API as a form value.
func formValue(value interface{}) (string, bool) {
	switch typed := value.(type) {
	case nil:
		return "", false
	case string:
		return typed, typed != ""
	case bool:
		return BoolForm(typed), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	default:
		return fmt.Sprint(typed), true
	}
}

func (c *Client) ReloadNodeNetwork(node string) (interface{}, error) {
	return c.Write(http.MethodPut, "/nodes/"+seg(node)+"/network", nil)
}

func (c *Client) NodeFirewallOptions(node string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/firewall/options", nil)
}

func (c *Client) SetNodeFirewallOptions(node string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/nodes/"+seg(node)+"/firewall/options", form)
}

func (c *Client) ReplicationJobs() (interface{}, error) {
	return c.Get("/cluster/replication", nil)
}

func (c *Client) CreateReplicationJob(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/cluster/replication", form)
}

func (c *Client) UpdateReplicationJob(id string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/replication/"+seg(id), form)
}

func (c *Client) DeleteReplicationJob(id string) (interface{}, error) {
	return c.Write(http.MethodDelete, "/cluster/replication/"+seg(id), nil)
}

func (c *Client) Pools() (interface{}, error) {
	return c.Get("/pools", nil)
}

func (c *Client) UpdatePool(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/pools", form)
}

func (c *Client) APITokens(userid string) (interface{}, error) {
	return c.Get("/access/users/"+seg(userid)+"/token", nil)
}

func (c *Client) CreateStorage(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/storage", form)
}

func (c *Client) UpdateStorage(storage string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/storage/"+seg(storage), form)
}

func (c *Client) CephFlags() (interface{}, error) {
	return c.Get("/cluster/ceph/flags", nil)
}

func (c *Client) SetCephFlag(flag string, enabled bool) (interface{}, error) {
	return c.Write(http.MethodPut, "/cluster/ceph/flags/"+seg(flag), map[string]string{
		"value": BoolForm(enabled),
	})
}

func (c *Client) CephRestartBulk(form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/cluster/ceph/restart-bulk", form)
}

func (c *Client) CephRestartNode(node string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/nodes/"+seg(node)+"/ceph/restart-bulk", form)
}

func (c *Client) CephReleases(node string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/ceph/releases", nil)
}

func (c *Client) AgentGetTime(node, vmid string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/qemu/"+seg(vmid)+"/agent/get-time", nil)
}

func (c *Client) SetGuestConfig(node, kind, vmid string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/nodes/"+seg(node)+"/"+seg(kind)+"/"+seg(vmid)+"/config", form)
}

func (c *Client) RestoreGuest(node, kind string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/nodes/"+seg(node)+"/"+seg(kind), form)
}

func (c *Client) CreateBackup(node string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/nodes/"+seg(node)+"/vzdump", form)
}

func (c *Client) RollbackSnapshot(node, kind, vmid, snapname string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPost, "/nodes/"+seg(node)+"/"+seg(kind)+"/"+seg(vmid)+"/snapshot/"+seg(snapname)+"/rollback", form)
}

func (c *Client) ConvertContainerTemplate(node, vmid string) (interface{}, error) {
	return c.Write(http.MethodPost, "/nodes/"+seg(node)+"/lxc/"+seg(vmid)+"/template", nil)
}

func (c *Client) ResizeVolume(node, kind, vmid, disk, size string) (string, error) {
	data, err := c.Write(http.MethodPut, "/nodes/"+seg(node)+"/"+seg(kind)+"/"+seg(vmid)+"/resize", map[string]string{
		"disk": disk,
		"size": size,
	})
	if err != nil {
		return "", err
	}
	task, _ := data.(string)
	return task, nil
}

// MigrateOptions selects Proxmox VE 9.3 migration behavior.
type MigrateOptions struct {
	Target             string
	Online             bool
	SkipConfigCheck    bool
	WithConntrackState bool
	// Restart migrates a running container by stopping it, moving it and
	// starting it again (containers cannot be migrated live).
	Restart bool
}

// Migrate migrates a VM or container to another node.
func (c *Client) Migrate(node string, vmid int, vmType string, opts MigrateOptions) (string, error) {
	data := map[string]string{
		"target": opts.Target,
	}
	if opts.Online {
		data["online"] = "1"
	}
	if opts.SkipConfigCheck {
		data["skip-config-check"] = "1"
	}
	if opts.WithConntrackState && vmType == "qemu" {
		data["with-conntrack-state"] = "1"
	}
	if opts.Restart && vmType == "lxc" {
		data["restart"] = "1"
	}
	out, err := c.Write(http.MethodPost, fmt.Sprintf("/nodes/%s/%s/%d/migrate", seg(node), seg(vmType), vmid), data)
	if err != nil {
		return "", err
	}
	task, _ := out.(string)
	return task, nil
}

// CephClusterStatus returns the raw 'ceph status' of the cluster, with
// health checks and their detail lines (GET /cluster/ceph/status).
func (c *Client) CephClusterStatus() (interface{}, error) {
	return c.Get("/cluster/ceph/status", nil)
}

// CephMetadata returns the daemons of the Ceph cluster (mon, mgr, mds as
// objects keyed by "<name>@<host>", osd as a list) and the Ceph version
// installed on each node (GET /cluster/ceph/metadata).
func (c *Client) CephMetadata() (interface{}, error) {
	return c.Get("/cluster/ceph/metadata", nil)
}

// UPIDNode returns the node a task runs on, from its UPID
// ("UPID:<node>:..."), or "" when upid is not one.
func UPIDNode(upid string) string {
	parts := strings.Split(upid, ":")
	if len(parts) < 3 || parts[0] != "UPID" {
		return ""
	}
	return parts[1]
}
