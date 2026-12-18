// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package prompt asks for confirmation before destructive operations.
package prompt

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"

	"pvecli/config"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Replaced in tests.
var (
	stdin      io.Reader = os.Stdin
	stderr     io.Writer = os.Stderr
	isTerminal           = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
)

// AddYesFlag registers --yes/-y on a command that asks for confirmation.
func AddYesFlag(cmd *cobra.Command) {
	cmd.Flags().BoolP("yes", "y", false, "Do not ask for confirmation")
}

// ErrCancelled is returned when the user answers anything but yes.
var ErrCancelled = errors.New("cancelled")

// ConfirmCmd asks the question unless the command was run with --yes.
func ConfirmCmd(cmd *cobra.Command, question string) error {
	yes, _ := cmd.Flags().GetBool("yes")
	return Confirm(yes, question)
}

// Confirm asks a yes/no question on the terminal. It returns nil only for an
// explicit yes. Without a terminal, or in json/yaml mode, it refuses unless
// assumeYes is set, so scripts never run a destructive step by accident.
func Confirm(assumeYes bool, question string) error {
	if assumeYes {
		return nil
	}
	_, _ = config.LoadConfig() // makes the configured output format known
	// Name the target cluster, so a wrong --env or default_env is noticed
	// before a destructive step runs.
	question = environmentLabel() + question
	if format := config.GetOutputFormat(); format != config.OutputFormatText {
		return fmt.Errorf("not confirmed: %s\n(pass --yes to confirm; %s output mode cannot ask)", question, format)
	}
	if !isTerminal() {
		return fmt.Errorf("not confirmed: %s\n(pass --yes to confirm; stdin is not a terminal)", question)
	}
	_, _ = fmt.Fprintf(stderr, "%s [y/N]: ", question)
	answer, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && answer == "" {
		return ErrCancelled
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return ErrCancelled
}

// environmentLabel is "[env <name> @ <host>] ", or "" without a config.
func environmentLabel() string {
	cluster, err := config.GetCurrentCluster()
	if err != nil || cluster == nil {
		return ""
	}
	return labelFor(config.GetCurrentEnvironment(), cluster.APIURL)
}

// labelFor builds the label from the environment name and API URL. It shows
// only the host name, never the raw URL, which could carry userinfo.
func labelFor(env, apiURL string) string {
	host := "unknown host"
	if parsed, err := url.Parse(apiURL); err == nil && parsed.Hostname() != "" {
		host = parsed.Hostname()
	}
	return fmt.Sprintf("[env %s @ %s] ", env, host)
}

// Keys lists the keys of form, sorted and comma-separated, for a question
// such as "Change storage local (content, path)?". Keys in skip are left out.
func Keys(form map[string]string, skip ...string) string {
	keys := make([]string, 0, len(form))
	for key := range form {
		if !slices.Contains(skip, key) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return strings.Join(keys, ", ")
}
