package ceph

import (
	"fmt"
	"sort"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"
)

// planNote is printed with every local plan so it is not mistaken for the
// server's plan or for a promise.
const planNote = "Approximate local preview from GET /cluster/ceph/metadata. Proxmox VE decides the order " +
	"and runs its health and ok-to-stop checks only during the restart (or --dry-run); " +
	"it can refuse or stop. This does not mean the restart will succeed or is safe."

// planDaemon is one daemon a restart would cover.
type planDaemon struct {
	Name     string `json:"name" yaml:"name"`
	Host     string `json:"host" yaml:"host"`
	Version  string `json:"version,omitempty" yaml:"version,omitempty"`
	Outdated bool   `json:"outdated,omitempty" yaml:"outdated,omitempty"`
}

// localPlan is the output of --plan.
type localPlan struct {
	Service string       `json:"service" yaml:"service"`
	Scope   string       `json:"scope" yaml:"scope"`
	Daemons []planDaemon `json:"daemons" yaml:"daemons"`
	Note    string       `json:"note" yaml:"note"`
}

// printLocalPlan reads the daemon list and prints which daemons a restart of
// service (cluster-wide, or the OSDs of node) would cover. It sends GET only.
func printLocalPlan(service, node string, onlyOutdated bool) error {
	client, err := newClient()
	if err != nil {
		return err
	}
	data, err := client.CephMetadata()
	if err != nil {
		return err
	}
	plan, err := buildLocalPlan(data, service, node, onlyOutdated)
	if err != nil {
		return err
	}
	if config.GetOutputFormat() != config.OutputFormatText {
		return output.Print(plan)
	}
	fmt.Printf("Restart of %s (%s), approximate:\n", plan.Service, plan.Scope)
	if len(plan.Daemons) == 0 {
		fmt.Println("  no matching daemons found")
	}
	for _, daemon := range plan.Daemons {
		mark := ""
		if daemon.Outdated {
			mark = " (older than the version installed on its node)"
		}
		fmt.Printf("  %-12s on %-12s %s%s\n", daemon.Name, daemon.Host, daemon.Version, mark)
	}
	fmt.Printf("\n%s\n", plan.Note)
	return nil
}

// buildLocalPlan selects the daemons from the metadata. With onlyOutdated,
// it keeps the daemons whose running version differs from the version
// installed on their node, which approximates the server's --only-outdated.
func buildLocalPlan(data interface{}, service, node string, onlyOutdated bool) (*localPlan, error) {
	meta, ok := data.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected Ceph metadata %T", data)
	}
	installed := map[string]string{}
	if nodes, ok := meta["node"].(map[string]interface{}); ok {
		for name, info := range nodes {
			entry, ok := info.(map[string]interface{})
			if !ok {
				continue
			}
			if version, ok := entry["version"].(map[string]interface{}); ok {
				installed[name], _ = version["str"].(string)
			}
		}
	}
	var entries []map[string]interface{}
	switch list := meta[service].(type) {
	case []interface{}:
		for _, item := range list {
			if entry, ok := item.(map[string]interface{}); ok {
				entries = append(entries, entry)
			}
		}
	case map[string]interface{}:
		for _, item := range list {
			if entry, ok := item.(map[string]interface{}); ok {
				entries = append(entries, entry)
			}
		}
	}
	plan := &localPlan{Service: service, Scope: "cluster-wide", Daemons: []planDaemon{}, Note: planNote}
	if node != "" {
		plan.Scope = "node " + node
	}
	for _, entry := range entries {
		host, _ := entry["hostname"].(string)
		if node != "" && host != node {
			continue
		}
		daemon := planDaemon{Host: host}
		daemon.Version, _ = entry["ceph_version_short"].(string)
		if name, ok := entry["name"].(string); ok {
			daemon.Name = name
		} else if id, ok := entry["id"].(float64); ok {
			daemon.Name = fmt.Sprintf("osd.%d", int(id))
		}
		if want := installed[host]; want != "" && daemon.Version != "" && want != daemon.Version {
			daemon.Outdated = true
		}
		if onlyOutdated && !daemon.Outdated {
			continue
		}
		plan.Daemons = append(plan.Daemons, daemon)
	}
	sort.Slice(plan.Daemons, func(a, b int) bool {
		if plan.Daemons[a].Host != plan.Daemons[b].Host {
			return plan.Daemons[a].Host < plan.Daemons[b].Host
		}
		return plan.Daemons[a].Name < plan.Daemons[b].Name
	})
	return plan, nil
}

// serverPlan is the output of --dry-run.
type serverPlan struct {
	Task   string   `json:"task" yaml:"task"`
	Status string   `json:"status" yaml:"status"`
	Log    []string `json:"log" yaml:"log"`
}

// printServerPlan waits for the dry-run task and prints its log, which holds
// the plan Proxmox VE computed. A failed task (e.g. a health check refused)
// is printed too and reported as an error.
func printServerPlan(client *pve.Client, data interface{}, timeout int) error {
	upid, _ := data.(string)
	node := pve.UPIDNode(upid)
	if node == "" {
		return fmt.Errorf("unexpected answer to the dry-run request: %v", data)
	}
	output.Progressf("Waiting for the dry-run task %s ...\n", upid)
	waitErr := client.WaitForTask(node, upid, timeout)
	lines, err := client.GetTaskLog(node, upid, 10000)
	if err != nil {
		return fmt.Errorf("read the log of %s: %w", upid, err)
	}
	plan := serverPlan{Task: upid, Status: "OK", Log: lines}
	if waitErr != nil {
		plan.Status = waitErr.Error()
	}
	if config.GetOutputFormat() != config.OutputFormatText {
		if err := output.Print(plan); err != nil {
			return err
		}
	} else {
		fmt.Printf("Proxmox VE restart plan (dry run, task %s):\n", upid)
		for _, line := range lines {
			fmt.Println("  " + line)
		}
		fmt.Println("\nNothing was restarted. The plan can differ when the restart really runs.")
	}
	if waitErr != nil {
		return fmt.Errorf("dry-run task did not finish OK: %w", waitErr)
	}
	return nil
}
