package ceph

import "testing"

// P9: the local plan selects the daemons in scope and marks those running a
// different version than the one installed on their node.
func TestBuildLocalPlan(t *testing.T) {
	meta := map[string]interface{}{
		"mon": map[string]interface{}{
			"a@n1": map[string]interface{}{"name": "a", "hostname": "n1", "ceph_version_short": "20.1.0"},
			"b@n2": map[string]interface{}{"name": "b", "hostname": "n2", "ceph_version_short": "20.2.0"},
		},
		"osd": []interface{}{
			map[string]interface{}{"id": float64(3), "hostname": "n2", "ceph_version_short": "20.2.0"},
		},
		"node": map[string]interface{}{
			"n1": map[string]interface{}{"version": map[string]interface{}{"str": "20.2.0"}},
			"n2": map[string]interface{}{"version": map[string]interface{}{"str": "20.2.0"}},
		},
	}
	plan, err := buildLocalPlan(meta, "mon", "", false)
	if err != nil || len(plan.Daemons) != 2 || !plan.Daemons[0].Outdated || plan.Daemons[1].Outdated {
		t.Fatalf("mon plan = %+v, %v", plan, err)
	}
	plan, _ = buildLocalPlan(meta, "mon", "", true)
	if len(plan.Daemons) != 1 || plan.Daemons[0].Name != "a" {
		t.Errorf("only-outdated = %+v", plan.Daemons)
	}
	plan, _ = buildLocalPlan(meta, "osd", "n2", false)
	if len(plan.Daemons) != 1 || plan.Daemons[0].Name != "osd.3" || plan.Scope != "node n2" {
		t.Errorf("osd plan = %+v", plan)
	}
	// Review F5: a malformed node entry is skipped, not a panic.
	meta["node"] = map[string]interface{}{"n1": "broken"}
	if _, err := buildLocalPlan(meta, "mon", "", false); err != nil {
		t.Errorf("malformed node entry: %v", err)
	}
	if _, err := buildLocalPlan("x", "osd", "", false); err == nil {
		t.Error("bad metadata accepted")
	}
}
