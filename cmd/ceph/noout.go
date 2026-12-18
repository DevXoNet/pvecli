package ceph

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"pvecli/internal/pve"
)

// osdFlagsDetail matches a detail line of Ceph's OSD_FLAGS health check,
// e.g. "osd.4 has flags noout" or "osd.4 has flags noin,noout".
var osdFlagsDetail = regexp.MustCompile(`^osd\.(\d+) has flags (\S+)`)

// nooutOSDs returns the OSDs that Ceph reports with the per-OSD 'noout' flag
// in the OSD_FLAGS health check of GET /cluster/ceph/status, sorted by id.
// unparsed is true when OSD_FLAGS exists but none of its detail lines name a
// single OSD (flags on CRUSH nodes or device classes, or a changed format).
func nooutOSDs(status interface{}) (osds []string, unparsed bool) {
	root, _ := status.(map[string]interface{})
	health, _ := root["health"].(map[string]interface{})
	checks, _ := health["checks"].(map[string]interface{})
	check, ok := checks["OSD_FLAGS"].(map[string]interface{})
	if !ok {
		return nil, false
	}
	details, _ := check["detail"].([]interface{})
	ids := []int{}
	matched := false
	for _, item := range details {
		entry, _ := item.(map[string]interface{})
		message, _ := entry["message"].(string)
		m := osdFlagsDetail.FindStringSubmatch(strings.TrimSpace(message))
		if m == nil {
			continue
		}
		matched = true
		for _, flag := range strings.Split(m[2], ",") {
			if flag == "noout" {
				id, _ := strconv.Atoi(m[1])
				ids = append(ids, id)
				break
			}
		}
	}
	sort.Ints(ids)
	for _, id := range ids {
		osds = append(osds, fmt.Sprintf("osd.%d", id))
	}
	return osds, !matched
}

// checkLeftoverNoout looks for a per-OSD 'noout' flag that a finished OSD
// restart left behind. Proxmox VE 9.3.1 does not always unset it: not when
// the task is stopped (the unset fails) and not after resume=1 (audit L6/L7).
// node limits the check to that node's OSDs; empty means all OSDs. It sends
// GET requests only, warns on stderr and returns the OSDs still flagged.
// A failed check is reported as a warning and does not change the result.
func checkLeftoverNoout(client *pve.Client, node string) []string {
	status, err := client.CephClusterStatus()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not check whether the restart left the 'noout' flag set: %v\n", err)
		return nil
	}
	flagged, unparsed := nooutOSDs(status)
	if unparsed {
		fmt.Fprintln(os.Stderr, "Warning: Ceph reports OSD flags (OSD_FLAGS) that pvecli cannot attribute to single OSDs; check 'ceph health detail' for a leftover 'noout'.")
		return nil
	}
	if len(flagged) > 0 && node != "" {
		meta, err := client.CephMetadata()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: could not read which OSDs belong to node %s: %v\n", node, err)
			return nil
		}
		plan, err := buildLocalPlan(meta, "osd", node, false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: could not read which OSDs belong to node %s: %v\n", node, err)
			return nil
		}
		onNode := map[string]bool{}
		for _, daemon := range plan.Daemons {
			onNode[daemon.Name] = true
		}
		var kept []string
		for _, osd := range flagged {
			if onNode[osd] {
				kept = append(kept, osd)
			}
		}
		flagged = kept
	}
	if len(flagged) == 0 {
		return nil
	}
	fmt.Fprintf(os.Stderr, "Warning: %s still %s the 'noout' flag after the restart. Proxmox VE does not always unset it "+
		"(after a stopped or resumed restart). While it is set, Ceph does not mark the OSD out when it fails, "+
		"and Proxmox VE refuses the next OSD restart (the OSD_FLAGS health check blocks it). "+
		"Unless it was set on purpose, unset it with: ceph osd rm-noout %s\n",
		strings.Join(flagged, ", "), hasHave(len(flagged)), strings.Join(flagged, " "))
	return flagged
}

func hasHave(n int) string {
	if n == 1 {
		return "has"
	}
	return "have"
}

// osdName is the only OSD name form used in the suggested commands.
var osdName = regexp.MustCompile(`^osd\.\d+$`)

// downOSD is an OSD that the OSD tree reports as down.
type downOSD struct {
	Name string
	Host string
}

// downOSDs walks the OSD tree of GET /nodes/{node}/ceph/osd and returns the
// OSDs whose status is not "up", limited to host when it is not empty,
// sorted by host and name.
func downOSDs(tree map[string]interface{}, host string) []downOSD {
	var found []downOSD
	var walk func(node map[string]interface{})
	walk = func(node map[string]interface{}) {
		if kind, _ := node["type"].(string); kind == "osd" {
			name, _ := node["name"].(string)
			osdHost, _ := node["host"].(string)
			status, _ := node["status"].(string)
			// The name goes into a suggested shell command: accept only osd.<digits>.
			if osdName.MatchString(name) && status != "up" && (host == "" || osdHost == host) {
				found = append(found, downOSD{Name: name, Host: osdHost})
			}
		}
		children, _ := node["children"].([]interface{})
		for _, child := range children {
			if entry, ok := child.(map[string]interface{}); ok {
				walk(entry)
			}
		}
	}
	if root, ok := tree["root"].(map[string]interface{}); ok {
		walk(root)
	}
	sort.Slice(found, func(a, b int) bool {
		if found[a].Host != found[b].Host {
			return found[a].Host < found[b].Host
		}
		return found[a].Name < found[b].Name
	})
	return found
}

// checkDownOSDs runs after a failed OSD restart task. Proxmox VE can leave
// an OSD down, for example when systemd refuses to start it again because
// ceph-osd@.service allows only 3 starts in 30 minutes (audit L9). It reads
// the OSD tree from taskNode (GET only), limits it to node when not empty,
// and names every down OSD with the commands to start it. A failed read is
// reported as a warning.
func checkDownOSDs(client *pve.Client, taskNode, node string) []string {
	tree, err := client.GetCephOSDs(taskNode)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not check whether the failed restart left OSDs down: %v\n", err)
		return nil
	}
	var names []string
	for _, osd := range downOSDs(tree, node) {
		names = append(names, osd.Name)
		id := strings.TrimPrefix(osd.Name, "osd.")
		where := "on its node"
		if osd.Host != "" {
			where = "on node " + osd.Host
		}
		fmt.Fprintf(os.Stderr, "Warning: %s is down after the failed restart. Check 'journalctl -u ceph-osd@%s' %s; "+
			"if systemd refused to start it ('start-limit-hit'), start it there with: "+
			"systemctl reset-failed ceph-osd@%s && systemctl start ceph-osd@%s\n",
			osd.Name, id, where, id, id)
	}
	return names
}
