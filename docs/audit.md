# Technical audit of pvecli

Date: 2026-12-17 · Branch: `9.3` (commit `aaa830f`) · Go 1.26.12

Analysis, prioritised plan and the status of every finding. The "Status" column
reflects the state after the implementation (section 5).

## 1. Scope and method

- All Go code was read (`cmd/`, `config/`, `internal/`), plus the Makefile, Dockerfile,
  docker-compose, CI workflows, README, SECURITY.md and the wiki (`../pvecli.wiki`).
  CLAUDE.md and AGENTS.md did not exist.
- An independent static security audit was done by the `ecc:security-reviewer` agent
  (read only). Its findings were checked against the code; matching ones are merged below,
  new ones are marked "(SR)".
- The tests run with an isolated `HOME` (an empty temporary directory), so that they
  cannot read the real `~/.devxo/pve.yaml` or `~/.ssh`. The tests use only
  `httptest` and in-process servers. No operation was run against a real
  Proxmox cluster; `scripts/smoke_test.py` (which works against a real cluster) was not started.
- **Confirmed** = proven by reading the code and/or by a regression test.
  **Hypothesis** = needs a real Proxmox API to confirm.

### Starting state (before changes)

| Check | Result |
|---|---|
| `go build ./...` | OK |
| `go vet ./...` | OK |
| `gofmt -l .` | clean |
| `go test ./...` | OK (11 packages without tests) |
| `go test -race ./...` | OK |
| `golangci-lint v2.12.2` (the CI version) | 0 issues |
| `staticcheck` | 0 issues |
| `govulncheck` | 0 reachable vulnerabilities; 1 in a module that is not called (L14) |

## 2. Findings

No Critical finding was found.

### High

| ID | File:line | Problem and consequence | Evidence | Solution | Status |
|---|---|---|---|---|---|
| H1 | `internal/ssh/ssh.go:99-121` | The SSH host key check is "fail-open": with a missing/unparsable `~/.ssh/known_hosts` or an unknown `HOME`, `ssh.InsecureIgnoreHostKey()` is used. `cluster update` runs `apt upgrade -y` as root over this connection → MITM without a trace. Contradicts SECURITY.md. | Confirmed | "accept-new" like OpenSSH: an unknown key is written to `known_hosts` (0600), **a changed key is rejected**, a missing `HOME` is an error. Strict mode → P5. | Fixed |
| H2 | `cmd/instance/console.go:186,252,337` | `ssh -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null`: the host key is never checked or saved → MITM on every console and tunnel. | Confirmed | Options removed; interactive `ssh` follows the user's `~/.ssh/config` (asks by default); the background tunnel uses `accept-new` only if the user has not set a stricter/other value (`ssh -G`); `--` before the destination. | Fixed |
| H3 | `cmd/cluster/update.go:135,366`, `internal/ssh/ssh.go:66` | With an empty node IP the address becomes `":22"`, which `net.Dial` reads as **the local machine** → `apt upgrade` can run on the workstation/jump host. IPv6 addresses are formatted wrongly. | Confirmed (code + `net.Dial` semantics) | Refuse an empty host; `net.JoinHostPort`. | Fixed |
| H4 | `cmd/config.go:236-245` | The wizard **disables TLS verification** by default (empty answer = skip). There is no option for an own CA, so a self-signed PVE has no safe alternative. The token is sent with every request. | Confirmed | New default + `ca_cert` option → P1 (needs approval). | Awaiting approval |
| H5 | `internal/pve/client.go:78,97,135,162` | `--debug`/`debug: true` prints all form fields (including `password` from `guest restore` and passwords from `storage --option`) and response bodies on **stdout** → secrets in logs and broken JSON/YAML. | Confirmed | Redaction of sensitive keys; debug to stderr. | Fixed |

### Medium

| ID | File:line | Problem and consequence | Evidence | Solution | Status |
|---|---|---|---|---|---|
| M1 | `internal/pve/client.go:104-113`, `cmd/root.go:140-209` | Every error containing "not running"/"already running" becomes a `FriendlyError` with the ID taken from the second-to-last path segment. For `/qemu/100/agent/ping` this gives "instance agent is not running" and JSON `{"vmid":"agent"}`. The logic in root is duplicated. | Confirmed (test) | Friendly messages only for `/{qemu,lxc}/{vmid}/status/{action}`; a shared helper. | Fixed |
| M2 | `cmd/instance/console.go` (12 places), `cmd/lxc/lxc.go:53-68`, `cmd/oci/oci.go:54-105` | Errors are printed and `nil` is returned → **exit code 0 on failure**. | Confirmed | Return the error. | Fixed |
| M3 | `cmd/cluster/update.go:404-481` | A failed `apt upgrade` on a node → exit 0. | Confirmed | Summary, then an error with the number of failures. | Fixed |
| M4 | `cmd/instance/console.go:401-424` | The noVNC URL is built from `api_url` (`…/api2/json/?console=kvm…`) → invalid; for LXC `console=kvm` instead of `lxc`. On Windows `cmd /c start` cuts the URL at `&`; on Linux, when `xdg-open` fails, `open` (openvt) is started. | Confirmed | Remove `/api2/json`, correct type, browser by `runtime.GOOS`. | Fixed |
| M5 | `cmd/vm/clone.go`, `cmd/vm/migrate.go`, `cmd/instance/console.go` | Progress text on stdout also in JSON/YAML mode → the output cannot be parsed. | Confirmed | In JSON/YAML mode progress goes to stderr; text mode is unchanged. | Fixed |
| M6 | `internal/pve/nodes.go:231-264`, `internal/pve/qemu.go:30-58,96` | Looking up a VMID reads **the config of every VM** on every node (N+1 requests); `VMActionForm` repeats the lookup. | Confirmed (a test counts the requests) | Look up by the list only; no repeated lookup. | Fixed |
| M7 | `internal/pve/nodes.go:137-160` | `WaitForTask` stops at the first transient error and reports "failed" while the task keeps running; the timeout counts iterations, not time. | Confirmed (test) | Wall-clock deadline; up to 3 consecutive errors while **reading** the status are tolerated (write requests are never repeated). | Fixed |
| M8 | `cmd/guest/guest.go:120,276` | The password for `guest restore` is only a CLI argument → visible in `ps`, history, CI logs. | Confirmed | New flag `--password-stdin` (added). | Fixed |
| M9 | `cmd/config.go:233-235` | The token secret is typed with echo. | Confirmed | `term.ReadPassword` on a terminal. | Fixed |
| M10 | `cmd/config.go:187,293` | A new configuration gets output `json`, the question about the format is not asked, and the documentation says "text". | Confirmed | Empty value → a question with default `text`. | Fixed |
| M11 | `docker-compose.yml`, `Dockerfile:34-37` | Compose mounts the config at `~/.pvecli/config.yaml`, the code reads `~/.devxo/pve.yaml`; `PVECLI_*` env variables are read nowhere. The Docker setup does not work. | Confirmed (grep) | Path corrected; unsupported env variables removed. | Fixed |
| M12 | `cmd/node/node.go:22-24,69-150`, `cmd/storage/backup.go:181-185`, `:55,156` (SR) | Changing commands without `--node` act on "the first online node"; `backup list/delete` use `nodes[0]` without checking that it is online. | Confirmed | P3 (needs approval). For `backup` the first online node is used (does not change the target in a healthy cluster). | Partly fixed (`backup`); the rest → P3 |
| M13 | many commands | No confirmation for destructive operations (`snapshot rollback/del`, `backup delete`, `stop`, `guest restore --force`, `ha rules delete`, `san multipath delete`, `notify/replication delete`, `sdn apply`, `node network reload`, `ceph restart`). | Confirmed | P2 (breaks scripts). | Awaiting approval |
| M14 | `cmd/cluster/update.go:384,355-414` | `apt upgrade` instead of `apt full-upgrade` (the Proxmox recommendation); continues after a failure; no maintenance mode. | Confirmed (code); the risk of a partial upgrade is a hypothesis | P4. | Awaiting approval |
| M15 | `config/config.go:180-214` | `~/.devxo` is created with 0755; the file is written with `O_TRUNC` (an interruption = lost configuration). | Confirmed | 0700; temporary file + `rename`. | Fixed |
| M16 | `cmd/guest/guest.go:79-95` | `guest restore`: errors from `FindVM` other than "not found" are swallowed and the type silently becomes `qemu`. | Confirmed (code); the consequence is a hypothesis | `ErrNotFound`; other errors are returned. | Fixed |

### Low

| ID | File:line | Problem | Solution | Status |
|---|---|---|---|---|
| L1 | `cmd/agent/agent.go:169-173` | `agent exec` without `SilenceErrors` → the error is printed twice. | `SilenceErrors: true`. | Fixed |
| L2 | `cmd/task/task.go:81-93` | Sorting only when the count > `--limit`; `--limit 0` → empty list. | Always sort; limit when >0. | Fixed |
| L3 | `cmd/task/task.go:256` | `task log --follow` has no effect. | Marked as deprecated. | Fixed |
| L4 | `cmd/monitoring/top.go:61-63,165-170` | Ctrl+C leaves the terminal in `cbreak -echo`; `--interval 0` → an endless loop of requests. | `stty -g` save/restore, SIGINT/SIGTERM, interval ≥ 1. | Fixed |
| L5 | `internal/pve/nodes.go:46,49`, `cmd/storage/backup.go:78,81,150,153` | Unchecked type assertions → panic. | comma-ok. | Fixed |
| L6 | `cmd/instance/console.go:122-176`, `internal/pve/lxc.go:70-78` | `console --ssh` uses an IP from the guest agent/LXC config (controlled by the guest) without validation. | `net.ParseIP`, otherwise fall back to the node. | Fixed |
| L7 | `cmd/instance/console.go:243` | VMID in a remote shell command; mitigated (it must match a real VMID). | ASCII digits only (`-5`/`+5` are refused). | Fixed |
| L8 | `internal/pve/oci.go:17` | `repository` not escaped in the query (`&` adds parameters). The older methods do not escape segments either (hygiene). | `url.Values`; `seg()` for node/vmid/snapname. | Fixed |
| L9 | `README.md` | "No SSH access required" (console and cluster update use SSH), `migrate 200 node02` (needs `--target`), "VNC/SPICE", advice about Privilege Separation without a warning; SSH/TLS/troubleshooting missing. | README updated. | Fixed |
| L10 | `.github/workflows/*.yml`, `Dockerfile:24` | `quality.yml` without `permissions:`; no `-race`; actions not pinned by SHA; `alpine:latest`; tools `@latest`. | `permissions`, `-race`, `go mod verify`; pin → P7. | Fixed (partly; pin → P7) |
| L11 | `cmd/instance/snapshot.go:31-34` | Help example without the required `--name`. | Corrected. | Fixed |
| L12 | `main.go:20-23` | `version`/`build` from ldflags are not shown. | P6. | Proposal |
| L13 | `config/config.go:115-118` | No warning for a group/world-readable file with tokens. | Warning on stderr. | Fixed |
| L14 | `go.mod` | govulncheck GO-2026-5932 (`x/crypto/openpgp`): not imported; fixed only in a pseudo-version. | No change. | No change |
| L15 | `internal/pve/client.go:59-61` | The own `http.Transport` ignores `HTTPS_PROXY`; no context/cancellation. | Not changed (it would redirect traffic); documented. | Documented |
| L16 (SR) | `internal/ssh/ssh.go:36-47` | The error while reading/parsing the key (e.g. a key with a passphrase) is lost → "no valid authentication methods" without a reason; no ssh-agent. | Return the real cause. | Fixed |
| L17 (SR) | `cmd/instance/console.go:337-351` | The tunnel is reported as "established" after a fixed `sleep 1` without a check; the process is not `Wait`ed (zombie). | Check that ssh still runs; `Wait` after `Kill`. | Fixed |

### Hypotheses

| ID | Place | Description |
|---|---|---|
| HYP1 | `internal/pve/nodes.go:205` | `DeleteBackup` sends the volid (`storage:backup/vzdump-…`) with an unescaped `/` in the path. If the PVE router does not accept it, the deletion will give 501/404. Not changed (escaping could change the behaviour too); needs a test PVE. |
| HYP2 | `internal/pve/client.go:164` | Errors from write requests include the whole response body; if PVE echoes submitted parameters, a value could be shown. Not observed. |

### Checked and fine

- **No automatic retries** of API requests. Repetitions exist only when polling a status
  (`WaitForTask`, `agent exec-status`, `task wait`), which is read only.
- `cluster update` requires `--yes` in JSON/YAML mode and asks in text mode.
- `backup delete` checks that the volume is a backup archive; `snapshot del` checks that it exists.
- The configuration file is written with 0600; the Authorization header is never logged.
- `exec.Command` never goes through a shell; `agent exec` sends argv.
- The commands in `cluster update` are constants.

## 3. Proposals that need approval

| ID | Proposal | Why approval |
|---|---|---|
| P1 | TLS: the wizard verifies the certificate by default; `ca_cert` option; a warning on stderr with `insecure_skip_verify: true`. | Changes a default and the output. |
| P2 | Confirmation for destructive commands (M13) with `--yes/-y`; in JSON/YAML mode without `--yes` → error. | Breaks scripts. |
| P3 | The changing `node …` commands and `backup create` require `--node` with >1 node. | Breaks calls without `--node`. |
| P4 | `cluster update`: `apt full-upgrade`, stop at the first failure, optional HA maintenance mode. | Changes what runs on production. |
| P5 | Strict SSH mode without TOFU (`ssh_strict_host_key: true`). | New behaviour. |
| P6 | `pvecli --version`. | New functionality. |
| P7 | Pin GitHub Actions by SHA and the Docker image by digest. | Needs a maintenance process. |

## 4. Plan

1. **API client** (`internal/pve`): M1, H5, M6, M7, M16, L5, L8 + regression tests with `httptest`.
2. **SSH** (`internal/ssh`): H1, H3, L16 + tests with an in-process SSH server.
3. **Console**: H2, M2, M4, L6, L7, L17.
4. **CLI behaviour**: M2 (lxc/oci), M3, M5, M12 (backup), L1–L4, L11.
5. **Config**: M8, M9, M10, M15, L13.
6. **Deploy/CI/documentation**: M11, L10, L9, CLAUDE.md.
7. Independent review (code quality + security agents) of the real diff, corrections, full verification.

After every step: `go build`, `go vet`, `go test` (isolated HOME), `gofmt`.

## 5. Result

All findings with the status "Fixed" are implemented in the working copy (no commit).
H4, M13, M14, L12 and the rest of M12/L10 await a decision on P1–P7.

### Independent review of the diff

Agents run: `ecc:go-reviewer` (quality) and `ecc:security-reviewer` (security).
The `ecc:planner` agent was **not** used: the plan in section 4 was written by hand.
Every finding was checked in the code before a correction.

| Review finding | Check | Action |
|---|---|---|
| `FindVMIDOnNode`/`FindNodeByVMID` turn an unreachable node into "not found" → the pre-check of `clone --new-id` and `restore` can miss an existing guest | Confirmed | The listing error is returned (it is not `ErrNotFound`); test `TestFindNodeByVMIDReportsUnreadableNode` |
| `accept-new` on the command line overrides a stricter `StrictHostKeyChecking` from `~/.ssh/config` | Confirmed | See H2 |
| The VMID check accepts `-5`/`+5` | Confirmed | `isDigits`; test `TestIsDigits` |
| A tunnel that dies after the first second leaves the command waiting for Ctrl+C and exits with 0 | Confirmed (pre-existing) | `select` on a signal and on the end of the ssh process → error |
| `known_hosts` without a final newline → the new entry is glued on | Confirmed | A `\n` is added; test `TestAppendKnownHostAddsMissingNewline` |
| An existing `~/.devxo` with 0755 is not tightened | Confirmed | A warning on stderr if the directory is writable by others (permissions are not changed automatically) |
| The redaction list misses `ticket`, `authkey`, `input-data` | Confirmed (by name) | Added; `pass` covers `password`/`passphrase` |
| `go test -count=2 ./config/` fails (`TestLoadConfig_MissingFile`) | Confirmed, **existed before** (checked on a clean tree) | The test resets the `cfg` cache |
| IP from the guest agent with a prefix/zone | Not a problem: `GetVMIPFromAgent` returns bare IPv4 only (`qemu.go:196`) | — |
| Redaction of query strings and bodies in debug | Potential; no current GET carries a secret | Left open (low) |
| `nodeIP` from the API is not validated | Hypothesis; after `--` it cannot inject options | Left open (low) |
| `WaitForTask` with timeout ≤ 0 makes one request | Nit | No change |

### Final verification (isolated HOME, no real cluster)

| Check | Result |
|---|---|
| `gofmt -l .` | clean |
| `go build ./...` | OK |
| `go vet ./...` | OK |
| `go mod verify` | all modules verified |
| `go test ./...` | 16/16 packages OK |
| `go test -race -count=2 ./...` | OK |
| `golangci-lint run` (v2.12.2) | 0 issues |
| `staticcheck ./...` | 0 issues |
| `govulncheck ./...` | 0 reachable vulnerabilities (L14 stays informational) |

Not run: `scripts/smoke_test.py` and any commands against a real Proxmox
(as required). The behaviour of the SSH console, the noVNC URL and `cluster update` against
a real node was checked with unit tests only → a manual check in a test cluster is recommended.

### Publicly visible behaviour changes

- Errors in `console`, `lxc templates`, `oci`, a partly failed `cluster update` → exit 1 (was 0).
- SSH: a changed host key → refused (was accepted without a check). After a reinstall: `ssh-keygen -R <ip>`.
- JSON/YAML: the progress lines of `clone`/`migrate`/`console` are on stderr.
- `--debug` writes to stderr and hides secrets.
- `top --interval 0` → error; `task list` always sorts; `--limit 0` = no limit; `task log --follow` is deprecated.
- New: `guest restore --password-stdin`; hidden input of the token secret; the wizard asks for the output format.
- Later stages (6–7):
  - confirmation/`--yes` for destructive commands;
  - `--node` is required for node operations in a cluster with more than one node;
  - action commands wait for their task (`--no-wait`/`--timeout`);
  - extra positional arguments are an error;
  - friendly messages (`already running` and similar) are on stderr;
  - `agent exec` returns the guest's exit code;
  - `ceph restart --node X --service <not osd>` is an error (before: a silent cluster-wide restart);
  - `node network set` refuses DHCP/SLAAC interfaces;
  - a partial `sdn fabrics status` gives exit 1;
  - warnings on stderr for an `http://` api_url and for insecure + proxy.

## 6. Second stage: P1–P7 and QA against the real cluster (2026-12-17)

With the user's approval P1–P7 were implemented:

- P1: `ca_cert`, the wizard verifies TLS by default, a warning with `insecure_skip_verify`.
- P2: confirmation with `--yes/-y` for destructive commands (`internal/prompt`).
- P3: `RequireNode` for `node network set/reload`, `node firewall set` and `backup create`.
- P4: `cluster update` uses `dist-upgrade`, stops at the first error and has `--maintenance`.
- P5: `ssh_strict_host_key`, ssh-agent.
- P6: `--version`.
- P7: pinning by SHA/digest.

After that, every command was QA-tested as a real user on the cluster (node1, own test guests 9901–9904 and 9910, cloned from the templates). All test resources and PBS archives were deleted at the end.

### QA findings and status

| ID | Finding | Status |
|---|---|---|
| Q1 | `list --node <nonexistent>` → empty success | fixed: error |
| Q2 | `status` shows type "VM" for a container | fixed |
| Q3 | invalid VMID | fixed: clear error |
| Q4/Q11 | double error and usage dump | fixed |
| Q5/Q10 | `task list`, `node journal`: raw dump | fixed: table / lines like journalctl |
| Q6 | misleading message from PVE | not in pvecli |
| Q7 | `ceph health` does not show which checks fail | fixed |
| Q8 | unpredictable order of nodes | fixed: sorting |
| Q9 | `node journal` without a limit → OOM (5 GB RSS) | fixed: 100 lines by default, 64 MiB limit per response |
| Q12/Q13 | `pbs`/`nfs` picks a disabled storage | fixed |
| Q14 | `sdn fabrics status` returns an index with exit 0 | fixed |
| Q15 | `top` without a TTY / with `-o json` | fixed: error |
| Q16 | the examples in `clone` | fixed |
| Q18/Q18b | power actions do not wait for the task; "already running" is exit 0 | fixed: waiting, `--no-wait`/`--timeout` |
| Q19 | `agent exec` does not pass on the exit code | fixed |
| Q20/Q22 | raw JSON or an empty message on API errors | fixed (`apiError`) |
| Q21 | no `snapshot list` | added |
| Q23 | text of the refusal on confirmation | fixed |
| Q24 | rollback output | fixed |
| Q25 | suspend shows "running" | fixed: `paused` |
| Q26 | friendly errors on stdout | fixed: stderr |
| Q27/Q34 | migrate without hints; no `--restart` for CTs; the cause is only in the task log | fixed |
| Q28 | `backup create` does not wait; silent `local` | fixed |
| Q29 | backup list/delete on node-local storage through a random node | fixed: requires `--node` |
| Q30 | `guest restore` reports success on a failed task | fixed |
| Q32/Q33/Q36 | `task: null`; resize message; `lxc template` without confirmation | fixed |
| Q35 | a slow GET fails after 20 s | fixed: one retry, for GET only |
| Q37 | `console` builds a tunnel to 59xx where nothing listens | fixed: noVNC URL; `--vncviewer` only with TCP VNC |
| Q38 | `console --ssh/--terminal` without a TTY; "exit status 255" | fixed |
| Q39 | `shutdown --force` missing | added |
| — | positional arguments are ignored (`node journal node1` reads another node) | fixed: error |
| Q17/Q31 | no `lxc create` and `vm destroy` | proposal (new functionality) |

### Not checked against the cluster

The auto mode classifier refused cluster-wide operations, including their validation paths: HA rules, migrate and maintenance; notify; replication; san multipath; sdn apply and zones/fabrics create; node network/firewall set and reload; ceph flag/restart; cluster options set; storage add/set; pool vnet.

`cluster update` was not run: its check step runs `apt update` on all 5 nodes.

The QA runner from the scratchpad (`q`) uses the real `~/.devxo/pve.yaml` and is therefore NOT isolated. It was switched off and is no longer used for these checks.

Instead, `cmd/isolation_test.go` checks the commands above locally:

- `TestMain` sets a temporary HOME with a configuration that points only to an `httptest` server. It clears the proxy variables and `SSH_AUTH_SOCK`.
- `TestIsolationUsesTemporaryConfig` checks that the configuration and `api_url` are the test ones.
- Without `--yes`, 8 destructive commands refuse and send no request that changes anything: ha rules delete, ha maintenance enable, sdn apply, node network reload, replication delete, san multipath delete, notify matchers delete, ceph restart.
- `node network set/reload` and `node firewall set` without `--node` in a 2-node cluster give an error without sending anything.
- With `--yes` or with valid flags, 13 commands send exactly one expected request (method, path and parameters) to the mock.
- The whole test suite passes in a network namespace with loopback only (`unshare -n`), where the real cluster is unreachable.

Remaining risk: the mock tests prove what pvecli sends, but not that Proxmox VE accepts these parameters. The check against the official schema is in section 7.

`cluster update` is not run in the mock tests either, because it opens SSH. Its logic is covered with a fake runner in `cmd/cluster`.

## 7. Third stage: compatibility with the official API schema (2026-12-17)

Source: the official API schema `https://pve.proxmox.com/pve-docs/api-viewer/apidoc.js` (Last-Modified 25 Nov 2026), which is for Proxmox VE 9.3.1 according to `pve-admin-guide.html` on the same site. The project targets 9.3. For semantics that the schema does not describe, the official source code from git.proxmox.com was read:
- `pve-manager` `PVE/API2/Network.pm`;
- `pve-storage` `src/PVE/API2/Storage/Config.pm`;
- `pve-ha-manager` `src/PVE/API2/HA/Rules.pm`.

No request was sent to the cluster.

### Method

- `scripts/pve_api_subset.py` generates `cmd/testdata/pve-api-9.3.1-subset.json` (157 paths) from the schema. The fixture is generated, not edited by hand. Overrides are documented with their source.
- The mock server in `cmd/isolation_test.go` validates every request (`cmd/apischema_test.go`): the path exists, the method is allowed, there are no unknown parameters, the required ones are given, enum/boolean/integer values are valid, `oneOf` variants are chosen by `type`.
- `TestAPISchemaValidator` proves that the validator rejects wrong requests.
- Static check: all 99 API paths in `internal/pve` with a determinable path exist in the schema with the right method.

### Results

| ID | Finding | Evidence | Status |
|---|---|---|---|
| S1 | `ceph restart` sends `service-type` | schema: `service-type` is required, enum mon/mgr/mds/osd; per node osd only | compatible |
| S2 | `pool vnet` sends `PUT /pools` with `poolid` and `network=vnet/<zone>/<vnet>` | schema: `network` (`pve-pool-network-list`), `poolid` is required | compatible |
| S3 | **`node network set`** does not send the required `type`, so 9.3 rejects the request. If only `type` is added, `update_network` sets `method=manual` and removes the IPv4 address when there is no `address`; the management bridge is left without an IP after reload | schema + `Network.pm` `update_network` | **fixed**: read-modify-write (`UpdateNodeNetwork`/`networkUpdateForm`), no `cidr` together with `address`; tests `TestNodeNetworkSetKeepsAddressing`, `TestNetworkUpdateForm` |
| S4 | `ceph restart --node` without `--service` sends a request without the required `service-type` | schema | **fixed**: `service-type=osd` |
| S5 | `ceph restart --node X --service mon` silently restarts the mons of **the whole cluster** (wrong context) | code | **fixed**: error; test `TestCephRestartScope` |
| S6 | `--resume` without `--node` → a parameter the cluster-wide endpoint does not have | schema | **fixed**: local error |
| S7 | `storage set` without `type`: the schema shows it as required | `Config.pm` `resolve_type` takes the type from the existing storage | false positive; override in the generator |
| S8 | `ha rules update`: the schema requires `type` | the CLI already reads the rule's type (`existingRuleType`) | compatible |
| S9 | `ceph restart --dry-run` is not local: it sends a POST, needs `Sys.Modify` on `/` and starts a task that only logs the plan. The CLI printed the UPID, and the help said "Print the restart plan" | schema (`dry-run`, `returns: string`, permissions) | help and README fixed; the behaviour was not changed |

### Proposals (awaiting approval, not implemented)

| ID | Proposal |
|---|---|
| P8 | `ceph restart --dry-run` waits for the task and prints the plan from the task log. It still sends a POST. |
| P9 | `ceph restart --plan`: a local approximate preview with GET only (`/cluster/ceph/metadata`), without a request that changes anything and without the server's safety checks. |
| Q17/Q31 | `lxc create`, `vm destroy`: new functionality, a future improvement. |
| P10 | Confirmation (`--yes`) for `vm migrate --restart`, `backup create --mode stop/suspend`, `node firewall set`, `storage set` (security review S3). Behaviour change: scripts without `--yes` will stop. |
| P11 | `ssh_strict_host_key: true` by default for `cluster update`, or showing the fingerprint and `--yes` for a new host (security review S4a). Behaviour change. |

### Code review (agent `ecc:go-reviewer`, the whole diff)

No high findings. Every finding was checked against the code or the official Proxmox source code.

| ID | Finding | Check | Status |
|---|---|---|---|
| R1 | `node network set` on a DHCP/SLAAC interface would turn it into static/manual | `Network.pm`: `method = address ? static : manual` | **fixed**: refused when `method`/`method6` is other than static/manual; `TestNetworkUpdateFormRefusesDHCP` |
| R2 | a partial `sdn fabrics status` gives exit 0 | code | **fixed**: `PartialError`, the data is shown, a warning on stderr, exit 1 |
| R3 | on a timeout of the HA wait the node stays in maintenance without a message; on a failed `leaveMaintenance` the hint is missing | code | **fixed**: `prepareMaintenance` disables maintenance on failure; a hint in both cases; `TestPrepareMaintenanceUndoesOnTimeout` |
| R4 | the validator picks a template by map order; the mock returns UPID/`[]` regardless of the real shape of the response | code | **fixed**: sorted templates; the response shape comes from `returns` in the schema (the generator records it) |
| R5 | friendly messages in text mode go to stderr (they were on stdout) | code | **documented** as a behaviour change (the exit code is the same) |
| R6 | Ctrl+C in the first second of `console --vncviewer` leaves `ssh -N` hanging | code | **fixed**: `signal.Notify` before `Start()` |
| R7 | `snapshot list` builds the path without escaping | code | **fixed** (`url.PathEscape`) |
| R8 | a storage without the `shared` field is treated as local and requires `--node` | hypothesis; the API returns `shared` for every storage | no change (the safe direction) |
| R9 | `ExpandHome` expands only `~/` | code | no change; documented |

### Security review (agent `ecc:security-reviewer`, after the code review fixes)

No critical/high findings. Every finding was checked in the code.

| ID | Priority | Finding | Status |
|---|---|---|---|
| S1 | medium | `TestNewClient_NoAuthMethods`/`InvalidKeyPath` do not isolate HOME and `SSH_AUTH_SOCK`; with an agent holding keys they would dial localhost:22 and write to the real `~/.ssh/known_hosts` | **fixed**: `isolatedHome(t)` |
| S2 | medium | the confirmation questions do not name the environment/cluster | **fixed**: prefix `[env <name> @ <host>]`; `TestConfirmationNamesEnvironment` |
| S3 | medium | without confirmation: `vm migrate --restart`, `backup create --mode stop/suspend`, `shutdown`/`reboot`/`suspend`, `disk resize`, `storage add/set`, `node firewall set`, `ceph flag set`, `ha rules create/update`, `ha migrate`, `cluster options set`, `agent exec`, `guest config --set` | **proposal P10**: adding confirmations is a change in public behaviour (scripts without `--yes` will stop); awaiting approval. Minimum: `migrate --restart`, `backup --mode stop/suspend`, `node firewall set`, `storage set` |
| S4 | medium | `cluster update`: (a) TOFU by default; (b) the upgrade order depends on the order in which the checks finish; (c) an empty/unreadable `ha-manager status` is treated as "no HA services" | (b) **fixed**: sorting by name; (c) **fixed**: requires the quorum line, `TestEnterMaintenanceRefusesUnreadableStatus`; (a) **proposal P11**: strict by default is a behaviour change; for now it is documented (`ssh_strict_host_key`) and included in the lab plan |
| S5 | low | the proxy warning was only for insecure; `http://` through a proxy also exposes the token | **fixed**, test case added |
| S6 | low | `scrubSecrets` was missing in `doRequest` (query); the keys `otp`/`totp` were missing | **fixed**: query values are masked; `otp`/`totp` with an exact match (`hotplug` contains "otp"); `TestQuerySecretsScrubbedAndOTPKey`. `AgentExec` sends no secret keys; the guest command is user input (documented in the help) |
| S7 | low | `agent.go` builds the path without `seg()` | **fixed** |
| S8 | low, hypothesis | `node network set`: no digest/optimistic locking, a concurrent edit in the UI can be overwritten | the 9.3.1 API does not accept `digest` for this PUT; the risk remains, described in the lab plan |

### Reassessment of L14, L15, redaction, nodeIP

| ID | Real impact | Action |
|---|---|---|
| L14 | GO-2026-5932 (`x/crypto/openpgp`): pvecli does not import `openpgp` (`go list -deps`), symbol scan: 0. The module-level finding still fails scanners/policies. | **fixed**: `x/crypto` v0.58.0 → v0.62.0 (tagged; also brings `x/sys` v0.51.0, `x/term` v0.49.0); `govulncheck -scan module`: No vulnerabilities found |
| L15 | The proxy is honoured (`ProxyFromEnvironment`). Two real risks: (a) an `http://` api_url sends the token unencrypted; (b) with `insecure_skip_verify` and a TLS-inspecting proxy the token is readable. Context/cancellation: Ctrl+C ends the process, the task in PVE continues, which is expected for a CLI. | **fixed**: `warnTransportRisks` warns on stderr about (a) outside loopback and about (b); `TestWarnTransportRisks` |
| Redaction | Debug prints bodies only on an error; keys holding secrets are masked. If Proxmox repeats a rejected value in a message under another key, it reaches the terminal/logs. | **fixed**: `scrubSecrets` removes the values of secret parameters from the body before debug and before `apiError`; `TestSecretValueNotEchoedInErrors` |
| nodeIP | All SSH targets (`cluster update`, `console`) go through `GetNodes`, which accepts only a literal IP (`net.ParseIP`) and has a test; `ssh` always gets `--`. The `cluster` overview shows the IP without a check, as text only. | checked, fine; no change |

### Lab verification

The plan is in [docs/lab-verification.md](lab-verification.md): prerequisites, a separate HOME and lab token, exact commands, expected results, checks afterwards and rollback for `node network set`, `ceph restart` and the SSH logic of `cluster update`. Not run at this stage (see section 10 and later).

### Checks (after all fixes)

| Check | Environment | Result |
|---|---|---|
| `gofmt -l .` | network namespace without network (`unshare -n`) | empty |
| `go vet ./...` | netns | OK |
| `go test -race -count=1 ./...` | netns; the lab/real API is not reachable from it (checked) | all packages `ok` |
| `go mod tidy` / `go mod verify` | local, `GOFLAGS=-mod=mod` from the cache | no changes / all modules verified |
| golangci-lint v2.12.2 | local | 0 issues |
| staticcheck | local | no findings |
| govulncheck (symbol and `-scan module`) | **outside** the netns: uses the public database vuln.go.dev; not a runtime test | No vulnerabilities found |

The mock tests check the requests against the official 9.3.1 schema and the shape of the responses. They do **not** prove compatibility with a real Proxmox; that is what the lab plan is for.

### Progress at this stage

- [x] Tasks 1–3: schema, mock validation, dry-run.
- [x] Code review (R1–R9) and fixes.
- [x] Security review (S1–S8) and fixes; S3 → P10 and S4(a) → P11 await approval.
- [x] L14, L15, redaction, nodeIP.
- [x] Full checks.
- [x] Lab verification plan ([lab-verification.md](lab-verification.md)), not run at this stage.

**Next step:** a person runs the lab plan in a lab; a decision on P8–P11; Q17/Q31 stay future improvements.

### Release blockers

1. The lab verification has not been done: `node network set` (read-modify-write), `ceph restart` (scope/dry-run/resume) and the SSH logic of `cluster update` (TOFU/strict, maintenance).
2. Decisions on changes to public behaviour: P10 (more confirmations), P11 (strict host key by default).
3. The changes are not committed; the release notes must describe the behaviour changes (section "Publicly visible behaviour changes").

## 8. Stage 8: P8–P11, S8/R8/R9, Q17/Q31 (approved by the user)

The user approved the changes to public behaviour for P8–P11. Compatibility and migration are described in [release-notes.md](release-notes.md).

### Done

| ID | Change | Check |
|---|---|---|
| P11 | The SSH host key is strict by default: an unknown and a changed key lead to a refusal (`HostKeyError` with the fingerprint, file:line of the known key, how to check and add it). `console` passes `-o StrictHostKeyChecking=yes` to every `ssh`, whatever `~/.ssh/config` says. Opt-in TOFU: `--accept-new-host-keys` / `ssh_host_key_policy: accept-new`; a changed key is refused even then. `ssh_strict_host_key` no longer has an effect (`false` does **not** enable TOFU). README: "Adding SSH host keys". | `internal/ssh`: unknown/changed (also with opt-in)/pre-added key/agent, all with an isolated HOME and known_hosts; `TestAcceptNewHostKeys`, `TestHostKeyOptions`; end-to-end `TestClusterUpdateHostKeyPolicyEndToEnd` (the real command, mock API, SSH server on 127.0.0.1, isolated known_hosts) |
| P10 | Confirmation for 22 more commands: shutdown, reboot, vm suspend/migrate/disk resize, lxc resize, backup create `--mode stop/suspend`, agent exec, guest config, storage add/set, node firewall set, node network set, ceph flag, cluster options set, ha rules create/update, ha migrate, san multipath add/set/overrides `--set`. The question names the environment and the API host, the target and the action. Refused without a TTY or in json/yaml, before the first request that changes anything. The full list and the commands that do not ask (they only add or stage) are in the README. | `TestDestructiveCommandsHaveYesFlag`, `TestClusterWriteCommandsRefuseWithoutYes` (30 cases, 0 change requests sent), `TestConfirmedCommandsSendWithYes`, `TestConfirmationNamesEnvironment` |
| S8 | The API has no `digest` or lock for `PUT /nodes/{node}/network/{iface}`: checked in the 9.3.1 schema and in `Network.pm` (a server-side lock only, during one write). Measures: (1) refuse when other staged changes exist (`changes` from `GET /nodes/{node}/network`), `--allow-pending`; (2) read again after the write: `mismatch`/`unverified`; (3) the staged diff in the result and before `reload`. **Residual risk:** an edit between the read and the write is overwritten. The check after the write detects only some of these cases and is not an atomic protection. | `TestNodeNetworkSetRefusesWithPendingChanges`, `TestCompareNetworkFields`, `TestPendingNetworkChanges` |
| R8 | `shared` is accepted as a number, a boolean or a string; when missing, by the storage type. The `@SHARED_STORAGE` list and `shared=1` come from pve-storage `Plugin.pm`, lines 44 and 693. Proxmox sets `shared=1` for the network types, so the scenario from the review is not reached. The change is defensive. | `TestIsShared` |
| R9 | `ExpandHome`: `~`, `~/`, `~user/`, `$VAR`/`${VAR}`. An unknown user leaves the path as it is. | `TestExpandHomeVariants` |
| P8 | `ceph restart --dry-run` sends a POST, waits for the task (`--timeout`), shows its log (the Proxmox VE plan) and returns an error if the task is not OK. | `TestCephRestartPlanAndDryRun` |
| P9 | `ceph restart --plan` uses GET only (`/cluster/ceph/metadata`) and shows an approximate list; `--only-outdated` is an approximation by version. The output says explicitly that it is not the server's plan and does not guarantee success or safety. It cannot be combined with `--dry-run`/`--resume`. | `TestCephRestartPlanAndDryRun` (0 change requests), `TestBuildLocalPlan` |

### Final code review (agent `ecc:go-reviewer`, stage 8)

| ID | Priority | Finding | Status |
|---|---|---|---|
| F1 | high, reproduced | a node with several host key types (Proxmox: rsa/ecdsa/ed25519) and only ed25519 in known_hosts → the Go client negotiates ecdsa → a false "CHANGED" refusal | **fixed**: `knownHostAlgorithms` limits `HostKeyAlgorithms` to the types in known_hosts for that host; `TestKnownHostWithSeveralServerKeyTypes` (fails without the fix, checked) |
| F2 | medium | `pool vnet --remove`, `replication update`, `notify matchers update` write without confirmation; the release notes claimed "all" | **fixed**: confirmations; the text in the release notes/README made precise |
| F3 | medium | `cluster update` runs `apt update` (and with opt-in records host keys) before the confirmation | documented in the help and README; the behaviour is intentional (the check is needed to show what will be upgraded) |
| F4 | medium | tests with weaker assertions than their names | **fixed**: e2e checks "is not in" + fingerprint and "CHANGED" + unchanged known_hosts; refusal without a terminal in text mode; 8 more commands in the refusal list; a mutex for `mockNodeIPs` |
| F5 | low | an unchecked type assertion in `plan.go` (panic on bad data); `$` in paths is expanded | **fixed** (comma-ok + test); the expansion is documented in the README |
| F6 | low, hypothesis | `haServicesOn` depends on the text format of `ha-manager status` | row 8a in the lab plan |

### Final security review (agent `ecc:security-reviewer`, after the code review fixes)

No critical/high findings.

| ID | Priority | Finding | Status |
|---|---|---|---|
| F1 | medium | SECURITY.md claimed that `console` is strict "regardless of ssh config"; the code overrides only `StrictHostKeyChecking`, while `UserKnownHostsFile`/`VerifyHostKeyDNS`/`KnownHostsCommand` come from the ssh config | **fixed in the documentation** (README, SECURITY.md). Strict + `UserKnownHostsFile /dev/null` leads to a refusal, i.e. fail-closed. The other sources are the user's choice. |
| F2 | low | the label in the confirmation would show the raw `api_url` (possibly with userinfo) if it cannot be parsed | **fixed**: hostname only, or "unknown host"; `TestEnvironmentLabelShowsHostOnly` |
| F3 | low | a known RSA key allowed a SHA-1 signature (`ssh-rsa`) | **fixed**: rsa-sha2-512/256 only; `TestRSAKeyNeverAllowsSHA1` |
| F4 | low, hypothesis | `--dry-run` relies on the server honouring `dry-run=1`; if a version ignored it, a real restart would follow without a question | residual risk. The parameter is in the official 9.3.1 schema of the same endpoint. Checked in the lab plan (section 2, rows 4–5) before a release. **Closed in the lab on 2026-12-18 (C3).** |
| F5 | low | the README procedure used a predictable `/tmp/node1.key` | **fixed**: `mktemp` |
| F6 | low | TOCTOU between the check for staged changes and reload/write | residual risk, already described in the README, the release notes and the text of the reload question |
| F7 | low | the task log and the staged diff are printed without redaction | documented in the README (server text) |

### Q17/Q31

`lxc create` and `vm destroy` are not implemented. The requirements in the audit are only "there is no such command". Product decisions are missing, so there are concrete questions for the user (see the report).
**Update:** implemented in stage 10 (section 9) according to the user's decisions.

### Checks (final, after all stage 8 fixes)

| Check | Environment | Result |
|---|---|---|
| `gofmt -l .` | network namespace without network | empty |
| `go vet ./...` | netns | OK |
| `go test -race -count=1 ./...` | netns; the real API is unreachable (checked) | 19/19 packages `ok` |
| `go mod tidy` / `go mod verify` | local | no changes / all modules verified |
| golangci-lint v2.12.2 | local | 0 issues |
| staticcheck | local | no findings |
| `go build` + `--help` of the changed commands | netns, empty temporary HOME | the help matches the behaviour |
| govulncheck (symbol and `-scan module`) | outside the netns; uses the public database vuln.go.dev, not a runtime test | No vulnerabilities found |

The locally checked SSH logic of `cluster update` (`TestClusterUpdateHostKeyPolicyEndToEnd`) uses an in-process SSH server, not the OpenSSH of a Proxmox node. This does not replace the lab plan.

### Checkpoint
- [x] P11, P10, S8, R8, R9, P8, P9 with tests.
- [x] README, CLI help, CLAUDE.md, SECURITY.md, release notes, lab plan.
- [x] Final code review (F1–F6), then security review (F1–F7), fixes.
- [x] Full checks.
- [x] Q17/Q31: decided by the user and implemented in stage 10 (section 9).
- [ ] Lab verification (`docs/lab-verification.md`): not run at this stage; it needs separate permission and a lab environment. (Later partly run, see section 10 and after.)

### Release blockers
1. The lab verification has not been done. It covers: `node network set` (read-modify-write, staged changes), `ceph restart` (scope, whether `--dry-run` honours `dry-run=1` (security F4), `--plan`), SSH of `cluster update` against the OpenSSH of PVE (strict, TOFU, changed key, several key types) and the format of `ha-manager status` (review F6).
2. The release notes describe breaking changes. Before a release a decision on the version (major) and a review of the migration text are needed.
3. The changes are not committed (as instructed).

## 9. Stage 10: discrepancies from the wiki review, Q17/Q31 (approved by the user)

The user approved fixing the six discrepancies found while updating the wiki (stage 9)
and answered Q17/Q31:
- Q17 `vm destroy`: remove everything, but only when the machine is stopped.
- Q31 `lxc create`: the password is optional, an SSH key by default, the container is unprivileged by default.

### Discrepancies

| ID | Was | Now | Test |
|---|---|---|---|
| W1 | `console --ssh` help: "SSH console to the host node"; the code connects to the guest's IP | the help and Long describe the guest and the fallback to the node | `TestHelpMatchesBehaviour` |
| W2 | `list`: `agent: 1,fstrim_cloned_disks=1` → `NO` | `pve.AgentEnabled` reads the `enabled` field (and the bare first value) in the format from the schema, boolean values 1/yes/on/true | `TestAgentEnabled`, `TestListsReportUnreadableNodes` (mock config with this form) |
| W3 | `list`/`task list`: an unreachable node is skipped, exit 0 | the partial result is printed, stderr names the node, exit 1 (`output.ExitError`, like `sdn fabrics status`) | `TestListsReportUnreadableNodes` |
| W4 | `task wait` without a timeout | `--timeout <s>` (0 = no limit, the default); negative → error; the task is not stopped | `TestTaskWaitTimeout` |
| W5 | without `default_env` a random environment is chosen (Go map order) | one environment → that one; several → an error with the names and `--env`/`config set default_env`; `config list/get` shows "(not set …)" | `TestNoDefaultEnvWithSeveralEnvironments`, `TestSingleEnvironmentIsDefault`, `TestExplicitDefaultEnvIsKept` |
| W6 | `--node` help says "first online node" also for commands with `RequireNode` | every subcommand of `node`/`san` has its own `--node` with exact text; `san status` and `san multipath` (cluster-wide) accept `--node` as a deprecated no-op | `TestHelpMatchesBehaviour` |

### Q17: `vm destroy <vmid>`

- `DELETE /nodes/{node}/qemu/{vmid}?purge=1&destroy-unreferenced-disks=1` (the parameters and the `VM.Allocate` permission were checked in the 9.3.1 schema; added to `cmd/testdata/pve-api-9.3.1-subset.json` with `scripts/pve_api_subset.py --add`, the other endpoints unchanged). `skiplock` is never sent.
- Before the request: `GET .../status/current`. Refused if `status` ≠ `stopped`, if `qmpstatus` is not `stopped`, if HA is `managed` with state `started`/`migrate`/`relocate`, if the ID is a container, or if the status cannot be read (fail closed). The CLI never stops a VM.
- Confirmation (`--yes`), waiting for the task (`--timeout` 600, `--no-wait`).
- Backup archives are **not** deleted (purge removes only the entries in jobs). Described in the help, README and wiki. Confirmed by the user on 2026-12-18.
- A VM can be started between the check and the DELETE. Proxmox VE itself refuses to destroy a running VM: **confirmed in the lab** (section 10, B3: `VM 9901 is running - destroy failed`).
- HA: after lab finding L1 the **requested** state is checked too (`GET /cluster/ha/resources/vm:<id>`, permission `Sys.Audit`); only `stopped`/`disabled`/`ignored` are allowed, missing = `started` (the schema default).

### Q31: `lxc create <ctid>`

- `POST /nodes/{node}/lxc` (already in the schema subset); `--node` through `RequireNode`; refused if the ID is taken or the check cannot be made.
- `unprivileged=1` always explicit (in 9.3.1 this is also the server default on create); `--privileged` → `0` and a warning on stderr.
- `features=nesting=1` for unprivileged, like the web UI (can be changed with `--features`). Confirmed by the user on 2026-12-18.
- SSH key by default: the first of `~/.ssh/id_ed25519.pub`, `id_ecdsa.pub`, `id_rsa.pub`, or `--ssh-public-key-file` (repeatable). Every line is parsed with `ssh.ParseAuthorizedKey`; a file with `PRIVATE KEY` is refused; limit 64 KiB.
- Password: only `--password-stdin` (at least 5 characters per the schema), no flag with a value. With `--no-ssh-key` the password is required. The output shows only `password_set`.
- No confirmation: the command only adds (the rule from stage 8).

### Checks

| Check | Environment | Result |
|---|---|---|
| `gofmt -l .` | local | empty |
| `go vet ./...` | local | OK |
| `go test -race -count=1 ./...` | network namespace without network (loopback only), temporary HOME | 19/19 packages `ok` |
| golangci-lint v2.12.2 | local | 0 issues |
| staticcheck | local | no findings |
| govulncheck | uses the public database vuln.go.dev | No vulnerabilities found |
| `go mod tidy` / `go mod verify` | local | no changes / all modules verified |
| wiki: commands, flags (`wikicheck`), coverage | help from the new binary, offline, empty HOME | 133 commands documented, 0 problems |

Not run: nothing against a real Proxmox VE. `vm destroy` and `lxc create` were checked only with the mock, which validates the requests against the 9.3.1 schema. Rows were added to the lab plan.

## 10. Lab verification (stage 10, homelab, 2026-12-17)

Permitted by the user: cluster `DevXo-dev` (PVE 9.3.1, 5 nodes, HA with watchdog fencing, Ceph), environment `homelab` from `~/.devxo/pve.yaml`.
Condition: nothing existing is deleted or changed; only what was created for the test is deleted. Test resources: VMs 9901, 9902 (clones of template 9004 in `ceph-lab`, on node5), extra disks `vm-9901-disk-9`/`vm-9902-disk-9`, disabled backup jobs `pvecli-lab-9901/9902`, HA resources for them, containers 9910–9912. Everything was deleted; `ceph-lab` contains only the unrelated `vm-202-*`, as before the test.

| Row | Check | Result |
|---|---|---|
| A1 | `cluster`, `list -o json` | OK, exit 0; `AGENT` matches the configurations (`enabled=1,fstrim_cloned_disks=1` → YES, `enabled=0,...` → NO, `1` → YES) |
| A2 | `task list`, `task wait <finished task> --timeout 5`, `--timeout -1` | OK / OK / refused |
| A3 | `task wait <vzcreate task> --timeout 1` | `still running after 1 seconds`, exit 1; then without a limit → OK |
| B1 | `vm destroy 9901 --yes` on a running VM | refused with `is running`, exit 1 |
| B2 | DELETE directly through `pvesh` on a running VM (bypasses pvecli) | Proxmox VE: `VM 9901 is running - destroy failed`; nothing was deleted |
| B3 | a stopped VM + `ha-manager add --state started`, right after it `vm destroy --yes` | **L1, finding:** the VM was deleted. `status/current.ha.state` shows the state of the HA manager, which lags: 2 s after `set --state started` it is still `request_stop`. Fixed (above); repeated with 9902 → refused with `requested state "started"` |
| B4 | `vm destroy 9902` without `--yes` (no TTY, and in json) | refused with `not confirmed`; the question names the environment, the host, the VM and the consequences |
| B5 | `vm destroy 9902 --yes` (HA state stopped) | exit 0; deleted: `disk-0`, cloudinit, `disk-9` (unreferenced), the HA resource, the backup job (purge also removes the empty job); again → `not found` |
| B6 | `lxc create 9910` (default key `~/.ssh/id_rsa.pub`) | `unprivileged: 1`, `features: nesting=1`, the key in `authorized_keys`, root without a password (`L`), DHCP IP, SSH login with the key works |
| B7 | `lxc create 9911 --no-ssh-key --password-stdin` | `password_set: true`, `passwd -S` → `P`, no `.ssh` |
| B8 | `lxc create 9912 --privileged` | a warning on stderr; the container was created privileged. **L2, finding:** the task ends with `WARNINGS: 1` (`Systemd 257 detected. You may need to enable nesting.`) and pvecli reports an error, exit 1: general behaviour of `WaitForTask`; awaiting a decision |
| B9 | ID taken, private key, no `--node` | three refusals, nothing sent |
| S2 | `cluster update` with an empty known_hosts (isolated HOME) | 5/5 refused with `is not in known_hosts; nothing was run`, the known_hosts file stays empty |
| S3 | known_hosts with only the ed25519 key of node1 (the server also offers ecdsa/rsa) | node1 passes (F1 confirmed), the others are refused; without `--yes` → `not confirmed` |
| S4 | `--accept-new-host-keys` | 4 entries; each matches the verified key in the user's `~/.ssh/known_hosts` |
| S5/S5a | a fake ecdsa key for node5; with the flag and with `ssh_host_key_policy: accept-new` | `has CHANGED` with both fingerprints and file:line; known_hosts unchanged |
| S8a | format of `ha-manager status` | `quorum OK`, `service vm:<id> (<node>, <state>)`: matches `haServicesOn` (review F6 confirmed) |

Observation **L3**: when only some of the nodes were checked, `cluster update` still asks "Apply these updates now?" without saying for which nodes. Proposal: the question lists the nodes.

Not run (affects existing infrastructure; awaiting a separate decision): section 1 (`node network set/reload`), section 2 (`ceph restart`, including whether the server honours `dry-run=1`), section 3 rows 6–11 (`cluster update --yes`, a real `dist-upgrade`; all 5 nodes have 10 updates). Row 3.1 (a key with a passphrase) was not run: it needs a change to `authorized_keys` on the nodes.

### Decisions after the lab

The user approved L2 and L3; implemented:
- **L2:** `WaitForTask` and `task wait` accept `WARNINGS: n` as success; the `WARN:` lines from the end of the log go to stderr (`pve.WarningWriter`), and `task wait` also returns them in JSON (`warnings`). Tests: `TestWaitForTaskAcceptsWarnings` (the log is the same as in the lab), `TestIsTaskWarnings`.
- **L3:** the `cluster update` question names the nodes to be upgraded and the unchecked ones, which will not be touched. Test: `TestApplyQuestionNamesNodes`.

### Lab verification, part 2: `ceph restart` and `cluster update` (2026-12-18)

Ceph: squid 19.2.7, 5 mon, 3 mgr, 5 OSDs (one per node), pools with size 3/min_size 2. Health `HEALTH_ERR` only because of `AUTH_INSECURE_*` (insecure auth keys; the configuration was not touched); 161 PGs `active+clean`.

| Row | Check | Result |
|---|---|---|
| C1 | `--node node5 --service mon` / `--resume` without `--node` / without `--yes` | three refusals without a request |
| C2 | `--plan` (node5 and mgr) with `--debug` | only 1 GET (`/cluster/ceph/metadata`); the lists match `ceph osd tree` and the mgrs |
| C3 | `--service mgr --dry-run`, `--node node5 --dry-run`, `--service osd --dry-run --only-outdated` | tasks OK, the log is the server's plan (`[DRY-RUN] ... no daemons were restarted`); `ActiveEnterTimestamp` of all mgr/osd unchanged → **security F4 closed: the server honours `dry-run=1`** |
| C4 | `--node node5 --yes`, then `task wait` | osd.4 restarted; noout only on osd.4 and removed; PGs briefly `undersized+degraded`, then 161 `active+clean`. Proxmox VE notes that `AUTH_INSECURE_*` do not block a rolling restart |
| C5 | `--service mgr --yes` | node1 → node3 → node5 one at a time; mgr available (1 active + 2 standby) |
| C6 | interrupt and `--resume` | run on 2026-12-18, see "C6 and L4 live" below; findings L6/L7 (Proxmox) |

**L4 (approved and implemented on 2026-12-18, see below):** `ceph restart --yes` returned only the UPID (documented in the wiki) and did not wait for the task. This does not follow the rule "UPID → WaitForTask". Proposal: wait by default, with `--no-wait` and `--timeout`.

`cluster update`: updates were only samba libraries (security) and a keyring on the 5 nodes.

| Row | Check | Result |
|---|---|---|
| U1 | `cluster update --maintenance --yes` | **L5, finding:** node1 enters maintenance, but HA does not move stopped services (`service vm:210 (node1, stopped)` stays); pvecli waits for all services → 15 min timeout → maintenance is removed, node1 not upgraded, node2–5 skipped, exit 1 (row 11 "maintenance timeout" confirmed: the node does not stay in maintenance; HA placement unchanged). Fix: `haServicesOn` does not count `stopped`/`disabled`/`ignored`; test `TestHAServicesOnSkipsRestingServices` |
| U2 | again, with the L5 fix | node1→node5 one at a time: maintenance → `dist-upgrade` (`--force-confdef --force-confold`, one operation per node in `history.log`) → maintenance off; 5/5 successful, exit 0 |
| U3 | checks afterwards | the same versions on all 5 nodes, 0 pending updates, quorum 5/5, no node in maintenance, HA placement as before, Ceph 161 `active+clean`, no reboot needed (no `reboot-required`) |
| U4 | `cluster update --yes` on an up-to-date cluster | "All nodes are up to date!", exit 0 |
| U9 | broken dpkg on node2 (a temporary file in `apt.conf.d`) | not run: the action was blocked by the session's safety guard; awaiting explicit approval |

Remaining: network (section 1), by the user's decision later; U9 (broken dpkg), see above. C6 and L4 were done on 2026-12-18 (see below).

### Decisions of 2026-12-18

The user approved C6, L4 and the two choices that had not been confirmed yet:
- **L4:** a real `ceph restart` waits for its task (`WaitForTask`; `--timeout`, default 3600 s, shared with `--dry-run`, which was 300 before; `--timeout` ≤ 0 is refused before the request). A failed task → `ceph restart: task failed ...`, exit 1. `WARNINGS: n` is success (L2). `--no-wait` returns `task_id` at once. The output is `PrintSuccess` with `task_id` and `node`, not the bare UPID. Test: `TestCephRestartWaitsForTask` (waiting, `--no-wait` without reading the status, a failed task, `--timeout 0` without a request). `taskExit` was added to the mock.
- `nesting=1` by default for an unprivileged `lxc create`: confirmed.
- `vm destroy` does not delete backup archives: confirmed.

### C6 and L4 live (2026-12-18, homelab, pve-manager 9.3.1, Ceph 19.2.7)

Starting state: flags `sortbitwise,recovery_deletes,purged_snapdirs,pglog_hardlimit`, no OSD with `noout`, no `pve/ceph-bulk-restart/*`, 161 PGs `active+clean`, health only `AUTH_INSECURE_*`. The binary was built from the current diff (with L4).

| Row | Step | Result |
|---|---|---|
| C6a | `ceph restart --node node5 --yes --no-wait -o json` | exit 0, `task_id`/`node`, the status was not read (L4 `--no-wait`) |
| C6b | after `[1/1] restarting osd.4`: `pvesh delete /nodes/node5/tasks/<UPID>` (= task stop) | the task: `received SIGTERM, aborting bulk-restart`. Checkpoint `{"noout_active":1,"noout_owned":["4"],"plan":["osd.4"],"next_index":0}`. **L6:** `unsetting 'noout' … failed … partial read`, osd.4 keeps `noout` |
| C6c | `ceph restart --node node5 --resume --yes -o json` (after 161 `active+clean`) | pvecli waits for the task (L4 live), 8 s, `Ceph restart finished`, exit 0. Log: `resuming … starting at index 0`, osd.4 restarted, `TASK OK`, checkpoint deleted. **L7:** the `noout` on osd.4 was **not** removed (`OSD_FLAGS` in health) |
| C6d | rollback: `ceph osd rm-noout osd.4` (the flag was created by the test) | no OSD with `noout`, no checkpoint, 161 `active+clean`, health only `AUTH_INSECURE_*` as before |

**L6 (Proxmox VE):** when the task is stopped, the SIGTERM handler of `PVE::Ceph::Services::with_noout` calls `osd unset-group`, but the mon command fails with `partial read` (probably the signal interrupts the current rados operation). The endpoint's description promises that a stop removes `noout`. Not checked whether this happens on every interruption (one attempt was made).

**L7 (Proxmox VE):** `resume=1` passes the saved `noout_owned` to `with_noout`, but that function first keeps only the OSDs **without** the flag (`unflagged_noout_osds`). The already flagged osd.4 drops out, the list is empty and the restart runs without `set`/`unset` → the flag stays forever. The comment in `API2/Ceph.pm` ("a resumed run unsets exactly what was set") does not match the code.

Consequence: after an interrupted per-node restart, `noout` stays on the OSDs until someone removes it by hand. If such an OSD fails later, Ceph does not mark it `out` and does not start recovery. A fresh restart (without `--resume`) would not remove it either, because the OSD is already flagged.

**L8 (approved and implemented on 2026-12-18, see below):** proposal: after `ceph restart --node` (on success, on error and with `--resume`) pvecli reads the flags of the node's OSDs and, if `noout` is left, warns on stderr with the command to fix it (`ceph osd rm-noout osd.N`). It needs a read permission and is a behaviour change. Separately: report L6/L7 to Proxmox (bugzilla).

### L8: warning about a leftover `noout` (2026-12-18)

- After an OSD task has ended (`--node` or `--service osd`; OK or `task failed …`), `finishRestart` calls `checkLeftoverNoout` (`cmd/ceph/noout.go`): `GET /cluster/ceph/status` → health check `OSD_FLAGS`, lines `osd.N has flags …noout…`. With `--node` only the OSDs of that node remain (`GET /cluster/ceph/metadata`, `buildLocalPlan`).
- Result: a warning on stderr with `ceph osd rm-noout osd.N …` and `noout_left` in JSON. The exit code does not change. A failed read → only a warning. `OSD_FLAGS` without a line for a single OSD (a flag on a CRUSH node/device class) → a general warning to check `ceph health detail`.
- No check with `--no-wait`, `--dry-run`, an expired `--timeout` or an unreadable task status (the task may still hold its own `noout`), nor for mon/mgr/mds.
- `/cluster/ceph/status` was added to `cmd/testdata/pve-api-9.3.1-subset.json` with `scripts/pve_api_subset.py --add` (the same apidoc.js, Last-Modified unchanged; diff: only the new endpoint).
- Tests: `TestNooutOSDs` (parsing), `TestCephRestartWarnsAboutLeftoverNoout` (`--node` filters by node, cluster-wide, a failed task, no read with `--no-wait`/mgr/`--dry-run`), `TestCephRestartNoWarningWhenClean`. Mutation check: with the check switched off, the test fails.
- Checked live: see "C6 repeated" below (the exact `OSD_FLAGS` detail text and the warning after a failed task).
- pvecli cannot tell a leftover flag from one set on purpose; it only warns.

### C6 repeated, with L8 (2026-12-18, homelab)

Starting state as in "C6 and L4 live" (no `noout`, no checkpoint, 161 PGs `active+clean`). Binary built from the current diff (L4 + L8).

| Row | Step | Result |
|---|---|---|
| C6e | `ceph restart --node node5 --yes --no-wait`, stop after `[1/1] restarting osd.4` | **L6 reproduced** (second attempt): `failed to unset 'noout' flag on OSDs 4 … partial read`; checkpoint `next_index 0`, `noout_owned ["4"]` |
| C6f | `ceph health detail` and `GET /cluster/ceph/status` | `OSD_FLAGS` detail `osd.4 has flags noout`: the exact text L8 parses. The check carries `"blocks-restart": {"osd": 1, …}` |
| C6g | `ceph restart --node node5 --resume --yes -o json` | **L8 confirmed live:** stderr `Warning: osd.4 still has the 'noout' flag after the restart … ceph osd rm-noout osd.4`. **L9, finding:** the task failed, `command '/bin/systemctl restart ceph-osd@4' failed: exit code 1`; pvecli exit 1 with that error. osd.4 stayed **down** |
| C6h | rollback | `systemctl reset-failed ceph-osd@4 && systemctl start ceph-osd@4` (osd.4 up after ~15 s, 161 `active+clean`); `ceph osd rm-noout osd.4`; `ceph config-key rm pve/ceph-bulk-restart/node/node5` (the failed resume kept the checkpoint). Afterwards: no `noout`, no checkpoint, flags as before, health only `AUTH_INSECURE_*` |

**L9 (Proxmox VE / systemd):** `ceph-osd@.service` has `StartLimitBurst=3` and `StartLimitIntervalUSec=30min`. Within 30 minutes osd.4 had been started 4 times (09:14:24, 09:14:54, 09:42:49, 09:43:18), so systemd refused the fourth start with `start-limit-hit`. The bulk restart does not reset the start limit and does not check it beforehand; it leaves the OSD down and reports a failed task. Cause in this lab: the repeated test restarts, not pvecli. A real operator can hit it by retrying a failed or interrupted restart several times. Data stayed available (4 of 5 OSDs, size 3/min_size 2), but degraded until the rollback.

**Consequences of a leftover `noout` (L6/L7), now confirmed:** besides keeping a failed OSD from being marked out, `OSD_FLAGS` is marked `blocks-restart` for osd. A later ordinary (non-resume) OSD restart is therefore refused until the flag is removed.

**Proposals (L10 and L11 approved and implemented on 2026-12-18, see below):**
- **L10:** the L8 warning also says that the leftover flag blocks the next OSD restart.
- **L11:** after a failed OSD restart task, pvecli checks the state of the OSDs in scope (`GET /nodes/{node}/ceph/osd`, `status`) and names any OSD that is down, with the fix (`systemctl reset-failed ceph-osd@N && systemctl start ceph-osd@N` on the node). Read only; a behaviour change in the output.
- Lab plan: do not restart the same OSD more than twice within 30 minutes (row 11 and the rollback now mention `reset-failed`).
- Report L6, L7 and L9 to Proxmox (bugzilla).

### L10 and L11 (approved and implemented on 2026-12-18)

- **L10:** the leftover-`noout` warning also says that Proxmox VE refuses the next OSD restart while the flag is set (`OSD_FLAGS` has `blocks-restart` for osd, seen live in C6f).
- **L11:** after a failed OSD restart task (`task failed …`; not after success, a timeout or an unreadable status), `finishRestart` calls `checkDownOSDs` (`cmd/ceph/noout.go`): `GET /nodes/{taskNode}/ceph/osd` (the node that ran the task; the tree covers the whole cluster), keeps the OSDs of `--node` (all OSDs for `--service osd`) whose `status` is not `up`, and warns on stderr for each with its host and `systemctl reset-failed ceph-osd@N && systemctl start ceph-osd@N`. The command still returns the task's error (exit 1). A failed read → a warning only.
- The OSD name goes into the suggested command, so only names matching `osd.<digits>` are used.
- Permission: `Sys.Audit` or `Datastore.Audit` on `/` (checked in the 9.3.1 source, `PVE/API2/Ceph/OSD.pm`). The endpoint was already in the schema subset.
- Tests: `TestDownOSDs` (tree shape as returned by the homelab, host filter, a malformed name ignored), `TestCephRestartReportsDownOSDsAfterFailure` (`--node` scope, cluster-wide, no tree read after a successful task), `TestCephRestartWarnsAboutLeftoverNoout` checks the L10 text. Mutation check: with the L11 call switched off, the test fails.
- All checks green: tests, `-race`, vet, gofmt, golangci-lint v2.12.2 (0 issues), govulncheck (no vulnerabilities), wikicheck.
- **Not checked live end to end:** L11 needs an OSD left down after a failed task. The tree fields it reads (`type`, `name`, `host`, `status`) were seen live on 2026-12-18. Making an OSD fail on purpose again was not done; with the start limit it would need waiting 30 minutes between runs.
