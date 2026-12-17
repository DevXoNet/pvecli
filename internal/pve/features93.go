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

func (c *Client) SDNFabricStatus(node, fabric string) (interface{}, error) {
	return c.Get("/nodes/"+seg(node)+"/sdn/fabrics/"+seg(fabric), nil)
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

func (c *Client) UpdateNodeNetwork(node, iface string, form map[string]string) (interface{}, error) {
	return c.Write(http.MethodPut, "/nodes/"+seg(node)+"/network/"+seg(iface), form)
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
	out, err := c.Write(http.MethodPost, fmt.Sprintf("/nodes/%s/%s/%d/migrate", seg(node), seg(vmType), vmid), data)
	if err != nil {
		return "", err
	}
	task, _ := out.(string)
	return task, nil
}
