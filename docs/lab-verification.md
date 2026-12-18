# Lab verification before a release

This plan checks, on a **lab** Proxmox VE 9.3 cluster, what the mock tests cannot prove. Scope: `node network set`, `ceph restart` and the SSH logic of `cluster update`. Parts of the plan were run on the homelab on 2026-12-17 and 2026-12-18; the protocols and findings are in `docs/audit.md` (section 10 and the sections after it). Section 1 (`node network set`) has not been run yet.

It is run by hand by a person with console access. It is never run against production and never uses production credentials.

## 0. General prerequisites

1. A separate lab cluster, Proxmox VE 9.3.x (`pveversion` on every node), at least 3 nodes. For `ceph restart`: Ceph with at least 3 OSDs on 3 nodes, `HEALTH_OK`.
2. Out-of-band console access to every node: IPMI/iLO/KVM, or the host console for a nested lab. Without it, the network is not touched.
3. Nested lab: a snapshot of every node VM before each section.
4. A separate API token for the lab only, e.g. `root@pam!lab-pvecli`. Permissions:
   - `Sys.Modify` on `/` for `ceph restart`;
   - `Sys.Modify` on `/nodes/<node>` for `node network set/reload`;
   - `Sys.Audit` for reading.
5. A separate HOME for pvecli, so that the production `~/.devxo/pve.yaml` is not loaded:

   ```bash
   export LAB_HOME=$(mktemp -d)
   mkdir -m 700 "$LAB_HOME/.devxo" "$LAB_HOME/.ssh"
   scp root@<lab-node1>:/etc/pve/pve-root-ca.pem "$LAB_HOME/.devxo/lab-ca.pem"
   cat > "$LAB_HOME/.devxo/pve.yaml" <<'EOF'
   environments:
     lab:
       api_url: https://<lab-node1>:8006/api2/json
       token_id: root@pam!lab-pvecli
       token_secret: <lab secret, entered by hand>
       ca_cert: ~/.devxo/lab-ca.pem
       ssh_user: root
       ssh_key_path: ~/.ssh/id_ed25519_lab
   default_env: lab
   EOF
   chmod 600 "$LAB_HOME/.devxo/pve.yaml"
   alias lab='HOME=$LAB_HOME pvecli --env lab'
   lab --version && lab cluster    # must show the LAB cluster
   ```

6. The binary is built from the current diff: `go build -o pvecli .`. `lab --version` must show the expected version.
7. The results (exit code, stdout/stderr, checks) are written to a protocol, one row per step.

Stop at the first unexpected behaviour: run "Rollback" and record a finding.

## 1. `node network set`

**Goal:** confirm that the read-modify-write keeps the addressing. Proxmox `update_network` sets `method=manual` when `address` is missing. Also: `type` is sent, `cidr` is not sent together with `address`, `--ip-forward`/`--vrf` are applied.

### 1.1 Preparation (on `<lab-node2>`, through the console)

```bash
cp -a /etc/network/interfaces /root/interfaces.before-pvecli
# A test bridge in an unused subnet, NOT the management bridge:
pvesh create /nodes/<lab-node2>/network --iface vmbr99 --type bridge \
  --cidr 198.51.100.10/24 --autostart 1 --comments "pvecli lab test"
pvesh set /nodes/<lab-node2>/network      # apply
ip -br addr show vmbr99                   # 198.51.100.10/24, UP
pvesh get /nodes/<lab-node2>/network/vmbr99 --output-format json > /root/vmbr99.before.json
```

### 1.2 Steps

| # | Command | Expected result |
|---|---|---|
| 1 | `lab node network set vmbr99 --ip-forward` | error `--node is required in a cluster with N nodes`, exit 1, nothing sent |
| 2 | `lab node network set vmbr99 --node <lab-node2> --ip-forward -o json` (without `--yes`) | refused: `not confirmed: [env lab @ <lab-node1>] Stage a change of interface vmbr99 on <lab-node2> (ip-forward)?`, exit 1, `interfaces.new` not created |
| 2a | the same with `--yes` | exit 0; JSON with `node`, `iface`, `result.pending_changes` (diff for `vmbr99` only), no `mismatch`; `unverified` names the fields that GET does not return |
| 2b | concurrent change: in the web UI of node2, change the comment of another interface without Apply; then `lab node network set vmbr99 --node <lab-node2> --ip-forward=false --yes` | refused with `already has staged network changes`, the diff of the UI change is shown, nothing sent |
| 2c | the same with `--allow-pending` | exit 0; `pending_changes` contains both changes |
| 3 | `diff /etc/network/interfaces /etc/network/interfaces.new` on node2 | only the ip-forward change in `vmbr99`; `address`, `gateway`, `bridge-ports` and `autostart` unchanged; no changes to other interfaces |
| 4 | `pvesh get /nodes/<lab-node2>/network/vmbr99 --output-format json` | `method: static`, `address: 198.51.100.10`, `netmask: 24`, `ip-forward: 1`; the other fields as in `vmbr99.before.json` |
| 5 | `lab node network reload --node <lab-node2>` (without `--yes`, without a TTY: `</dev/null`) | stderr shows the staged diff; refused with `not confirmed`, exit 1, `interfaces.new` still exists |
| 6 | `lab node network reload --node <lab-node2> --yes` | exit 0; task OK |
| 7 | `ip -br addr show vmbr99`; `sysctl net.ipv4.conf.vmbr99.forwarding` | the address is kept; forwarding = 1 |
| 8 | `lab node network set vmbr99 --node <lab-node2> --ip-forward=false` and reload | forwarding = 0, the address is kept |
| 9 | (optional, only with a console) steps 2–7 on the management bridge of node2 | node2 stays reachable over SSH/API; `pvecm status` is OK |

### 1.3 Checks afterwards

- `pvecm status`: quorum unchanged.
- `ping <lab-node2>`: management access is kept.
- `pvesh get /nodes/<lab-node2>/network` shows no unexpected pending changes.
- `journalctl -u networking -u pveproxy --since -15min` shows no errors.

### 1.4 Rollback

```bash
# pending change, before reload:
rm -f /etc/network/interfaces.new
# after reload, through the console:
cp -a /root/interfaces.before-pvecli /etc/network/interfaces && ifreload -a
# remove the test bridge:
pvesh delete /nodes/<lab-node2>/network/vmbr99 && pvesh set /nodes/<lab-node2>/network
```

Nested lab: roll back to the snapshot.

## 2. `ceph restart`

**Goal:** confirm the scope (`--node` OSDs only, cluster-wide with `--service`), dry-run (a POST and a task that only logs the plan), `--resume`, the confirmation, and that `noout` is removed at the end.

### 2.1 Prerequisites

```bash
ceph -s                      # HEALTH_OK, all OSDs up/in, PGs active+clean
ceph osd dump | grep flags   # record the current flags
ceph versions > /root/ceph-versions.before
```

Restart-bulk refuses on HEALTH_WARN with incompatible checks and on HEALTH_ERR. The test starts from `HEALTH_OK` only. (On the homelab, a `HEALTH_ERR` caused only by `AUTH_INSECURE_*` did not block the restart; Proxmox VE lists these checks as safe for a rolling restart.)

### 2.2 Steps

| # | Command | Expected result |
|---|---|---|
| 1 | `lab ceph restart --node <n2> --service mon --yes` | error `--node restarts the OSDs of one node only… drop --node`, exit 1, no request |
| 2 | `lab ceph restart --resume --service osd --yes` | error `--resume applies to a per-node OSD restart; add --node`, exit 1 |
| 3 | `lab ceph restart --service osd </dev/null` | refused with `not confirmed`, exit 1 |
| 4 | `lab ceph restart --service mgr --dry-run -o json` | exit 0; JSON with `task`, `status: OK` and `log` (the Proxmox VE plan: which mgr daemons, in which order) |
| 5 | after 4: `ceph -s`, `ceph versions`, `journalctl -u ceph-mgr@* --since -10min` | nothing was restarted; `pvecli task log <task>` shows the same log |
| 6 | `lab ceph restart --node <n2> --dry-run` | the log names only the OSDs of n2 |
| 6a | `lab ceph restart --node <n2> --plan -o json` while recording the HTTP requests (`--debug`) | GET requests only (`/cluster/ceph/metadata`); the list matches the OSDs of n2 in `ceph osd tree`; the "Approximate" note is present |
| 6b | `lab ceph restart --service osd --plan --only-outdated` after upgrading the packages of one node without a restart | the OSDs whose version differs from the installed one are marked; compare with `--dry-run --only-outdated` (the server's plan is authoritative) |
| 7 | `lab ceph restart --node <n2> --yes` | pvecli waits for the task; the OSDs of n2 restart one at a time; the task is OK, exit 0 |
| 8 | during 7, in another console: `ceph -s`, `ceph osd dump \| grep -E 'flags\|noout'` | temporary `noout` on the OSDs of n2 only |
| 9 | after 7: `ceph -s`, `ceph osd dump \| grep noout` | HEALTH_OK, no `noout` left |
| 10 | `lab ceph restart --service mgr --yes` | the mgr daemons restart one at a time; HEALTH_OK at the end |
| 11 | interrupt and resume: start 7 with `--no-wait`, stop the task half-way (`pvesh delete /nodes/<n2>/tasks/<UPID>`), then `lab ceph restart --node <n2> --resume --yes` | expected from the API description: `noout` is removed after the stop; resume continues from the checkpoint. **Actual in 9.3.1 (2026-12-18):** `noout` stays after the stop and after the resume (audit L6/L7). pvecli warns about it after the task (L8); remove it with `ceph osd rm-noout osd.N`. Do not restart the same OSD more than twice within 30 minutes: `ceph-osd@.service` allows 3 starts per 30 min, and the next restart leaves the OSD down (`start-limit-hit`, audit L9) |

### 2.3 Checks afterwards

- `ceph -s`: HEALTH_OK, all OSDs up/in.
- `ceph versions` matches `/root/ceph-versions.before` if there was no upgrade.
- `ceph osd dump | grep flags`: as before the test; no OSD has `noout`.
- `lab task list --limit 10`: all tasks are OK.

### 2.4 Rollback

```bash
pvesh delete /nodes/<n>/tasks/<UPID>   # stop a running restart task
ceph osd unset noout                   # if a cluster-wide noout is left
ceph osd rm-noout osd.<id>             # for noout left on a single OSD
systemctl reset-failed ceph-osd@<id>   # if systemd refused it (start-limit-hit)
systemctl start ceph-osd@<id>          # if an OSD stayed down
ceph config-key rm pve/ceph-bulk-restart/node/<n>   # checkpoint left by a failed run
ceph -s                                # wait for HEALTH_OK
```

## 3. SSH logic of `cluster update`

**Goal:** confirm:
- known_hosts behaviour: by default an unknown and a changed key are refused; with `--accept-new-host-keys` an unknown key is recorded and a changed key is still refused;
- ssh-agent and `~` in the key path;
- shell quoting of node names;
- the confirmation and stopping at the first error;
- `--maintenance`: HA guests are moved and the mode is removed after success and after an error.

### 3.1 Prerequisites

- A lab key `~/.ssh/id_ed25519_lab` in `$LAB_HOME/.ssh`, with a passphrase. The public key is in `/root/.ssh/authorized_keys` on all lab nodes.
- `$LAB_HOME/.ssh/known_hosts` starts **empty**. The real `~/.ssh` is not used, because HOME is `$LAB_HOME`.
- An HA test guest on n2: `ha-manager add vm:<id>`.
- Snapshots of the nodes (nested), or a confirmed APT mirror/repository for the lab.

### 3.2 Steps

| # | Command | Expected result |
|---|---|---|
| 1 | `lab cluster update </dev/null` (empty known_hosts, no agent) | error about a passphrase-protected key with a hint to use `ssh-add`, exit 1 |
| 2 | `eval $(ssh-agent) && ssh-add $LAB_HOME/.ssh/id_ed25519_lab`, then `lab cluster update </dev/null` (known_hosts still empty) | for every node: refused with `host key for <ip> is not in .../known_hosts; nothing was run. It presented ssh-ed25519 SHA256:...`; exit 1; known_hosts stays empty; `/var/log/auth.log` on the nodes shows no executed command |
| 2a | for n1: the procedure from the README, "Adding SSH host keys" (fingerprint from the console of n1, `ssh-keyscan`, compare, add) | the fingerprints match; a line for the IP of n1 in known_hosts |
| 3 | `lab cluster update </dev/null` | n1 passes the check step; n2/n3 are refused as unknown; refused with `not confirmed`, nothing installed |
| 4 | `lab cluster update --accept-new-host-keys </dev/null` | n2/n3 are recorded in known_hosts (one line per IP); the check step passes; refused with `not confirmed` |
| 5 | replace the known_hosts entry of n3 with another key (`ssh-keyscan` of another host); repeat 4 | n3 is refused with `has CHANGED`, both fingerprints and file:line are shown; known_hosts is unchanged; nothing runs on n3 |
| 5a | the same with `ssh_host_key_policy: accept-new` in the configuration | still refused with `has CHANGED` |
| 5b | `lab console <vmid> --ssh` to a node with an unknown key | `ssh` refuses (`Host key verification failed`), whatever `StrictHostKeyChecking` says in `~/.ssh/config` |
| 6 | restore known_hosts; `lab cluster update --yes` on a cluster that is up to date | "All nodes are up to date", exit 0 |
| 7 | with updates available: `lab cluster update --maintenance --yes` | node by node: maintenance → the HA guest moves → `dist-upgrade` → maintenance off; exit 0 |
| 8 | during 7, in another console: `ha-manager status` | a node is in maintenance only during its own upgrade; the guest comes back or stays on another node |
| 8a | record `ha-manager status` on PVE 9.3 and compare with the format pvecli recognises (`quorum ...`, `service vm:<id> (<node>, <state>)`) | matches; if not, `--maintenance` would wait wrongly, which is a finding (review F6) |
| 9 | error: temporarily break apt on n2 (e.g. an invalid line in `/etc/apt/sources.list.d/lab-broken.list`), then `lab cluster update --maintenance --yes` | n1 is upgraded; n2 is `failed`; n3 is `skipped`; exit 1; a message that n2 stays in maintenance, with the command to leave it |
| 10 | `lab ha maintenance <n2> disable --yes`; remove `lab-broken.list` | n2 leaves maintenance |
| 11 | maintenance timeout: an HA guest that cannot migrate (e.g. with a local disk), and `lab cluster update --maintenance --yes` | after the wait runs out the node does **not** stay in maintenance; a clear message, the upgrade is not run, exit 1 |

### 3.3 Checks afterwards

- `pveversion -v` on all nodes: the same versions after a successful run.
- `pvecm status`: quorum OK.
- `ha-manager status`: no node is in maintenance.
- `grep -E 'Commandline|Start-Date' /var/log/apt/history.log`: exactly one `dist-upgrade` operation per node, with the flags `--force-confdef --force-confold`.
- Reboot needed: `ls /var/run/reboot-required`, or compare `uname -r` with the installed kernel. pvecli does not reboot nodes; that is done by hand.

### 3.4 Rollback

```bash
ha-manager crm-command node-maintenance disable <node>   # if maintenance is left on
rm -f /etc/apt/sources.list.d/lab-broken.list && apt update
dpkg --configure -a && apt -f install                    # interrupted upgrade
```

Nested lab: roll back to the node snapshots. A known hosts entry on the workstation: `ssh-keygen -R <ip> -f $LAB_HOME/.ssh/known_hosts`.

## 3a. `vm destroy` and `lxc create` (stage 10)

Only test guests with IDs from 9900 upwards, created for this purpose. Nothing productive is deleted.

### 3a.1 Preparation

- `<lab-node1>`: storage `local-lvm` (or `local-zfs`), template `local:vztmpl/debian-13-standard_*.tar.zst`, bridge `vmbr0` with DHCP.
- VM 9901 (small, no OS), with a backup job that includes it, and with a replication job if there is a second node with ZFS.
- A hand-made "unreferenced" disk: `pvesm alloc local-lvm 9901 vm-9901-disk-9 1G`.
- Key: `ssh-keygen -t ed25519 -f $LAB_HOME/.ssh/id_ed25519 -N ''`.

### 3a.2 Steps

| # | Command | Expected result |
|---|---|---|
| 1 | `lab start 9901`, then `lab vm destroy 9901 --yes` | refused with `VM 9901 is running`, exit 1, the VM still exists |
| 2 | `ha-manager add vm:9901 --state started`; `lab stop 9901 --yes`; right after it `lab vm destroy 9901 --yes` | refused with `managed by HA with state "started"` (or `is running`, if HA has already started it) |
| 3 | `ha-manager set vm:9901 --state stopped`; wait for `stopped`; `lab vm destroy 9901 </dev/null` | refused with `not confirmed`, nothing sent |
| 4 | `lab vm destroy 9901 --yes -o json` | exit 0; `pvesm list local-lvm --vmid 9901` is empty (including `disk-9`); `ha-manager status` without `vm:9901`; the backup/replication jobs without 9901; the backup archives of 9901 are still there |
| 5 | `lab vm destroy 9901 --yes` | error `not found`, exit 1 |
| 6 | (race) `lab start 9902` at the moment of `lab vm destroy 9902 --yes` | either refused by pvecli, or a failed task from Proxmox VE (`VM 9902 is running - destroy failed`); the VM is not deleted |
| 7 | `HOME=$LAB_HOME lab lxc create 9910 --node <lab-node1> --storage local-lvm --ostemplate <tpl> --hostname t9910 --start -o json` | exit 0; `pct config 9910` has `unprivileged: 1`, `features: nesting=1`; `ssh root@<ip>` with the key works; no password (`passwd -S root` → `L`/`NP`) |
| 8 | `printf 'Lab-Pass-1\n' \| lab lxc create 9911 --node <lab-node1> --storage local-lvm --ostemplate <tpl> --no-ssh-key --password-stdin` | exit 0; login with the password from the console works; `ps`/history do not contain the password |
| 9 | `lab lxc create 9912 ... --privileged` | a warning on stderr; `pct config 9912` without `unprivileged: 1`; with a token without `Sys.Modify` on `/` → a permission error |
| 10 | `lab lxc create 9910 ...` (ID taken), `--ssh-public-key-file $LAB_HOME/.ssh/id_ed25519` (private key) | refused without a request in both cases |

### 3a.3 Rollback

`pct destroy 9910 --purge`, `pct destroy 9911 --purge`, `pct destroy 9912 --purge`; if row 4 failed: `qm destroy 9901 --purge --destroy-unreferenced-disks 1`, `ha-manager remove vm:9901`.

## 4. Success criterion

Every row in the tables matches the expected result and the checks afterwards are green. The protocol and every deviation are added to `docs/audit.md` (section 10 and later, "Lab verification"). Only then are S3/S4/S5 and the SSH logic of `cluster update` counted as verified in a real environment.
