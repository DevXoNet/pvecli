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

pvecli addresses these pain points by offering a unified command-line interface that works across your entire cluster. Almost every command uses the Proxmox REST API with token-based authentication. Only `console` and `cluster update` connect to nodes over SSH.

## 🔐 Security Audit

Every commit in `main` and `dev` undergoes:

- CodeQL security analysis  
- govulncheck dependency vulnerability scan  
- staticcheck deep inspection  
- golangci-lint secure coding rules  
- Token-based API authentication (no API passwords)  
- SSH host keys verified against `~/.ssh/known_hosts` (SSH is used only by `console` and `cluster update`)  

The latest technical audit, with findings and their status, is in [docs/audit.md](docs/audit.md).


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
- Create backups (vzdump) to PBS (Proxmox Backup Server) or NFS storage
- Auto-detection of available backup storage
- List and delete existing backups with filtering options

**Advanced Capabilities**
- Guest Agent detection and status reporting
- API-based operation; SSH only for `console` and `cluster update`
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
3. Select a user (preferably a dedicated user such as `automation@pve`)
4. Set Token ID (e.g., `cli`)
5. Keep "Privilege Separation" enabled and grant the token only the roles it needs
   (for read-only use, `PVEAuditor` on `/`). Unchecking it gives the token every
   permission of the user; with `root@pam` that is full control of the cluster.
6. Copy the generated secret. It is shown only once.

### 2. Configure pvecli

Run the interactive configuration wizard:

```bash
pvecli config
```

Enter when prompted:
- **Environment name**: Name for this cluster (e.g., `prod`, `dev`, `staging`)
- **API URL**: a host name or IP (expanded to `https://<host>:8006/api2/json`) or a full URL
- **Token ID**: `automation@pve!cli`
- **Token Secret**: `<your-secret>` (not echoed when typed in a terminal)
- **CA certificate** (optional): path to a copy of the cluster CA
  (`/etc/pve/pve-root-ca.pem`), so the self-signed node certificate is trusted
- **Skip TLS verification**: defaults to `no`. Answer `yes` only on a trusted
  network when you have neither a CA file nor a trusted certificate; see [TLS](#tls) below.
- **SSH settings** (optional): user, key path and port for `console` and `cluster update`
- **Output format**: `text` (default), `json` or `yaml`

Configuration is stored in `~/.devxo/pve.yaml`. The file holds API token secrets:
pvecli writes it with mode `600` (directory `700`) and prints a warning when it
is readable by other users.

### Configuration file reference

```yaml
environments:
  prod:
    api_url: "https://pve-prod.example.com:8006/api2/json"
    token_id: "automation@pve!cli"
    token_secret: "<secret>"
    insecure_skip_verify: false   # true disables TLS certificate checks (prints a warning)
    ca_cert: ~/.devxo/pve-root-ca.pem  # optional: trust this CA (copy of /etc/pve/pve-root-ca.pem)
    ssh_user: root                # optional, default root
    ssh_key_path: ~/.ssh/id_ed25519  # optional; default: the first of ~/.ssh/id_rsa, id_ed25519, id_ecdsa
    ssh_port: 22                  # optional
    ssh_host_key_policy: strict   # optional: strict (default) or accept-new (trust on first use)
default_env: prod
output_format: text               # text, json or yaml
debug: false
```

Paths (`ssh_key_path`, `ca_cert`, and the `--ssh-key`/`--key` flags) may start with `~` or
`~user` and may contain environment variables (`$HOME`, `${XDG_CONFIG_HOME}`); a literal
`$` in a path is therefore expanded too.

`pvecli config list`, `pvecli config get [key]` and `pvecli config set <key> <value>`
(`output_format`, `default_env`, `debug`) read and change it. With one environment it
is the default; with several and no `default_env`, every command fails and asks for
`--env <name>` or `pvecli config set default_env <name>` (no environment is guessed). There is no
environment-variable configuration, except that the standard `HTTPS_PROXY` /
`NO_PROXY` variables are honoured for API requests. pvecli warns on stderr when
`api_url` uses plain `http://` (except for the local host), and when certificate
checks are off while a proxy is in use, because a TLS-inspecting proxy could then
read the API token.

### TLS

With `insecure_skip_verify: false`, pvecli checks the API certificate against the
system trust store plus the optional `ca_cert` file. Proxmox VE installs a
self-signed certificate by default; the simplest secure setup is to copy the
cluster CA from a node (`/etc/pve/pve-root-ca.pem`) and point `ca_cert` at it
(the `pvecli config` wizard asks for it). Alternatives: a trusted certificate on the nodes
(Datacenter → ACME), or `insecure_skip_verify: true`. The last option sends the API
token to whatever answers on that address, so use it only on trusted networks;
pvecli prints a warning on stderr every time it is used.

### SSH

`console` and `cluster update` use SSH key authentication. `cluster update` uses the
key file and, when `SSH_AUTH_SOCK` is set, the keys in ssh-agent (load a
passphrase-protected key with `ssh-add`).

Host keys are checked strictly (OpenSSH `StrictHostKeyChecking=yes`). `cluster update`
checks them against `~/.ssh/known_hosts`. Every `ssh` that `console` runs gets
`-o StrictHostKeyChecking=yes`, which overrides that setting in your `~/.ssh/config`.
Which files and sources ssh trusts (`UserKnownHostsFile`, `VerifyHostKeyDNS`,
`KnownHostsCommand`) still come from your ssh config.

- A host that is **not in known_hosts** is refused. Nothing runs on it. The error
  shows the key fingerprint the host presented.
- A host whose key has **changed** is always refused. The error shows both
  fingerprints and the file and line of the known entry.
- To trust unknown hosts on first use, opt in with `--accept-new-host-keys` (one run)
  or `ssh_host_key_policy: accept-new` (that environment). Their key is then recorded.
  A changed key is still refused.

#### Adding SSH host keys

Add each node's key once, after checking it on a channel you already trust:

```bash
# 1. On the node itself (console, IPMI, or an SSH session you already trust):
ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
# 2. On your workstation: fetch the key over the network into a private file
#    and show its fingerprint
key=$(mktemp)
ssh-keyscan -t ed25519 -p 22 192.0.2.11 > "$key"
ssh-keygen -lf "$key"
# 3. Only if both fingerprints are identical:
cat "$key" >> ~/.ssh/known_hosts; rm -f "$key"
```

pvecli connects to the node IP that the cluster reports (`pvecli cluster` lists them), so add
the entry for that IP. Use the `[ip]:port` form that `ssh-keyscan -p` writes for a port other than 22.

After reinstalling a node, verify its new fingerprint the same way, remove the old entry
with `ssh-keygen -R <node-ip>`, and add the new one.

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
pvecli -e staging migrate 200 --target node02 --wait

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
- **stop** - Stop a VM/container (asks for confirmation)
- **reboot** - Reboot a VM/container and wait until it runs again
- **shutdown** - Gracefully shutdown a VM/container (`--force` stops it after the timeout)
- **vm suspend / vm resume** - Suspend and resume VMs

Power actions wait for their Proxmox task and report its result; `--no-wait` returns
once the task is queued and `--timeout <s>` changes how long to wait.

### Advanced Operations
- **clone** - Clone VM templates (full/linked clones)
- **migrate** - Migrate VM/container to another node
- **backup** - Create (waits for the task; `--no-wait`), list and delete backups. The
  `pbs`/`nfs` shortcuts skip disabled storages; node-local storage such as `local`
  needs `--node`
- **snapshot** - Create, list, roll back and delete snapshots
- **template** - Convert VM to template
- **disk** - Disk management operations

### Monitoring & Management
- **top** - Real-time resource monitoring with graphs
- **task** - Monitor and manage Proxmox tasks
- **cluster** - View cluster information and health
- **ceph** - Inspect Ceph health, OSDs, and pools
- **console** - Console access: noVNC URL of the Proxmox VE web UI (default), `qm terminal`/`pct enter` over SSH (`--terminal`), SSH to the guest/node (`--ssh`), or an SSH tunnel for a VNC viewer (`--vncviewer`, only for VMs with a TCP VNC server)

### Configuration
- **config** - Configure pvecli settings and manage multiple cluster environments

### Proxmox VE 9.3
- **guest identity** - Stable guest `uid` plus the cluster id from `/cluster/status`
- **guest restore** - Restore a VM or container, including `--allow-identity-mismatch`, container passwords (`--password-stdin` keeps them out of the process list), and SSH keys
- **guest config** - Set `machine`, NIC `host-tunnel`, guest-agent `sync-time-on-resume`, and container `features`
- **cluster options set** - Next-id unique/enforce policy, API token policy, and base64 consent text
- **cluster nextid** - Next free guest ID under that policy
- **san** - Cluster SAN status, iSCSI initiator, NVMe-oF discovery, and multipath entries
- **storage add/set** - `nvmeof` storages, `snapshot-as-volume-chain`, iSCSI `managed-multipath`, LVM discard-on-remove, content restricted to `vm-vol` / `vm-state` / `ct-vol`, and third-party plugins via `--option`
- **ha** - Affinity rules with `--affinity negative`, node maintenance mode, and `ha migrate --with-conntrack-state`
- **sdn** - Simple-zone VRF and static routes, WireGuard fabric neighbors and interfaces
- **notify matchers** - Nested matcher expressions
- **node journal / access-log / apt-history** - System journal, API access log, and APT transaction history
- **node network set** - `ip-forward` and VRF membership. Proxmox VE replaces the whole
  interface definition, so pvecli reads the current settings and sends them back with
  the change. Interfaces configured by DHCP or SLAAC are refused, because the update
  would turn them into static/manual. The API has no lock for this call, so pvecli:
  - refuses when the node already has staged changes from someone else (`--allow-pending` adds to them);
  - reads the interface back afterwards and warns about fields that differ;
  - returns the pending diff.

  This narrows, but does not close, the window for a concurrent edit. `node network reload`
  shows the staged diff before it asks, and applies what is staged at that moment, including
  anything staged after the listing. The diff and `ceph restart --dry-run` task logs are
  server text and are printed as they are, without redaction
- **node firewall set** - Opt in to the nftables backend
- **replication** - Jobs with `--skip-freeze-fs`
- **pool vnet** - Add an SDN VNet to a resource pool
- **access tokens** - List API tokens for a user
- **ceph flag / restart / releases** - `noautoscale`, rolling daemon restart, and installable releases including Umbrella.
  `ceph restart --service <type>` restarts that daemon type cluster-wide; `--node <node>`
  restarts only that node's OSDs (`--resume` continues such a run). There are two previews:
  - `--dry-run` asks Proxmox VE. It still sends the request (needs `Sys.Modify` on `/`).
    Proxmox VE runs its checks in a task that only logs the plan; pvecli waits for the task
    (`--timeout`) and prints the log. Nothing is restarted.
  A real restart waits for its task (`--timeout`, default 3600 s) and fails when the task fails;
  `--no-wait` returns the task id at once. After an OSD restart has ended, pvecli warns on
  stderr about OSDs that still have `noout` (Proxmox VE 9.3.1 can leave it after a stopped or
  resumed restart; it also blocks the next OSD restart) and adds `noout_left` to the JSON result.
  After a failed OSD restart task it names OSDs that are left down, with the commands to start
  them (systemd allows 3 starts of `ceph-osd@` in 30 minutes).
  - `--plan` sends only GET requests and lists the daemons in scope, from
    `/cluster/ceph/metadata`. It is an approximation: Proxmox VE decides the order and the
    safety checks during the run.

  Neither preview guarantees that the restart will succeed or is safe
- **backup create** - Manual backup with `--notification-mode none`
- **vm migrate** - `--skip-config-check`, `--with-conntrack-state`, and `--restart` for running containers
- **start / vm resume / snapshot rollback** - `--sync-time-on-resume`
- **agent time** - Read the guest clock
- **lxc template / lxc resize** - Convert an LVM-backed container (asks for confirmation) and surface resize task failures
- **lxc create** - Unprivileged by default (`--privileged` to opt out), root login with your SSH public key (`~/.ssh/id_ed25519.pub`, `id_ecdsa.pub` or `id_rsa.pub`, or `--ssh-public-key-file`), optional root password from `--password-stdin`; waits for the create task
- **vm destroy** - Destroys a **stopped** VM with all its disks, unreferenced disks with its VMID, and its backup/replication/HA entries (`purge=1`, `destroy-unreferenced-disks=1`); refuses running VMs and VMs whose requested HA state is not stopped/disabled/ignored; backup archives are kept; asks for confirmation
- **cluster update** - `apt-get dist-upgrade` on one node at a time (node-name order), stopping at the first failure; `--maintenance` moves HA guests away first. The check step before the confirmation already connects to every node and runs `apt update` (package lists only); with `--accept-new-host-keys` it also records new host keys there

Installer, kernel, and packaging-only 9.3 changes stay on the node. Ceph service-key rotation and `pvecm ca rotate` are node commands without a matching API in the 9.3 schema. Growing an existing iSCSI LUN still needs a manual rescan; `san iscsi` reports the initiator.

For detailed documentation on each command, see the [wiki](https://github.com/DevXoNet/pvecli/wiki).

## Output, errors and exit codes

- `--output/-o text|json|yaml` overrides the configured format for one command.
- In `json`/`yaml` mode stdout carries only the structured document. Progress
  messages (for example from `clone` and `migrate`) go to stderr.
- Errors exit with status `1`. In `text` mode they are printed to stderr as
  `Error: ...`; in `json`/`yaml` mode they are printed to stdout as `{"error": "..."}`.
  A failed Proxmox task is an error too, with the reason from the task log.
- `agent exec` exits with the guest command's exit status.
- A Proxmox task that ends with `WARNINGS: n` counts as success (exit 0); its `WARN:` log
  lines are printed on stderr.
- `list` and `task list` print what they could read when a node does not answer, name the
  missing node on stderr and exit with status `1` (incomplete list).
- `task wait --timeout <seconds>` stops waiting (exit 1) and leaves the task running; without
  it, `task wait` waits until the task ends.
- Commands that delete, interrupt or change infrastructure ask for confirmation. The
  question names the environment and API host, the target and the action, for example
  `[env prod @ pve1.example.com] Shut down qemu 100 on node1? [y/N]`.
  `--yes`/`-y` skips the question. Without a terminal, or in `json`/`yaml` mode, they
  refuse with `not confirmed: ...` unless `--yes` is given, and nothing is sent. These commands ask:
  - guests: stop, shutdown, reboot, vm destroy, vm suspend, vm migrate, vm disk resize,
    lxc resize, snapshot del/rollback, vm/lxc template, guest restore --force, guest config, agent exec;
  - backups: backup create with `--mode stop|suspend`, backup delete;
  - cluster and nodes: cluster update, cluster options set, node network set/reload,
    node firewall set, storage add/set;
  - HA: ha rules create/update/delete, ha migrate, ha maintenance;
  - Ceph: ceph flag, ceph restart (not `--dry-run` or `--plan`);
  - SAN: san multipath add/set/delete, `san multipath overrides --set`;
  - other: notify matchers update/delete, replication update/delete, sdn apply,
    `pool vnet --remove`.

  Commands that only add something, or stage a change that a confirmed command applies
  later, do not ask: start, vm resume, vm clone, lxc create, snapshot, backup create in snapshot
  mode (or without `--mode`: the node's vzdump default applies), replication create,
  notify matchers create, sdn zones/fabrics create/update (applied by `sdn apply`),
  `pool vnet` (adding).
- Commands that act on one node (`node network set/reload`, `node firewall set`,
  `backup create --all`, `lxc create`) need `--node` in a cluster with more than one node.
  Read commands (`node journal`, `san luns`, ...) use the first online node without it;
  each command's `--help` says which of the two applies.
- `node journal` returns the last 100 entries unless `--since`, `--until` or
  `--lastentries` is given. API responses larger than 64 MiB are refused.
- `pvecli --version` prints the version and build.
- Starting a running guest or stopping a stopped one prints
  `instance <id> is already running` / `is not running` to stderr and exits with status `1`.
- A combined result that is only partly available (`sdn fabrics status`) is printed,
  with a warning on stderr, and exits with status `1`.
- `--debug` prints API requests to stderr. Values of password, secret, token and
  key fields are replaced with `<redacted>`.
- pvecli never retries a request that changes something. A read (GET) that times
  out is sent once more. Waiting for a task
  (`--wait`, snapshots, resize, `task wait`) polls the task status, a read-only
  request, and tolerates up to three consecutive failed polls.

Changes between versions, including breaking changes and migration steps, are listed in
[docs/release-notes.md](docs/release-notes.md).

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `read /home/<user>/.devxo/pve.yaml: no such file or directory` | Run `pvecli config`. |
| `x509: certificate signed by unknown authority` | See [TLS](#tls). |
| `environment 'x' not found in config` | Check `pvecli config list`; select with `--env`. |
| `401` / `authentication failure` | Token ID must be `user@realm!tokenid`; check the secret and that the token has not expired. |
| `403` / `Permission check failed` | Grant the token the required role on the right path (Privilege Separation limits the token to its own ACLs). |
| `host key for ... has CHANGED` | The node's SSH key differs from known_hosts. If you reinstalled it, verify the new fingerprint and replace the entry (see [Adding SSH host keys](#adding-ssh-host-keys)); otherwise investigate. |
| `host key for ... is not in ~/.ssh/known_hosts` | Add the verified key (see [Adding SSH host keys](#adding-ssh-host-keys)) or opt in with `--accept-new-host-keys`. |
| `not confirmed: ...` | The command asks for confirmation and there is no terminal, or the output is json/yaml. Add `--yes` after checking the target. |
| `node ... already has staged network changes` | Someone staged a network edit that is not applied. Review it in the web UI, then apply or revert it, or use `--allow-pending`. |
| `the key is passphrase-protected` | Load the key into ssh-agent (`ssh-add <key>`), or use a dedicated key without a passphrase. |
| `QEMU guest agent is not running` | Install and start `qemu-guest-agent` in the VM and enable the agent option. |
| `cannot read status of task ... (it may still be running)` | The task status could not be read three times in a row. Check it with `pvecli task status <upid>`. |

## Development

```bash
make build                 # build ./pvecli
go vet ./...
gofmt -l .                 # must print nothing
go test ./...
go test -race ./...
golangci-lint run          # v2, configured in .golangci.yml
govulncheck ./...
```

Unit tests use `httptest` servers and an in-process SSH server; they never
contact a real cluster. To make sure they cannot read your real configuration,
run them with a throw-away home directory, for example
`HOME=$(mktemp -d) GOPATH=$(go env GOPATH) GOMODCACHE=$(go env GOMODCACHE) GOCACHE=$(go env GOCACHE) go test ./...`.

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
