package node

import (
	"bytes"
	"strings"
	"testing"
)

// QA Q10: journal text output is one readable line per entry.
func TestPrintJournal(t *testing.T) {
	var buf bytes.Buffer
	printJournal(&buf, []interface{}{
		map[string]interface{}{"ty": "cursor", "c": "s=1"},
		map[string]interface{}{"id": "pmxcfs", "pid": float64(7), "msg": "notice", "t": float64(0)},
		"plain line",
	})
	got := buf.String()
	if strings.Contains(got, "cursor") || !strings.Contains(got, "pmxcfs[7]: notice") || !strings.Contains(got, "plain line\n") {
		t.Fatalf("journal output = %q", got)
	}
}
