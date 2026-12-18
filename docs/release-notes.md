# Release notes

## Unreleased

This release makes pvecli safer to run against production clusters. Several
defaults changed. Read **Breaking changes** before you upgrade scripts or CI jobs.

### Breaking changes

| Area | Before | Now | What to do |
|---|---|---|---|
| Confirmations | Only a few commands asked (e.g. `stop`). | Commands that delete, interrupt or change existing infrastructure ask. The exact list, and the commands that only add or stage something and do not ask, are in the README ("Behaviour"). Without a terminal, or with `-o json/yaml`, they refuse with `not confirmed: ...` and send no request that changes anything. | Add `--yes` (`-y`) in scripts, after you have checked the target. |
| SSH host keys | An unknown host was recorded on first use (`cluster update`); `console` followed your `~/.ssh/config`. | Strict: unknown **and** changed host keys are refused by `cluster update` and by every `ssh` that `console` runs. `cluster update` asks a node only for the key types that known_hosts holds for it, so one verified key type (e.g. ed25519) is enough. | Add verified node keys to `~/.ssh/known_hosts` (README, "Adding SSH host keys"), or opt in to trust on first use with `--accept-new-host-keys` / `ssh_host_key_policy: accept-new`. |
| `ssh_strict_host_key` | `true` refused unknown hosts. | No effect; strict is the default. `ssh_strict_host_key: false` **no longer** enables trust on first use. | Remove it. Use `ssh_host_key_policy` if you want trust on first use. |
| Power actions | Returned when the task was queued. | Wait for the task and report its failure (`--no-wait`, `--timeout`). | Use `--no-wait` for the old behaviour. |
| `--node` | Node-level commands used the first online node. | `node network set/reload`, `node firewall set`, `backup create --all`, `ceph restart --node` need `--node` in a multi-node cluster. | Pass `--node`. |
| `ceph restart --node X --service mon` | Silently restarted mon cluster-wide. | Error: `--node` restarts OSDs only. | Drop `--node` for mon/mgr/mds. |
| `ceph restart` (real restart) | Printed the task id; a failed restart task looked like success. | Waits for the task (`--timeout`, default 3600 s) and exits 1 if it fails; prints `task_id` and `node`. Found in the lab (L4). | Use `--no-wait` for the old behaviour. |
| `ceph restart` (OSDs) | Nothing was checked after the restart. | Warns on stderr when OSDs still have `noout` after the task ended (Proxmox VE 9.3.1 leaves it after a stopped or resumed restart, lab L6/L7; it also blocks the next OSD restart); `noout_left` in JSON. After a failed task, also warns about OSDs left down, with the commands to start them (lab L9). Exit status unchanged. Reads `GET /cluster/ceph/status` and `GET /nodes/{node}/ceph/osd` (`Sys.Audit`). | Unset a leftover flag with `ceph osd rm-noout osd.N`; start a down OSD as the warning says. |
| `ceph restart --dry-run` | Printed the task id. | Waits for the dry-run task and prints its log (the plan); fails if the task fails. | Read the plan from the output; `--timeout` bounds the wait. |
| `node network set` | Sent only the changed field. Proxmox VE then dropped the IPv4 address. | Reads the interface, sends it back with the change. Refused for DHCP/SLAAC interfaces and when other changes are staged. The API offers no lock: an edit made between pvecli's read and write is still overwritten, and the read-back check only detects some of these cases. | Review the returned `pending_changes`; `--allow-pending` to add to staged changes. |
| Stray arguments | Ignored (`node journal node1` read another node). | Error. | Use the documented flags. |
| Friendly messages | `instance 100 is already running` on stdout. | On stderr; exit status 1 unchanged. | Read stderr if you parse it. |
| `agent exec` | Exit 0 whatever the guest command returned. | Exits with the guest command's status. | Check the exit code. |
| `sdn fabrics status` | Exit 0 with partial data. | Partial data printed, warning on stderr, exit 1. | Treat exit 1 as "incomplete". |
| Tasks ending with `WARNINGS: n` | Reported as a failure, exit 1 (e.g. `lxc create --privileged`, whose task warns about nesting). | Success, exit 0; the `WARN:` lines go to stderr; `task wait` adds `warnings` to JSON. | Read stderr if you need the warnings. |
| `cluster update --maintenance` | Waited for every HA service to leave the node; a stopped HA guest never leaves, so the 15-minute wait always timed out. | Waits only for services that still have to move (not `stopped`/`disabled`/`ignored`). Found and verified on a 5-node PVE 9.3.1 cluster. | Nothing. |
| `cluster update` question | `Apply these updates now?` | Names the nodes that will be upgraded and the nodes that could not be checked (left alone). | Nothing. |
| `list`, `task list` | A node that did not answer was skipped; exit 0. | The rest is printed, stderr names the node, exit 1. | Treat exit 1 as "incomplete". |
| No `default_env`, several environments | A random environment was used (Go map order, could change between runs). | Error asking for `--env` or `default_env`. One environment is still the default. | Set `default_env` (`pvecli config set default_env <name>`). |
| `san status --node`, `san multipath ... --node` | Accepted, no effect. | Still accepted, prints a deprecation notice. | Drop `--node` there. |

### New

- `vm destroy <vmid>`: destroys a **stopped** VM with all disks, unreferenced disks with
  its VMID and its backup/replication/HA entries (`purge=1`,
  `destroy-unreferenced-disks=1`). Refuses running/paused VMs and VMs whose requested HA
  state is not stopped/disabled/ignored (checked in a lab: the HA manager state alone lags); never stops a VM itself; keeps backup archives; asks for confirmation.
- `lxc create <ctid>`: unprivileged by default (`--privileged`), `features nesting=1`
  for unprivileged containers like the web UI, root login with the user's SSH public key
  by default (`--ssh-public-key-file`, `--no-ssh-key`), optional root password only via
  `--password-stdin`. Private key files are refused.
- `task wait --timeout <seconds>`.
- `list` shows the guest agent as enabled for `agent: 1,fstrim_cloned_disks=1` and the
  other forms of the option (was `NO`).
- Help texts corrected: `console --ssh` (connects to the guest, falls back to the node),
  `--node` of `node`/`san` subcommands (says whether it is required).
- `ceph restart --plan`: local, approximate preview from `GET /cluster/ceph/metadata`.
  It sends no request that changes anything. It is not the server's plan and does not
  guarantee that the restart will succeed or is safe. Use `--dry-run` for the plan of
  Proxmox VE itself.
- `--accept-new-host-keys` for `cluster update` and `console`; `ssh_host_key_policy`.
- `node network set --allow-pending`; `node network reload` shows the staged diff first.
- The confirmation question names the environment and API host: `[env prod @ pve1] ...`.
- Warnings on stderr for an `http://` API URL, and for a proxy when certificate checks are off.
- `snapshot list`, `--node` for backups, `ca_cert`, ssh-agent support (earlier in this cycle).

### Security fixes

- API token values are scrubbed from error messages and debug output when Proxmox VE echoes them.
- `golang.org/x/crypto` v0.62.0 (govulncheck: no findings).
- Unknown SSH hosts are no longer trusted silently (see Breaking changes).

### Automation examples

```bash
# CI job: never prompts; refuses to act when --yes is missing.
pvecli --env lab -o json snapshot 100 --name pre-upgrade
pvecli --env lab -o json shutdown 100 --yes --timeout 300
pvecli --env lab -o json backup create --node node1 --vmid 100 --mode stop --yes --no-wait

# Preview first, then act.
pvecli --env lab ceph restart --service mgr --plan          # GET only, approximate
pvecli --env lab ceph restart --service mgr --dry-run       # Proxmox VE plan (sends POST, restarts nothing)
pvecli --env lab ceph restart --service mgr --yes

# Network change on one node, reviewed before it is applied.
pvecli --env lab -o json node network set vmbr1 --node node2 --ip-forward --yes | jq -r .result.pending_changes
pvecli --env lab node network reload --node node2 --yes

# cluster update with verified host keys (see README) ...
pvecli --env lab cluster update --yes
# ... or, once, trusting the nodes' current keys on first use (never a changed key):
pvecli --env lab cluster update --yes --accept-new-host-keys
```

A script that relied on a command running without `--yes` now fails with
`not confirmed: ...`. Exit status 1. Nothing was changed.

### Migration checklist

1. Search scripts for the commands listed in the README ("Behaviour") and add `--yes` where
   the action is intended.
2. Add verified node host keys to `~/.ssh/known_hosts` on every machine that runs
   `cluster update` or `console`, or set `ssh_host_key_policy: accept-new` on purpose.
3. Remove `ssh_strict_host_key` from `~/.devxo/pve.yaml`.
4. Add `--node` to node-level commands in multi-node clusters.
5. If you parsed the task id of `ceph restart --dry-run`, read the `task` field of the JSON output instead.
