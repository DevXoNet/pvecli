// Copyright 2025 DevXo part of vByte Ltd //
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package instance

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"
	"pvecli/internal/ssh"
)

var (
	consoleSSHUser    string
	consoleSSHKeyPath string
	consoleSSHPort    int
	consoleSSH        bool
	consoleTerminal   bool
	// consoleAcceptNewHostKeys records unknown host keys on first use.
	consoleAcceptNewHostKeys bool
	consoleVNCViewer         bool
	consoleLocalPort         int
	consoleRemotePort        int
	consoleOpenBrowser       bool
)

var consoleCmd = &cobra.Command{
	SilenceUsage:  true,
	SilenceErrors: true,
	Use:           "console <vmid>",
	Short:         "Open console for VM or LXC container",
	Long: `Access VM/Container console - multiple modes available.

Modes:
1. Browser (default): Prints and opens the noVNC console URL of the Proxmox VE web UI
2. Terminal (--terminal): Opens console directly (qm terminal for VM, pct enter for LXC)
3. VNC Viewer (--vncviewer): SSH tunnel + VNC client; only for VMs with a TCP VNC
   server (args: -vnc 0.0.0.0:<display>) or an explicit --remote-port
4. SSH (--ssh): SSH to the guest itself, at the IP from the QEMU guest agent (VM)
   or the static ip= in the container config (LXC); when no IP is found it
   falls back to SSH on the host node

This command:
1. Automatically detects which node hosts the instance
2. Prints the noVNC URL (browser), creates an SSH tunnel to the node (vncviewer) or
   connects via SSH: to the node (terminal) or to the guest (ssh)
3. Opens console in selected mode

Exit Instructions:
- Terminal mode (VM): Press Ctrl+O to exit, then 'exit' for SSH
- Terminal mode (LXC): Type 'exit' or press Ctrl+D, then 'exit' for SSH
- VNC viewer mode: Press Ctrl+C to close the tunnel
- SSH mode: Type 'exit' or press Ctrl+D

Examples:
  pvecli console 240                    # Browser mode (default)
  pvecli console 240 --terminal         # Terminal mode (qm terminal)
  pvecli console 240 -t                 # Short form
  pvecli console 240 --vncviewer        # VNC client mode
  pvecli console 240 --ssh              # SSH to the guest (host node if it has no IP)
  pvecli console 240 --ssh --user admin # SSH with custom user
  pvecli console 240 --browser=false    # Print the URL only
  pvecli console 240 -v --local-port 12345 # VNC viewer on a custom local port`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		vmid := args[0]
		// The VMID is used in a remote shell command, so it must be a plain number.
		if !isDigits(vmid) {
			return fmt.Errorf("invalid VMID %q", vmid)
		}
		// Load configuration
		cfg, err := config.LoadConfig()
		if err != nil {
			return fmt.Errorf("config error: %w", err)
		}
		client := pve.NewClient(cfg)

		// Get cluster config for SSH settings
		cluster, err := config.GetCurrentCluster()
		if err != nil {
			return err
		}

		// Get SSH settings from config or flags
		sshUser := consoleSSHUser
		if sshUser == "" && cluster.SSHUser != "" {
			sshUser = cluster.SSHUser
		}
		if sshUser == "" {
			sshUser = "root"
		}

		sshKeyPath := consoleSSHKeyPath
		if sshKeyPath == "" && cluster.SSHKeyPath != "" {
			sshKeyPath = cluster.SSHKeyPath
		}
		if sshKeyPath == "" {
			sshKeyPath = ssh.GetDefaultSSHKeyPath()
		}
		sshKeyPath = config.ExpandHome(sshKeyPath)
		// Host keys: every ssh call is told explicitly how to check them, so a
		// laxer setting in the user's ssh config ("no", "ask") does not apply.
		acceptNew, err := cluster.AcceptNewHostKeys(consoleAcceptNewHostKeys)
		if err != nil {
			return err
		}
		hostKeyOpts := hostKeyOptions(acceptNew)

		sshPort := consoleSSHPort
		if sshPort == 0 && cluster.SSHPort != 0 {
			sshPort = cluster.SSHPort
		}
		if sshPort == 0 {
			sshPort = 22
		}

		// Find node and instance type
		output.Progressf("Locating instance %s...\n", vmid)
		node, instanceType, err := FindInstance(client, vmid)
		if err != nil {
			return err
		}

		// SSH mode - connect to the guest IP, or to the host node when there is none
		if (consoleSSH || consoleTerminal) && !term.IsTerminal(int(os.Stdin.Fd())) {
			return fmt.Errorf("console --ssh and --terminal need an interactive terminal")
		}

		if consoleSSH {
			// Try to get VM/container IP
			var vmIP string
			var ipErr error

			if instanceType == "qemu" {
				fmt.Printf("Getting IP from QEMU Guest Agent...\n")
				vmIP, ipErr = client.GetVMIPFromAgent(node, vmid)
			} else {
				fmt.Printf("Getting IP from container config...\n")
				vmIP, ipErr = client.GetContainerIPFromConfig(node, vmid)
			}

			// The address comes from the guest (agent or container config), so it
			// is only used as an SSH target when it is a literal IP address.
			if ipErr == nil && net.ParseIP(vmIP) == nil {
				ipErr = fmt.Errorf("guest reported an invalid IP address %q", vmIP)
			}
			if ipErr != nil || net.ParseIP(vmIP) == nil {
				// Fallback to node SSH
				fmt.Printf("Could not get %s IP: %v\n", instanceType, ipErr)
				fmt.Printf("\nFalling back to node SSH connection...\n")
				fmt.Printf("After connecting, use:\n")
				if instanceType == "qemu" {
					fmt.Printf("  qm terminal %s    (for VM console)\n", vmid)
				} else {
					fmt.Printf("  pct console %s    (for container console)\n", vmid)
				}
				fmt.Println()

				// Get node IP
				nodes, err := client.GetNodes()
				if err != nil {
					return fmt.Errorf("failed to get nodes: %w", err)
				}

				var nodeIP string
				for _, n := range nodes {
					if n.Node == node {
						nodeIP = n.IP
						break
					}
				}

				if nodeIP == "" {
					return fmt.Errorf("could not find IP for node %s", node)
				}

				vmIP = nodeIP
				fmt.Printf("Connecting to node %s (%s) as %s@%s:%d...\n", node, nodeIP, sshUser, nodeIP, sshPort)
			} else {
				fmt.Printf("Found %s %s with IP %s\n", instanceType, vmid, vmIP)
				fmt.Printf("Connecting to %s@%s:%d...\n", sshUser, vmIP, sshPort)
			}

			// Use native SSH client for better terminal handling
			sshCmd := exec.Command("ssh",
				"-i", sshKeyPath,
				"-p", fmt.Sprintf("%d", sshPort),
				"--",
				fmt.Sprintf("%s@%s", sshUser, vmIP),
			)
			sshCmd.Args = withOptions(sshCmd.Args, hostKeyOpts)
			sshCmd.Stdin = os.Stdin
			sshCmd.Stdout = os.Stdout
			sshCmd.Stderr = os.Stderr

			return sshError(fmt.Sprintf("%s@%s", sshUser, vmIP), sshCmd.Run())
		}

		// Terminal mode - direct terminal via SSH (qm terminal for VMs, pct enter for LXC)
		terminalCommand := "qm terminal"
		if instanceType == "lxc" {
			terminalCommand = "pct enter"
		}
		if consoleTerminal {
			// Get node IP
			nodes, err := client.GetNodes()
			if err != nil {
				return fmt.Errorf("failed to get nodes: %w", err)
			}

			var nodeIP string
			for _, n := range nodes {
				if n.Node == node {
					nodeIP = n.IP
					break
				}
			}

			if nodeIP == "" {
				return fmt.Errorf("could not find IP for node %s", node)
			}

			instanceName := "VM"
			if instanceType == "lxc" {
				instanceName = "Container"
			}

			fmt.Printf("Found %s %s on node %s (%s)\n", instanceName, vmid, node, nodeIP)
			fmt.Printf("Opening terminal console via SSH...\n")
			fmt.Printf("\n")

			// Fixed width box - 60 characters
			fmt.Printf("╔══════════════════════════════════════════════════════════╗\n")
			fmt.Printf("║  HOW TO EXIT:                                            ║\n")
			if instanceType == "lxc" {
				fmt.Printf("║  Type 'exit' or press Ctrl+D                             ║\n")
			} else {
				fmt.Printf("║  Press Ctrl+O to exit serial terminal                    ║\n")
			}
			fmt.Printf("║  Then type 'exit' to close SSH                           ║\n")
			fmt.Printf("╚══════════════════════════════════════════════════════════╝\n")
			fmt.Printf("\n")

			// Use qm terminal (VM) or pct console (LXC) command via SSH
			sshTerminalCmd := exec.Command("ssh",
				"-i", sshKeyPath,
				"-p", strconv.Itoa(sshPort),
				"-t", // Force pseudo-terminal allocation
				"--",
				fmt.Sprintf("%s@%s", sshUser, nodeIP),
				fmt.Sprintf("%s %s", terminalCommand, vmid),
			)
			sshTerminalCmd.Args = withOptions(sshTerminalCmd.Args, hostKeyOpts)
			sshTerminalCmd.Stdin = os.Stdin
			sshTerminalCmd.Stdout = os.Stdout
			sshTerminalCmd.Stderr = os.Stderr

			if err := sshTerminalCmd.Run(); err != nil {
				if instanceType == "lxc" {
					fmt.Printf("\n⚠️  LXC console access failed (common issue with unprivileged containers)\n")
					fmt.Printf("💡 Try using browser mode instead:\n")
					fmt.Printf("   pvecli console %s\n\n", vmid)
					fmt.Printf("Or use SSH to the node and run:\n")
					fmt.Printf("   pct enter %s\n\n", vmid)
				}
				return fmt.Errorf("failed to open terminal: %w", sshError(fmt.Sprintf("%s@%s", sshUser, nodeIP), err))
			}

			fmt.Printf("\nTerminal session closed.\n")
			return nil
		}

		if !consoleVNCViewer {
			// Browser mode: the noVNC page is served by Proxmox VE itself, so
			// no tunnel or node lookup is needed; the browser logs in to the web UI.
			novncURL := noVNCURL(cluster.APIURL, "", node, vmid, instanceType)
			fmt.Printf("noVNC Console URL:\n   %s\n", novncURL)
			if consoleOpenBrowser {
				if err := openBrowser(novncURL); err != nil {
					fmt.Printf("Could not open a browser (%v); open the URL above manually.\n", err)
				}
			}
			return nil
		}

		// Get VM config to find VNC display
		vmConfig, err := client.GetInstanceConfig(node, vmid, instanceType)
		if err != nil {
			return fmt.Errorf("failed to get VM config: %w", err)
		}

		// Proxmox VE serves guest consoles through noVNC on its web port; QEMU
		// VNC normally listens only on a unix socket with a one-time ticket.
		// A TCP VNC port exists only when the VM has "args: -vnc host:display".
		qemuArgs, _ := vmConfig["args"].(string)
		remotePort := consoleRemotePort
		if remotePort == 0 {
			if port, ok := vncPortFromArgs(qemuArgs); ok {
				remotePort = port
			}
		}
		if consoleVNCViewer && (instanceType != "qemu" || remotePort == 0) {
			return fmt.Errorf("%s %s has no TCP VNC server, so a VNC viewer cannot connect.\n"+
				"Use the noVNC console instead: pvecli console %s\n"+
				"(or add 'args: -vnc 0.0.0.0:<display>' to the VM, or pass --remote-port)", instanceType, vmid, vmid)
		}

		localPort := consoleLocalPort
		if localPort == 0 {
			localPort = 5900
		}

		// Get node IP
		nodes, err := client.GetNodes()
		if err != nil {
			return fmt.Errorf("failed to get nodes: %w", err)
		}

		var nodeIP string
		for _, n := range nodes {
			if n.Node == node {
				nodeIP = n.IP
				break
			}
		}

		if nodeIP == "" {
			return fmt.Errorf("could not find IP for node %s", node)
		}

		fmt.Printf("Found VM %s on node %s (%s)\n", vmid, node, nodeIP)
		fmt.Printf("VNC port: %d\n", remotePort)
		fmt.Printf("Creating SSH tunnel: localhost:%d -> %s:%d\n", localPort, nodeIP, remotePort)

		// Create SSH tunnel command
		// ssh -L local_port:localhost:remote_port user@node -N -f
		tunnelSpec := fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", localPort, remotePort)
		sshCmd := exec.Command("ssh",
			"-L", tunnelSpec,
			"-i", sshKeyPath,
			"-p", strconv.Itoa(sshPort),
			"-o", "ExitOnForwardFailure=yes",
		)
		tunnelDest := fmt.Sprintf("%s@%s", sshUser, nodeIP)
		sshCmd.Args = append(sshCmd.Args, hostKeyOpts...)
		sshCmd.Args = append(sshCmd.Args, "-N", "--", tunnelDest)

		// Catch Ctrl+C before the tunnel starts, so it is always closed
		// instead of leaving an orphaned "ssh -N" behind.
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(sigChan)

		// Start SSH tunnel
		if err := sshCmd.Start(); err != nil {
			return fmt.Errorf("failed to start SSH tunnel: %w", err)
		}

		// Watch the tunnel process; with ExitOnForwardFailure it exits when the
		// forward cannot be set up.
		tunnelDone := make(chan error, 1)
		go func() { tunnelDone <- sshCmd.Wait() }()
		closeTunnel := func() {
			fmt.Printf("\nClosing SSH tunnel...\n")
			if err := sshCmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				fmt.Printf("Warning: failed to kill SSH process: %v\n", err)
			}
			<-tunnelDone
			fmt.Printf("Tunnel closed. Goodbye!\n")
		}

		// Wait a bit for tunnel to establish
		select {
		case err := <-tunnelDone:
			if err == nil {
				err = fmt.Errorf("ssh exited")
			}
			return fmt.Errorf("SSH tunnel to %s failed: %w", nodeIP, err)
		case <-sigChan:
			closeTunnel()
			return nil
		case <-time.After(1 * time.Second):
		}

		fmt.Printf("SSH tunnel established!\n\n")

		// VNC Viewer mode - open VNC client
		if consoleVNCViewer {
			fmt.Printf("Opening VNC viewer...\n")

			// Try common VNC viewers
			vncViewers := []string{"vncviewer", "vinagre", "krdc", "remmina"}
			var viewerCmd *exec.Cmd
			viewerFound := false

			for _, viewer := range vncViewers {
				if _, err := exec.LookPath(viewer); err == nil {
					fmt.Printf("   Using %s\n", viewer)
					viewerCmd = exec.Command(viewer, fmt.Sprintf("localhost:%d", localPort))
					viewerFound = true
					break
				}
			}

			if !viewerFound {
				fmt.Printf("No VNC viewer found. Please install one of: %v\n", vncViewers)
				fmt.Printf("   Or connect manually to: localhost:%d\n\n", localPort)
			} else {
				if err := viewerCmd.Start(); err != nil {
					fmt.Printf("Failed to start VNC viewer: %v\n", err)
					fmt.Printf("   Connect manually to: localhost:%d\n\n", localPort)
				} else {
					fmt.Printf("VNC viewer started\n\n")
				}
			}

			fmt.Printf("Press Ctrl+C to close the tunnel...\n")

			// Wait for interrupt
			select {
			case <-sigChan:
			case err := <-tunnelDone:
				return tunnelClosedError(nodeIP, err)
			}

			closeTunnel()
			return nil
		}

		return nil
	},
}

// withOptions inserts ssh options right after the program name, before "--".
func withOptions(args, options []string) []string {
	if len(options) == 0 || len(args) == 0 {
		return args
	}
	out := append([]string{args[0]}, options...)
	return append(out, args[1:]...)
}

// sshError explains the exit status 255 that ssh uses for its own failures
// (connection refused, authentication, host key). Other statuses come from
// the remote session and are returned unchanged.
func sshError(target string, err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 255 {
		return fmt.Errorf("ssh to %s failed (exit 255): check that 'ssh %s' works from this machine", target, target)
	}
	if errors.As(err, &exitErr) && exitErr.ExitCode() > 0 {
		// The remote session ended with this status; pass it on like ssh does.
		return &output.ExitError{Code: exitErr.ExitCode()}
	}
	return err
}

// vncPortFromArgs finds the TCP VNC port in QEMU extra args such as
// "-vnc 0.0.0.0:77" (port 5977). Unix-socket VNC has no port.
func vncPortFromArgs(args string) (int, bool) {
	fields := strings.Fields(args)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] != "-vnc" {
			continue
		}
		spec := strings.SplitN(fields[i+1], ",", 2)[0]
		if strings.HasPrefix(spec, "unix:") {
			return 0, false
		}
		colon := strings.LastIndex(spec, ":")
		if colon < 0 {
			return 0, false
		}
		display, err := strconv.Atoi(spec[colon+1:])
		if err != nil || display < 0 {
			return 0, false
		}
		return 5900 + display, true
	}
	return 0, false
}

// tunnelClosedError describes an SSH tunnel that exited on its own.
func tunnelClosedError(nodeIP string, err error) error {
	if err == nil {
		return fmt.Errorf("SSH tunnel to %s closed unexpectedly", nodeIP)
	}
	return fmt.Errorf("SSH tunnel to %s closed unexpectedly: %w", nodeIP, err)
}

// isDigits reports whether s is a non-empty string of ASCII digits.
func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// hostKeyOptions is the ssh option for host key checking: "yes" (unknown
// and changed keys are refused) or, when opted in, "accept-new" (unknown
// keys are recorded, changed keys are still refused).
func hostKeyOptions(acceptNew bool) []string {
	if acceptNew {
		return []string{"-o", "StrictHostKeyChecking=accept-new"}
	}
	return []string{"-o", "StrictHostKeyChecking=yes"}
}

// noVNCURL builds the Proxmox VE web console URL. apiURL is the configured
// API endpoint (https://host:8006/api2/json); the console lives at the web root.
func noVNCURL(apiURL, nodeIP, node, vmid, instanceType string) string {
	base := strings.TrimRight(apiURL, "/")
	base = strings.TrimSuffix(base, "/api2/json")
	base = strings.TrimRight(base, "/")
	if base == "" {
		base = "https://" + net.JoinHostPort(nodeIP, "8006")
	}
	consoleType := "kvm"
	if instanceType == "lxc" {
		consoleType = "lxc"
	}
	query := url.Values{}
	query.Set("console", consoleType)
	query.Set("novnc", "1")
	query.Set("vmid", vmid)
	query.Set("node", node)
	return base + "/?" + query.Encode()
}

// openBrowser opens a URL with the platform's default handler. It never goes
// through a shell, so characters such as & in the URL stay part of it.
func openBrowser(target string) error {
	var name string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		name, args = "open", []string{target}
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", target}
	default:
		name, args = "xdg-open", []string{target}
	}
	return exec.Command(name, args...).Run()
}

func init() {
	consoleCmd.Flags().BoolVar(&consoleSSH, "ssh", false, "SSH to the guest at its IP (guest agent or container ip=); falls back to the host node when no IP is found")
	consoleCmd.Flags().StringVarP(&consoleSSHUser, "user", "u", "", "SSH user (default: from config or 'root')")
	consoleCmd.Flags().StringVarP(&consoleSSHKeyPath, "key", "k", "", "SSH key path (default: from config or ~/.ssh/id_rsa)")
	consoleCmd.Flags().IntVarP(&consoleSSHPort, "port", "p", 0, "SSH port (default: from config or 22)")
	consoleCmd.Flags().BoolVarP(&consoleTerminal, "terminal", "t", false, "Open qm terminal directly (no VNC)")
	consoleCmd.Flags().BoolVar(&consoleAcceptNewHostKeys, "accept-new-host-keys", false,
		"Record the SSH host key of a host missing from ~/.ssh/known_hosts (trust on first use) instead of refusing it; a changed key is still refused")
	consoleCmd.Flags().BoolVarP(&consoleVNCViewer, "vncviewer", "v", false, "Open VNC viewer client (requires vncviewer installed)")
	consoleCmd.Flags().IntVarP(&consoleLocalPort, "local-port", "l", 5900, "Local port for SSH tunnel")
	consoleCmd.Flags().IntVarP(&consoleRemotePort, "remote-port", "r", 0, "Remote VNC port (default: auto-detect)")
	consoleCmd.Flags().BoolVarP(&consoleOpenBrowser, "browser", "b", true, "Open browser automatically (browser mode only)")
}
