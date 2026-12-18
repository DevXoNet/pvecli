package guest

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func restoreFlags() *cobra.Command {
	cmd := &cobra.Command{Use: "restore"}
	cmd.Flags().String("password", "", "")
	cmd.Flags().Bool("password-stdin", false, "")
	return cmd
}

// M8: the password can come from stdin instead of the command line.
func TestAddPasswordFromStdin(t *testing.T) {
	cmd := restoreFlags()
	cmd.SetIn(strings.NewReader("s3cret pass\nignored\n"))
	if err := cmd.Flags().Set("password-stdin", "true"); err != nil {
		t.Fatal(err)
	}
	form := map[string]string{}
	if err := addPassword(cmd, form); err != nil {
		t.Fatal(err)
	}
	if form["password"] != "s3cret pass" {
		t.Fatalf("password = %q", form["password"])
	}
}

func TestAddPasswordRejectsBothSources(t *testing.T) {
	cmd := restoreFlags()
	cmd.SetIn(strings.NewReader("x\n"))
	_ = cmd.Flags().Set("password-stdin", "true")
	_ = cmd.Flags().Set("password", "y")
	if err := addPassword(cmd, map[string]string{}); err == nil {
		t.Fatal("both password sources were accepted")
	}
}

func TestAddPasswordRejectsEmptyStdin(t *testing.T) {
	cmd := restoreFlags()
	cmd.SetIn(strings.NewReader(""))
	_ = cmd.Flags().Set("password-stdin", "true")
	if err := addPassword(cmd, map[string]string{}); err == nil {
		t.Fatal("empty stdin was accepted")
	}
}

func TestAddPasswordFlagUnchanged(t *testing.T) {
	cmd := restoreFlags()
	_ = cmd.Flags().Set("password", "flag-value")
	form := map[string]string{}
	if err := addPassword(cmd, form); err != nil || form["password"] != "flag-value" {
		t.Fatalf("form = %v, err = %v", form, err)
	}
}
