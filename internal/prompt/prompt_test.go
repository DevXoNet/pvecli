package prompt

import (
	"bytes"
	"strings"
	"testing"

	"pvecli/config"
)

func setup(t *testing.T, terminal bool, input string) *bytes.Buffer {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	var out bytes.Buffer
	oldIn, oldErr, oldTerm := stdin, stderr, isTerminal
	stdin, stderr, isTerminal = strings.NewReader(input), &out, func() bool { return terminal }
	t.Cleanup(func() {
		stdin, stderr, isTerminal = oldIn, oldErr, oldTerm
		_ = config.SetOutputFormat("")
	})
	return &out
}

func TestConfirmAcceptsYes(t *testing.T) {
	out := setup(t, true, "y\n")
	if err := Confirm(false, "Delete X?"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Delete X? [y/N]") {
		t.Fatalf("prompt = %q", out.String())
	}
}

func TestConfirmDefaultsToNo(t *testing.T) {
	for _, answer := range []string{"\n", "n\n", "nope\n", ""} {
		setup(t, true, answer)
		if err := Confirm(false, "Delete X?"); err == nil {
			t.Fatalf("answer %q was accepted", answer)
		}
	}
}

func TestConfirmRefusesWithoutTerminal(t *testing.T) {
	setup(t, false, "y\n")
	err := Confirm(false, "Delete X?")
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfirmRefusesInJSONMode(t *testing.T) {
	setup(t, true, "y\n")
	_ = config.SetOutputFormat(config.OutputFormatJSON)
	if err := Confirm(false, "Delete X?"); err == nil {
		t.Fatal("json mode asked instead of requiring --yes")
	}
}

func TestConfirmAssumeYes(t *testing.T) {
	out := setup(t, false, "")
	if err := Confirm(true, "Delete X?"); err != nil || out.Len() != 0 {
		t.Fatalf("err = %v, prompt = %q", err, out.String())
	}
}

// Security review F2: the label never shows a raw API URL (it may carry
// userinfo); only the host name, or a placeholder.
func TestEnvironmentLabelShowsHostOnly(t *testing.T) {
	for apiURL, want := range map[string]string{
		"https://user:pw@pve.example.com:8006/api2/json": "[env e @ pve.example.com]",
		"pve.example.com:8006":                           "[env e @ unknown host]",
		"user:pw@pve":                                    "[env e @ unknown host]",
	} {
		got := labelFor("e", apiURL)
		if !strings.Contains(got, want) || strings.Contains(got, "pw") {
			t.Errorf("%s: label %q, want %q", apiURL, got, want)
		}
	}
}
