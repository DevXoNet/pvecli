<p align="center">

  ![Code Quality](https://github.com/DevXoNet/pvecli/actions/workflows/quality.yml/badge.svg)
  ![Build](https://img.shields.io/badge/Build-Passing-brightgreen)
  ![Security Scan](https://img.shields.io/badge/Security-Scanner%20Passed-brightgreen)
  ![Static Analysis](https://img.shields.io/badge/SAST-Passed-blueviolet)
  ![Lint](https://img.shields.io/badge/Lint-golangci--lint%20clean-success)
  ![Tests](https://img.shields.io/badge/Tests-Passing-brightgreen)
  ![Go Version](https://img.shields.io/badge/Go-1.26.12-blue)
  ![License](https://img.shields.io/badge/License-Apache%202.0-green)
  ![CodeQL](https://github.com/DevXoNet/pvecli/actions/workflows/codeql.yml/badge.svg)
  ![Security Policy](https://img.shields.io/badge/Security-Policy%20Available-brightgreen)
</p>



# pvecli

`pvecli` is a lightweight, secure, and extensible command-line interface (CLI) designed for efficient management of Proxmox Virtual Environment (PVE) clusters. Built in Go, it provides a unified, developer-friendly way to interact with multiple Proxmox nodes via a REST API, making it ideal for automation, scripting, and daily operations.

## Why pvecli?

Traditional Proxmox cluster management presents several challenges. Administrators often need SSH access to individual nodes, must manually track which VMs reside on which nodes, and rely on separate commands for different operations. While the web UI provides cluster-wide visibility, it's not ideal for automation or scripting workflows.

pvecli addresses these pain points by offering a unified command-line interface that works across your entire cluster. Using Proxmox's REST API and token-based authentication, it eliminates the need for SSH access while providing powerful automation capabilities.

## 🔐 Security Audit

Every commit in `main` and `dev` undergoes:

- CodeQL security analysis  
- govulncheck dependency vulnerability scan  
- staticcheck deep inspection  
- golangci-lint secure coding rules  
- TLS-only API communication  
- No password-based authentication  
- No SSH access required  


## Key Features

**Cluster-Wide Operations**
- Manage VMs and containers across all nodes from a single command
- Automatic node detection - no need to specify where a VM is located
- Real-time cluster health monitoring with resource usage metrics
- Batch operations for cluster-wide updates

**Flexible Output**
- Multiple output formats: JSON, YAML, plain text, and formatted tables
- Structured output perfect for scripting and integration with other tools
- Configurable default format per user preference

**Backup Management**
- Create snapshots to PBS (Proxmox Backup Server) or NFS storage
- Auto-detection of available backup storage
- List and manage existing backups with filtering options

**Advanced Capabilities**
- Guest Agent detection and status reporting
- Pure API-based operation - no direct node access needed
- Built for automation, scripting, and daily operations

## Installation

### Prerequisites
- Go 1.26.12 or later
- Proxmox VE 9.0+ cluster with API access
- API token with appropriate permissions

### Build from source

```bash
git clone https://github.com/DevXoNet/pvecli.git
cd pvecli
make setup
make build
```

The binary will be created as `pvecli` in the current directory.

### Cross-platform builds

```bash
make build-all
```

Binaries for all platforms will be in `_build/` directory.

## Initial Setup

### 1. Create Proxmox API Token

In Proxmox Web UI:
1. Navigate to Datacenter → Permissions → API Tokens
2. Click "Add"
3. Select user (e.g., `root@pam`)
4. Set Token ID (e.g., `cli`)
5. Uncheck "Privilege Separation" for full permissions
6. Copy the generated secret

### 2. Configure pvecli

Run the interactive configuration wizard:

```bash
pvecli config
```

Enter when prompted:
- **Environment name**: Name for this cluster (e.g., `prod`, `dev`, `staging`)
- **API URL**: `https://your-proxmox:8006/api2/json`
- **Token ID**: `root@pam!cli`
- **Token Secret**: `<your-secret>`
- **Skip TLS verification**: `yes` (for self-signed certificates)

Configuration is stored in `~/.devxo/pve.yaml`

### 3. Multi-Cluster Setup (Optional)

To manage multiple Proxmox clusters, add additional environments:

```bash
# Add production cluster
pvecli config
# Enter: prod, https://pve-prod.example.com:8006/api2/json, credentials...

# Add development cluster
pvecli config
# Enter: dev, https://pve-dev.example.com:8006/api2/json, credentials...

# List all configured environments
pvecli config list
```

**Using different environments:**

```bash
# Use default environment
pvecli list

# Use specific environment
pvecli --env prod list
pvecli -e dev start 100
pvecli -e staging cluster
```

### 4. Configure Output Format

pvecli supports multiple output formats that can be configured in `~/.devxo/pve.yaml`:

```yaml
# Output format: text, json, or yaml
output_format: text
```

**Available formats:**
- **text** (default): Human-friendly tables and summaries
- **json**: Structured JSON output, ideal for scripting and automation
- **yaml**: Structured YAML output

Override the configured format for a single command with `--output`/`-o`:

```bash
pvecli cluster                 # human-friendly output
pvecli cluster --output json   # automation
pvecli cluster -o yaml
```

## Quick Start Examples

### Single Cluster

```bash
# List all VMs and containers
pvecli list --table

# Start a VM
pvecli start 100

# Check cluster status
pvecli cluster

# Real-time monitoring
pvecli top
```

### Multi-Cluster Management

```bash
# List VMs in production cluster
pvecli -e prod list --table

# Start VM in development cluster
pvecli -e dev start 100

# Migrate VM in staging cluster
pvecli -e staging migrate 200 node02

# Check status across different clusters
pvecli -e prod cluster
pvecli -e dev cluster
pvecli -e staging cluster
```

## Available Commands

### VM/Container Management
- **list** - List all VMs and containers across the cluster
- **info** - Show detailed VM/container configuration
- **status** - Check VM/container status
- **start** - Start a VM/container
- **stop** - Stop a VM/container
- **reboot** - Reboot a VM/container
- **shutdown** - Gracefully shutdown a VM/container
- **suspend** - Suspend and resume VMs

### Advanced Operations
- **clone** - Clone VM templates (full/linked clones)
- **migrate** - Migrate VM/container to another node
- **backup** - Create and manage backups (PBS/NFS)
- **snapshot** - Create and manage VM snapshots
- **template** - Convert VM to template
- **disk** - Disk management operations

### Monitoring & Management
- **top** - Real-time resource monitoring with graphs
- **task** - Monitor and manage Proxmox tasks
- **cluster** - View cluster information and health
- **ceph** - Inspect Ceph health, OSDs, and pools
- **console** - Interactive console access (VNC/SPICE)

### Configuration
- **config** - Configure pvecli settings and manage multiple cluster environments

### Proxmox VE 9.3
- **guest identity** - Stable guest `uid` plus the cluster id from `/cluster/status`
- **guest restore** - Restore a VM or container, including `--allow-identity-mismatch`, container passwords, and SSH keys
- **guest config** - Set `machine`, NIC `host-tunnel`, guest-agent `sync-time-on-resume`, and container `features`
- **cluster options set** - Next-id unique/enforce policy, API token policy, and base64 consent text
- **cluster nextid** - Next free guest ID under that policy
- **san** - Cluster SAN status, iSCSI initiator, NVMe-oF discovery, and multipath entries
- **storage add/set** - `nvmeof` storages, `snapshot-as-volume-chain`, iSCSI `managed-multipath`, LVM discard-on-remove, content restricted to `vm-vol` / `vm-state` / `ct-vol`, and third-party plugins via `--option`
- **ha** - Affinity rules with `--affinity negative`, node maintenance mode, and `ha migrate --with-conntrack-state`
- **sdn** - Simple-zone VRF and static routes, WireGuard fabric neighbors and interfaces
- **notify matchers** - Nested matcher expressions
- **node journal / access-log / apt-history** - System journal, API access log, and APT transaction history
- **node network set** - `ip-forward` and VRF membership
- **node firewall set** - Opt in to the nftables backend
- **replication** - Jobs with `--skip-freeze-fs`
- **pool vnet** - Add an SDN VNet to a resource pool
- **access tokens** - List API tokens for a user
- **ceph flag / restart / releases** - `noautoscale`, rolling daemon restart, and installable releases including Umbrella
- **backup create** - Manual backup with `--notification-mode none`
- **vm migrate** - `--skip-config-check` and `--with-conntrack-state`
- **start / vm resume / snapshot rollback** - `--sync-time-on-resume`
- **agent time** - Read the guest clock
- **lxc template / lxc resize** - Convert an LVM-backed container and surface resize task failures

Installer, kernel, and packaging-only 9.3 changes stay on the node. Ceph service-key rotation and `pvecm ca rotate` are node commands without a matching API in the 9.3 schema. Growing an existing iSCSI LUN still needs a manual rescan; `san iscsi` reports the initiator.

For detailed documentation on each command, see the [wiki](https://github.com/DevXoNet/pvecli/wiki).

## Safe cluster smoke tests

After building `pvecli`, install the YAML parser and run the non-destructive Python smoke-test suite:

```bash
python3 -m pip install PyYAML
python3 scripts/smoke_test.py --storage Backups
```

Optional arguments:

```bash
python3 scripts/smoke_test.py --env dev --vmid 200 --storage Backups --timeout 60
python3 scripts/smoke_test.py --skip-agent
```

The runner executes every command with `--help`, but functionally runs only an explicit read-only allowlist. Every safe command is executed against the real cluster in `text`, `json`, and `yaml` modes. The runner parses JSON and YAML, rejects JSON fallback in text mode, detects empty output, and records output excerpts for diagnosis. It never starts, stops, reboots, migrates, clones, resizes, updates, deletes, opens consoles, or executes commands inside guests. Results are written to `smoke-report.json`, and the process exits with status `1` when a test fails.

## Disclaimer

`pvecli` is an independent open-source project and is **not affiliated with, endorsed, or sponsored by Proxmox Server Solutions GmbH**.  
All trademarks and product names, including **Proxmox**, are the property of their respective owners.


## License

Licensed under the [Apache License 2.0](./LICENSE).


---
