package ceph

import (
	"encoding/json"
	"reflect"
	"testing"
)

// L8: the OSDs with a per-OSD noout are read from the OSD_FLAGS detail lines.
func TestNooutOSDs(t *testing.T) {
	cases := []struct {
		name     string
		status   string
		want     []string
		unparsed bool
	}{
		{"no OSD_FLAGS", `{"health":{"checks":{"AUTH_INSECURE_KEYS_ALLOWED":{"detail":[]}}}}`, nil, false},
		{"empty", `{}`, nil, false},
		// Detail lines as Ceph 19.2 writes them (OSDMap::check_health).
		{"one OSD", `{"health":{"checks":{"OSD_FLAGS":{"summary":{"message":"1 OSDs or CRUSH {nodes, device-classes} have {NOUP,NODOWN,NOIN,NOOUT} flags set"},` +
			`"detail":[{"message":"osd.4 has flags noout"}]}}}}`, []string{"osd.4"}, false},
		{"several flags", `{"health":{"checks":{"OSD_FLAGS":{"detail":[{"message":"osd.12 has flags noin,noout"},` +
			`{"message":"osd.3 has flags noup"},{"message":"osd.2 has flags noout"}]}}}}`, []string{"osd.2", "osd.12"}, false},
		{"only a CRUSH node", `{"health":{"checks":{"OSD_FLAGS":{"detail":[{"message":"host node5 has flags noout"}]}}}}`, nil, true},
		{"no detail", `{"health":{"checks":{"OSD_FLAGS":{"summary":{"message":"x"}}}}}`, nil, true},
	}
	for _, tc := range cases {
		var status interface{}
		if err := json.Unmarshal([]byte(tc.status), &status); err != nil {
			t.Fatal(err)
		}
		got, unparsed := nooutOSDs(status)
		if !reflect.DeepEqual(got, tc.want) || unparsed != tc.unparsed {
			t.Errorf("%s: got %v unparsed=%v, want %v unparsed=%v", tc.name, got, unparsed, tc.want, tc.unparsed)
		}
	}
}

// L11: down OSDs are read from the OSD tree, limited to a host when given;
// names that are not osd.<digits> are ignored because they go into a command.
func TestDownOSDs(t *testing.T) {
	var tree map[string]interface{}
	// Shape as GET /nodes/{node}/ceph/osd returns it on 9.3.1 (homelab).
	data := `{"flags":"sortbitwise","root":{"leaf":0,"children":[{"id":"-1","name":"default","type":"root","children":[
		{"id":"-16","name":"node5","type":"host","children":[{"id":"4","name":"osd.4","type":"osd","host":"node5","status":"down","in":1}]},
		{"id":"-13","name":"node4","type":"host","children":[{"id":"3","name":"osd.3","type":"osd","host":"node4","status":"up","in":1}]},
		{"id":"-5","name":"node2","type":"host","children":[{"id":"1","name":"osd.1","type":"osd","host":"node2","status":"down","in":1},
			{"id":"9","name":"osd.9; rm -rf /","type":"osd","host":"node2","status":"down"}]}]}]}}`
	if err := json.Unmarshal([]byte(data), &tree); err != nil {
		t.Fatal(err)
	}
	want := []downOSD{{"osd.1", "node2"}, {"osd.4", "node5"}}
	if got := downOSDs(tree, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("all hosts: %v, want %v", got, want)
	}
	if got := downOSDs(tree, "node5"); !reflect.DeepEqual(got, want[1:]) {
		t.Errorf("node5: %v", got)
	}
	if got := downOSDs(tree, "node4"); len(got) != 0 {
		t.Errorf("node4: %v", got)
	}
	if got := downOSDs(map[string]interface{}{}, ""); len(got) != 0 {
		t.Errorf("empty: %v", got)
	}
}
