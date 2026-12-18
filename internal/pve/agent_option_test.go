package pve

import "testing"

// Review: list showed "agent: 1,fstrim_cloned_disks=1" as no agent.
func TestAgentEnabled(t *testing.T) {
	cases := []struct {
		value interface{}
		want  bool
	}{
		{nil, false},
		{float64(1), true},
		{float64(0), false},
		{"1", true},
		{"0", false},
		{"1,fstrim_cloned_disks=1", true},
		{"0,fstrim_cloned_disks=1", false},
		{"enabled=1", true},
		{"enabled=0,type=isa", false},
		{"type=virtio,enabled=1", true},
		{"fstrim_cloned_disks=1", false},
		{"yes,freeze-fs-on-backup=0", true},
		{"on", true},
		{"true", true},
		{"enabled=1x", false},
		{"", false},
	}
	for _, c := range cases {
		if got := AgentEnabled(c.value); got != c.want {
			t.Errorf("AgentEnabled(%#v) = %v, want %v", c.value, got, c.want)
		}
	}
}
